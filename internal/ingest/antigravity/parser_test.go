package antigravity

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"

	"llm-consolidated-memory/internal/domain"
	"llm-consolidated-memory/internal/ingest"
)

func TestAntigravityAdapterDiscoverMetadataAndParse(t *testing.T) {
	ctx := context.Background()
	rootA := filepath.Join(t.TempDir(), "antigravity-cli")
	rootB := filepath.Join(t.TempDir(), "acp-agy")

	convA := "7df5e0ed-1b5b-4801-92f0-71711c4f5459"
	logsA := filepath.Join(rootA, "brain", convA, ".system_generated", "logs")
	if err := os.MkdirAll(logsA, 0o755); err != nil {
		t.Fatalf("mkdir A: %v", err)
	}
	txFull := `{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","created_at":"2026-12-06T09:00:00Z","content":"<USER_REQUEST>\nBuild transcript search tool\n</USER_REQUEST>\n<ADDITIONAL_METADATA>\ntime\n</ADDITIONAL_METADATA>"}
{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","created_at":"2026-12-06T09:00:05Z","model":"gemini-4-neon-high","thinking":"Inspect workspace first","content":"I will inspect the workspace.","tool_calls":[{"name":"run_command","args":{"CommandLine":"ls -la"}}]}
{"step_index":2,"source":"MODEL","type":"GENERIC","created_at":"2026-12-06T09:00:06Z","content":"total 8\nAGENTS.md"}
{"step_index":3,"source":"SYSTEM","type":"SYSTEM_MESSAGE","created_at":"2026-12-06T09:00:07Z","content":"internal notification noise"}
{"step_index":4,"source":"SYSTEM","type":"CHECKPOINT","created_at":"2026-12-06T09:05:00Z","content":"Compaction summary: schema finalized."}
`
	if err := os.WriteFile(filepath.Join(logsA, "transcript_full.jsonl"), []byte(txFull), 0o644); err != nil {
		t.Fatalf("write full: %v", err)
	}
	if err := os.WriteFile(filepath.Join(logsA, "transcript.jsonl"), []byte(`{"type":"USER_INPUT","content":"truncated"}`+"\n"), 0o644); err != nil {
		t.Fatalf("write compact: %v", err)
	}

	convB := "00f259f4-ce1c-439e-805f-ed6e4265d374"
	logsB := filepath.Join(rootB, "brain", convB, ".system_generated", "logs")
	if err := os.MkdirAll(logsB, 0o755); err != nil {
		t.Fatalf("mkdir B: %v", err)
	}
	if err := os.WriteFile(filepath.Join(logsB, "transcript.jsonl"), []byte(`{"step_index":0,"type":"USER_INPUT","created_at":"2026-12-05T10:00:00Z","content":"ACP fallback test"}`+"\n"), 0o644); err != nil {
		t.Fatalf("write B: %v", err)
	}

	sumDB, err := sql.Open("sqlite", filepath.Join(rootA, "conversation_summaries.db"))
	if err != nil {
		t.Fatalf("open summary db: %v", err)
	}
	_, err = sumDB.Exec(`
CREATE TABLE conversation_summaries (
    conversation_id TEXT PRIMARY KEY,
    title TEXT NOT NULL,
    preview TEXT NOT NULL,
    workspace_uris TEXT NOT NULL,
    parent_conversation_id TEXT NOT NULL,
    last_modified_time TEXT NOT NULL
);
INSERT INTO conversation_summaries VALUES (?, 'Transcript Search Tool', 'Build transcript search', '["file:///home/user/llm-consolidated-memory"]', '', '2026-12-06T09:05:00Z');`, convA)
	_ = sumDB.Close()
	if err != nil {
		t.Fatalf("seed summary db: %v", err)
	}

	adapter := NewAdapter([]string{rootA, rootB})
	meta, err := adapter.LoadMetadata(ctx)
	if err != nil {
		t.Fatalf("load metadata: %v", err)
	}
	if meta[convA].Title != "Transcript Search Tool" || meta[convA].Workspace != "/home/user/llm-consolidated-memory" {
		t.Fatalf("unexpected metadata: %+v", meta[convA])
	}

	discovered, err := adapter.Discover(ctx)
	if err != nil || len(discovered) != 2 {
		t.Fatalf("discover: len=%d err=%v", len(discovered), err)
	}

	var fileA ingest.DiscoveredFile
	for _, f := range discovered {
		if f.NativeID == convA {
			fileA = f
		}
	}
	if filepath.Base(fileA.Path) != "transcript_full.jsonl" {
		t.Fatalf("expected transcript_full.jsonl preferred, got %s", fileA.Path)
	}

	parsed, err := adapter.Parse(ctx, fileA, ingest.ParseOptions{
		Limits: ingest.TextLimits{MaxToolBytes: 32768, MaxMessageBytes: 131072},
	})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if parsed.Model != "gemini-4-neon-high" {
		t.Fatalf("model = %q", parsed.Model)
	}
	if len(parsed.Entries) != 7 {
		t.Fatalf("expected 7 entries (user, thinking, assistant, tool_call, generic, system_msg, checkpoint), got %d", len(parsed.Entries))
	}
	if parsed.Entries[0].Text != "Build transcript search tool" {
		t.Fatalf("user request extraction failed: %q", parsed.Entries[0].Text)
	}
	if parsed.Entries[1].SourceLine != 2 || parsed.Entries[2].SourceLine != 2 || parsed.Entries[3].SourceLine != 2 {
		t.Fatalf("expected planner response sub-entries to share line 2")
	}
	if parsed.Entries[5].Searchable || parsed.Entries[5].Kind != domain.KindSystemMessage {
		t.Fatalf("expected SYSTEM_MESSAGE non-searchable, got %+v", parsed.Entries[5])
	}
	if !parsed.Entries[6].Searchable || parsed.Entries[6].Kind != domain.KindCheckpoint {
		t.Fatalf("expected CHECKPOINT searchable, got %+v", parsed.Entries[6])
	}
}
