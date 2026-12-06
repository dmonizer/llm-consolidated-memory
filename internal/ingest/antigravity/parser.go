package antigravity

import (
	"context"
	"encoding/json"
	"strings"

	"llm-consolidated-memory/internal/domain"
	"llm-consolidated-memory/internal/ingest"
)

type transcriptToolCall struct {
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

type transcriptStep struct {
	StepIndex int                  `json:"step_index"`
	Source    string               `json:"source"`
	Type      string               `json:"type"`
	Status    string               `json:"status"`
	CreatedAt string               `json:"created_at"`
	Model     string               `json:"model"`
	Content   string               `json:"content"`
	Thinking  string               `json:"thinking"`
	ToolCalls []transcriptToolCall `json:"tool_calls"`
}

func (a *Adapter) Parse(ctx context.Context, file ingest.DiscoveredFile, opts ingest.ParseOptions) (ingest.ParseResult, error) {
	res := ingest.ParseResult{
		ConversationID: file.ConversationID,
		NativeID:       file.NativeID,
		NewOffset:      opts.StartOffset,
		LastLineNo:     opts.StartLine,
		LastSeq:        opts.StartSeq,
	}

	newOffset, lastLine, err := ingest.ScanCompleteLines(file.Path, opts.StartOffset, opts.StartLine, func(lineNo int, byteOffset int64, raw []byte) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if len(raw) == 0 {
			return nil
		}

		var step transcriptStep
		if err := json.Unmarshal(raw, &step); err != nil {
			res.SkippedMalformedLines++
			return nil
		}

		ts := domain.NormalizeTimestamp(step.CreatedAt)
		updateBounds(&res, ts)
		if step.Model != "" {
			res.Model = step.Model
		}

		produced := buildStepEntries(step, lineNo, byteOffset, ts, opts.Limits)
		for _, entry := range produced {
			res.LastSeq++
			entry.Seq = res.LastSeq
			entry.ConversationID = res.ConversationID
			res.Entries = append(res.Entries, entry)
		}
		return nil
	})
	if err != nil {
		return ingest.ParseResult{}, err
	}

	res.NewOffset = newOffset
	res.LastLineNo = lastLine
	return res, nil
}

func buildStepEntries(
	step transcriptStep,
	lineNo int,
	byteOffset int64,
	ts string,
	limits ingest.TextLimits,
) []domain.Entry {
	switch step.Type {
	case "USER_INPUT":
		cleaned := domain.CleanWhitespace(extractUserRequest(step.Content))
		if cleaned == "" {
			return nil
		}
		clipped, truncated := domain.TruncateUTF8(cleaned, limits.LimitFor(domain.RoleUser, domain.KindMessage))
		return []domain.Entry{
			{
				SourceLine:       lineNo,
				SourceByteOffset: byteOffset,
				Timestamp:        ts,
				Role:             domain.RoleUser,
				Kind:             domain.KindMessage,
				Text:             clipped,
				Truncated:        truncated,
				Searchable:       true,
			},
		}

	case "PLANNER_RESPONSE":
		out := make([]domain.Entry, 0, 2+len(step.ToolCalls))
		if thinking := domain.CleanWhitespace(step.Thinking); thinking != "" {
			clipped, truncated := domain.TruncateUTF8(thinking, limits.LimitFor(domain.RoleReasoning, domain.KindReasoning))
			out = append(out, domain.Entry{
				SourceLine:       lineNo,
				SourceByteOffset: byteOffset,
				Timestamp:        ts,
				Role:             domain.RoleReasoning,
				Kind:             domain.KindReasoning,
				Text:             clipped,
				Truncated:        truncated,
				Searchable:       true,
			})
		}
		if body := domain.CleanWhitespace(step.Content); body != "" {
			clipped, truncated := domain.TruncateUTF8(body, limits.LimitFor(domain.RoleAssistant, domain.KindMessage))
			out = append(out, domain.Entry{
				SourceLine:       lineNo,
				SourceByteOffset: byteOffset,
				Timestamp:        ts,
				Role:             domain.RoleAssistant,
				Kind:             domain.KindMessage,
				Text:             clipped,
				Truncated:        truncated,
				Searchable:       true,
			})
		}
		for _, tc := range step.ToolCalls {
			argText := domain.CleanWhitespace(strings.TrimSpace(string(tc.Args)))
			if argText == "" && tc.Name == "" {
				continue
			}
			clipped, truncated := domain.TruncateUTF8(argText, limits.LimitFor(domain.RoleTool, domain.KindToolCall))
			out = append(out, domain.Entry{
				SourceLine:       lineNo,
				SourceByteOffset: byteOffset,
				Timestamp:        ts,
				Role:             domain.RoleTool,
				Kind:             domain.KindToolCall,
				ToolName:         tc.Name,
				Text:             clipped,
				Truncated:        truncated,
				Searchable:       true,
			})
		}
		return out

	case "GENERIC":
		body := domain.CleanWhitespace(step.Content)
		if body == "" {
			return nil
		}
		clipped, truncated := domain.TruncateUTF8(body, limits.LimitFor(domain.RoleTool, domain.KindToolResult))
		return []domain.Entry{
			{
				SourceLine:       lineNo,
				SourceByteOffset: byteOffset,
				Timestamp:        ts,
				Role:             domain.RoleTool,
				Kind:             domain.KindToolResult,
				Text:             clipped,
				Truncated:        truncated,
				Searchable:       true,
			},
		}

	case "CHECKPOINT":
		body := domain.CleanWhitespace(step.Content)
		if body == "" {
			return nil
		}
		clipped, truncated := domain.TruncateUTF8(body, limits.LimitFor(domain.RoleSystem, domain.KindCheckpoint))
		return []domain.Entry{
			{
				SourceLine:       lineNo,
				SourceByteOffset: byteOffset,
				Timestamp:        ts,
				Role:             domain.RoleSystem,
				Kind:             domain.KindCheckpoint,
				Text:             clipped,
				Truncated:        truncated,
				Searchable:       true,
			},
		}

	case "SYSTEM_MESSAGE":
		body := domain.CleanWhitespace(step.Content)
		if body == "" {
			return nil
		}
		clipped, truncated := domain.TruncateUTF8(body, limits.LimitFor(domain.RoleSystem, domain.KindSystemMessage))
		return []domain.Entry{
			{
				SourceLine:       lineNo,
				SourceByteOffset: byteOffset,
				Timestamp:        ts,
				Role:             domain.RoleSystem,
				Kind:             domain.KindSystemMessage,
				Text:             clipped,
				Truncated:        truncated,
				Searchable:       false,
			},
		}

	default:
		return nil
	}
}

func extractUserRequest(content string) string {
	const openTag = "<USER_REQUEST>"
	const closeTag = "</USER_REQUEST>"
	start := strings.Index(content, openTag)
	if start >= 0 {
		rest := content[start+len(openTag):]
		if end := strings.Index(rest, closeTag); end >= 0 {
			return rest[:end]
		}
		return rest
	}
	if metaIdx := strings.Index(content, "<ADDITIONAL_METADATA>"); metaIdx >= 0 {
		return content[:metaIdx]
	}
	return content
}

func updateBounds(res *ingest.ParseResult, ts string) {
	if ts == "" {
		return
	}
	if res.StartedAt == "" || ts < res.StartedAt {
		res.StartedAt = ts
	}
	if ts > res.UpdatedAt {
		res.UpdatedAt = ts
	}
}
