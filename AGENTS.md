# AGENTS.md

## Repository Overview

`llm-consolidated-memory` (`lcm`) ingests local LLM conversation transcripts from Codex, Antigravity, and Aiharn into a local SQLite database with FTS5 full-text search, conversation summaries, and targeted slice/line retrieval, designed to run incrementally from `crontab`.

## Coding & Engineering Guidelines

1. **Clean Code & Modular Architecture**
   - Prefer cohesive modules, explicit dependencies, small interfaces, and one authoritative implementation of shared rules.
   - Separate rendering, domain rules, storage, source adapters, and orchestration where their responsibilities differ.
   - No GOD files: any file longer than about 500 lines requires a very good justification.

2. **No Comments**
   - Do not write comments in source code or test code.
   - Express intent through clear module boundaries, descriptive type/function/variable names, and small, focused functions.

3. **Living Documentation**
   - Keep this root `AGENTS.md` and any relevant child `AGENTS.md` files up to date whenever their respective area is touched.
   - Document the **current implementation and its invariants** here. Keep design proposals and unimplemented plans separate (in `docs/`) from established architecture.

4. **Verification Before Commit**
   - Verify behavior with all relevant checks (build, lint/vet, unit tests, integration tests) before committing.
   - Explicitly report any runtime checks that were not performed and why.

5. **Small, Meaningful Commits**
   - Commit small and often in meaningful, logically cohesive batches.

6. **Definition of Done**
   - No feature is complete until it has automated tests, the **WHOLE** test suite is green, relevant `AGENTS.md` files are updated, and the code is committed.

## Current Implementation & Architecture

Implemented in Go (`cmd/lcm`, pure-Go SQLite via `modernc.org/sqlite`):

- `cmd/lcm/main.go` — thin binary entrypoint delegating to `internal/cli`.
- `internal/config` — TOML config loader (default `~/.llm-consolidated-memory/config.toml`), `~` path expansion, environment (`LCM_CONFIG`, `LCM_DB_PATH`, `LCM_LOCK_PATH`, `LCM_RUN_LOG_PATH`) and flag overrides.
- `internal/domain` — canonical data types, `ConversationID`, UTF-8-safe truncation, workspace URI/directory-filter normalization, and UTC timestamp/date-filter parsing.
- `internal/lock` — non-blocking advisory `flock` lock for crontab single-instance safety.
- `internal/storage` — SQLite WAL store, versioned migrations, file cursors, conversations, entries, and trigger-maintained external-content FTS5 (`entries_fts`, `conversations_fts`). See `internal/storage/AGENTS.md`.
- `internal/ingest` — incremental orchestrator, newline-safe byte-offset scanner, extractive summaries, and source adapters (`codex`, `antigravity`, `aiharn`). See `internal/ingest/AGENTS.md`.
- `internal/query` — search filter orchestration and targeted conversation reading (`seq`, `around`, rendered `lines`, and `raw_lines`). See `internal/query/AGENTS.md`.
- `internal/render` — pure text and JSON formatters decoupled from storage and ingest.
- `internal/runlog` — best-effort JSONL append logger recording `search` and `read` invocations, parameters, and outcomes (default `~/.lcm/run.log`).
- `internal/cli` — subcommands (`ingest`, `search`, `read`, `list`, `status`, `doctor`) with interspersed flag parsing.

## Established Invariants

- All upstream transcript directories (`~/.codex`, `~/.gemini/antigravity-cli`, `~/.aiharn/acp/agy/antigravity-cli`, `~/.aiharn`, or any configured roots) are accessed strictly read-only.
- Every path (`db_path`, `lock_path`, `run_log_path`, and each source's `roots`) is configurable via `~/.llm-consolidated-memory/config.toml`, env vars, or CLI flags.
- `lcm ingest` skips overlapping runs cleanly (exit 0) when the advisory lock is already held.
- Incremental ingestion tracks `(inode, device, file_size, mtime_ns, byte_offset, last_line_no, last_seq)` and never consumes an incomplete trailing JSONL line lacking `\n`.
- Tool/message texts are UTF-8 truncated at ingest bounds while preserving `(source_line, source_byte_offset)` so `lcm read --raw-lines` always retrieves verbatim source lines from disk.
- System prompts and injected environment boilerplate are persisted with `searchable = 0` so they do not pollute FTS5 rankings.
- `lcm search` suppresses per-result `lcm read` command hints by default and prints them only when `--first-time` is passed.
- `--workspace` resolves directory paths (`~`, `.`, `..`, relative/absolute paths, `file://`) to canonical paths matched at directory/subdirectory boundaries (never matching sibling directories), while bare names perform escaped case-insensitive substring matching.
- Every `lcm search` and `lcm read` run (including errors) appends a structured JSONL entry with timestamp, duration, working directory, parameters, and outcome summary to `run_log_path` (default `~/.lcm/run.log`; setting `run_log_path = ""` disables logging). Logging errors never abort the command.

## Verification Commands

- `go vet ./...`
- `go test -race -count=1 ./...`
- `go build ./cmd/lcm`

## Child `AGENTS.md` Files

- `internal/storage/AGENTS.md`
- `internal/ingest/AGENTS.md`
- `internal/query/AGENTS.md`

## Proposals (Not Yet Implemented)

- Optional Phase 4 asynchronous LLM summarizer (`lcm summarize`) and benchmark suite remain proposed in `docs/implementation-plan.md`.
