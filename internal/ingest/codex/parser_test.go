package codex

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

func TestCodexAdapterDiscoverMetadataAndParse(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	sessDir := filepath.Join(root, "sessions", "2026", "12", "06")
	if err := os.MkdirAll(sessDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	threadID := "01a24a8f-b218-7d51-aee3-97968316a631"
	rolloutPath := filepath.Join(sessDir, "rollout-2026-12-06T10-54-20-"+threadID+".jsonl")
	rollout := `{"timestamp":"2026-12-06T08:54:20Z","type":"session_meta","payload":{"id":"` + threadID + `","cwd":"/home/user/kindle-project","timestamp":"2026-12-06T08:54:20Z"}}
{"timestamp":"2026-12-06T08:54:21Z","type":"turn_context","payload":{"cwd":"/home/user/kindle-project","model":"gpt-6"}}
{"timestamp":"2026-12-06T08:54:21Z","type":"response_item","payload":{"type":"message","role":"developer","content":[{"type":"input_text","text":"You are Codex system prompt boilerplate"}]}}
{"timestamp":"2026-12-06T08:54:22Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context>\n  <cwd>/home/user/kindle-project</cwd>\n</environment_context>"}]}}
{"timestamp":"2026-12-06T08:54:23Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"How do I back up Kindle books from shared folder?"}]}}
{"timestamp":"2026-12-06T08:54:24Z","type":"event_msg","payload":{"type":"user_message","message":"duplicate event_msg should be ignored"}}
{"timestamp":"2026-12-06T08:54:25Z","type":"response_item","payload":{"type":"reasoning","summary":[{"type":"summary_text","text":"Inspect shared folder paths"}],"encrypted_content":"opaque-blob"}}
{"timestamp":"2026-12-06T08:54:26Z","type":"response_item","payload":{"type":"custom_tool_call","call_id":"call-1","name":"exec","input":"ls -la shared/"}}
{"timestamp":"2026-12-06T08:54:27Z","type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"call-1","output":"book1.azw3\n"}}
{"timestamp":"2026-12-06T08:54:28Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Copy files from shared/ to your backup directory."}]}}
`
	if err := os.WriteFile(rolloutPath, []byte(rollout), 0o644); err != nil {
		t.Fatalf("write rollout: %v", err)
	}

	idxContent := `{"id":"` + threadID + `","thread_name":"Copy Kindle books to backup","updated_at":"2026-12-06T08:55:59Z"}` + "\n"
	if err := os.WriteFile(filepath.Join(root, "session_index.jsonl"), []byte(idxContent), 0o644); err != nil {
		t.Fatalf("write index: %v", err)
	}

	stateDB, err := sql.Open("sqlite", filepath.Join(root, "state_5.sqlite"))
	if err != nil {
		t.Fatalf("open state db: %v", err)
	}
	_, err = stateDB.Exec(`
CREATE TABLE threads (
    id TEXT PRIMARY KEY,
    title TEXT NOT NULL,
    first_user_message TEXT NOT NULL,
    preview TEXT NOT NULL,
    cwd TEXT NOT NULL,
    model TEXT,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    attached_thread_parent_id TEXT
);
INSERT INTO threads VALUES (?, 'Raw prompt title', 'first msg', 'preview text', '/home/user/kindle-project', 'gpt-6', 1765011260, 1765011359, '');`, threadID)
	_ = stateDB.Close()
	if err != nil {
		t.Fatalf("seed state db: %v", err)
	}

	adapter := NewAdapter([]string{root})
	meta, err := adapter.LoadMetadata(ctx)
	if err != nil {
		t.Fatalf("load metadata: %v", err)
	}
	gotMeta := meta[threadID]
	if gotMeta.Title != "Copy Kindle books to backup" {
		t.Fatalf("expected session_index thread_name priority, got %q", gotMeta.Title)
	}
	if gotMeta.Workspace != "/home/user/kindle-project" {
		t.Fatalf("workspace = %q", gotMeta.Workspace)
	}

	discovered, err := adapter.Discover(ctx)
	if err != nil || len(discovered) != 1 {
		t.Fatalf("discover: len=%d err=%v", len(discovered), err)
	}
	if discovered[0].NativeID != threadID {
		t.Fatalf("native id = %q, want %q", discovered[0].NativeID, threadID)
	}

	parsed, err := adapter.Parse(ctx, discovered[0], ingest.ParseOptions{
		Limits: ingest.TextLimits{MaxToolBytes: 32768, MaxMessageBytes: 131072},
	})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if parsed.Model != "gpt-6" || parsed.Workspace != "/home/user/kindle-project" {
		t.Fatalf("unexpected metadata: model=%q ws=%q", parsed.Model, parsed.Workspace)
	}
	if len(parsed.Entries) != 7 {
		t.Fatalf("expected 7 entries (developer, env_ctx, user, reasoning, call, output, assistant), got %d", len(parsed.Entries))
	}
	if parsed.Entries[0].Searchable || parsed.Entries[0].Kind != domain.KindSystemPrompt {
		t.Fatalf("expected entry 0 non-searchable system_prompt, got %+v", parsed.Entries[0])
	}
	if parsed.Entries[1].Searchable || parsed.Entries[1].Kind != domain.KindSystemContext {
		t.Fatalf("expected entry 1 non-searchable system_context, got %+v", parsed.Entries[1])
	}
	if !parsed.Entries[2].Searchable || parsed.Entries[2].Role != domain.RoleUser {
		t.Fatalf("expected entry 2 searchable user message, got %+v", parsed.Entries[2])
	}
	if parsed.Entries[3].Role != domain.RoleReasoning || parsed.Entries[3].Text != "Inspect shared folder paths" {
		t.Fatalf("unexpected reasoning entry: %+v", parsed.Entries[3])
	}
	if parsed.Entries[4].ToolName != "exec" || parsed.Entries[5].CallID != "call-1" {
		t.Fatalf("unexpected tool entries: %+v %+v", parsed.Entries[4], parsed.Entries[5])
	}
	if parsed.Entries[6].Role != domain.RoleAssistant || parsed.Entries[6].SourceLine != 10 {
		t.Fatalf("unexpected assistant entry: %+v", parsed.Entries[6])
	}
}
