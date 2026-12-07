# Implementation Plan: LLM Consolidated Memory (`lcm`)

> **Status**: Phases 1–3 implemented in Go (`modernc.org/sqlite`, offline native/extractive summaries, config at `~/.llm-consolidated-memory/config.toml`). Phase 4 (optional asynchronous LLM summarizer and benchmarks) remains a proposal. This plan is grounded in inspection of the actual local transcript stores on this machine (`~/.codex`, `~/.gemini/antigravity-cli`, `~/.aiharn`, and `~/.aiharn/acp/agy/antigravity-cli`).

## 1. Goals & Non-Goals

### Goals
- Periodically ingest all new and updated transcripts from **Codex**, **Antigravity**, and **Aiharn** via `crontab` into a single local **SQLite** database.
- Support fast, incremental, crash-safe ingestion that does not re-parse unchanged transcripts or corrupt/duplicate rows when active conversations are still being written.
- Provide **full-text search (FTS5)** returning ranked **conversation anchors** (conversation ID, source, workspace, timestamps, title/summary, and top matching entry anchors with snippets, sequence numbers, and source line numbers).
- Provide **targeted retrieval** of any part of a conversation by entry sequence range, anchor neighborhood (`--around`), rendered line range, or raw JSONL line range.
- Maintain strict read-only access to all upstream transcript stores.

### Non-Goals (Initial Release)
- Replacing or mutating upstream transcript files or databases.
- Vector/semantic embeddings (kept cleanly extensible as a future phase once FTS5 + summaries are proven).
- Background daemon / file-watcher service (cron-driven pull model is simpler, stateless, and explicitly requested).
- Web UI (CLI + `--json` output serves both human terminal use and LLM agent tool calls).

---

## 2. Technology Stack Recommendation

### Recommended: Go (1.26+, pure-Go SQLite via `modernc.org/sqlite`)
- **Why Go**:
  - **Single static binary**: ideal for `crontab` (no virtualenv, `PATH`, `nvm`, or Python version drift).
  - **Throughput on real data**: current local transcript volume is already **~1.7 GB** (~890 MB Codex + ~816 MB Aiharn + ~14 MB Antigravity), including **5.2+ million** streaming delta lines in Aiharn. Go scans and filters this in ~1–2 seconds for a full rebuild and milliseconds for incremental cron ticks.
  - **FTS5 built-in**: `modernc.org/sqlite` includes SQLite with FTS5 enabled and requires no CGO (fast `go test ./...`, trivial cross-builds).
  - **Ecosystem alignment**: matches existing local projects (`aiharn`, etc.) and supports strict clean-code packaging with small interfaces and explicit dependency injection.

### Alternative: Python 3.12 (stdlib `sqlite3`)
- Zero third-party dependencies (`sqlite3` 3.45.1 with FTS5 is installed locally), but initial full scan of ~1.7 GB JSONL takes ~20–35s and cron invocation requires pinning interpreter/script paths.
- Everything below (schema, adapter rules, CLI contract, test strategy) applies identically if Python is preferred; module paths assume Go unless changed before Phase 1.

---

## 3. Observed Source Formats & Ingestion Rules

All source paths are configurable with defaults matching this machine. Every adapter supports **multiple root directories** (for instance, Antigravity transcripts exist under both `~/.gemini/antigravity-cli` and `~/.aiharn/acp/agy/antigravity-cli`).

### 3.1 Codex (`source = "codex"`)
- **Default root**: `~/.codex`
- **Transcript files**: `sessions/YYYY/MM/DD/rollout-<timestamp>-<thread_id>.jsonl` (518 files, ~890 MB observed).
- **Companion metadata (read-only)**:
  - `session_index.jsonl`: JSONL mapping `id` -> `thread_name`, `updated_at`.
  - `state_5.sqlite` (`threads` table, opened read-only via `file:...?mode=ro` with `busy_timeout`): provides `title`, `first_user_message`, `preview`, `cwd`, `archived`, `git_branch`, `git_origin_url`, `model`, `created_at`, `updated_at`, `attached_thread_parent_id`.
  - Metadata lookup must degrade gracefully if either file is missing or temporarily locked.
- **Line-level parsing rules**:
  - `session_meta`: captures `id`, `parent_thread_id`, `cwd`, `timestamp`, `source` (including subagent attribution such as `guardian`), `originator`, `git`.
  - `turn_context`: captures `cwd`, `model` updates.
  - `response_item` (authoritative across both legacy `history_mode='legacy'` and newer `'paginated'` rollouts):
    - `payload.type == "message"`:
      - `role == "user"`: extract text parts (`input_text`, `text`). Detect and separate injected `<environment_context>` / `<INSTRUCTIONS>` boilerplate blocks (`kind = "system_context"`, `searchable = 0`) from actual user utterances (`kind = "message"`, `searchable = 1`).
      - `role == "assistant"`: extract text parts (`output_text`, `text`) -> `role = "assistant", kind = "message", searchable = 1`.
      - `role == "developer"`: store with `role = "system", kind = "system_prompt", searchable = 0` (excluded from FTS so system prompts do not flood every search, while still addressable if requested).
    - `payload.type == "reasoning"`: extract `summary` text only (`role = "reasoning", kind = "reasoning"`); ignore opaque `encrypted_content`.
    - `payload.type == "function_call"` / `"custom_tool_call"`: `role = "tool", kind = "tool_call"`, capturing `tool_name`, `call_id`, and `arguments`/`input`.
    - `payload.type == "function_call_output"` / `"custom_tool_call_output"`: `role = "tool", kind = "tool_result"`, capturing `call_id` and `output`.
  - **Skipped records** (prevents duplication and bloat): `event_msg` (`user_message`, `agent_message`, `item_completed`, `token_count`, `task_started`, `task_complete`, `thread_settings_applied`, `turn_aborted`), `world_state`, `token_usage_record`, `response_item:additional_tools`, `response_item:configuration_update`.
- **Canonical conversation ID**: `codex:<thread_id>` (extracted from `session_meta.payload.id`, falling back to UUID suffix of filename).

### 3.2 Antigravity (`source = "antigravity"`)
- **Default roots**:
  - `~/.gemini/antigravity-cli` (`root_label = "cli"`)
  - `~/.aiharn/acp/agy/antigravity-cli` (`root_label = "aiharn-acp"`, enabled if present)
- **Transcript files**: `<root>/brain/<conversation_id>/.system_generated/logs/transcript_full.jsonl`, falling back to `transcript.jsonl` if `_full` is absent (26 files / ~13.6 MB in primary root + 2 in ACP root observed).
- **Companion metadata (read-only)**:
  - `<root>/conversation_summaries.db` (`conversation_summaries` table): `conversation_id`, `title`, `preview`, `workspace_uris` (JSON array of `file://` URIs normalized to filesystem paths), `parent_conversation_id`, `nesting_depth`, `last_modified_time`.
- **Line-level parsing rules**:
  - `USER_INPUT`: extract text inside `<USER_REQUEST>...</USER_REQUEST>` when present (falling back to full `content`), stripping `<ADDITIONAL_METADATA>` boilerplate from the indexed text -> `role = "user", kind = "message", searchable = 1`.
  - `PLANNER_RESPONSE`: one JSONL line may emit up to three ordered entries sharing the same `source_line` and `source_byte_offset`:
    1. `thinking` (when non-empty) -> `role = "reasoning", kind = "reasoning", searchable = 1`.
    2. `content` (when non-empty) -> `role = "assistant", kind = "message", searchable = 1`.
    3. each item in `tool_calls` -> `role = "tool", kind = "tool_call", tool_name = call.name`, serialized compact `args`.
  - `GENERIC`: tool execution output -> `role = "tool", kind = "tool_result", searchable = 1`.
  - `CHECKPOINT`: compaction summary -> `role = "system", kind = "checkpoint", searchable = 1` (high-value summary signal).
  - `SYSTEM_MESSAGE`: system notifications -> `role = "system", kind = "system_message", searchable = 0` (kept retrievable, excluded from default FTS noise).
- **Canonical conversation ID**: `antigravity:<conversation_id>`.

### 3.3 Aiharn (`source = "aiharn"`)
- **Default root**: `~/.aiharn`
- **Transcript files**: `transcripts/*.jsonl` (141 files, ~816 MB observed).
- **Critical fast-path filter**:
  - Across existing files, **98.8% of lines** are streaming token deltas (`reasoning_delta`: 4.73M lines, `text_delta`: 511k lines).
  - Before full JSON unmarshaling, check raw line bytes for `"type":"reasoning_delta"` or `"type":"text_delta"` (accounting for optional whitespace) and skip immediately while still advancing line count and byte offset accurately.
  - Because Aiharn always emits a consolidated `reasoning` and `assistant` record once a turn finishes, skipping deltas eliminates >98% of CPU and storage work with zero loss of completed content.
- **Line-level parsing rules**:
  - `session`: captures `session_id`, `session_name`, `agent`, `model`, `channel`, `started_at`. (Some files lack a `session` line; fall back to filename timestamp stem.)
  - `user`: `role = "user", kind = "message", searchable = 1`, capturing `agent_id`, `time`, `content`.
  - `assistant`: `role = "assistant", kind = "message", searchable = 1`, capturing `agent_id`, `time`, `content`.
  - `reasoning`: `role = "reasoning", kind = "reasoning", searchable = 1`, capturing `agent_id`, `time`, `content`.
  - `tool_call`: `role = "tool", kind = "tool_call", tool_name = name, call_id`, compact JSON `arguments`.
  - `tool_output_full` vs `tool_result`:
    - Aiharn typically emits both for the same `call_id`.
    - Ingest `tool_output_full` when seen and track seen `call_id`s per conversation (via lightweight query or in-memory set for the session) so duplicate `tool_result` for the same `call_id` is skipped; if a `tool_result` arrives with no preceding `tool_output_full`, ingest it.
  - `task_queued`: subagent task delegation prompt -> `role = "user", kind = "task", agent_id, searchable = 1`.
  - `external_session`: captures link to ACP child conversation (`content` = external session ID, `name` = workspace path) and populates conversation `workspace` when empty; stored as `role = "system", kind = "meta", searchable = 0`.
  - `context_checkpoint`: `role = "system", kind = "checkpoint", searchable = 1`.
  - Skipped lifecycle events: `state`, `tool_limit`, `timeout`.
- **Canonical conversation ID**: `aiharn:<filename_stem>` (note: `session_id` in Aiharn is often `"default"` across many files, so the UTC timestamp filename stem is the true unique identifier per transcript file).

---

## 4. Database Schema & Indexing Design

Default DB path: `~/.local/share/llm-consolidated-memory/memory.sqlite` (overridable via `LCM_DB_PATH` or config file).

### SQLite Pragmas (applied on every connection)
```sql
PRAGMA journal_mode = WAL;
PRAGMA synchronous = NORMAL;
PRAGMA foreign_keys = ON;
PRAGMA busy_timeout = 5000;
PRAGMA temp_store = MEMORY;
```

### Tables

#### `schema_migrations`
```sql
CREATE TABLE schema_migrations (
    version INTEGER PRIMARY KEY,
    applied_at TEXT NOT NULL
);
```

#### `ingested_files`
Tracks file-level incremental cursors for fast no-op checks and byte-offset resumption.
```sql
CREATE TABLE ingested_files (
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

CREATE INDEX idx_ingested_files_conversation ON ingested_files(conversation_id);
```

#### `conversations`
One row per logical conversation, holding search-anchor metadata and summaries.
```sql
CREATE TABLE conversations (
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

CREATE INDEX idx_conversations_source_updated ON conversations(source, updated_at DESC);
CREATE INDEX idx_conversations_workspace ON conversations(workspace);
CREATE INDEX idx_conversations_updated ON conversations(updated_at DESC);
```

#### `entries`
Normalized conversation entries with dual addressing: dense `seq` (within conversation) and exact `(source_line, source_byte_offset)` in the raw JSONL transcript.
```sql
CREATE TABLE entries (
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

CREATE INDEX idx_entries_conv_seq ON entries(conversation_id, seq);
CREATE INDEX idx_entries_conv_line ON entries(conversation_id, source_line);
CREATE INDEX idx_entries_conv_call ON entries(conversation_id, call_id) WHERE call_id != '';
```

**Storage & Truncation Invariant**:
- Tool outputs and gigantic payloads stored in `entries.text` are bounded to a configurable max (default **32 KiB** for `tool_result` / `tool_call`, **128 KiB** for `message` / `reasoning` / `checkpoint`), setting `truncated = 1` when clipped.
- Because `source_line` and `source_byte_offset` are always persisted, `lcm read --raw-lines` can still retrieve the verbatim, untruncated JSONL record directly from the source file on disk when needed.
- This prevents multi-megabyte log dumps or base64 blobs from bloating the SQLite DB and FTS index.

#### Full-Text Search Virtual Tables (`FTS5`)

1. **`entries_fts`** (external-content FTS5 backed by `entries`, synced via SQL triggers so text is never stored twice):
```sql
CREATE VIRTUAL TABLE entries_fts USING fts5(
    text,
    tool_name,
    content='entries',
    content_rowid='id',
    tokenize='unicode61 remove_diacritics 2'
);

CREATE TRIGGER entries_fts_insert AFTER INSERT ON entries WHEN NEW.searchable = 1 BEGIN
    INSERT INTO entries_fts(rowid, text, tool_name)
    VALUES (NEW.id, NEW.text, NEW.tool_name);
END;

CREATE TRIGGER entries_fts_delete AFTER DELETE ON entries WHEN OLD.searchable = 1 BEGIN
    INSERT INTO entries_fts(entries_fts, rowid, text, tool_name)
    VALUES ('delete', OLD.id, OLD.text, OLD.tool_name);
END;

CREATE TRIGGER entries_fts_update AFTER UPDATE ON entries BEGIN
    INSERT INTO entries_fts(entries_fts, rowid, text, tool_name)
    SELECT 'delete', OLD.id, OLD.text, OLD.tool_name WHERE OLD.searchable = 1;
    INSERT INTO entries_fts(rowid, text, tool_name)
    SELECT NEW.id, NEW.text, NEW.tool_name WHERE NEW.searchable = 1;
END;
```

2. **`conversations_fts`** (external-content FTS5 backed by `conversations` via `rowid`, enabling fast matches on titles, summaries, and workspaces):
```sql
CREATE VIRTUAL TABLE conversations_fts USING fts5(
    title,
    summary,
    workspace,
    content='conversations',
    content_rowid='rowid',
    tokenize='unicode61 remove_diacritics 2'
);
```
Synced via matching `AFTER INSERT / DELETE / UPDATE` triggers on `conversations`.

---

## 5. Incremental Ingestion & Crontab Safety

### Execution Flow (`lcm ingest`)
1. **Acquire advisory lock**: non-blocking `flock` on `<db_dir>/ingest.lock`. If another ingest run is already active, log a notice and exit `0` cleanly (preventing overlapping cron failures or lock storms).
2. **Load companion metadata snapshots** (read-only):
   - Codex `session_index.jsonl` + `state_5.sqlite` threads map.
   - Antigravity `conversation_summaries.db` summaries map per configured root.
3. **Discover candidate files** across all enabled adapters and roots.
4. **Per-file incremental decision**:
   - Stat file (`inode`, `device`, `size`, `mtime_ns`).
   - Look up `ingested_files` by `file_path`.
   - **Unchanged** (`inode`, `device`, `file_size`, `mtime_ns` all equal and `status == 'ok'`):
     - Skip file I/O entirely. Still refresh conversation `title`/`workspace` if upstream companion metadata updated (cheap in-memory diff).
   - **Appended** (`inode` & `device` match and `file_size > byte_offset`):
     - Seek directly to `byte_offset`.
     - Read complete newline-terminated lines only (if the final line lacks `\n` because an active agent is mid-write, stop before that line so `byte_offset` stays at the last complete line boundary!).
     - Continue numbering at `last_line_no + 1` and `last_seq + 1`.
   - **Replaced / Truncated / Re-ingest (`--full`)** (`inode`/`device` changed or `file_size < byte_offset`):
     - Within one transaction, delete existing `entries` for that conversation/file and re-parse from byte `0`.
5. **Atomic per-file transaction**:
   - Insert new `entries`, upsert `conversations` (counts, timestamps, title, extractive summary), and update `ingested_files` in a single SQLite transaction.
   - A malformed JSON line in one file is counted/logged without aborting the entire cron run; unparseable lines are skipped and recorded in run metrics so one corrupt line never blocks subsequent transcripts.
6. **Cron hygiene**:
   - Quiet on stdout/stderr on normal runs when invoked with `--quiet` (recommended for crontab), or emit a single structured summary line; non-zero exit code only on fatal DB/lock/config errors.
   - Example crontab entry (every 5 minutes):
     ```cron
     */5 * * * * /usr/local/bin/lcm ingest --quiet
     ```

---

## 6. Summaries Strategy

Conversation summaries make search anchors immediately scannable without opening full transcripts.

### Tier 1: Native Source Metadata (Always On)
- **Codex**: prefer `session_index.jsonl` `thread_name` as `title`, falling back to `state_5.sqlite` `threads.title` / `first_user_message`.
- **Antigravity**: use `conversation_summaries.db` `title` and `preview`.
- **Aiharn**: use `session.session_name` when distinct from `"Default"`.

### Tier 2: Deterministic Extractive Summary (Always On, Zero External Calls)
Computed inline whenever a conversation is created or receives new entries (unless already upgraded to an up-to-date `llm` summary):
- First cleaned user request (trimmed to ~160 chars).
- Latest checkpoint or final assistant conclusion (trimmed to ~180 chars) when distinct from the prompt.
- Compact context tag: workspace basename + turn count (e.g., `[llm-consolidated-memory | 12 user turns]`).
- Authoritative single builder in `internal/ingest/summary.go` so summary format is consistent across all three sources.

### Tier 3: Optional Asynchronous LLM Summarizer (Phase 4 / Opt-In)
- Separate subcommand `lcm summarize [--limit N] [--min-new-entries K]` so ingestion stays 100% local, fast, and deterministic.
- Targets conversations where `summary_source != 'llm'` or `(entry_count - summarized_through_seq) >= K`.
- Calls a configurable command or OpenAI-compatible HTTP endpoint (configurable via config file / env vars) with a condensed transcript excerpt (first user prompt + checkpoints + sampled user/assistant turns).
- Updates `summary`, sets `summary_source = 'llm'`, and records `summarized_through_seq = entry_count`.

---

## 7. Search & Conversation Retrieval Design

### 7.1 Full-Text Search (`lcm search`)
- **Query handling**:
  - Accepts standard FTS5 syntax (phrases `"exact phrase"`, boolean `AND`/`OR`/`NOT`, prefix `migrat*`) AND safely escapes plain user queries when `--literal` is passed or when raw punctuation would otherwise trigger an FTS5 syntax error (automatic fallback to quoted token query with a note in metadata).
- **Ranking & Grouping**:
  - Searches both `entries_fts` (BM25 weighted: `text = 1.0, tool_name = 0.5`) and `conversations_fts` (BM25 weighted: `title = 3.0, summary = 2.0, workspace = 1.5`).
  - Default search filters out `system_prompt` / `system_message` (`searchable = 1`) and optionally down-weights `tool_result` relative to `user` / `assistant` / `checkpoint` messages so conversational matches surface first.
  - Filters supported:
    - `--source codex|antigravity|aiharn` (repeatable)
    - `--workspace <substring-or-path>`
    - `--role user|assistant|tool|reasoning|system` (repeatable)
    - `--kind message|reasoning|tool_call|tool_result|checkpoint|task` (repeatable)
    - `--after <YYYY-MM-DD|RFC3339>` / `--before <YYYY-MM-DD|RFC3339>`
    - `--no-tools` / `--no-reasoning` (convenience flags for high-signal search)
    - `--limit <N>` (conversations returned, default `15`)
    - `--hits-per-conv <N>` (matching anchors per conversation, default `3`)
    - `--json` (machine-readable output for scripts & agents)
- **Anchor Output Shape** (per matched conversation):
  - `conversation_id`, `source`, `title`, `summary`, `workspace`, `started_at`, `updated_at`, `entry_count`, `score`
  - `anchors`: array of `{ seq, source_line, timestamp, role, kind, tool_name, snippet }`
  - Suggested read command hint in human text mode (e.g., `lcm read codex:01a24a8f-... --around 42 --context 5`).

### 7.2 Targeted Conversation Reading (`lcm read`)
Supports four clean addressing modes on `<conversation_id>` (also accepts unique native ID prefix if unambiguous):
1. **Sequence range** (default): `--from <seq> --to <seq>` (defaults to `--from 1 --to 30`).
2. **Anchor window**: `--around <seq> --context <N>` (e.g., `--around 42 --context 5` returns `seq 37..47`).
3. **Rendered line range**: `--lines <start>:<end>` — renders the filtered conversation deterministically with 1-based line numbers and slices exact lines `[start, end]`, returning total line count and next slice bounds.
4. **Raw transcript line range**: `--raw-lines <start>:<end>` — reads exact 1-based lines directly from `conversations.source_path` on disk (useful when full untruncated JSONL or raw tool payloads are needed).

Additional `read` options:
- `--role ...`, `--kind ...`, `--no-tools`, `--no-reasoning`
- `--max-entry-chars <N>` (caps rendered length per entry in terminal output without mutating DB)
- `--json`

### 7.3 Supporting Commands
- `lcm list [--source ...] [--workspace ...] [--after ...] [--limit N] [--json]`
- `lcm status [--json]` — counts by source, DB size, last ingest timestamps, any errored files.
- `lcm doctor` — validates config, source directory readability, `PRAGMA integrity_check`, and `entries_fts` / `conversations_fts` integrity checks.

---

## 8. Module Architecture

Designed to uphold all `AGENTS.md` principles: cohesive packages, explicit dependencies, small interfaces, single authoritative rule implementations, separation of rendering/domain/storage/orchestration, no comments, and no files over ~500 lines.

```text
llm-consolidated-memory/
├── AGENTS.md
├── docs/
│   └── implementation-plan.md
├── go.mod
├── go.sum
├── cmd/
│   └── lcm/
│       └── main.go
└── internal/
    ├── config/
    │   ├── config.go            # Config structs, defaults, env/TOML loading
    │   └── config_test.go
    ├── domain/
    │   ├── types.go             # Conversation, Entry, Anchor, SearchQuery, SearchHit, ReadRequest, ReadSlice
    │   ├── normalize.go         # Authoritative text cleanup, truncation, workspace URI normalization
    │   └── normalize_test.go
    ├── lock/
    │   ├── flock.go             # Non-blocking advisory lock for crontab safety
    │   └── flock_test.go
    ├── storage/
    │   ├── AGENTS.md
    │   ├── db.go                # Connection setup, WAL pragmas, schema migrations
    │   ├── migrations.go        # Versioned DDL + FTS5 triggers
    │   ├── files.go             # FileStateStore (ingested_files CRUD)
    │   ├── conversations.go     # ConversationStore (upsert, lookup, prefix resolution, list, stats)
    │   ├── entries.go           # EntryStore (batch insert, slice by seq, call_id lookup)
    │   ├── search.go            # FTS5 search, BM25 ranking, query sanitization, grouping
    │   └── storage_test.go
    ├── ingest/
    │   ├── AGENTS.md
    │   ├── adapter.go           # SourceAdapter interface, DiscoveredFile, ParsedChunk, ConversationMeta
    │   ├── reader.go            # Shared newline-safe byte-offset JSONL line scanner
    │   ├── summary.go           # Authoritative extractive summary generator
    │   ├── orchestrator.go      # Incremental sync loop, atomic per-file transactions, metrics
    │   ├── orchestrator_test.go
    │   ├── codex/
    │   │   ├── discover.go      # Session file discovery
    │   │   ├── metadata.go      # Read-only session_index.jsonl + state_5.sqlite reader
    │   │   ├── parser.go        # Codex rollout JSONL -> domain.Entry
    │   │   └── parser_test.go
    │   ├── antigravity/
    │   │   ├── discover.go      # Brain transcript_full.jsonl / transcript.jsonl discovery across roots
    │   │   ├── metadata.go      # Read-only conversation_summaries.db reader
    │   │   ├── parser.go        # Antigravity JSONL -> domain.Entry
    │   │   └── parser_test.go
    │   └── aiharn/
    │       ├── discover.go      # ~/.aiharn/transcripts/*.jsonl discovery
    │       ├── parser.go        # Fast-skip delta filter, tool_output dedup, event parsing
    │       └── parser_test.go
    ├── query/
    │   ├── AGENTS.md
    │   ├── search.go            # Orchestrates search query validation & result assembly
    │   ├── reader.go            # Orchestrates seq / around / rendered-lines / raw-lines retrieval
    │   ├── rawfile.go           # Safe raw JSONL line-range reader from disk
    │   └── query_test.go
    ├── render/
    │   ├── search.go            # Human-readable search anchor formatting
    │   ├── conversation.go      # Deterministic line-numbered conversation rendering
    │   ├── json.go              # Structured JSON output formatting
    │   └── render_test.go
    └── cli/
        ├── app.go               # Dependency wiring & subcommand dispatch
        ├── ingest.go
        ├── search.go
        ├── read.go
        ├── list.go
        ├── status.go
        ├── doctor.go
        └── cli_test.go
```

### Key Interface Boundaries
- `ingest.SourceAdapter`:
  - `Name() domain.Source`
  - `LoadMetadata(ctx) (MetadataIndex, error)`
  - `Discover(ctx) ([]DiscoveredFile, error)`
  - `ParseLines(ctx, file, startOffset, startLine, startSeq, existingCallIDs) (ParseResult, error)`
- `storage.Store` split into focused small interfaces consumed by callers (`IngestStore`, `SearchStore`, `ReadStore`, `StatusStore`) so each package depends only on the exact methods it calls.
- `render` has zero imports of `storage` or `ingest`; it transforms `domain` structs into formatted text/JSON only.

---

## 9. Configuration

Default config path: `~/.llm-consolidated-memory/config.toml` (optional — tool runs out of the box with sensible defaults; overridable via `--config` or `LCM_CONFIG`). All paths (`db_path`, `lock_path`, `run_log_path`, and every source's `roots`) are configurable and support `~` expansion.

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

---

## 10. Phased Delivery Roadmap

Each phase ends with green tests across the entire test suite, updated `AGENTS.md` files, and small meaningful commits.

### Phase 1: Foundation, Storage & Locking
- Initialize git repository and Go module (`go.mod` with `modernc.org/sqlite` + minimal TOML parser).
- Implement `internal/config`, `internal/domain`, `internal/lock`, and `internal/storage` (WAL pragmas, schema migrations, FTS5 tables & triggers, file cursor store, conversation & entry stores).
- Unit & integration tests covering:
  - Migration idempotency & FTS5 trigger consistency on insert/update/delete.
  - Non-blocking lock contention behavior.
  - Text normalization and truncation invariants.

### Phase 2: Incremental Ingest Orchestrator & All Three Adapters
- Implement `internal/ingest/reader.go` (byte-offset scanner that never consumes incomplete trailing lines) and `internal/ingest/summary.go` (extractive summaries).
- Implement `internal/ingest/orchestrator.go` with atomic per-file transactions and unchanged/append/replace handling.
- Implement adapters one by one (separate commits per adapter) with realistic sanitized JSONL & SQLite fixtures:
  1. **Codex adapter**: legacy + paginated rollouts, `developer` boilerplate filtering, `<environment_context>` separation, `session_index.jsonl` + `state_5.sqlite` metadata.
  2. **Antigravity adapter**: `transcript_full.jsonl` preference + fallback, multi-entry `PLANNER_RESPONSE` expansion, `<USER_REQUEST>` extraction, `conversation_summaries.db` metadata, multi-root support.
  3. **Aiharn adapter**: byte-level fast-skip of `reasoning_delta`/`text_delta`, `tool_output_full`/`tool_result` deduplication by `call_id`, `external_session` workspace capture, headerless transcript fallback.
- Integration tests verifying:
  - First ingest -> no-op second ingest -> append new complete line -> ignore partial trailing line -> complete line on next run -> truncated/replaced file triggers clean re-ingest without duplicate entries or stale FTS hits.

### Phase 3: Search, Slicing, Rendering & CLI
- Implement `internal/storage/search.go` and `internal/query` (`search`, `read` with `--from`/`--to`, `--around`/`--context`, `--lines`, `--raw-lines`).
- Implement `internal/render` (human-readable terminal views + `--json`).
- Implement `internal/cli` + `cmd/lcm/main.go` (`ingest`, `search`, `read`, `list`, `status`, `doctor`).
- End-to-end CLI integration tests exercising full workflow: ingest fixture transcripts -> search -> inspect anchor -> fetch slice by `seq`, `--around`, `--lines`, and `--raw-lines`.
- Smoke test against real local directories using a temporary DB path (read-only against real sources) to verify performance, DB size, and search quality on all ~685 real conversations.

### Phase 4: Crontab Packaging & Optional LLM Summarizer
- Document installation (`go install` / build to `~/.local/bin/lcm`) and crontab setup (`docs/crontab.md` or `README.md`).
- Optionally add `lcm summarize` backed by a configurable external command or OpenAI-compatible HTTP endpoint for higher-level 2–3 sentence summaries, keeping `ingest` strictly offline and deterministic.
- Add performance regression benchmarks (`go test -bench ./...`) on synthetic large Aiharn delta streams.

---

## 11. Verification & Test Strategy

- **Unit tests**: every package has focused `*_test.go` tests (table-driven for parsers, normalization, FTS query escaping, line slicing).
- **Fixture-based adapter tests**: anonymized synthetic JSONL and SQLite fixtures modeling every observed event variant across Codex (legacy & paginated), Antigravity (`transcript_full` & `transcript`), and Aiharn (millions-of-deltas pattern, tool output dedup, `external_session`).
- **Crash & concurrency tests**:
  - Half-written JSONL line at EOF (no trailing `\n`).
  - File rotation / truncation / inode swap.
  - Concurrent `ingest` lock contention and concurrent `search` during active `ingest` under WAL mode.
- **Full-suite gate**: `go vet ./... && go test -race ./...` must pass cleanly before every commit.
- **Real-data dry verification**: run `lcm ingest --db /tmp/lcm-verify.sqlite` against real local transcripts, verify `lcm doctor` passes, measure ingestion duration and DB footprint, and test representative searches and reads.

---

## 12. Confirmed Decisions

1. **Implementation language**: **Go** (`modernc.org/sqlite`, single static binary).
2. **Antigravity ACP root**: Enabled by default alongside `~/.gemini/antigravity-cli`, with all paths configurable via `~/.llm-consolidated-memory/config.toml`.
3. **Summaries**: Offline native metadata + deterministic extractive summaries for Phases 1–3; optional LLM summarizer deferred to Phase 4.
4. **Default DB location**: `~/.local/share/llm-consolidated-memory/memory.sqlite` (configurable via config file, `LCM_DB_PATH`, or `--db`).
