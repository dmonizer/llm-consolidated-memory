package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"llm-consolidated-memory/internal/domain"
	"llm-consolidated-memory/internal/runlog"
)

func TestEndToEndCLIIngestSearchReadListStatusDoctor(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()

	codexDir := filepath.Join(home, ".codex", "sessions", "2026", "12", "06")
	agyDir := filepath.Join(home, ".gemini", "antigravity-cli", "brain", "agy-1", ".system_generated", "logs")
	aiharnDir := filepath.Join(home, ".aiharn", "transcripts")
	for _, dir := range []string{codexDir, agyDir, aiharnDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}

	codexFile := filepath.Join(codexDir, "rollout-2026-12-06T10-00-00-codex-1.jsonl")
	codexBody := `{"timestamp":"2026-12-06T08:00:00Z","type":"session_meta","payload":{"id":"codex-1","cwd":"/home/user/ebpf-repo"}}
{"timestamp":"2026-12-06T08:00:01Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Explain unikernel networking in Go"}]}}
{"timestamp":"2026-12-06T08:00:05Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Use virtio-net ring buffers with zero-copy queues."}]}}
`
	if err := os.WriteFile(codexFile, []byte(codexBody), 0o644); err != nil {
		t.Fatalf("write codex: %v", err)
	}

	agyFile := filepath.Join(agyDir, "transcript_full.jsonl")
	agyBody := `{"step_index":0,"type":"USER_INPUT","created_at":"2026-12-06T09:00:00Z","content":"<USER_REQUEST>\nDesign sqlite fts5 anchor schema\n</USER_REQUEST>"}
{"step_index":1,"type":"PLANNER_RESPONSE","created_at":"2026-12-06T09:00:10Z","content":"Use external-content FTS5 triggers for entries and conversations."}
`
	if err := os.WriteFile(agyFile, []byte(agyBody), 0o644); err != nil {
		t.Fatalf("write agy: %v", err)
	}

	aiharnFile := filepath.Join(aiharnDir, "2026-12-06T09-30-00Z.jsonl")
	aiharnBody := `{"type":"session","session_id":"default","session_name":"Camera Firmware","started_at":"2026-12-06T09:30:00Z"}
{"type":"user","time":"2026-12-06T09:30:01Z","agent_id":"main","content":"Configure ESP32 OV2640 frame buffer"}
{"type":"text_delta","time":"2026-12-06T09:30:02Z","agent_id":"main","content":"Set"}
{"type":"assistant","time":"2026-12-06T09:30:03Z","agent_id":"main","content":"Set PIXFORMAT_JPEG with PSRAM double buffering."}
`
	if err := os.WriteFile(aiharnFile, []byte(aiharnBody), 0o644); err != nil {
		t.Fatalf("write aiharn: %v", err)
	}

	runCLI := func(args ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		app := &App{
			Stdout:  &stdout,
			Stderr:  &stderr,
			HomeDir: home,
			Getenv:  func(string) string { return "" },
		}
		code := app.Run(ctx, args)
		return code, stdout.String(), stderr.String()
	}

	code, out, errOut := runCLI("ingest", "--json")
	if code != 0 {
		t.Fatalf("ingest failed (%d): %s %s", code, out, errOut)
	}
	if !strings.Contains(out, `"files_discovered": 3`) {
		t.Fatalf("unexpected ingest output: %s", out)
	}

	code, out, errOut = runCLI("search", "virtio-net", "--source", "codex", "--json")
	if code != 0 {
		t.Fatalf("search failed (%d): %s %s", code, out, errOut)
	}
	var searchRes domain.SearchResult
	if err := json.Unmarshal([]byte(out), &searchRes); err != nil {
		t.Fatalf("decode search json: %v\n%s", err, out)
	}
	if len(searchRes.Hits) != 1 || searchRes.Hits[0].Conversation.ID != "codex:codex-1" {
		t.Fatalf("unexpected search hits: %+v", searchRes)
	}
	if len(searchRes.Hits[0].Anchors) != 1 || searchRes.Hits[0].Anchors[0].Seq != 2 {
		t.Fatalf("unexpected anchors: %+v", searchRes.Hits[0].Anchors)
	}

	code, out, errOut = runCLI("read", "codex:codex-1", "--around", "2", "--context", "1")
	if code != 0 {
		t.Fatalf("read around failed (%d): %s %s", code, out, errOut)
	}
	if !strings.Contains(out, "Explain unikernel networking") || !strings.Contains(out, "virtio-net") {
		t.Fatalf("unexpected read output:\n%s", out)
	}

	code, out, errOut = runCLI("read", "antigravity:agy-1", "--lines", "1:3")
	if code != 0 {
		t.Fatalf("read lines failed (%d): %s %s", code, out, errOut)
	}
	if !strings.Contains(out, "Design sqlite fts5 anchor schema") {
		t.Fatalf("unexpected lines output:\n%s", out)
	}

	code, out, errOut = runCLI("read", "aiharn:2026-12-06T09-30-00Z", "--raw-lines", "1:2")
	if code != 0 {
		t.Fatalf("read raw-lines failed (%d): %s %s", code, out, errOut)
	}
	if !strings.Contains(out, `"Camera Firmware"`) {
		t.Fatalf("unexpected raw-lines output:\n%s", out)
	}

	code, out, errOut = runCLI("list", "--limit", "10")
	if code != 0 {
		t.Fatalf("list failed (%d): %s %s", code, out, errOut)
	}
	if !strings.Contains(out, "codex:codex-1") || !strings.Contains(out, "antigravity:agy-1") || !strings.Contains(out, "aiharn:2026-12-06T09-30-00Z") {
		t.Fatalf("unexpected list output:\n%s", out)
	}

	code, out, errOut = runCLI("status", "--json")
	if code != 0 {
		t.Fatalf("status failed (%d): %s %s", code, out, errOut)
	}
	if !strings.Contains(out, `"total_conversations": 3`) {
		t.Fatalf("unexpected status output:\n%s", out)
	}

	code, out, errOut = runCLI("doctor")
	if code != 0 {
		t.Fatalf("doctor failed (%d): %s %s", code, out, errOut)
	}
	if !strings.Contains(out, "entries_fts and conversations_fts ok") {
		t.Fatalf("unexpected doctor output:\n%s", out)
	}
}

func TestCLISearchFirstTimeFlagAndWorkspaceDirectoryFilter(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	codexDir := filepath.Join(home, ".codex", "sessions", "2026", "12", "06")
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	repoA := filepath.Join(home, "Development", "alpha")
	repoASub := filepath.Join(repoA, "subpkg")
	repoSibling := filepath.Join(home, "Development", "alpha-v2")

	fixtures := []struct {
		id  string
		cwd string
	}{
		{"conv-a", repoA},
		{"conv-a-sub", repoASub},
		{"conv-sibling", repoSibling},
	}
	for _, fx := range fixtures {
		path := filepath.Join(codexDir, "rollout-2026-12-06T10-00-00-"+fx.id+".jsonl")
		body := `{"timestamp":"2026-12-06T08:00:00Z","type":"session_meta","payload":{"id":"` + fx.id + `","cwd":"` + fx.cwd + `"}}
{"timestamp":"2026-12-06T08:00:01Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"configure telemetry pipeline"}]}}
`
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", fx.id, err)
		}
	}

	runCLI := func(workDir string, args ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		app := &App{
			Stdout:  &stdout,
			Stderr:  &stderr,
			HomeDir: home,
			WorkDir: workDir,
			Getenv:  func(string) string { return "" },
		}
		code := app.Run(ctx, args)
		return code, stdout.String(), stderr.String()
	}

	if code, out, errOut := runCLI(home, "ingest"); code != 0 {
		t.Fatalf("ingest failed (%d): %s %s", code, out, errOut)
	}

	code, defaultOut, errOut := runCLI(home, "search", "telemetry")
	if code != 0 {
		t.Fatalf("default search failed (%d): %s %s", code, defaultOut, errOut)
	}
	if strings.Contains(defaultOut, "Read:") || strings.Contains(defaultOut, "lcm read ") {
		t.Fatalf("expected command printout suppressed without --first-time, got:\n%s", defaultOut)
	}

	code, firstTimeOut, errOut := runCLI(home, "search", "--first-time", "telemetry")
	if code != 0 {
		t.Fatalf("first-time search failed (%d): %s %s", code, firstTimeOut, errOut)
	}
	if !strings.Contains(firstTimeOut, "Read:      lcm read codex:") {
		t.Fatalf("expected command printout with --first-time, got:\n%s", firstTimeOut)
	}

	for _, tc := range []struct {
		name      string
		workDir   string
		workspace string
	}{
		{"trailing_slash", home, repoA + "/"},
		{"tilde_path", home, "~/Development/alpha"},
		{"dot_cwd", repoA, "."},
	} {
		code, wsOut, wsErr := runCLI(tc.workDir, "search", "telemetry", "--workspace", tc.workspace, "--json")
		if code != 0 {
			t.Fatalf("%s search failed (%d): %s %s", tc.name, code, wsOut, wsErr)
		}
		var res domain.SearchResult
		if err := json.Unmarshal([]byte(wsOut), &res); err != nil {
			t.Fatalf("%s decode json: %v", tc.name, err)
		}
		if len(res.Hits) != 2 {
			t.Fatalf("%s expected 2 hits (alpha + alpha/subpkg), got %d: %+v", tc.name, len(res.Hits), res.Hits)
		}
		for _, h := range res.Hits {
			if h.Conversation.ID == "codex:conv-sibling" {
				t.Fatalf("%s unexpectedly matched sibling workspace alpha-v2", tc.name)
			}
		}
	}
}

func TestCLILogsSearchAndReadRunsToRunLog(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	codexDir := filepath.Join(home, ".codex", "sessions", "2026", "12", "07")
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	repo := filepath.Join(home, "Development", "logger-app")
	transcriptPath := filepath.Join(codexDir, "rollout-2026-12-07T10-00-00-conv-log.jsonl")
	body := `{"timestamp":"2026-12-07T08:00:00Z","type":"session_meta","payload":{"id":"conv-log","cwd":"` + repo + `"}}
{"timestamp":"2026-12-07T08:00:01Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"measure search and read usage"}]}}
{"timestamp":"2026-12-07T08:00:02Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"append JSONL run log entries"}]}}
`
	if err := os.WriteFile(transcriptPath, []byte(body), 0o644); err != nil {
		t.Fatalf("write transcript: %v", err)
	}

	runCLI := func(args ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		app := &App{
			Stdout:  &stdout,
			Stderr:  &stderr,
			HomeDir: home,
			WorkDir: repo,
			Getenv:  func(string) string { return "" },
		}
		code := app.Run(ctx, args)
		return code, stdout.String(), stderr.String()
	}

	if code, out, errOut := runCLI("ingest"); code != 0 {
		t.Fatalf("ingest failed (%d): %s %s", code, out, errOut)
	}
	if code, out, errOut := runCLI("status"); code != 0 {
		t.Fatalf("status failed (%d): %s %s", code, out, errOut)
	}
	logPath := filepath.Join(home, ".lcm", "run.log")
	if _, err := os.Stat(logPath); !os.IsNotExist(err) {
		t.Fatalf("expected no run.log after ingest/status, stat err=%v", err)
	}

	if code, out, errOut := runCLI("search", "usage", "--workspace", ".", "--first-time", "--limit", "5"); code != 0 {
		t.Fatalf("search failed (%d): %s %s", code, out, errOut)
	}
	if code, out, errOut := runCLI("read", "codex:conv-log", "--around", "2", "--context", "1"); code != 0 {
		t.Fatalf("read failed (%d): %s %s", code, out, errOut)
	}
	if code, _, _ := runCLI("read", "codex:missing-conv"); code == 0 {
		t.Fatalf("expected missing read to fail")
	}

	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read run.log: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 log lines, got %d:\n%s", len(lines), string(raw))
	}

	var entries []runlog.Entry
	for i, line := range lines {
		var e runlog.Entry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("decode line %d: %v", i, err)
		}
		entries = append(entries, e)
	}

	if entries[0].Command != "search" || !entries[0].OK || entries[0].WorkDir != repo {
		t.Fatalf("unexpected search log entry: %+v", entries[0])
	}
	searchParams, ok := entries[0].Params.(map[string]any)
	if !ok || searchParams["query"] != "usage" || searchParams["workspace"] != repo || searchParams["first_time"] != true {
		t.Fatalf("unexpected search params: %#v", entries[0].Params)
	}
	searchOutcome, ok := entries[0].Outcome.(map[string]any)
	if !ok || searchOutcome["hits"] != float64(1) {
		t.Fatalf("unexpected search outcome: %#v", entries[0].Outcome)
	}

	if entries[1].Command != "read" || !entries[1].OK {
		t.Fatalf("unexpected read log entry: %+v", entries[1])
	}
	readParams, ok := entries[1].Params.(map[string]any)
	if !ok || readParams["conversation_ref"] != "codex:conv-log" || readParams["mode"] != "around" || readParams["around"] != float64(2) {
		t.Fatalf("unexpected read params: %#v", entries[1].Params)
	}
	readOutcome, ok := entries[1].Outcome.(map[string]any)
	if !ok || readOutcome["conversation_id"] != "codex:conv-log" || readOutcome["returned_count"] != float64(2) {
		t.Fatalf("unexpected read outcome: %#v", entries[1].Outcome)
	}

	if entries[2].Command != "read" || entries[2].OK || !strings.Contains(entries[2].Error, "conversation not found") {
		t.Fatalf("unexpected failed read log entry: %+v", entries[2])
	}
}
