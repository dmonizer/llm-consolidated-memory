# internal/ingest/AGENTS.md

## Responsibilities
- Coordinates incremental discovery, parsing, extractive summarization, and atomic per-file persistence across all transcript source adapters (`codex`, `antigravity`, `aiharn`).
- Provides the shared newline-safe byte-offset scanner (`ScanCompleteLines`) and single authoritative extractive summary builder (`BuildTitle`, `BuildExtractiveSummary`).

## Invariants
- Never modifies, locks, or writes into any upstream transcript directory.
- Unchanged files (same `inode`, `device`, `file_size`, `mtime_ns`, and `status == 'ok'`) are skipped without reading file bytes; companion metadata updates (`title`, `workspace`) are still refreshed when changed.
- Incomplete trailing lines without a terminating `\n` are never consumed so active agent sessions never produce partial entries.
- File truncation or inode replacement atomically clears prior entries for that conversation before re-ingesting from byte 0.
- Malformed JSONL lines are counted and skipped rather than aborting a cron run.

## Verification
- `go vet ./internal/ingest/... && go test -race ./internal/ingest/...`
