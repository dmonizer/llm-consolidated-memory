package codex

import (
	"context"
	"encoding/json"
	"strings"

	"llm-consolidated-memory/internal/domain"
	"llm-consolidated-memory/internal/ingest"
)

type rolloutEnvelope struct {
	Timestamp string          `json:"timestamp"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
}

type sessionMetaPayload struct {
	ID             string `json:"id"`
	ParentThreadID string `json:"parent_thread_id"`
	Timestamp      string `json:"timestamp"`
	CWD            string `json:"cwd"`
}

type turnContextPayload struct {
	CWD   string `json:"cwd"`
	Model string `json:"model"`
}

type responseItemPayload struct {
	Type      string          `json:"type"`
	Role      string          `json:"role"`
	Name      string          `json:"name"`
	CallID    string          `json:"call_id"`
	Arguments json.RawMessage `json:"arguments"`
	Input     json.RawMessage `json:"input"`
	Output    json.RawMessage `json:"output"`
	Content   json.RawMessage `json:"content"`
	Summary   json.RawMessage `json:"summary"`
}

type contentBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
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

		var env rolloutEnvelope
		if err := json.Unmarshal(raw, &env); err != nil {
			res.SkippedMalformedLines++
			return nil
		}

		ts := domain.NormalizeTimestamp(env.Timestamp)
		updateTimeBounds(&res, ts)

		switch env.Type {
		case "session_meta":
			var meta sessionMetaPayload
			if err := json.Unmarshal(env.Payload, &meta); err == nil {
				if meta.ID != "" {
					res.NativeID = meta.ID
					res.ConversationID = domain.ConversationID(domain.SourceCodex, meta.ID)
				}
				if meta.ParentThreadID != "" {
					res.ParentID = domain.ConversationID(domain.SourceCodex, meta.ParentThreadID)
				}
				if meta.CWD != "" && res.Workspace == "" {
					res.Workspace = domain.NormalizeWorkspace(meta.CWD)
				}
				updateTimeBounds(&res, domain.NormalizeTimestamp(meta.Timestamp))
			}
		case "turn_context":
			var tc turnContextPayload
			if err := json.Unmarshal(env.Payload, &tc); err == nil {
				if tc.CWD != "" && res.Workspace == "" {
					res.Workspace = domain.NormalizeWorkspace(tc.CWD)
				}
				if tc.Model != "" {
					res.Model = tc.Model
				}
			}
		case "response_item":
			var item responseItemPayload
			if err := json.Unmarshal(env.Payload, &item); err != nil {
				res.SkippedMalformedLines++
				return nil
			}
			entry, ok := buildResponseEntry(item, lineNo, byteOffset, ts, opts.Limits)
			if ok {
				res.LastSeq++
				entry.Seq = res.LastSeq
				entry.ConversationID = res.ConversationID
				res.Entries = append(res.Entries, entry)
			}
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

func buildResponseEntry(
	item responseItemPayload,
	lineNo int,
	byteOffset int64,
	ts string,
	limits ingest.TextLimits,
) (domain.Entry, bool) {
	switch item.Type {
	case "message":
		text := domain.CleanWhitespace(extractTextParts(item.Content))
		if text == "" {
			return domain.Entry{}, false
		}
		role, kind, searchable := classifyMessage(item.Role, text)
		clipped, truncated := domain.TruncateUTF8(text, limits.LimitFor(role, kind))
		return domain.Entry{
			SourceLine:       lineNo,
			SourceByteOffset: byteOffset,
			Timestamp:        ts,
			Role:             role,
			Kind:             kind,
			Text:             clipped,
			Truncated:        truncated,
			Searchable:       searchable,
		}, true

	case "reasoning":
		text := domain.CleanWhitespace(extractTextParts(item.Summary))
		if text == "" {
			return domain.Entry{}, false
		}
		clipped, truncated := domain.TruncateUTF8(text, limits.LimitFor(domain.RoleReasoning, domain.KindReasoning))
		return domain.Entry{
			SourceLine:       lineNo,
			SourceByteOffset: byteOffset,
			Timestamp:        ts,
			Role:             domain.RoleReasoning,
			Kind:             domain.KindReasoning,
			Text:             clipped,
			Truncated:        truncated,
			Searchable:       true,
		}, true

	case "function_call", "custom_tool_call":
		rawArg := item.Arguments
		if len(rawArg) == 0 {
			rawArg = item.Input
		}
		text := domain.CleanWhitespace(extractScalarOrJSON(rawArg))
		if text == "" && item.Name == "" {
			return domain.Entry{}, false
		}
		clipped, truncated := domain.TruncateUTF8(text, limits.LimitFor(domain.RoleTool, domain.KindToolCall))
		return domain.Entry{
			SourceLine:       lineNo,
			SourceByteOffset: byteOffset,
			Timestamp:        ts,
			Role:             domain.RoleTool,
			Kind:             domain.KindToolCall,
			ToolName:         item.Name,
			CallID:           item.CallID,
			Text:             clipped,
			Truncated:        truncated,
			Searchable:       true,
		}, true

	case "function_call_output", "custom_tool_call_output":
		text := domain.CleanWhitespace(extractScalarOrJSON(item.Output))
		if text == "" {
			return domain.Entry{}, false
		}
		clipped, truncated := domain.TruncateUTF8(text, limits.LimitFor(domain.RoleTool, domain.KindToolResult))
		return domain.Entry{
			SourceLine:       lineNo,
			SourceByteOffset: byteOffset,
			Timestamp:        ts,
			Role:             domain.RoleTool,
			Kind:             domain.KindToolResult,
			CallID:           item.CallID,
			Text:             clipped,
			Truncated:        truncated,
			Searchable:       true,
		}, true

	default:
		return domain.Entry{}, false
	}
}

func classifyMessage(rawRole, text string) (domain.Role, domain.EntryKind, bool) {
	switch strings.ToLower(strings.TrimSpace(rawRole)) {
	case "developer", "system":
		return domain.RoleSystem, domain.KindSystemPrompt, false
	case "assistant":
		return domain.RoleAssistant, domain.KindMessage, true
	case "user":
		if isInjectedUserContext(text) {
			return domain.RoleSystem, domain.KindSystemContext, false
		}
		return domain.RoleUser, domain.KindMessage, true
	default:
		return domain.RoleSystem, domain.KindMeta, false
	}
}

func isInjectedUserContext(text string) bool {
	prefixes := []string{
		"<environment_context>",
		"<INSTRUCTIONS>",
		"<permissions instructions>",
		"# AGENTS.md instructions",
		"<collaboration_mode>",
		"<turn_aborted>",
	}
	for _, prefix := range prefixes {
		if strings.HasPrefix(text, prefix) {
			return true
		}
	}
	return false
}

func extractTextParts(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var plain string
	if err := json.Unmarshal(raw, &plain); err == nil {
		return plain
	}
	var blocks []contentBlock
	if err := json.Unmarshal(raw, &blocks); err == nil && len(blocks) > 0 {
		parts := make([]string, 0, len(blocks))
		for _, b := range blocks {
			if strings.TrimSpace(b.Text) != "" {
				parts = append(parts, b.Text)
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, "\n\n")
		}
	}
	var strList []string
	if err := json.Unmarshal(raw, &strList); err == nil && len(strList) > 0 {
		return strings.Join(strList, "\n\n")
	}
	return ""
}

func extractScalarOrJSON(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var plain string
	if err := json.Unmarshal(raw, &plain); err == nil {
		return plain
	}
	var blocks []contentBlock
	if err := json.Unmarshal(raw, &blocks); err == nil && len(blocks) > 0 {
		parts := make([]string, 0, len(blocks))
		for _, b := range blocks {
			if strings.TrimSpace(b.Text) != "" {
				parts = append(parts, b.Text)
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, "\n")
		}
	}
	return strings.TrimSpace(string(raw))
}

func updateTimeBounds(res *ingest.ParseResult, ts string) {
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
