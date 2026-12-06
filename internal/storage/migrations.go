package storage

import (
	"context"
	"fmt"
	"time"
)

type migration struct {
	version int
	sql     string
}

var migrations = []migration{
	{
		version: 1,
		sql: `
CREATE TABLE IF NOT EXISTS ingested_files (
    file_path TEXT PRIMARY KEY,
    source TEXT NOT NULL,
    root_label TEXT NOT NULL DEFAULT '',
    conversation_id TEXT NOT NULL,
    inode INTEGER NOT NULL,
    device INTEGER NOT NULL,
    file_size INTEGER NOT NULL,
    mtime_ns INTEGER NOT NULL,
    byte_offset INTEGER NOT NULL,
    last_line_no INTEGER NOT NULL,
    last_seq INTEGER NOT NULL,
    status TEXT NOT NULL DEFAULT 'ok',
    last_error TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_ingested_files_conversation
    ON ingested_files(conversation_id);

CREATE TABLE IF NOT EXISTS conversations (
    id TEXT PRIMARY KEY,
    source TEXT NOT NULL,
    native_id TEXT NOT NULL,
    parent_id TEXT NOT NULL DEFAULT '',
    source_path TEXT NOT NULL,
    workspace TEXT NOT NULL DEFAULT '',
    title TEXT NOT NULL DEFAULT '',
    summary TEXT NOT NULL DEFAULT '',
    summary_source TEXT NOT NULL DEFAULT 'none',
    summarized_through_seq INTEGER NOT NULL DEFAULT 0,
    model TEXT NOT NULL DEFAULT '',
    started_at TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL DEFAULT '',
    entry_count INTEGER NOT NULL DEFAULT 0,
    user_turn_count INTEGER NOT NULL DEFAULT 0,
    metadata_json TEXT NOT NULL DEFAULT '{}'
);

CREATE INDEX IF NOT EXISTS idx_conversations_source_updated
    ON conversations(source, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_conversations_workspace
    ON conversations(workspace);
CREATE INDEX IF NOT EXISTS idx_conversations_updated
    ON conversations(updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_conversations_native_id
    ON conversations(native_id);

CREATE TABLE IF NOT EXISTS entries (
    id INTEGER PRIMARY KEY,
    conversation_id TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    seq INTEGER NOT NULL,
    source_line INTEGER NOT NULL,
    source_byte_offset INTEGER NOT NULL,
    timestamp TEXT NOT NULL DEFAULT '',
    role TEXT NOT NULL,
    kind TEXT NOT NULL,
    agent_id TEXT NOT NULL DEFAULT '',
    tool_name TEXT NOT NULL DEFAULT '',
    call_id TEXT NOT NULL DEFAULT '',
    text TEXT NOT NULL,
    truncated INTEGER NOT NULL DEFAULT 0,
    searchable INTEGER NOT NULL DEFAULT 1,
    UNIQUE(conversation_id, seq)
);

CREATE INDEX IF NOT EXISTS idx_entries_conv_seq
    ON entries(conversation_id, seq);
CREATE INDEX IF NOT EXISTS idx_entries_conv_line
    ON entries(conversation_id, source_line);
CREATE INDEX IF NOT EXISTS idx_entries_conv_call
    ON entries(conversation_id, call_id) WHERE call_id != '';

CREATE VIRTUAL TABLE IF NOT EXISTS entries_fts USING fts5(
    text,
    tool_name,
    content='entries',
    content_rowid='id',
    tokenize='unicode61 remove_diacritics 2'
);

CREATE TRIGGER IF NOT EXISTS entries_fts_insert
AFTER INSERT ON entries WHEN NEW.searchable = 1 BEGIN
    INSERT INTO entries_fts(rowid, text, tool_name)
    VALUES (NEW.id, NEW.text, NEW.tool_name);
END;

CREATE TRIGGER IF NOT EXISTS entries_fts_delete
AFTER DELETE ON entries WHEN OLD.searchable = 1 BEGIN
    INSERT INTO entries_fts(entries_fts, rowid, text, tool_name)
    VALUES ('delete', OLD.id, OLD.text, OLD.tool_name);
END;

CREATE TRIGGER IF NOT EXISTS entries_fts_update
AFTER UPDATE ON entries BEGIN
    INSERT INTO entries_fts(entries_fts, rowid, text, tool_name)
    SELECT 'delete', OLD.id, OLD.text, OLD.tool_name WHERE OLD.searchable = 1;
    INSERT INTO entries_fts(rowid, text, tool_name)
    SELECT NEW.id, NEW.text, NEW.tool_name WHERE NEW.searchable = 1;
END;

CREATE VIRTUAL TABLE IF NOT EXISTS conversations_fts USING fts5(
    title,
    summary,
    workspace,
    content='conversations',
    content_rowid='rowid',
    tokenize='unicode61 remove_diacritics 2'
);

CREATE TRIGGER IF NOT EXISTS conversations_fts_insert
AFTER INSERT ON conversations BEGIN
    INSERT INTO conversations_fts(rowid, title, summary, workspace)
    VALUES (NEW.rowid, NEW.title, NEW.summary, NEW.workspace);
END;

CREATE TRIGGER IF NOT EXISTS conversations_fts_delete
AFTER DELETE ON conversations BEGIN
    INSERT INTO conversations_fts(conversations_fts, rowid, title, summary, workspace)
    VALUES ('delete', OLD.rowid, OLD.title, OLD.summary, OLD.workspace);
END;

CREATE TRIGGER IF NOT EXISTS conversations_fts_update
AFTER UPDATE ON conversations BEGIN
    INSERT INTO conversations_fts(conversations_fts, rowid, title, summary, workspace)
    VALUES ('delete', OLD.rowid, OLD.title, OLD.summary, OLD.workspace);
    INSERT INTO conversations_fts(rowid, title, summary, workspace)
    VALUES (NEW.rowid, NEW.title, NEW.summary, NEW.workspace);
END;
`,
	},
}

func (s *Store) migrate(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS schema_migrations (
    version INTEGER PRIMARY KEY,
    applied_at TEXT NOT NULL
);`)
	if err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	for _, m := range migrations {
		var exists int
		err := s.db.QueryRowContext(
			ctx,
			"SELECT COUNT(1) FROM schema_migrations WHERE version = ?",
			m.version,
		).Scan(&exists)
		if err != nil {
			return fmt.Errorf("check migration %d: %w", m.version, err)
		}
		if exists > 0 {
			continue
		}

		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin migration %d: %w", m.version, err)
		}
		if _, err := tx.ExecContext(ctx, m.sql); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("execute migration %d: %w", m.version, err)
		}
		if _, err := tx.ExecContext(
			ctx,
			"INSERT INTO schema_migrations(version, applied_at) VALUES (?, ?)",
			m.version,
			time.Now().UTC().Format(time.RFC3339Nano),
		); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %d: %w", m.version, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %d: %w", m.version, err)
		}
	}
	return nil
}
