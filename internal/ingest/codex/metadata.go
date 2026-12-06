package codex

import (
	"bufio"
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

type sessionIndexLine struct {
	ID         string `json:"id"`
	ThreadName string `json:"thread_name"`
	UpdatedAt  string `json:"updated_at"`
}

func (a *Adapter) LoadMetadata(ctx context.Context) (ingest.MetadataIndex, error) {
	index := make(ingest.MetadataIndex)
	for _, root := range a.roots {
		loadStateSQLite(ctx, filepath.Join(root, "state_5.sqlite"), index)
		loadSessionIndexJSONL(filepath.Join(root, "session_index.jsonl"), index)
	}
	return index, nil
}

func loadSessionIndexJSONL(path string, index ingest.MetadataIndex) {
	file, err := os.Open(path)
	if err != nil {
		return
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var rec sessionIndexLine
		if err := json.Unmarshal([]byte(line), &rec); err != nil || rec.ID == "" {
			continue
		}
		meta := index[rec.ID]
		if trimmed := strings.TrimSpace(rec.ThreadName); trimmed != "" {
			meta.Title = trimmed
		}
		if ts := domain.NormalizeTimestamp(rec.UpdatedAt); ts != "" && ts > meta.UpdatedAt {
			meta.UpdatedAt = ts
		}
		index[rec.ID] = meta
	}
}

func loadStateSQLite(ctx context.Context, path string, index ingest.MetadataIndex) {
	if _, err := os.Stat(path); err != nil {
		return
	}
	dsn := "file:" + path + "?mode=ro&_pragma=busy_timeout(2000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return
	}
	defer db.Close()

	cols := tableColumns(ctx, db, "threads")
	if len(cols) == 0 {
		return
	}

	selectExpr := func(col string, fallback string) string {
		if _, ok := cols[col]; ok {
			return "COALESCE(" + col + ", " + fallback + ")"
		}
		return fallback
	}

	query := "SELECT id, " +
		selectExpr("title", "''") + ", " +
		selectExpr("first_user_message", "''") + ", " +
		selectExpr("preview", "''") + ", " +
		selectExpr("cwd", "''") + ", " +
		selectExpr("model", "''") + ", " +
		selectExpr("created_at", "0") + ", " +
		selectExpr("updated_at", "0") + ", " +
		selectExpr("attached_thread_parent_id", "''") +
		" FROM threads"

	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return
	}
	defer rows.Close()

	for rows.Next() {
		var id, title, firstMsg, preview, cwd, model, parentID string
		var createdAt, updatedAt int64
		if err := rows.Scan(&id, &title, &firstMsg, &preview, &cwd, &model, &createdAt, &updatedAt, &parentID); err != nil {
			continue
		}
		if id == "" {
			continue
		}
		meta := index[id]
		if meta.Title == "" {
			meta.Title = strings.TrimSpace(title)
		}
		if meta.Preview == "" {
			if p := strings.TrimSpace(preview); p != "" {
				meta.Preview = p
			} else {
				meta.Preview = strings.TrimSpace(firstMsg)
			}
		}
		if meta.Workspace == "" && cwd != "" {
			meta.Workspace = domain.NormalizeWorkspace(cwd)
		}
		if meta.Model == "" && model != "" {
			meta.Model = model
		}
		if meta.ParentID == "" && parentID != "" {
			meta.ParentID = domain.ConversationID(domain.SourceCodex, parentID)
		}
		if started := domain.UnixSecondsToTimestamp(createdAt); started != "" && (meta.StartedAt == "" || started < meta.StartedAt) {
			meta.StartedAt = started
		}
		if updated := domain.UnixSecondsToTimestamp(updatedAt); updated != "" && updated > meta.UpdatedAt {
			meta.UpdatedAt = updated
		}
		index[id] = meta
	}
}

func tableColumns(ctx context.Context, db *sql.DB, table string) map[string]struct{} {
	rows, err := db.QueryContext(ctx, "PRAGMA table_info("+table+")")
	if err != nil {
		return nil
	}
	defer rows.Close()

	cols := make(map[string]struct{})
	for rows.Next() {
		var cid int
		var name, typ string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err == nil {
			cols[name] = struct{}{}
		}
	}
	return cols
}
