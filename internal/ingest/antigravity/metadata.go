package antigravity

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"

	"llm-consolidated-memory/internal/domain"
	"llm-consolidated-memory/internal/ingest"
)

func (a *Adapter) LoadMetadata(ctx context.Context) (ingest.MetadataIndex, error) {
	index := make(ingest.MetadataIndex)
	for _, root := range a.roots {
		loadSummariesDB(ctx, filepath.Join(root, "conversation_summaries.db"), index)
	}
	return index, nil
}

func loadSummariesDB(ctx context.Context, path string, index ingest.MetadataIndex) {
	if _, err := os.Stat(path); err != nil {
		return
	}
	dsn := "file:" + path + "?mode=ro&_pragma=busy_timeout(2000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return
	}
	defer db.Close()

	rows, err := db.QueryContext(ctx, `
SELECT conversation_id,
       COALESCE(title, ''),
       COALESCE(preview, ''),
       COALESCE(workspace_uris, ''),
       COALESCE(parent_conversation_id, ''),
       COALESCE(CAST(last_modified_time AS TEXT), '')
FROM conversation_summaries`)
	if err != nil {
		return
	}
	defer rows.Close()

	for rows.Next() {
		var id, title, preview, wsURIs, parentID, lastMod string
		if err := rows.Scan(&id, &title, &preview, &wsURIs, &parentID, &lastMod); err != nil {
			continue
		}
		if id == "" {
			continue
		}
		meta := index[id]
		if t := strings.TrimSpace(title); t != "" {
			meta.Title = t
		}
		if p := strings.TrimSpace(preview); p != "" {
			meta.Preview = p
		}
		if ws := firstWorkspaceURI(wsURIs); ws != "" {
			meta.Workspace = ws
		}
		if parentID != "" {
			meta.ParentID = domain.ConversationID(domain.SourceAntigravity, parentID)
		}
		if ts := domain.NormalizeTimestamp(lastMod); ts != "" && ts > meta.UpdatedAt {
			meta.UpdatedAt = ts
		}
		index[id] = meta
	}
}

func firstWorkspaceURI(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	var uris []string
	if err := json.Unmarshal([]byte(trimmed), &uris); err == nil {
		for _, uri := range uris {
			if norm := domain.NormalizeWorkspace(uri); norm != "" {
				return norm
			}
		}
		return ""
	}
	return domain.NormalizeWorkspace(trimmed)
}
