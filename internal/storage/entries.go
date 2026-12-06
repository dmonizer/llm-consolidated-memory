package storage

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"llm-consolidated-memory/internal/domain"
)

type SummarySamples struct {
	FirstUserText       string
	LatestCheckpoint    string
	LatestAssistantText string
	EntryCount          int
	UserTurnCount       int
}

func (s *Store) DeleteConversationEntriesTx(ctx context.Context, tx *sql.Tx, conversationID string) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM entries WHERE conversation_id = ?", conversationID)
	if err != nil {
		return fmt.Errorf("delete entries for %s: %w", conversationID, err)
	}
	return nil
}

func (s *Store) InsertEntriesTx(ctx context.Context, tx *sql.Tx, entries []domain.Entry) error {
	if len(entries) == 0 {
		return nil
	}
	stmt, err := tx.PrepareContext(ctx, `
INSERT INTO entries (
    conversation_id, seq, source_line, source_byte_offset, timestamp,
    role, kind, agent_id, tool_name, call_id, text, truncated, searchable
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("prepare entry insert: %w", err)
	}
	defer stmt.Close()

	for _, e := range entries {
		if _, err := stmt.ExecContext(ctx,
			e.ConversationID, e.Seq, e.SourceLine, e.SourceByteOffset, e.Timestamp,
			string(e.Role), string(e.Kind), e.AgentID, e.ToolName, e.CallID,
			e.Text, boolToInt(e.Truncated), boolToInt(e.Searchable),
		); err != nil {
			return fmt.Errorf("insert entry conv=%s seq=%d: %w", e.ConversationID, e.Seq, err)
		}
	}
	return nil
}

func (s *Store) ListExistingToolResultCallIDs(ctx context.Context, conversationID string) (map[string]struct{}, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT call_id
FROM entries
WHERE conversation_id = ? AND kind = ? AND call_id != ''`,
		conversationID, string(domain.KindToolResult))
	if err != nil {
		return nil, fmt.Errorf("list existing call ids %s: %w", conversationID, err)
	}
	defer rows.Close()

	out := make(map[string]struct{})
	for rows.Next() {
		var callID string
		if err := rows.Scan(&callID); err != nil {
			return nil, err
		}
		out[callID] = struct{}{}
	}
	return out, rows.Err()
}

func (s *Store) SummarySamplesTx(ctx context.Context, tx *sql.Tx, conversationID string) (SummarySamples, error) {
	var samples SummarySamples
	err := tx.QueryRowContext(ctx, `
SELECT COUNT(*),
       COALESCE(SUM(CASE WHEN role = 'user' AND kind IN ('message', 'task') THEN 1 ELSE 0 END), 0)
FROM entries
WHERE conversation_id = ?`, conversationID).Scan(&samples.EntryCount, &samples.UserTurnCount)
	if err != nil {
		return SummarySamples{}, fmt.Errorf("count entries for summary %s: %w", conversationID, err)
	}

	_ = tx.QueryRowContext(ctx, `
SELECT text FROM entries
WHERE conversation_id = ? AND role = 'user' AND kind IN ('message', 'task') AND text != ''
ORDER BY seq ASC
LIMIT 1`, conversationID).Scan(&samples.FirstUserText)

	_ = tx.QueryRowContext(ctx, `
SELECT text FROM entries
WHERE conversation_id = ? AND kind = 'checkpoint' AND text != ''
ORDER BY seq DESC
LIMIT 1`, conversationID).Scan(&samples.LatestCheckpoint)

	_ = tx.QueryRowContext(ctx, `
SELECT text FROM entries
WHERE conversation_id = ? AND role = 'assistant' AND kind = 'message' AND text != ''
ORDER BY seq DESC
LIMIT 1`, conversationID).Scan(&samples.LatestAssistantText)

	return samples, nil
}

type EntryFilter struct {
	ConversationID string
	FromSeq        int
	ToSeq          int
	Roles          []domain.Role
	Kinds          []domain.EntryKind
	HideTools      bool
	HideReasoning  bool
}

func (s *Store) ListEntries(ctx context.Context, filter EntryFilter) ([]domain.Entry, error) {
	where := []string{"conversation_id = ?"}
	args := []any{filter.ConversationID}

	if filter.FromSeq > 0 {
		where = append(where, "seq >= ?")
		args = append(args, filter.FromSeq)
	}
	if filter.ToSeq > 0 {
		where = append(where, "seq <= ?")
		args = append(args, filter.ToSeq)
	}
	if len(filter.Roles) > 0 {
		ph := make([]string, len(filter.Roles))
		for i, r := range filter.Roles {
			ph[i] = "?"
			args = append(args, string(r))
		}
		where = append(where, "role IN ("+strings.Join(ph, ",")+")")
	}
	if len(filter.Kinds) > 0 {
		ph := make([]string, len(filter.Kinds))
		for i, k := range filter.Kinds {
			ph[i] = "?"
			args = append(args, string(k))
		}
		where = append(where, "kind IN ("+strings.Join(ph, ",")+")")
	}
	if filter.HideTools {
		where = append(where, "role != 'tool'")
	}
	if filter.HideReasoning {
		where = append(where, "role != 'reasoning'")
	}

	query := `
SELECT id, conversation_id, seq, source_line, source_byte_offset, timestamp,
       role, kind, agent_id, tool_name, call_id, text, truncated, searchable
FROM entries
WHERE ` + strings.Join(where, " AND ") + `
ORDER BY seq ASC`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list entries %s: %w", filter.ConversationID, err)
	}
	defer rows.Close()

	var out []domain.Entry
	for rows.Next() {
		var e domain.Entry
		var role, kind string
		var truncated, searchable int
		if err := rows.Scan(
			&e.ID, &e.ConversationID, &e.Seq, &e.SourceLine, &e.SourceByteOffset,
			&e.Timestamp, &role, &kind, &e.AgentID, &e.ToolName, &e.CallID,
			&e.Text, &truncated, &searchable,
		); err != nil {
			return nil, fmt.Errorf("scan entry: %w", err)
		}
		e.Role = domain.Role(role)
		e.Kind = domain.EntryKind(kind)
		e.Truncated = truncated != 0
		e.Searchable = searchable != 0
		out = append(out, e)
	}
	return out, rows.Err()
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
