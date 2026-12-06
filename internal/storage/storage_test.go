package storage

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"llm-consolidated-memory/internal/domain"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.sqlite")
	store, err := Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() {
		_ = store.Close()
	})
	return store
}

func TestMigrationsAndIntegrityChecks(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "reopen.sqlite")

	first, err := Open(dbPath)
	if err != nil {
		t.Fatalf("first open: %v", err)
	}
	if err := first.IntegrityCheck(ctx); err != nil {
		t.Fatalf("integrity check: %v", err)
	}
	if err := first.FTSIntegrityCheck(ctx); err != nil {
		t.Fatalf("fts integrity check: %v", err)
	}
	_ = first.Close()

	second, err := Open(dbPath)
	if err != nil {
		t.Fatalf("reopen failed: %v", err)
	}
	defer second.Close()
	if err := second.FTSIntegrityCheck(ctx); err != nil {
		t.Fatalf("reopen fts integrity check: %v", err)
	}
}

func TestFTSTriggersExcludeNonSearchableAndCleanOnDelete(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)

	tx, err := store.BeginTx(ctx)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	conv := domain.Conversation{
		ID:            "codex:conv-1",
		Source:        domain.SourceCodex,
		NativeID:      "conv-1",
		SourcePath:    "/tmp/rollout-1.jsonl",
		Workspace:     "/home/user/ebpf-app",
		Title:         "Add eBPF socket filter",
		Summary:       "Implemented socket filter for packet capture.",
		SummarySource: domain.SummaryExtractive,
		StartedAt:     "2026-12-01T10:00:00Z",
		UpdatedAt:     "2026-12-01T10:15:00Z",
		EntryCount:    3,
		UserTurnCount: 1,
	}
	if err := store.UpsertConversationTx(ctx, tx, conv); err != nil {
		t.Fatalf("upsert conv: %v", err)
	}
	entries := []domain.Entry{
		{
			ConversationID: conv.ID,
			Seq:            1,
			SourceLine:     3,
			Timestamp:      "2026-12-01T10:00:00Z",
			Role:           domain.RoleSystem,
			Kind:           domain.KindSystemPrompt,
			Text:           "secretboilerplatephrase should never appear in fts",
			Searchable:     false,
		},
		{
			ConversationID: conv.ID,
			Seq:            2,
			SourceLine:     6,
			Timestamp:      "2026-12-01T10:01:00Z",
			Role:           domain.RoleUser,
			Kind:           domain.KindMessage,
			Text:           "How do I attach an eBPF socket filter in Go?",
			Searchable:     true,
		},
		{
			ConversationID: conv.ID,
			Seq:            3,
			SourceLine:     12,
			Timestamp:      "2026-12-01T10:02:00Z",
			Role:           domain.RoleTool,
			Kind:           domain.KindToolResult,
			ToolName:       "exec",
			CallID:         "call-1",
			Text:           "toolonlytoken output from bpftool",
			Searchable:     true,
		},
	}
	if err := store.InsertEntriesTx(ctx, tx, entries); err != nil {
		t.Fatalf("insert entries: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}

	resBoiler, err := store.Search(ctx, domain.SearchQuery{Query: "secretboilerplatephrase"})
	if err != nil {
		t.Fatalf("search boilerplate: %v", err)
	}
	if len(resBoiler.Hits) != 0 {
		t.Fatalf("expected 0 hits for non-searchable system prompt, got %d", len(resBoiler.Hits))
	}

	resMsg, err := store.Search(ctx, domain.SearchQuery{Query: "eBPF socket"})
	if err != nil {
		t.Fatalf("search message: %v", err)
	}
	if len(resMsg.Hits) != 1 || len(resMsg.Hits[0].Anchors) != 1 {
		t.Fatalf("expected 1 hit with 1 anchor, got %+v", resMsg)
	}
	if resMsg.Hits[0].Anchors[0].Seq != 2 || resMsg.Hits[0].Anchors[0].SourceLine != 6 {
		t.Fatalf("unexpected anchor: %+v", resMsg.Hits[0].Anchors[0])
	}

	resToolExcluded, err := store.Search(ctx, domain.SearchQuery{Query: "toolonlytoken", IncludeTools: false})
	if err != nil {
		t.Fatalf("search tool excluded: %v", err)
	}
	if len(resToolExcluded.Hits) != 0 {
		t.Fatalf("expected tool hit excluded by default, got %d", len(resToolExcluded.Hits))
	}

	resToolIncluded, err := store.Search(ctx, domain.SearchQuery{Query: "toolonlytoken", IncludeTools: true})
	if err != nil {
		t.Fatalf("search tool included: %v", err)
	}
	if len(resToolIncluded.Hits) != 1 {
		t.Fatalf("expected 1 tool hit when IncludeTools=true, got %d", len(resToolIncluded.Hits))
	}

	resPunct, err := store.Search(ctx, domain.SearchQuery{Query: "eBPF: (socket/filter)"})
	if err != nil {
		t.Fatalf("search with punctuation should fallback cleanly: %v", err)
	}
	if !resPunct.FallbackUsed {
		t.Fatalf("expected FallbackUsed=true for raw punctuation query")
	}

	tx2, err := store.BeginTx(ctx)
	if err != nil {
		t.Fatalf("begin tx2: %v", err)
	}
	if err := store.DeleteConversationEntriesTx(ctx, tx2, conv.ID); err != nil {
		t.Fatalf("delete entries: %v", err)
	}
	if err := tx2.Commit(); err != nil {
		t.Fatalf("commit tx2: %v", err)
	}
	if err := store.FTSIntegrityCheck(ctx); err != nil {
		t.Fatalf("fts integrity after delete: %v", err)
	}

	resAfterDelete, err := store.Search(ctx, domain.SearchQuery{Query: "toolonlytoken", IncludeTools: true})
	if err != nil {
		t.Fatalf("search after delete: %v", err)
	}
	if len(resAfterDelete.Hits) != 0 {
		t.Fatalf("expected 0 hits after delete, got %d", len(resAfterDelete.Hits))
	}
}

func TestResolveConversationPrefixAndAmbiguity(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)

	tx, err := store.BeginTx(ctx)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	for _, id := range []string{"abc111", "abc222", "xyz999"} {
		err := store.UpsertConversationTx(ctx, tx, domain.Conversation{
			ID:         domain.ConversationID(domain.SourceCodex, id),
			Source:     domain.SourceCodex,
			NativeID:   id,
			SourcePath: "/tmp/" + id + ".jsonl",
			UpdatedAt:  "2026-12-01T10:00:00Z",
		})
		if err != nil {
			t.Fatalf("upsert %s: %v", id, err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}

	got, err := store.ResolveConversation(ctx, "xyz")
	if err != nil || got.ID != "codex:xyz999" {
		t.Fatalf("resolve unique prefix: got=%+v err=%v", got, err)
	}

	_, err = store.ResolveConversation(ctx, "abc")
	if !errors.Is(err, ErrAmbiguousConversation) {
		t.Fatalf("expected ErrAmbiguousConversation, got %v", err)
	}

	_, err = store.ResolveConversation(ctx, "missing")
	if !errors.Is(err, ErrConversationNotFound) {
		t.Fatalf("expected ErrConversationNotFound, got %v", err)
	}
}

func TestSearchWorkspaceDirectoryBoundaryAndEscaping(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)

	tx, err := store.BeginTx(ctx)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	records := []struct {
		id        string
		workspace string
	}{
		{"codex:exact", "/home/user/app_one"},
		{"codex:nested", "/home/user/app_one/cmd/server"},
		{"codex:sibling", "/home/user/app_one-v2"},
		{"codex:wildcard", "/home/user/appXone"},
	}
	for i, r := range records {
		conv := domain.Conversation{
			ID:            r.id,
			Source:        domain.SourceCodex,
			NativeID:      r.id,
			SourcePath:    "/tmp/" + r.id + ".jsonl",
			Workspace:     r.workspace,
			Title:         "Workspace test",
			UpdatedAt:     "2026-12-06T10:00:00Z",
			EntryCount:    1,
			UserTurnCount: 1,
		}
		if err := store.UpsertConversationTx(ctx, tx, conv); err != nil {
			t.Fatalf("upsert conv %s: %v", r.id, err)
		}
		entry := domain.Entry{
			ConversationID: r.id,
			Seq:            1,
			SourceLine:     i + 1,
			Role:           domain.RoleUser,
			Kind:           domain.KindMessage,
			Text:           "shareduniquekeyword for workspace test",
			Searchable:     true,
		}
		if err := store.InsertEntriesTx(ctx, tx, []domain.Entry{entry}); err != nil {
			t.Fatalf("insert entry %s: %v", r.id, err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}

	dirRes, err := store.Search(ctx, domain.SearchQuery{
		Query:     "shareduniquekeyword",
		Workspace: "/home/user/app_one",
	})
	if err != nil {
		t.Fatalf("search by directory: %v", err)
	}
	if len(dirRes.Hits) != 2 {
		t.Fatalf("expected 2 hits (exact + nested), got %d: %+v", len(dirRes.Hits), dirRes.Hits)
	}
	gotIDs := map[string]bool{}
	for _, h := range dirRes.Hits {
		gotIDs[h.Conversation.ID] = true
	}
	if !gotIDs["codex:exact"] || !gotIDs["codex:nested"] {
		t.Fatalf("expected exact and nested matches only, got %+v", gotIDs)
	}

	subRes, err := store.Search(ctx, domain.SearchQuery{
		Query:     "shareduniquekeyword",
		Workspace: "app_one",
	})
	if err != nil {
		t.Fatalf("search by substring: %v", err)
	}
	if len(subRes.Hits) != 3 {
		t.Fatalf("expected 3 hits (escaped underscore excludes appXone), got %d", len(subRes.Hits))
	}
}
