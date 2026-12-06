package aiharn

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"llm-consolidated-memory/internal/domain"
	"llm-consolidated-memory/internal/ingest"
)

func TestAiharnAdapterSkipsDeltasDeduplicatesToolsAndKeepsLiteralMention(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	txDir := filepath.Join(root, "transcripts")
	if err := os.MkdirAll(txDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	txPath := filepath.Join(txDir, "2026-12-04T18-59-48.433786966Z.jsonl")
	body := `{"type":"session","session_id":"default","session_name":"Default","model":"deepseek_flash","started_at":"2026-12-04T20:59:48+02:00"}
{"type":"state","time":"2026-12-04T21:00:05+02:00","agent_id":"main","content":"running"}
{"type":"user","time":"2026-12-04T21:00:05+02:00","agent_id":"main","content":"Please filter \"type\":\"reasoning_delta\" fast"}
{"type":"reasoning_delta","time":"2026-12-04T21:00:06+02:00","agent_id":"main","content":"The"}
{"type":"text_delta","time":"2026-12-04T21:00:07+02:00","agent_id":"main","content":"I"}
{"type":"reasoning","time":"2026-12-04T21:00:08+02:00","agent_id":"main","content":"Use fast byte scan"}
{"type":"assistant","time":"2026-12-04T21:00:09+02:00","agent_id":"main","content":"Checking configured ACP agents."}
{"type":"tool_call","time":"2026-12-04T21:00:10+02:00","agent_id":"main","call_id":"call-1","name":"execute_command","arguments":{"command":"ls"}}
{"type":"tool_output_full","time":"2026-12-04T21:00:11+02:00","agent_id":"main","call_id":"call-1","name":"execute_command","content":"full output text"}
{"type":"tool_result","time":"2026-12-04T21:00:11+02:00","agent_id":"main","call_id":"call-1","content":"duplicate result text"}
{"type":"tool_result","time":"2026-12-04T21:00:12+02:00","agent_id":"main","call_id":"call-2","content":"standalone result without full"}
{"type":"external_session","time":"2026-12-04T21:03:05+02:00","agent_id":"acp:agy","content":"00f259f4-ce1c-439e-805f-ed6e4265d374","name":"/home/user/ttgo-camera-esp32"}
{"type":"context_checkpoint","time":"2026-12-04T21:04:00+02:00","agent_id":"main","content":"Checkpoint: ACP setup verified."}
`
	if err := os.WriteFile(txPath, []byte(body), 0o644); err != nil {
		t.Fatalf("write transcript: %v", err)
	}

	adapter := NewAdapter([]string{root})
	discovered, err := adapter.Discover(ctx)
	if err != nil || len(discovered) != 1 {
		t.Fatalf("discover: len=%d err=%v", len(discovered), err)
	}
	if discovered[0].ConversationID != "aiharn:2026-12-04T18-59-48.433786966Z" {
		t.Fatalf("unexpected conversation id: %s", discovered[0].ConversationID)
	}

	parsed, err := adapter.Parse(ctx, discovered[0], ingest.ParseOptions{
		Limits: ingest.TextLimits{MaxToolBytes: 32768, MaxMessageBytes: 131072},
	})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if parsed.Title != "" {
		t.Fatalf("Default session name should not become title, got %q", parsed.Title)
	}
	if parsed.Model != "deepseek_flash" {
		t.Fatalf("model = %q", parsed.Model)
	}
	if parsed.Workspace != "/home/user/ttgo-camera-esp32" {
		t.Fatalf("workspace = %q", parsed.Workspace)
	}
	if len(parsed.Entries) != 8 {
		t.Fatalf("expected 8 entries (user, reasoning, assistant, tool_call, tool_output_full, call-2 tool_result, external_session, checkpoint), got %d", len(parsed.Entries))
	}
	if parsed.Entries[0].Role != domain.RoleUser || parsed.Entries[0].SourceLine != 3 {
		t.Fatalf("user message mentioning reasoning_delta must not be skipped: %+v", parsed.Entries[0])
	}
	if parsed.Entries[4].CallID != "call-1" || parsed.Entries[4].Text != "full output text" {
		t.Fatalf("expected tool_output_full kept for call-1: %+v", parsed.Entries[4])
	}
	if parsed.Entries[5].CallID != "call-2" || parsed.Entries[5].Text != "standalone result without full" {
		t.Fatalf("expected standalone call-2 tool_result kept: %+v", parsed.Entries[5])
	}
	if parsed.Entries[6].Searchable || parsed.Entries[6].Kind != domain.KindMeta {
		t.Fatalf("expected external_session non-searchable meta: %+v", parsed.Entries[6])
	}
	if !parsed.Entries[7].Searchable || parsed.Entries[7].Kind != domain.KindCheckpoint {
		t.Fatalf("expected checkpoint searchable: %+v", parsed.Entries[7])
	}
}
