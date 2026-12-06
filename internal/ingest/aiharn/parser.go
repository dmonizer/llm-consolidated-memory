package aiharn

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"

	"llm-consolidated-memory/internal/domain"
	"llm-consolidated-memory/internal/ingest"
)

var (
	reasoningDeltaCompact = []byte(`"type":"reasoning_delta"`)
	reasoningDeltaSpaced  = []byte(`"type": "reasoning_delta"`)
	textDeltaCompact      = []byte(`"type":"text_delta"`)
	textDeltaSpaced       = []byte(`"type": "text_delta"`)
)

type aiharnEvent struct {
	Type        string          `json:"type"`
	Time        string          `json:"time"`
	StartedAt   string          `json:"started_at"`
	SessionName string          `json:"session_name"`
	Model       string          `json:"model"`
	AgentID     string          `json:"agent_id"`
	CallID      string          `json:"call_id"`
	Name        string          `json:"name"`
	Content     string          `json:"content"`
	Arguments   json.RawMessage `json:"arguments"`
}

func (a *Adapter) Parse(ctx context.Context, file ingest.DiscoveredFile, opts ingest.ParseOptions) (ingest.ParseResult, error) {
	res := ingest.ParseResult{
		ConversationID: file.ConversationID,
		NativeID:       file.NativeID,
		StartedAt:      domain.NormalizeTimestamp(file.NativeID),
		NewOffset:      opts.StartOffset,
		LastLineNo:     opts.StartLine,
		LastSeq:        opts.StartSeq,
	}

	seenToolResultCallIDs := make(map[string]struct{}, len(opts.ExistingCallIDs))
	for id := range opts.ExistingCallIDs {
		seenToolResultCallIDs[id] = struct{}{}
	}

	newOffset, lastLine, err := ingest.ScanCompleteLines(file.Path, opts.StartOffset, opts.StartLine, func(lineNo int, byteOffset int64, raw []byte) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if len(raw) == 0 || isStreamingDeltaLine(raw) {
			return nil
		}

		var ev aiharnEvent
		if err := json.Unmarshal(raw, &ev); err != nil {
			res.SkippedMalformedLines++
			return nil
		}

		ts := domain.NormalizeTimestamp(ev.Time)
		if ts == "" {
			ts = domain.NormalizeTimestamp(ev.StartedAt)
		}
		updateBounds(&res, ts)

		switch ev.Type {
		case "reasoning_delta", "text_delta", "state", "tool_limit", "timeout":
			return nil

		case "session":
			if name := strings.TrimSpace(ev.SessionName); name != "" && !strings.EqualFold(name, "default") {
				res.Title = name
			}
			if ev.Model != "" {
				res.Model = ev.Model
			}
			return nil

		case "external_session":
			if ev.Name != "" && res.Workspace == "" && strings.HasPrefix(ev.Name, "/") {
				res.Workspace = domain.NormalizeWorkspace(ev.Name)
			}
			text := strings.TrimSpace("external_session " + ev.AgentID + ": " + ev.Content + " " + ev.Name)
			appendEntry(&res, domain.Entry{
				SourceLine:       lineNo,
				SourceByteOffset: byteOffset,
				Timestamp:        ts,
				Role:             domain.RoleSystem,
				Kind:             domain.KindMeta,
				AgentID:          ev.AgentID,
				Text:             text,
				Searchable:       false,
			})
			return nil

		case "user":
			body := domain.CleanWhitespace(ev.Content)
			if body == "" {
				return nil
			}
			clipped, truncated := domain.TruncateUTF8(body, opts.Limits.LimitFor(domain.RoleUser, domain.KindMessage))
			appendEntry(&res, domain.Entry{
				SourceLine:       lineNo,
				SourceByteOffset: byteOffset,
				Timestamp:        ts,
				Role:             domain.RoleUser,
				Kind:             domain.KindMessage,
				AgentID:          ev.AgentID,
				Text:             clipped,
				Truncated:        truncated,
				Searchable:       true,
			})
			return nil

		case "task_queued":
			body := domain.CleanWhitespace(ev.Content)
			if body == "" {
				return nil
			}
			clipped, truncated := domain.TruncateUTF8(body, opts.Limits.LimitFor(domain.RoleUser, domain.KindTask))
			appendEntry(&res, domain.Entry{
				SourceLine:       lineNo,
				SourceByteOffset: byteOffset,
				Timestamp:        ts,
				Role:             domain.RoleUser,
				Kind:             domain.KindTask,
				AgentID:          ev.AgentID,
				Text:             clipped,
				Truncated:        truncated,
				Searchable:       true,
			})
			return nil

		case "assistant":
			body := domain.CleanWhitespace(ev.Content)
			if body == "" {
				return nil
			}
			clipped, truncated := domain.TruncateUTF8(body, opts.Limits.LimitFor(domain.RoleAssistant, domain.KindMessage))
			appendEntry(&res, domain.Entry{
				SourceLine:       lineNo,
				SourceByteOffset: byteOffset,
				Timestamp:        ts,
				Role:             domain.RoleAssistant,
				Kind:             domain.KindMessage,
				AgentID:          ev.AgentID,
				Text:             clipped,
				Truncated:        truncated,
				Searchable:       true,
			})
			return nil

		case "reasoning":
			body := domain.CleanWhitespace(ev.Content)
			if body == "" {
				return nil
			}
			clipped, truncated := domain.TruncateUTF8(body, opts.Limits.LimitFor(domain.RoleReasoning, domain.KindReasoning))
			appendEntry(&res, domain.Entry{
				SourceLine:       lineNo,
				SourceByteOffset: byteOffset,
				Timestamp:        ts,
				Role:             domain.RoleReasoning,
				Kind:             domain.KindReasoning,
				AgentID:          ev.AgentID,
				Text:             clipped,
				Truncated:        truncated,
				Searchable:       true,
			})
			return nil

		case "tool_call":
			argText := domain.CleanWhitespace(strings.TrimSpace(string(ev.Arguments)))
			if argText == "" && ev.Name == "" {
				return nil
			}
			clipped, truncated := domain.TruncateUTF8(argText, opts.Limits.LimitFor(domain.RoleTool, domain.KindToolCall))
			appendEntry(&res, domain.Entry{
				SourceLine:       lineNo,
				SourceByteOffset: byteOffset,
				Timestamp:        ts,
				Role:             domain.RoleTool,
				Kind:             domain.KindToolCall,
				AgentID:          ev.AgentID,
				ToolName:         ev.Name,
				CallID:           ev.CallID,
				Text:             clipped,
				Truncated:        truncated,
				Searchable:       true,
			})
			return nil

		case "tool_output_full":
			body := domain.CleanWhitespace(ev.Content)
			if body == "" {
				return nil
			}
			if ev.CallID != "" {
				seenToolResultCallIDs[ev.CallID] = struct{}{}
			}
			clipped, truncated := domain.TruncateUTF8(body, opts.Limits.LimitFor(domain.RoleTool, domain.KindToolResult))
			appendEntry(&res, domain.Entry{
				SourceLine:       lineNo,
				SourceByteOffset: byteOffset,
				Timestamp:        ts,
				Role:             domain.RoleTool,
				Kind:             domain.KindToolResult,
				AgentID:          ev.AgentID,
				ToolName:         ev.Name,
				CallID:           ev.CallID,
				Text:             clipped,
				Truncated:        truncated,
				Searchable:       true,
			})
			return nil

		case "tool_result":
			if ev.CallID != "" {
				if _, already := seenToolResultCallIDs[ev.CallID]; already {
					return nil
				}
				seenToolResultCallIDs[ev.CallID] = struct{}{}
			}
			body := domain.CleanWhitespace(ev.Content)
			if body == "" {
				return nil
			}
			clipped, truncated := domain.TruncateUTF8(body, opts.Limits.LimitFor(domain.RoleTool, domain.KindToolResult))
			appendEntry(&res, domain.Entry{
				SourceLine:       lineNo,
				SourceByteOffset: byteOffset,
				Timestamp:        ts,
				Role:             domain.RoleTool,
				Kind:             domain.KindToolResult,
				AgentID:          ev.AgentID,
				ToolName:         ev.Name,
				CallID:           ev.CallID,
				Text:             clipped,
				Truncated:        truncated,
				Searchable:       true,
			})
			return nil

		case "context_checkpoint":
			body := domain.CleanWhitespace(ev.Content)
			if body == "" {
				return nil
			}
			clipped, truncated := domain.TruncateUTF8(body, opts.Limits.LimitFor(domain.RoleSystem, domain.KindCheckpoint))
			appendEntry(&res, domain.Entry{
				SourceLine:       lineNo,
				SourceByteOffset: byteOffset,
				Timestamp:        ts,
				Role:             domain.RoleSystem,
				Kind:             domain.KindCheckpoint,
				AgentID:          ev.AgentID,
				Text:             clipped,
				Truncated:        truncated,
				Searchable:       true,
			})
			return nil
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

func isStreamingDeltaLine(raw []byte) bool {
	return hasTopLevelPattern(raw, reasoningDeltaCompact) ||
		hasTopLevelPattern(raw, textDeltaCompact) ||
		hasTopLevelPattern(raw, reasoningDeltaSpaced) ||
		hasTopLevelPattern(raw, textDeltaSpaced)
}

func hasTopLevelPattern(raw, pattern []byte) bool {
	idx := bytes.Index(raw, pattern)
	if idx < 0 {
		return false
	}
	if idx == 0 {
		return true
	}
	prev := raw[idx-1]
	return prev == '{' || prev == ',' || prev == ' ' || prev == '\t'
}

func appendEntry(res *ingest.ParseResult, entry domain.Entry) {
	res.LastSeq++
	entry.Seq = res.LastSeq
	entry.ConversationID = res.ConversationID
	res.Entries = append(res.Entries, entry)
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
