# internal/storage/AGENTS.md

## Responsibilities
- Owns the SQLite database lifecycle (`Store`), connection pragmas, versioned schema migrations, and all SQL/FTS5 persistence and search operations.
- Persists file-level incremental cursors (`ingested_files`), normalized conversation metadata (`conversations`), dual-addressed transcript entries (`entries`), and external-content FTS5 indexes (`entries_fts`, `conversations_fts`).

## Invariants
- Every non-memory SQLite connection runs with `journal_mode=WAL`, `synchronous=NORMAL`, `foreign_keys=ON`, and `busy_timeout=5000`, allowing concurrent CLI readers during cron ingestion.
- Single-connection pooling (`SetMaxOpenConns(1)`) prevents intra-process `SQLITE_BUSY` write contention.
- `entries_fts` and `conversations_fts` are external-content FTS5 tables maintained exclusively by SQL triggers; `entries` with `searchable = 0` are never inserted into `entries_fts`.
- `Search` automatically falls back to literal tokenized FTS queries on FTS5 syntax errors and reports `FallbackUsed = true`.
- Workspace filtering (`appendWorkspaceFilter`, shared across search and list) matches canonical absolute directory paths at exact directory or nested subdirectory boundaries with `LIKE` wildcard escaping, while preserving case-insensitive substring matching for bare names.

## Verification
- `go vet ./internal/storage/... && go test -race ./internal/storage/...`
