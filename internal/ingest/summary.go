package ingest

import (
	"fmt"
	"path/filepath"
	"strings"

	"llm-consolidated-memory/internal/domain"
	"llm-consolidated-memory/internal/storage"
)

func BuildTitle(metaTitle, parsedTitle, firstUserText, nativeID string) string {
	for _, candidate := range []string{metaTitle, parsedTitle, firstUserText} {
		compact := domain.CompactSnippetText(candidate, 96)
		if compact != "" {
			return compact
		}
	}
	return nativeID
}

func BuildExtractiveSummary(
	title string,
	nativePreview string,
	workspace string,
	samples storage.SummarySamples,
) (string, domain.SummarySource) {
	parts := make([]string, 0, 3)

	promptPart := domain.CompactSnippetText(samples.FirstUserText, 160)
	if promptPart == "" {
		promptPart = domain.CompactSnippetText(nativePreview, 160)
	}
	if promptPart != "" {
		parts = append(parts, promptPart)
	}

	outcomeSource := samples.LatestAssistantText
	if strings.TrimSpace(outcomeSource) == "" {
		outcomeSource = samples.LatestCheckpoint
	}
	outcomePart := domain.CompactSnippetText(outcomeSource, 180)
	if outcomePart != "" && !strings.EqualFold(outcomePart, promptPart) && !strings.EqualFold(outcomePart, title) {
		parts = append(parts, "Outcome: "+outcomePart)
	}

	tag := buildContextTag(workspace, samples.UserTurnCount, samples.EntryCount)
	if len(parts) == 0 {
		fallback := domain.CompactSnippetText(title, 160)
		if fallback != "" {
			parts = append(parts, fallback)
		}
	}
	if tag != "" {
		parts = append(parts, tag)
	}

	summary := strings.Join(parts, " | ")
	if summary == "" {
		return "", domain.SummaryNone
	}
	if samples.FirstUserText == "" && nativePreview != "" {
		return summary, domain.SummaryNative
	}
	return summary, domain.SummaryExtractive
}

func buildContextTag(workspace string, userTurns, totalEntries int) string {
	segments := make([]string, 0, 2)
	if base := workspaceBase(workspace); base != "" {
		segments = append(segments, base)
	}
	if userTurns > 0 {
		noun := "turns"
		if userTurns == 1 {
			noun = "turn"
		}
		segments = append(segments, fmt.Sprintf("%d user %s", userTurns, noun))
	} else if totalEntries > 0 {
		segments = append(segments, fmt.Sprintf("%d entries", totalEntries))
	}
	if len(segments) == 0 {
		return ""
	}
	return "[" + strings.Join(segments, ", ") + "]"
}

func workspaceBase(workspace string) string {
	clean := strings.TrimSpace(workspace)
	if clean == "" || clean == "/" || clean == "." {
		return ""
	}
	return filepath.Base(clean)
}
