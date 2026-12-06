package render

import (
	"fmt"
	"strings"

	"llm-consolidated-memory/internal/domain"
)

type IngestSummary struct {
	FilesDiscovered   int
	FilesUnchanged    int
	FilesAppended     int
	FilesReingested   int
	FilesErrored      int
	EntriesInserted   int
	MalformedLines    int
	MetadataRefreshed int
	DurationMS        int64
	Errors            []string
}

type SearchFormatOptions struct {
	ShowReadCommand bool
}

func FormatSearchText(res domain.SearchResult, opts SearchFormatOptions) string {
	var b strings.Builder
	if res.FallbackUsed {
		fmt.Fprintf(&b, "Note: FTS syntax fallback applied; effective query: %s\n\n", res.EffectiveFTS)
	}
	if len(res.Hits) == 0 {
		b.WriteString("No matching conversations found.\n")
		return b.String()
	}

	for i, hit := range res.Hits {
		conv := hit.Conversation
		fmt.Fprintf(&b, "%d. %s [%s] (%s)\n", i+1, conv.ID, conv.Source, shortTimestamp(conv.UpdatedAt))
		if conv.Title != "" {
			fmt.Fprintf(&b, "   Title:     %s\n", conv.Title)
		}
		if conv.Workspace != "" {
			fmt.Fprintf(&b, "   Workspace: %s\n", conv.Workspace)
		}
		if conv.Summary != "" {
			fmt.Fprintf(&b, "   Summary:   %s\n", conv.Summary)
		}
		fmt.Fprintf(&b, "   Stats:     entries=%d user_turns=%d score=%.2f\n", conv.EntryCount, conv.UserTurnCount, hit.Score)
		for _, anchor := range hit.Anchors {
			label := string(anchor.Role)
			if anchor.ToolName != "" {
				label += ":" + anchor.ToolName
			}
			fmt.Fprintf(&b, "   - [#%d | L%d | %s] %s\n", anchor.Seq, anchor.SourceLine, label, anchor.Snippet)
		}
		if opts.ShowReadCommand {
			if len(hit.Anchors) > 0 {
				fmt.Fprintf(&b, "   Read:      lcm read %s --around %d --context 5\n", conv.ID, hit.Anchors[0].Seq)
			} else {
				fmt.Fprintf(&b, "   Read:      lcm read %s --from 1 --to 30\n", conv.ID)
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func FormatListText(conversations []domain.Conversation) string {
	if len(conversations) == 0 {
		return "No conversations indexed.\n"
	}
	var b strings.Builder
	for _, conv := range conversations {
		fmt.Fprintf(&b, "%s  %-11s  %s  entries=%-4d  %s\n",
			shortTimestamp(conv.UpdatedAt),
			conv.Source,
			conv.ID,
			conv.EntryCount,
			conv.Title,
		)
		if conv.Workspace != "" || conv.Summary != "" {
			fmt.Fprintf(&b, "   workspace=%s\n", conv.Workspace)
			if conv.Summary != "" {
				fmt.Fprintf(&b, "   summary=%s\n", conv.Summary)
			}
		}
	}
	return b.String()
}

func FormatStatusText(report domain.StatusReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Database:      %s (%d bytes)\n", report.DBPath, report.DBSizeBytes)
	fmt.Fprintf(&b, "Conversations: %d\n", report.TotalConversations)
	fmt.Fprintf(&b, "Entries:       %d\n\n", report.TotalEntries)
	for _, src := range report.Sources {
		fmt.Fprintf(&b, "%-12s convs=%-5d entries=%-7d files=%-5d errors=%-3d updated=%s\n",
			src.Source,
			src.ConversationCount,
			src.EntryCount,
			src.FileCount,
			src.ErrorFileCount,
			shortTimestamp(src.LastUpdatedAt),
		)
	}
	if len(report.ErroredFiles) > 0 {
		b.WriteString("\nErrored files:\n")
		for _, ef := range report.ErroredFiles {
			fmt.Fprintf(&b, "- %s: %s\n", ef.FilePath, ef.LastError)
		}
	}
	return b.String()
}

func FormatDoctorText(report domain.DoctorReport) string {
	var b strings.Builder
	for _, check := range report.Checks {
		status := "OK"
		if !check.OK {
			status = "FAIL"
		}
		fmt.Fprintf(&b, "[%-4s] %-24s %s\n", status, check.Name, check.Details)
	}
	return b.String()
}

func FormatIngestText(rep IngestSummary) string {
	var b strings.Builder
	fmt.Fprintf(&b, "ingest: discovered=%d unchanged=%d appended=%d reingested=%d errored=%d entries=%d malformed=%d metadata_refreshed=%d duration_ms=%d\n",
		rep.FilesDiscovered,
		rep.FilesUnchanged,
		rep.FilesAppended,
		rep.FilesReingested,
		rep.FilesErrored,
		rep.EntriesInserted,
		rep.MalformedLines,
		rep.MetadataRefreshed,
		rep.DurationMS,
	)
	for _, errMsg := range rep.Errors {
		fmt.Fprintf(&b, "error: %s\n", errMsg)
	}
	return b.String()
}
