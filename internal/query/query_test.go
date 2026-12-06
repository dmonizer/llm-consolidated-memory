package query

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"llm-consolidated-memory/internal/domain"
	"llm-consolidated-memory/internal/storage"
)

func TestReadServiceSeqAroundRenderedLinesAndRawLines(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	store, err := storage.Open(filepath.Join(tmp, "mem.sqlite"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer store.Close()

	rawPath := filepath.Join(tmp, "transcript.jsonl")
	rawContent := "{\"line\":1}\n{\"line\":2}\n{\"line\":3}\n{\"line\":4}\n{\"line\":5}\n"
	if err := os.WriteFile(rawPath, []byte(rawContent), 0o644); err != nil {
		t.Fatalf("write raw: %v", err)
	}

	tx, err := store.BeginTx(ctx)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	conv := domain.Conversation{
		ID:            "antigravity:conv-xyz",
		Source:        domain.SourceAntigravity,
		NativeID:      "conv-xyz",
		SourcePath:    rawPath,
		Title:         "Query Slicing Test",
		EntryCount:    4,
		UserTurnCount: 2,
		UpdatedAt:     "2026-12-06T09:00:00Z",
	}
	if err := store.UpsertConversationTx(ctx, tx, conv); err != nil {
		t.Fatalf("upsert conv: %v", err)
	}
	entries := []domain.Entry{
		{ConversationID: conv.ID, Seq: 1, SourceLine: 1, Role: domain.RoleUser, Kind: domain.KindMessage, Text: "first question", Searchable: true},
		{ConversationID: conv.ID, Seq: 2, SourceLine: 2, Role: domain.RoleAssistant, Kind: domain.KindMessage, Text: "first answer", Searchable: true},
		{ConversationID: conv.ID, Seq: 3, SourceLine: 3, Role: domain.RoleTool, Kind: domain.KindToolCall, ToolName: "exec", Text: "echo hi", Searchable: true},
		{ConversationID: conv.ID, Seq: 4, SourceLine: 4, Role: domain.RoleAssistant, Kind: domain.KindMessage, Text: "final wrap up", Searchable: true},
	}
	if err := store.InsertEntriesTx(ctx, tx, entries); err != nil {
		t.Fatalf("insert entries: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}

	svc := NewReadService(store)

	seqSlice, err := svc.Read(ctx, domain.ReadRequest{
		ConversationRef: "conv-xyz",
		Mode:            domain.ReadModeSeq,
		FromSeq:         1,
		ToSeq:           2,
	})
	if err != nil {
		t.Fatalf("seq read: %v", err)
	}
	if len(seqSlice.Entries) != 2 || !seqSlice.HasMore || seqSlice.NextFrom != 3 {
		t.Fatalf("unexpected seq slice: %+v", seqSlice)
	}

	aroundSlice, err := svc.Read(ctx, domain.ReadRequest{
		ConversationRef: conv.ID,
		Mode:            domain.ReadModeAround,
		AroundSeq:       3,
		Context:         1,
	})
	if err != nil {
		t.Fatalf("around read: %v", err)
	}
	if len(aroundSlice.Entries) != 3 || aroundSlice.Entries[0].Seq != 2 || aroundSlice.Entries[2].Seq != 4 {
		t.Fatalf("unexpected around slice: %+v", aroundSlice.Entries)
	}

	lineSlice, err := svc.Read(ctx, domain.ReadRequest{
		ConversationRef: conv.ID,
		Mode:            domain.ReadModeLines,
		StartLine:       1,
		EndLine:         4,
		HideTools:       true,
	})
	if err != nil {
		t.Fatalf("lines read: %v", err)
	}
	if len(lineSlice.RenderedLines) != 4 || !lineSlice.HasMore || lineSlice.NextFrom != 5 {
		t.Fatalf("unexpected line slice: len=%d hasMore=%v next=%d", len(lineSlice.RenderedLines), lineSlice.HasMore, lineSlice.NextFrom)
	}

	rawSlice, err := svc.Read(ctx, domain.ReadRequest{
		ConversationRef: conv.ID,
		Mode:            domain.ReadModeRawLines,
		StartLine:       2,
		EndLine:         4,
	})
	if err != nil {
		t.Fatalf("raw lines read: %v", err)
	}
	if len(rawSlice.RawLines) != 3 || rawSlice.TotalLines != 5 || !rawSlice.HasMore || rawSlice.NextFrom != 5 {
		t.Fatalf("unexpected raw slice: %+v", rawSlice)
	}
	if rawSlice.RawLines[0].Text != "{\"line\":2}" {
		t.Fatalf("unexpected raw line 2: %q", rawSlice.RawLines[0].Text)
	}
}

func TestParseLineRange(t *testing.T) {
	s, e, err := ParseLineRange("10:25")
	if err != nil || s != 10 || e != 25 {
		t.Fatalf("got %d:%d err=%v", s, e, err)
	}
	if _, _, err := ParseLineRange("25:10"); err == nil {
		t.Fatalf("expected error for descending range")
	}
}
