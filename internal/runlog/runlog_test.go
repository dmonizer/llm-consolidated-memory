package runlog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppendCreatesDirectoryAndAppendsJSONLines(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), ".lcm", "run.log")

	err := Append(logPath, Entry{
		Command:    "search",
		DurationMS: 12,
		OK:         true,
		Params: map[string]any{
			"query": "sqlite",
		},
		Outcome: map[string]any{
			"hits": 3,
		},
	})
	if err != nil {
		t.Fatalf("append 1 failed: %v", err)
	}

	err = Append(logPath, Entry{
		Command:    "read",
		DurationMS: 4,
		OK:         false,
		Error:      "conversation not found",
		Params: map[string]any{
			"conversation_ref": "missing",
		},
	})
	if err != nil {
		t.Fatalf("append 2 failed: %v", err)
	}

	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 lines, got %d:\n%s", len(lines), string(raw))
	}

	var first, second Entry
	if err := json.Unmarshal([]byte(lines[0]), &first); err != nil {
		t.Fatalf("decode line 1: %v", err)
	}
	if err := json.Unmarshal([]byte(lines[1]), &second); err != nil {
		t.Fatalf("decode line 2: %v", err)
	}
	if first.Command != "search" || !first.OK || first.Timestamp == "" {
		t.Fatalf("unexpected first entry: %+v", first)
	}
	if second.Command != "read" || second.OK || second.Error != "conversation not found" {
		t.Fatalf("unexpected second entry: %+v", second)
	}
}

func TestAppendSkipsWhenPathEmpty(t *testing.T) {
	if err := Append("", Entry{Command: "search", OK: true}); err != nil {
		t.Fatalf("expected nil error for empty path, got %v", err)
	}
}
