# internal/query/AGENTS.md

## Responsibilities
- Orchestrates full-text search filtering/time normalization (`SearchService`) and targeted conversation slicing (`ReadService`).
- Supports four retrieval modes: sequence range (`seq`), anchor window (`around`), deterministic rendered lines (`lines`), and verbatim raw JSONL lines read directly from disk (`raw_lines`).

## Invariants
- Rendered-line slicing delegates line formatting exclusively to `internal/render.FormatEntryLines` so line numbers are deterministic and consistent across commands.
- Raw-line retrieval opens source transcript files strictly read-only and handles arbitrarily long JSONL lines without fixed token buffer limits.
- Every slice reports pagination bounds (`TotalEntries` or `TotalLines`, `HasMore`, `NextFrom`).

## Verification
- `go vet ./internal/query/... && go test -race ./internal/query/...`
