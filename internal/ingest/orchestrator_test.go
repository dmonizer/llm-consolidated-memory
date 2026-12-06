package ingest

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"llm-consolidated-memory/internal/domain"
	"llm-consolidated-memory/internal/storage"
)

type fakeLineRecord struct {
	Role      string `json:"role"`
	Text      string `json:"text"`
	Timestamp string `json:"ts"`
}

type fakeAdapter struct {
	filePath string
	meta     MetadataIndex
}

func (a *fakeAdapter) Name() domain.Source {
	return domain.SourceCodex
}

func (a *fakeAdapter) LoadMetadata(context.Context) (MetadataIndex, error) {
	return a.meta, nil
}

func (a *fakeAdapter) Discover(context.Context) ([]DiscoveredFile, error) {
	return []DiscoveredFile{
		{
			Path:           a.filePath,
			RootLabel:      "test",
			Source:         domain.SourceCodex,
			NativeID:       "sess-1",
			ConversationID: domain.ConversationID(domain.SourceCodex, "sess-1"),
		},
	}, nil
}

func (a *fakeAdapter) Parse(_ context.Context, file DiscoveredFile, opts ParseOptions) (ParseResult, error) {
	res := ParseResult{
		ConversationID: file.ConversationID,
		NativeID:       file.NativeID,
		Workspace:      "/home/user/demo",
		LastSeq:        opts.StartSeq,
		LastLineNo:     opts.StartLine,
		NewOffset:      opts.StartOffset,
	}
	newOff, lastLine, err := ScanCompleteLines(file.Path, opts.StartOffset, opts.StartLine, func(lineNo int, byteOffset int64, raw []byte) error {
		if len(raw) == 0 {
			return nil
		}
		var rec fakeLineRecord
		if err := json.Unmarshal(raw, &rec); err != nil {
			res.SkippedMalformedLines++
			return nil
		}
		res.LastSeq++
		ts := domain.NormalizeTimestamp(rec.Timestamp)
		if res.StartedAt == "" || (ts != "" && ts < res.StartedAt) {
			res.StartedAt = ts
		}
		if ts > res.UpdatedAt {
			res.UpdatedAt = ts
		}
		res.Entries = append(res.Entries, domain.Entry{
			ConversationID:   file.ConversationID,
			Seq:              res.LastSeq,
			SourceLine:       lineNo,
			SourceByteOffset: byteOffset,
			Timestamp:        ts,
			Role:             domain.Role(rec.Role),
			Kind:             domain.KindMessage,
			Text:             rec.Text,
			Searchable:       true,
		})
		return nil
	})
	if err != nil {
		return ParseResult{}, err
	}
	res.NewOffset = newOff
	res.LastLineNo = lastLine
	return res, nil
}

func TestScanCompleteLinesSkipsIncompleteTrailingLineAndHandlesHugeLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stream.jsonl")
	huge := strings.Repeat("x", 300*1024)
	content := "{\"a\":1}\n" + huge + "\n{\"partial\":tru"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	var lines []string
	var lineNos []int
	newOff, lastLine, err := ScanCompleteLines(path, 0, 0, func(lineNo int, _ int64, raw []byte) error {
		lineNos = append(lineNos, lineNo)
		lines = append(lines, string(raw))
		return nil
	})
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(lines) != 2 || lastLine != 2 {
		t.Fatalf("expected 2 complete lines, got %d (lastLine=%d)", len(lines), lastLine)
	}
	if len(lines[1]) != len(huge) {
		t.Fatalf("huge line truncated: got %d, want %d", len(lines[1]), len(huge))
	}
	wantOff := int64(len("{\"a\":1}\n") + len(huge) + 1)
	if newOff != wantOff {
		t.Fatalf("newOff = %d, want %d", newOff, wantOff)
	}
}

func TestOrchestratorIncrementalAppendPartialLineAndTruncateReingest(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "mem.sqlite")
	store, err := storage.Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer store.Close()

	transcriptPath := filepath.Join(tmp, "sess-1.jsonl")
	initial := "{\"role\":\"user\",\"text\":\"how to tune sqlite wal\",\"ts\":\"2026-12-01T10:00:00Z\"}\n" +
		"{\"role\":\"assistant\",\"text\":\"use synchronous NORMAL and WAL mode\",\"ts\":\"2026-12-01T10:01:00Z\"}\n"
	if err := os.WriteFile(transcriptPath, []byte(initial), 0o644); err != nil {
		t.Fatalf("write initial: %v", err)
	}

	adapter := &fakeAdapter{
		filePath: transcriptPath,
		meta:     MetadataIndex{},
	}
	orch := NewOrchestrator(store, []SourceAdapter{adapter}, TextLimits{MaxToolBytes: 32768, MaxMessageBytes: 131072})

	rep1, err := orch.Run(ctx, RunOptions{})
	if err != nil {
		t.Fatalf("run 1: %v", err)
	}
	if rep1.FilesReingested != 1 || rep1.EntriesInserted != 2 {
		t.Fatalf("unexpected run 1 report: %+v", rep1)
	}

	rep2, err := orch.Run(ctx, RunOptions{})
	if err != nil {
		t.Fatalf("run 2: %v", err)
	}
	if rep2.FilesUnchanged != 1 || rep2.EntriesInserted != 0 {
		t.Fatalf("expected unchanged run 2, got %+v", rep2)
	}

	f, err := os.OpenFile(transcriptPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("open append: %v", err)
	}
	_, _ = f.WriteString("{\"role\":\"user\",\"text\":\"partialunterminatedtoken")
	_ = f.Close()

	rep3, err := orch.Run(ctx, RunOptions{})
	if err != nil {
		t.Fatalf("run 3: %v", err)
	}
	if rep3.EntriesInserted != 0 {
		t.Fatalf("partial line must not be ingested, got %+v", rep3)
	}

	f, err = os.OpenFile(transcriptPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("open append 2: %v", err)
	}
	_, _ = f.WriteString(" completed\",\"ts\":\"2026-12-01T10:05:00Z\"}\n")
	_ = f.Close()

	rep4, err := orch.Run(ctx, RunOptions{})
	if err != nil {
		t.Fatalf("run 4: %v", err)
	}
	if rep4.FilesAppended != 1 || rep4.EntriesInserted != 1 {
		t.Fatalf("expected 1 appended entry, got %+v", rep4)
	}

	entries, err := store.ListEntries(ctx, storage.EntryFilter{ConversationID: "codex:sess-1"})
	if err != nil {
		t.Fatalf("list entries: %v", err)
	}
	if len(entries) != 3 || entries[2].Seq != 3 || entries[2].SourceLine != 3 {
		t.Fatalf("unexpected entries after append: %+v", entries)
	}

	replaced := "{\"role\":\"user\",\"text\":\"fresh replacement transcript\",\"ts\":\"2026-12-02T09:00:00Z\"}\n"
	if err := os.WriteFile(transcriptPath, []byte(replaced), 0o644); err != nil {
		t.Fatalf("write replaced: %v", err)
	}

	rep5, err := orch.Run(ctx, RunOptions{})
	if err != nil {
		t.Fatalf("run 5: %v", err)
	}
	if rep5.FilesReingested != 1 || rep5.EntriesInserted != 1 {
		t.Fatalf("expected clean re-ingest on truncation, got %+v", rep5)
	}

	staleSearch, err := store.Search(ctx, domain.SearchQuery{Query: "partialunterminatedtoken"})
	if err != nil {
		t.Fatalf("stale search: %v", err)
	}
	if len(staleSearch.Hits) != 0 {
		t.Fatalf("expected stale token removed after re-ingest, got %+v", staleSearch)
	}

	freshSearch, err := store.Search(ctx, domain.SearchQuery{Query: "replacement"})
	if err != nil {
		t.Fatalf("fresh search: %v", err)
	}
	if len(freshSearch.Hits) != 1 {
		t.Fatalf("expected fresh token indexed, got %+v", freshSearch)
	}
}
