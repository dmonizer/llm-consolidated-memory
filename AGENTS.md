# AGENTS.md

## Repository Overview

`llm-consolidated-memory` is a greenfield project for ingesting local LLM conversation transcripts (Codex, Antigravity, and Aiharn) into a SQLite database with full-text search, conversation summaries, and targeted slice/line retrieval.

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

## Current Implementation & Invariants

- **Status**: Greenfield planning stage. No application code, build configuration, or test suite exists yet.
- **Current repository contents**:
  - `AGENTS.md` — engineering rules and living architecture reference.
  - `docs/implementation-plan.md` — detailed implementation plan (proposal; not yet implemented).
- **Established invariants**:
  - Source transcript directories (`~/.codex`, `~/.gemini/antigravity-cli`, `~/.aiharn`) must always be treated as strictly read-only.

## Child `AGENTS.md` Policy

- Add a child `AGENTS.md` inside any non-trivial subsystem directory (for example `internal/storage/AGENTS.md`, `internal/ingest/AGENTS.md`, `internal/query/AGENTS.md`) once that subsystem is implemented.
- Each child `AGENTS.md` must document only that subsystem's implemented responsibilities, invariants, edge cases, and verification commands.

## Proposals (Not Yet Implemented)

- See `docs/implementation-plan.md` for the proposed architecture, SQLite schema, adapter specifications, CLI contract, and phased delivery roadmap.
