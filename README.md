# llm-consolidated-memory (`lcm`)

`lcm` incrementally ingests local LLM conversation transcripts into a single SQLite database with FTS5 full-text search, conversation summaries, and targeted slice/line retrieval. It is designed to run periodically from `crontab` without mutating any upstream transcript store.

## Supported Sources

All upstream directories are accessed strictly **read-only**. Multiple roots per source are supported.

| Source | Default Root(s) | Transcript & Metadata Inputs | Conversation ID Format |
|---|---|---|---|
| **Codex** (`codex`) | `~/.codex` | `sessions/**/*.jsonl` rollouts + `session_index.jsonl` & `state_5.sqlite` | `codex:<thread_id>` |
| **Antigravity** (`antigravity`) | `~/.gemini/antigravity-cli`, `~/.aiharn/acp/agy/antigravity-cli` | `brain/<id>/.system_generated/logs/transcript_full.jsonl` (fallback `transcript.jsonl`) + `conversation_summaries.db` | `antigravity:<conversation_id>` |
| **Aiharn** (`aiharn`) | `~/.aiharn` | `transcripts/*.jsonl` (fast-skips streaming `*_delta` lines, deduplicates `tool_output_full`/`tool_result` by `call_id`, captures workspace from `external_session`) | `aiharn:<filename_stem>` |

Claude et al currently not supported as these are the ones I use - feel free to tell your LLM to implement and create a PR.

### Key Features
- **Incremental & crash-safe ingestion**: Tracks `(inode, device, file_size, mtime_ns, byte_offset, last_line_no, last_seq)` per file, resumes appended files at `byte_offset`, never consumes incomplete trailing lines lacking `\n`, and cleanly re-ingests truncated or replaced files.
- **Crontab single-instance safety**: Uses a non-blocking advisory `flock` lock; overlapping `ingest` runs exit `0` cleanly.
- **High-signal FTS5 search**: Indexes messages, reasoning, checkpoints, and tool entries via external-content FTS5 (`entries_fts`, `conversations_fts`), while marking system prompts and injected `<environment_context>` wrappers `searchable = 0`.
- **Offline summaries**: Combines native source titles/previews with deterministic extractive summaries (first user prompt + latest assistant response/checkpoint + workspace/turn tag).
- **Targeted retrieval (`lcm read`)**: Read by sequence range (`--from`/`--to`), anchor window (`--around`/`--context`), deterministic rendered lines (`--lines`), or verbatim raw JSONL lines on disk (`--raw-lines`).
- **Usage logging**: Appends structured JSONL records of every `search` and `read` invocation to `~/.lcm/run.log` (configurable).

## Installation

Requires Go `1.26+` (pure-Go SQLite via `modernc.org/sqlite`; no CGO required).

```bash
go build -o ~/.local/bin/lcm ./cmd/lcm
```

Or install directly into `$GOBIN` / `$(go env GOPATH)/bin`:

```bash
go install ./cmd/lcm
```

## Quick Start

1. Check environment and source paths:
   ```bash
   lcm doctor
   ```
2. Run initial ingestion:
   ```bash
   lcm ingest
   ```
3. Search conversations:
   ```bash
   lcm search "sqlite wal"
   lcm search "sqlite wal" --workspace ~/Development/llm-consolidated-memory
   lcm search "sqlite wal" --workspace . --first-time
   ```
4. Read a specific slice of a matching conversation:
   ```bash
   lcm read codex:01a24a8f-b218-7d51-aee3-97968316a631 --around 42 --context 5
   lcm read antigravity:7df5e0ed-1b5b-4801-92f0-71711c4f5459 --lines 1:60
   lcm read aiharn:2026-12-04T18-59-48.433786966Z --raw-lines 10:25
   ```
5. Add (or link) the binary to a directory on path and add an instructions to your repo AGENTS.md OR start a session and tell it to create a skill for **lcm** usage.

## Crontab Setup

Run incremental ingestion every 5 minutes (`--quiet` suppresses normal output and emits only errors to stderr):

```cron
*/5 * * * * /home/nimda/.local/bin/lcm ingest --quiet
```

Adjust the binary path to match where you installed `lcm`.

## Configuration

`lcm` works with zero configuration. To customize paths or source roots, create `~/.llm-consolidated-memory/config.toml` (all paths support `~` expansion):

```toml
db_path = "~/.local/share/llm-consolidated-memory/memory.sqlite"
lock_path = "~/.local/share/llm-consolidated-memory/ingest.lock"
run_log_path = "~/.lcm/run.log"
max_tool_text_bytes = 32768
max_message_text_bytes = 131072

[sources.codex]
enabled = true
roots = ["~/.codex"]

[sources.antigravity]
enabled = true
roots = [
  "~/.gemini/antigravity-cli",
  "~/.aiharn/acp/agy/antigravity-cli",
]

[sources.aiharn]
enabled = true
roots = ["~/.aiharn"]
```

### Environment Variables & Precedence

Overrides apply in order: defaults < `config.toml` < environment variables < CLI flags.

- `LCM_CONFIG` — path to `config.toml`
- `LCM_DB_PATH` — SQLite database path (also updates default `lock_path` directory unless `LCM_LOCK_PATH` or `--lock` is set)
- `LCM_LOCK_PATH` — advisory lock file path
- `LCM_RUN_LOG_PATH` — path to JSONL usage log (set `run_log_path = ""` in `config.toml` to disable)

## Command Reference

Flags can appear before or after positional arguments.

### `lcm ingest`
Ingests new and updated transcripts across enabled sources.

- `--config PATH` — config file override
- `--db PATH` — SQLite database path override
- `--lock PATH` — lock file path override
- `--source NAME` — limit to source (`codex`, `antigravity`, `aiharn`; repeatable or comma-separated)
- `--full` — re-ingest all discovered transcripts from byte `0`
- `--dry-run` — scan and parse without writing to SQLite or acquiring the lock
- `--quiet` — suppress non-error output (recommended for `crontab`)
- `--json` — output JSON report

### `lcm search [flags] <query...>`
Full-text search returning ranked conversations and matching entry anchors (`seq` and `source_line`). Supports FTS5 syntax (`"exact phrase"`, `AND`/`OR`/`NOT`, `prefix*`) and automatically falls back to literal tokenized matching if raw punctuation triggers an FTS5 syntax error.

- `--workspace DIR` — limit search to a workspace. Directory paths (`~`, `.`, `..`, `./sub`, `/abs/path`, `file://...`) match strictly at directory/subdirectory boundaries (never sibling directories); bare names match as case-insensitive substrings
- `--first-time` — print the suggested `lcm read ...` command under each result (suppressed by default)
- `--source NAME` — filter by source (`codex`, `antigravity`, `aiharn`; repeatable)
- `--role ROLE` — filter by role (`user`, `assistant`, `tool`, `reasoning`, `system`; repeatable)
- `--kind KIND` — filter by entry kind (`message`, `reasoning`, `tool_call`, `tool_result`, `checkpoint`, `task`; repeatable)
- `--after DATE` / `--before DATE` — filter conversations updated on/after or on/before `YYYY-MM-DD` or `RFC3339`
- `--literal` — treat query as literal words rather than FTS5 syntax
- `--include-tools` — include `tool` entries (excluded by default)
- `--include-reasoning` — include `reasoning` entries (excluded by default)
- `--limit N` — max conversations returned (default `15`)
- `--hits-per-conv N` — max anchors per conversation (default `3`)
- `--config PATH`, `--db PATH`, `--json`

### `lcm read [flags] <conversation_id>`
Reads a targeted slice of a conversation. `<conversation_id>` accepts a full canonical ID (e.g. `codex:<uuid>`), a native ID, or an unambiguous prefix.

Addressing modes (choose at most one; defaults to `--from 1 --to 30`):
- `--from N --to M` — 1-based entry sequence range
- `--around N --context K` — entry window `[N-K, N+K]` (default `--context 5`)
- `--lines START:END` — 1-based line slice over the deterministically rendered conversation
- `--raw-lines START:END` — 1-based verbatim JSONL lines read directly from the upstream source file on disk (useful when entries were truncated at ingest bounds)

Filtering & output flags:
- `--role ROLE`, `--kind KIND` — filter entries (repeatable)
- `--hide-tools` — omit `tool` entries
- `--hide-reasoning` — omit `reasoning` entries
- `--max-entry-chars N` — cap rendered characters per entry in output
- `--config PATH`, `--db PATH`, `--json`

### `lcm list`
Lists indexed conversations ordered by `updated_at DESC`.

- `--source NAME`, `--workspace DIR`, `--after DATE`, `--before DATE`, `--limit N` (default `25`), `--config PATH`, `--db PATH`, `--json`

### `lcm status`
Reports database size, per-source conversation/entry/file counts, last update timestamps, and any errored files.

- `--config PATH`, `--db PATH`, `--json`

### `lcm doctor`
Verifies config loading, source root readability, lock acquisition, SQLite `PRAGMA integrity_check`, and FTS5 index integrity (`entries_fts`, `conversations_fts`).

- `--config PATH`, `--db PATH`, `--lock PATH`, `--json`

## Usage Log (`~/.lcm/run.log`)

Every `lcm search` and `lcm read` run (including errors) appends one JSON line to `run_log_path` (default `~/.lcm/run.log`):

```json
{"timestamp":"2026-12-07T14:57:00Z","command":"search","duration_ms":14,"ok":true,"cwd":"/home/nimda/Development/aiharn","params":{"raw_args":["acp","--workspace","."],"query":"acp","workspace_raw":".","workspace":"/home/nimda/Development/aiharn","limit":15,"hits_per_conv":3},"outcome":{"hits":4,"effective_fts":"acp"}}
```

Inspect recent usage with `jq`:

```bash
tail -n 20 ~/.lcm/run.log | jq .
```

## Development & Verification

```bash
go vet ./...
go test -race -count=1 ./...
go build ./cmd/lcm
```
