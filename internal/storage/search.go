package storage

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"llm-consolidated-memory/internal/domain"
)

func (s *Store) Search(ctx context.Context, q domain.SearchQuery) (domain.SearchResult, error) {
	trimmed := strings.TrimSpace(q.Query)
	if trimmed == "" {
		return domain.SearchResult{}, fmt.Errorf("search query must not be empty")
	}

	limit := q.Limit
	if limit <= 0 {
		limit = 15
	}
	hitsPerConv := q.HitsPerConv
	if hitsPerConv <= 0 {
		hitsPerConv = 3
	}

	effectiveFTS := trimmed
	fallbackUsed := false
	if q.Literal {
		effectiveFTS = BuildLiteralFTSQuery(trimmed)
	}

	hits, err := s.executeSearch(ctx, q, effectiveFTS, limit, hitsPerConv)
	if err != nil && !q.Literal && isFTSSyntaxError(err) {
		effectiveFTS = BuildLiteralFTSQuery(trimmed)
		fallbackUsed = true
		hits, err = s.executeSearch(ctx, q, effectiveFTS, limit, hitsPerConv)
	}
	if err != nil {
		return domain.SearchResult{}, err
	}

	return domain.SearchResult{
		Query:         trimmed,
		EffectiveFTS:  effectiveFTS,
		FallbackUsed:  fallbackUsed,
		TotalReturned: len(hits),
		Hits:          hits,
	}, nil
}

func (s *Store) executeSearch(
	ctx context.Context,
	q domain.SearchQuery,
	ftsQuery string,
	limit int,
	hitsPerConv int,
) ([]domain.SearchHit, error) {
	if ftsQuery == "" {
		return nil, nil
	}

	entryMatches, err := s.searchEntriesFTS(ctx, q, ftsQuery, limit*hitsPerConv*6)
	if err != nil {
		return nil, err
	}

	convMatches, err := s.searchConversationsFTS(ctx, q, ftsQuery, limit*3)
	if err != nil {
		return nil, err
	}

	grouped := make(map[string]*domain.SearchHit)
	for _, em := range entryMatches {
		hit, ok := grouped[em.conversation.ID]
		if !ok {
			convCopy := em.conversation
			hit = &domain.SearchHit{
				Conversation: convCopy,
			}
			grouped[em.conversation.ID] = hit
		}
		if len(hit.Anchors) < hitsPerConv {
			hit.Anchors = append(hit.Anchors, em.anchor)
		}
		if em.anchor.Score > hit.Score {
			hit.Score = em.anchor.Score
		}
	}

	for _, cm := range convMatches {
		hit, ok := grouped[cm.conversation.ID]
		if !ok {
			if len(q.Roles) > 0 || len(q.Kinds) > 0 {
				continue
			}
			convCopy := cm.conversation
			hit = &domain.SearchHit{
				Conversation: convCopy,
				Score:        cm.score,
			}
			grouped[cm.conversation.ID] = hit
		} else {
			hit.Score += cm.score * 0.5
		}
	}

	results := make([]domain.SearchHit, 0, len(grouped))
	for _, hit := range grouped {
		results = append(results, *hit)
	}
	sort.Slice(results, func(i, j int) bool {
		if results[i].Score != results[j].Score {
			return results[i].Score > results[j].Score
		}
		if results[i].Conversation.UpdatedAt != results[j].Conversation.UpdatedAt {
			return results[i].Conversation.UpdatedAt > results[j].Conversation.UpdatedAt
		}
		return results[i].Conversation.ID < results[j].Conversation.ID
	})

	if len(results) > limit {
		results = results[:limit]
	}
	return results, nil
}

type entryMatchRow struct {
	conversation domain.Conversation
	anchor       domain.Anchor
}

type convMatchRow struct {
	conversation domain.Conversation
	score        float64
}

func (s *Store) searchEntriesFTS(
	ctx context.Context,
	q domain.SearchQuery,
	ftsQuery string,
	rowLimit int,
) ([]entryMatchRow, error) {
	where := []string{"entries_fts MATCH ?"}
	args := []any{ftsQuery}

	if len(q.Sources) > 0 {
		ph := make([]string, len(q.Sources))
		for i, src := range q.Sources {
			ph[i] = "?"
			args = append(args, string(src))
		}
		where = append(where, "c.source IN ("+strings.Join(ph, ",")+")")
	}
	appendWorkspaceFilter(&where, &args, "c.workspace", q.Workspace)
	if q.After != "" {
		where = append(where, "c.updated_at >= ?")
		args = append(args, q.After)
	}
	if q.Before != "" {
		where = append(where, "c.updated_at <= ?")
		args = append(args, q.Before)
	}
	if len(q.Roles) > 0 {
		ph := make([]string, len(q.Roles))
		for i, r := range q.Roles {
			ph[i] = "?"
			args = append(args, string(r))
		}
		where = append(where, "e.role IN ("+strings.Join(ph, ",")+")")
	}
	if len(q.Kinds) > 0 {
		ph := make([]string, len(q.Kinds))
		for i, k := range q.Kinds {
			ph[i] = "?"
			args = append(args, string(k))
		}
		where = append(where, "e.kind IN ("+strings.Join(ph, ",")+")")
	}
	if !q.IncludeTools && !containsRole(q.Roles, domain.RoleTool) {
		where = append(where, "e.role != 'tool'")
	}
	if !q.IncludeReasoning && !containsRole(q.Roles, domain.RoleReasoning) {
		where = append(where, "e.role != 'reasoning'")
	}

	if rowLimit < 50 {
		rowLimit = 50
	}
	args = append(args, rowLimit)

	query := `
SELECT c.id, c.source, c.native_id, c.parent_id, c.source_path, c.workspace, c.title,
       c.summary, c.summary_source, c.summarized_through_seq, c.model,
       c.started_at, c.updated_at, c.entry_count, c.user_turn_count, c.metadata_json,
       e.seq, e.source_line, e.timestamp, e.role, e.kind, e.tool_name,
       snippet(entries_fts, 0, '[[', ']]', ' ... ', 24),
       -bm25(entries_fts, 1.0, 0.5) AS raw_score
FROM entries_fts
JOIN entries e ON e.id = entries_fts.rowid
JOIN conversations c ON c.id = e.conversation_id
WHERE ` + strings.Join(where, " AND ") + `
ORDER BY raw_score DESC, c.updated_at DESC, e.seq ASC
LIMIT ?`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("search entries_fts: %w", err)
	}
	defer rows.Close()

	var out []entryMatchRow
	for rows.Next() {
		var c domain.Conversation
		var source, summarySource string
		var a domain.Anchor
		var role, kind string
		var rawScore float64
		if err := rows.Scan(
			&c.ID, &source, &c.NativeID, &c.ParentID, &c.SourcePath, &c.Workspace, &c.Title,
			&c.Summary, &summarySource, &c.SummarizedThroughSeq, &c.Model,
			&c.StartedAt, &c.UpdatedAt, &c.EntryCount, &c.UserTurnCount, &c.MetadataJSON,
			&a.Seq, &a.SourceLine, &a.Timestamp, &role, &kind, &a.ToolName,
			&a.Snippet, &rawScore,
		); err != nil {
			return nil, fmt.Errorf("scan entry search hit: %w", err)
		}
		c.Source = domain.Source(source)
		c.SummarySource = domain.SummarySource(summarySource)
		a.Role = domain.Role(role)
		a.Kind = domain.EntryKind(kind)
		a.Snippet = domain.CompactSnippetText(a.Snippet, 260)
		a.Score = weightScore(rawScore, a.Role, a.Kind)
		out = append(out, entryMatchRow{conversation: c, anchor: a})
	}
	return out, rows.Err()
}

func (s *Store) searchConversationsFTS(
	ctx context.Context,
	q domain.SearchQuery,
	ftsQuery string,
	rowLimit int,
) ([]convMatchRow, error) {
	where := []string{"conversations_fts MATCH ?"}
	args := []any{ftsQuery}

	if len(q.Sources) > 0 {
		ph := make([]string, len(q.Sources))
		for i, src := range q.Sources {
			ph[i] = "?"
			args = append(args, string(src))
		}
		where = append(where, "c.source IN ("+strings.Join(ph, ",")+")")
	}
	appendWorkspaceFilter(&where, &args, "c.workspace", q.Workspace)
	if q.After != "" {
		where = append(where, "c.updated_at >= ?")
		args = append(args, q.After)
	}
	if q.Before != "" {
		where = append(where, "c.updated_at <= ?")
		args = append(args, q.Before)
	}
	if rowLimit < 20 {
		rowLimit = 20
	}
	args = append(args, rowLimit)

	query := `
SELECT c.id, c.source, c.native_id, c.parent_id, c.source_path, c.workspace, c.title,
       c.summary, c.summary_source, c.summarized_through_seq, c.model,
       c.started_at, c.updated_at, c.entry_count, c.user_turn_count, c.metadata_json,
       -bm25(conversations_fts, 3.0, 2.0, 1.5) AS raw_score
FROM conversations_fts
JOIN conversations c ON c.rowid = conversations_fts.rowid
WHERE ` + strings.Join(where, " AND ") + `
ORDER BY raw_score DESC, c.updated_at DESC
LIMIT ?`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("search conversations_fts: %w", err)
	}
	defer rows.Close()

	var out []convMatchRow
	for rows.Next() {
		var c domain.Conversation
		var source, summarySource string
		var rawScore float64
		if err := rows.Scan(
			&c.ID, &source, &c.NativeID, &c.ParentID, &c.SourcePath, &c.Workspace, &c.Title,
			&c.Summary, &summarySource, &c.SummarizedThroughSeq, &c.Model,
			&c.StartedAt, &c.UpdatedAt, &c.EntryCount, &c.UserTurnCount, &c.MetadataJSON,
			&rawScore,
		); err != nil {
			return nil, fmt.Errorf("scan conversation search hit: %w", err)
		}
		c.Source = domain.Source(source)
		c.SummarySource = domain.SummarySource(summarySource)
		if rawScore < 0.01 {
			rawScore = 0.01
		}
		out = append(out, convMatchRow{conversation: c, score: rawScore * 1.2})
	}
	return out, rows.Err()
}

func weightScore(raw float64, role domain.Role, kind domain.EntryKind) float64 {
	base := raw
	if base < 0.01 {
		base = 0.01
	}
	switch {
	case role == domain.RoleUser || role == domain.RoleAssistant || kind == domain.KindCheckpoint:
		return base * 1.3
	case role == domain.RoleTool:
		return base * 0.75
	default:
		return base
	}
}

func containsRole(roles []domain.Role, target domain.Role) bool {
	for _, r := range roles {
		if r == target {
			return true
		}
	}
	return false
}

func appendWorkspaceFilter(where *[]string, args *[]any, column string, workspace string) {
	trimmed := strings.TrimSpace(workspace)
	if trimmed == "" {
		return
	}
	if strings.HasPrefix(trimmed, "/") {
		clean := filepath.Clean(trimmed)
		if clean == "/" {
			*where = append(*where, column+" LIKE '/%'")
			return
		}
		escaped := escapeLikePattern(clean)
		*where = append(*where, fmt.Sprintf("(%s = ? OR %s LIKE ? ESCAPE '\\')", column, column))
		*args = append(*args, clean, escaped+"/%")
		return
	}
	escaped := escapeLikePattern(trimmed)
	*where = append(*where, fmt.Sprintf("LOWER(%s) LIKE LOWER(?) ESCAPE '\\'", column))
	*args = append(*args, "%"+escaped+"%")
}

func escapeLikePattern(raw string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return replacer.Replace(raw)
}

func BuildLiteralFTSQuery(raw string) string {
	tokens := strings.Fields(raw)
	if len(tokens) == 0 {
		return ""
	}
	quoted := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		escaped := strings.ReplaceAll(tok, `"`, `""`)
		quoted = append(quoted, `"`+escaped+`"`)
	}
	return strings.Join(quoted, " AND ")
}

func isFTSSyntaxError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "fts5: syntax error") ||
		strings.Contains(msg, "unterminated string") ||
		strings.Contains(msg, "no such column")
}
