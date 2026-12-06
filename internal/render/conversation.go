package render

import (
	"fmt"
	"strings"

	"llm-consolidated-memory/internal/domain"
)

func FormatEntryLines(entries []domain.Entry, maxEntryChars int) []domain.RenderedLine {
	var lines []domain.RenderedLine
	lineNo := 0
	for _, entry := range entries {
		header := formatEntryHeader(entry)
		lineNo++
		lines = append(lines, domain.RenderedLine{LineNumber: lineNo, Text: header})

		body := entry.Text
		clippedByRender := false
		if maxEntryChars > 0 {
			runes := []rune(body)
			if len(runes) > maxEntryChars {
				body = string(runes[:maxEntryChars]) + " ...[clipped]"
				clippedByRender = true
			}
		}
		if entry.Truncated && !clippedByRender {
			body += " ...[truncated at ingest; use --raw-lines for verbatim source]"
		}

		bodyLines := strings.Split(body, "\n")
		for _, bl := range bodyLines {
			lineNo++
			lines = append(lines, domain.RenderedLine{LineNumber: lineNo, Text: "  " + bl})
		}
		lineNo++
		lines = append(lines, domain.RenderedLine{LineNumber: lineNo, Text: ""})
	}
	return lines
}

func formatEntryHeader(e domain.Entry) string {
	parts := []string{
		fmt.Sprintf("#%d", e.Seq),
		fmt.Sprintf("L%d", e.SourceLine),
	}
	if e.Timestamp != "" {
		parts = append(parts, shortTimestamp(e.Timestamp))
	}
	roleLabel := string(e.Role)
	if e.Kind != "" && e.Kind != domain.KindMessage && string(e.Kind) != string(e.Role) {
		roleLabel += "/" + string(e.Kind)
	}
	if e.ToolName != "" {
		roleLabel += ":" + e.ToolName
	}
	if e.AgentID != "" && e.AgentID != "main" {
		roleLabel += "@" + e.AgentID
	}
	parts = append(parts, roleLabel)
	return "[" + strings.Join(parts, " | ") + "]"
}

func FormatReadSliceText(slice domain.ReadSlice, maxEntryChars int) string {
	var b strings.Builder
	conv := slice.Conversation
	fmt.Fprintf(&b, "Conversation: %s\n", conv.ID)
	if conv.Title != "" {
		fmt.Fprintf(&b, "Title:        %s\n", conv.Title)
	}
	if conv.Workspace != "" {
		fmt.Fprintf(&b, "Workspace:    %s\n", conv.Workspace)
	}
	if conv.Summary != "" {
		fmt.Fprintf(&b, "Summary:      %s\n", conv.Summary)
	}
	fmt.Fprintf(&b, "Source Path:  %s\n", conv.SourcePath)
	fmt.Fprintf(&b, "Slice:        mode=%s range=%d..%d", slice.Mode, slice.From, slice.To)
	if slice.Mode == domain.ReadModeLines || slice.Mode == domain.ReadModeRawLines {
		fmt.Fprintf(&b, " (total_lines=%d)", slice.TotalLines)
	} else {
		fmt.Fprintf(&b, " (total_entries=%d)", slice.TotalEntries)
	}
	if slice.HasMore {
		fmt.Fprintf(&b, " next_from=%d", slice.NextFrom)
	}
	b.WriteString("\n\n")

	switch slice.Mode {
	case domain.ReadModeLines:
		for _, rl := range slice.RenderedLines {
			fmt.Fprintf(&b, "%5d | %s\n", rl.LineNumber, rl.Text)
		}
	case domain.ReadModeRawLines:
		for _, rl := range slice.RawLines {
			fmt.Fprintf(&b, "%5d | %s\n", rl.LineNumber, rl.Text)
		}
	default:
		rendered := FormatEntryLines(slice.Entries, maxEntryChars)
		for _, rl := range rendered {
			b.WriteString(rl.Text)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func shortTimestamp(ts string) string {
	if len(ts) >= 19 {
		return ts[:19] + "Z"
	}
	return ts
}
