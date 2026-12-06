package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"llm-consolidated-memory/internal/domain"
)

var (
	ErrConversationNotFound  = errors.New("conversation not found")
	ErrAmbiguousConversation = errors.New("conversation reference matches multiple conversations")
)

func (s *Store) UpsertConversationTx(ctx context.Context, tx *sql.Tx, c domain.Conversation) error {
	metadata := c.MetadataJSON
	if metadata == "" {
		metadata = "{}"
	}
	summarySource := c.SummarySource
	if summarySource == "" {
		summarySource = domain.SummaryNone
	}
	_, err := tx.ExecContext(ctx, `
INSERT INTO conversations (
    id, source, native_id, parent_id, source_path, workspace, title,
    summary, summary_source, summarized_through_seq, model,
    started_at, updated_at, entry_count, user_turn_count, metadata_json
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
    source = excluded.source,
    native_id = excluded.native_id,
    parent_id = CASE WHEN excluded.parent_id != '' THEN excluded.parent_id ELSE conversations.parent_id END,
    source_path = excluded.source_path,
    workspace = CASE WHEN excluded.workspace != '' THEN excluded.workspace ELSE conversations.workspace END,
    title = CASE WHEN excluded.title != '' THEN excluded.title ELSE conversations.title END,
    summary = CASE WHEN excluded.summary != '' THEN excluded.summary ELSE conversations.summary END,
    summary_source = CASE WHEN excluded.summary != '' THEN excluded.summary_source ELSE conversations.summary_source END,
    summarized_through_seq = CASE WHEN excluded.summarized_through_seq > conversations.summarized_through_seq THEN excluded.summarized_through_seq ELSE conversations.summarized_through_seq END,
    model = CASE WHEN excluded.model != '' THEN excluded.model ELSE conversations.model END,
    started_at = CASE WHEN conversations.started_at = '' OR (excluded.started_at != '' AND excluded.started_at < conversations.started_at) THEN excluded.started_at ELSE conversations.started_at END,
    updated_at = CASE WHEN excluded.updated_at > conversations.updated_at THEN excluded.updated_at ELSE conversations.updated_at END,
    entry_count = excluded.entry_count,
    user_turn_count = excluded.user_turn_count,
    metadata_json = excluded.metadata_json`,
		c.ID, string(c.Source), c.NativeID, c.ParentID, c.SourcePath,
		c.Workspace, c.Title, c.Summary, string(summarySource),
		c.SummarizedThroughSeq, c.Model, c.StartedAt, c.UpdatedAt,
		c.EntryCount, c.UserTurnCount, metadata,
	)
	if err != nil {
		return fmt.Errorf("upsert conversation %s: %w", c.ID, err)
	}
	return nil
}

func (s *Store) GetConversation(ctx context.Context, id string) (domain.Conversation, bool, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT id, source, native_id, parent_id, source_path, workspace, title,
       summary, summary_source, summarized_through_seq, model,
       started_at, updated_at, entry_count, user_turn_count, metadata_json
FROM conversations
WHERE id = ?`, id)
	c, err := scanConversation(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Conversation{}, false, nil
	}
	if err != nil {
		return domain.Conversation{}, false, fmt.Errorf("get conversation %s: %w", id, err)
	}
	return c, true, nil
}

func (s *Store) ResolveConversation(ctx context.Context, ref string) (domain.Conversation, error) {
	trimmed := strings.TrimSpace(ref)
	if trimmed == "" {
		return domain.Conversation{}, ErrConversationNotFound
	}
	if conv, found, err := s.GetConversation(ctx, trimmed); err != nil {
		return domain.Conversation{}, err
	} else if found {
		return conv, nil
	}

	rows, err := s.db.QueryContext(ctx, `
SELECT id, source, native_id, parent_id, source_path, workspace, title,
       summary, summary_source, summarized_through_seq, model,
       started_at, updated_at, entry_count, user_turn_count, metadata_json
FROM conversations
WHERE native_id = ? OR id LIKE ? OR native_id LIKE ?
ORDER BY updated_at DESC
LIMIT 5`, trimmed, trimmed+"%", trimmed+"%")
	if err != nil {
		return domain.Conversation{}, fmt.Errorf("resolve conversation %q: %w", trimmed, err)
	}
	defer rows.Close()

	var matches []domain.Conversation
	for rows.Next() {
		c, scanErr := scanConversation(rows)
		if scanErr != nil {
			return domain.Conversation{}, scanErr
		}
		matches = append(matches, c)
	}
	if err := rows.Err(); err != nil {
		return domain.Conversation{}, err
	}
	if len(matches) == 0 {
		return domain.Conversation{}, fmt.Errorf("%w: %s", ErrConversationNotFound, trimmed)
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	for _, m := range matches {
		if m.NativeID == trimmed {
			return m, nil
		}
	}
	ids := make([]string, 0, len(matches))
	for _, m := range matches {
		ids = append(ids, m.ID)
	}
	return domain.Conversation{}, fmt.Errorf("%w (%s): matches %s", ErrAmbiguousConversation, trimmed, strings.Join(ids, ", "))
}

func (s *Store) UpdateConversationTitleAndWorkspace(ctx context.Context, id, title, workspace string) error {
	_, err := s.db.ExecContext(ctx, `
UPDATE conversations
SET title = CASE WHEN ? != '' THEN ? ELSE title END,
    workspace = CASE WHEN ? != '' THEN ? ELSE workspace END
WHERE id = ?`, title, title, workspace, workspace, id)
	if err != nil {
		return fmt.Errorf("update conversation metadata %s: %w", id, err)
	}
	return nil
}

func (s *Store) ListConversations(ctx context.Context, filter domain.ListFilter) ([]domain.Conversation, error) {
	where := make([]string, 0, 4)
	args := make([]any, 0, 8)

	if len(filter.Sources) > 0 {
		placeholders := make([]string, len(filter.Sources))
		for i, src := range filter.Sources {
			placeholders[i] = "?"
			args = append(args, string(src))
		}
		where = append(where, "source IN ("+strings.Join(placeholders, ",")+")")
	}
	if filter.Workspace != "" {
		where = append(where, "LOWER(workspace) LIKE LOWER(?)")
		args = append(args, "%"+filter.Workspace+"%")
	}
	if filter.After != "" {
		where = append(where, "updated_at >= ?")
		args = append(args, filter.After)
	}
	if filter.Before != "" {
		where = append(where, "updated_at <= ?")
		args = append(args, filter.Before)
	}

	limit := filter.Limit
	if limit <= 0 {
		limit = 25
	}

	query := `
SELECT id, source, native_id, parent_id, source_path, workspace, title,
       summary, summary_source, summarized_through_seq, model,
       started_at, updated_at, entry_count, user_turn_count, metadata_json
FROM conversations`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY updated_at DESC, id DESC LIMIT ?"
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list conversations: %w", err)
	}
	defer rows.Close()

	var out []domain.Conversation
	for rows.Next() {
		c, scanErr := scanConversation(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) StatusReport(ctx context.Context) (domain.StatusReport, error) {
	size, err := s.DBSizeBytes()
	if err != nil {
		return domain.StatusReport{}, err
	}
	report := domain.StatusReport{
		DBPath:      s.dbPath,
		DBSizeBytes: size,
	}

	statsMap := make(map[domain.Source]*domain.SourceStats)
	for _, src := range domain.AllSources() {
		statsMap[src] = &domain.SourceStats{Source: src}
	}

	rows, err := s.db.QueryContext(ctx, `
SELECT source, COUNT(*), COALESCE(SUM(entry_count), 0), COALESCE(MAX(updated_at), '')
FROM conversations
GROUP BY source`)
	if err != nil {
		return domain.StatusReport{}, fmt.Errorf("query conversation stats: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var src string
		var convCount, entryCount int
		var lastUpdated string
		if err := rows.Scan(&src, &convCount, &entryCount, &lastUpdated); err != nil {
			return domain.StatusReport{}, err
		}
		ds := domain.Source(src)
		st, ok := statsMap[ds]
		if !ok {
			st = &domain.SourceStats{Source: ds}
			statsMap[ds] = st
		}
		st.ConversationCount = convCount
		st.EntryCount = entryCount
		st.LastUpdatedAt = lastUpdated
		report.TotalConversations += convCount
		report.TotalEntries += entryCount
	}
	if err := rows.Err(); err != nil {
		return domain.StatusReport{}, err
	}

	fileRows, err := s.db.QueryContext(ctx, `
SELECT source, COUNT(*), SUM(CASE WHEN status != 'ok' THEN 1 ELSE 0 END)
FROM ingested_files
GROUP BY source`)
	if err != nil {
		return domain.StatusReport{}, fmt.Errorf("query file stats: %w", err)
	}
	defer fileRows.Close()
	for fileRows.Next() {
		var src string
		var fileCount, errCount int
		if err := fileRows.Scan(&src, &fileCount, &errCount); err != nil {
			return domain.StatusReport{}, err
		}
		ds := domain.Source(src)
		st, ok := statsMap[ds]
		if !ok {
			st = &domain.SourceStats{Source: ds}
			statsMap[ds] = st
		}
		st.FileCount = fileCount
		st.ErrorFileCount = errCount
	}
	if err := fileRows.Err(); err != nil {
		return domain.StatusReport{}, err
	}

	for _, src := range domain.AllSources() {
		report.Sources = append(report.Sources, *statsMap[src])
	}

	errored, err := s.ListErroredFiles(ctx)
	if err != nil {
		return domain.StatusReport{}, err
	}
	report.ErroredFiles = errored
	return report, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanConversation(r rowScanner) (domain.Conversation, error) {
	var c domain.Conversation
	var source, summarySource string
	err := r.Scan(
		&c.ID, &source, &c.NativeID, &c.ParentID, &c.SourcePath,
		&c.Workspace, &c.Title, &c.Summary, &summarySource,
		&c.SummarizedThroughSeq, &c.Model, &c.StartedAt, &c.UpdatedAt,
		&c.EntryCount, &c.UserTurnCount, &c.MetadataJSON,
	)
	if err != nil {
		return domain.Conversation{}, err
	}
	c.Source = domain.Source(source)
	c.SummarySource = domain.SummarySource(summarySource)
	return c, nil
}
