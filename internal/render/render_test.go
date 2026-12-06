package render

import (
	"strings"
	"testing"

	"llm-consolidated-memory/internal/domain"
)

func TestFormatEntryLinesNumbersDeterministically(t *testing.T) {
	entries := []domain.Entry{
		{
			Seq:        1,
			SourceLine: 5,
			Timestamp:  "2026-12-06T09:00:00Z",
			Role:       domain.RoleUser,
			Kind:       domain.KindMessage,
			Text:       "line one\nline two",
		},
		{
			Seq:        2,
			SourceLine: 8,
			Timestamp:  "2026-12-06T09:00:05Z",
			Role:       domain.RoleTool,
			Kind:       domain.KindToolCall,
			ToolName:   "exec",
			Text:       "ls -la",
			Truncated:  true,
		},
	}

	lines := FormatEntryLines(entries, 0)
	if len(lines) != 7 {
		t.Fatalf("expected 7 rendered lines, got %d", len(lines))
	}
	if lines[0].LineNumber != 1 || !strings.Contains(lines[0].Text, "#1 | L5") {
		t.Fatalf("unexpected header line: %+v", lines[0])
	}
	if lines[4].LineNumber != 5 || !strings.Contains(lines[4].Text, "tool/tool_call:exec") {
		t.Fatalf("unexpected tool header: %+v", lines[4])
	}
	if !strings.Contains(lines[5].Text, "truncated at ingest") {
		t.Fatalf("expected truncation notice, got %q", lines[5].Text)
	}
}

func TestFormatSearchTextReadCommandToggle(t *testing.T) {
	sample := domain.SearchResult{
		Query:         "sqlite",
		EffectiveFTS:  "sqlite",
		TotalReturned: 1,
		Hits: []domain.SearchHit{
			{
				Conversation: domain.Conversation{
					ID:            "codex:abc",
					Source:        domain.SourceCodex,
					Title:         "SQLite WAL setup",
					Summary:       "Configured WAL mode",
					Workspace:     "/home/user/app",
					UpdatedAt:     "2026-12-06T09:00:00Z",
					EntryCount:    10,
					UserTurnCount: 3,
				},
				Score: 2.5,
				Anchors: []domain.Anchor{
					{
						Seq:        4,
						SourceLine: 19,
						Role:       domain.RoleAssistant,
						Kind:       domain.KindMessage,
						Snippet:    "Enable [[SQLite]] WAL mode",
					},
				},
			},
		},
	}

	withoutHint := FormatSearchText(sample, SearchFormatOptions{})
	if strings.Contains(withoutHint, "Read:") || strings.Contains(withoutHint, "lcm read") {
		t.Fatalf("expected read command suppressed by default, got:\n%s", withoutHint)
	}

	withHint := FormatSearchText(sample, SearchFormatOptions{ShowReadCommand: true})
	if !strings.Contains(withHint, "lcm read codex:abc --around 4 --context 5") {
		t.Fatalf("missing read hint when ShowReadCommand=true:\n%s", withHint)
	}
}
