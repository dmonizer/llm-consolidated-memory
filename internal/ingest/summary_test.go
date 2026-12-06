package ingest

import (
	"strings"
	"testing"

	"llm-consolidated-memory/internal/domain"
	"llm-consolidated-memory/internal/storage"
)

func TestBuildExtractiveSummaryPrefersAssistantOverCompactionCheckpoint(t *testing.T) {
	summary, src := BuildExtractiveSummary(
		"ACP Integration",
		"",
		"/home/user/aiharn",
		storage.SummarySamples{
			FirstUserText:       "Review the ACP integration plan",
			LatestCheckpoint:    "# Resuming from a compaction boilerplate",
			LatestAssistantText: "Added ACP agent config entries and verified tests.",
			EntryCount:          120,
			UserTurnCount:       5,
		},
	)
	if src != domain.SummaryExtractive {
		t.Fatalf("expected extractive summary source, got %q", src)
	}
	if !strings.Contains(summary, "Added ACP agent config entries") {
		t.Fatalf("expected assistant outcome in summary, got %q", summary)
	}
	if strings.Contains(summary, "Resuming from a compaction") {
		t.Fatalf("did not expect compaction preamble when assistant text exists: %q", summary)
	}
	if !strings.Contains(summary, "[aiharn, 5 user turns]") {
		t.Fatalf("expected context tag in summary, got %q", summary)
	}
}
