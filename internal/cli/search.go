package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"
	"time"

	"llm-consolidated-memory/internal/domain"
	"llm-consolidated-memory/internal/query"
	"llm-consolidated-memory/internal/render"
	"llm-consolidated-memory/internal/storage"
)

type searchLogParams struct {
	RawArgs          []string `json:"raw_args,omitempty"`
	Query            string   `json:"query,omitempty"`
	Literal          bool     `json:"literal,omitempty"`
	Sources          []string `json:"sources,omitempty"`
	WorkspaceRaw     string   `json:"workspace_raw,omitempty"`
	Workspace        string   `json:"workspace,omitempty"`
	Roles            []string `json:"roles,omitempty"`
	Kinds            []string `json:"kinds,omitempty"`
	After            string   `json:"after,omitempty"`
	Before           string   `json:"before,omitempty"`
	IncludeTools     bool     `json:"include_tools,omitempty"`
	IncludeReasoning bool     `json:"include_reasoning,omitempty"`
	FirstTime        bool     `json:"first_time,omitempty"`
	Limit            int      `json:"limit,omitempty"`
	HitsPerConv      int      `json:"hits_per_conv,omitempty"`
	JSON             bool     `json:"json,omitempty"`
}

type searchLogOutcome struct {
	Hits         int    `json:"hits"`
	EffectiveFTS string `json:"effective_fts,omitempty"`
	FallbackUsed bool   `json:"fallback_used,omitempty"`
}

func (a *App) runSearch(ctx context.Context, args []string) (retErr error) {
	started := time.Now()
	fs := flag.NewFlagSet("search", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)

	var configPath, dbPath, workspace, after, before string
	var sourcesFlag, rolesFlag, kindsFlag multiStringFlag
	var literal, includeTools, includeReasoning, firstTime, asJSON bool
	var limit, hitsPerConv int

	fs.StringVar(&configPath, "config", "", "path to config.toml")
	fs.StringVar(&dbPath, "db", "", "override SQLite DB path")
	fs.Var(&sourcesFlag, "source", "filter source (codex, antigravity, aiharn)")
	fs.StringVar(&workspace, "workspace", "", "limit search to workspace directory or name")
	fs.Var(&rolesFlag, "role", "filter role (user, assistant, tool, reasoning, system)")
	fs.Var(&kindsFlag, "kind", "filter kind (message, reasoning, tool_call, tool_result, checkpoint, task)")
	fs.StringVar(&after, "after", "", "filter conversations updated on/after YYYY-MM-DD or RFC3339")
	fs.StringVar(&before, "before", "", "filter conversations updated on/before YYYY-MM-DD or RFC3339")
	fs.BoolVar(&literal, "literal", false, "treat query as literal words instead of FTS5 syntax")
	fs.BoolVar(&includeTools, "include-tools", false, "include tool calls and tool outputs in search")
	fs.BoolVar(&includeReasoning, "include-reasoning", false, "include reasoning entries in search")
	fs.BoolVar(&firstTime, "first-time", false, "print suggested lcm read command for each result")
	fs.IntVar(&limit, "limit", 15, "maximum matching conversations to return")
	fs.IntVar(&hitsPerConv, "hits-per-conv", 3, "maximum matching entry anchors per conversation")
	fs.BoolVar(&asJSON, "json", false, "output JSON")

	params := searchLogParams{RawArgs: args}
	var outcome *searchLogOutcome
	var resolvedLogPath string

	defer func() {
		if resolvedLogPath == "" {
			resolvedLogPath = a.fallbackRunLogPath(configPath, dbPath)
		}
		a.writeRunLog(resolvedLogPath, "search", started, params, outcome, retErr)
	}()

	posArgs, err := parseFlagsInterspersed(fs, args)
	if err != nil {
		return err
	}
	queryText := strings.TrimSpace(strings.Join(posArgs, " "))
	params = searchLogParams{
		RawArgs:          args,
		Query:            queryText,
		Literal:          literal,
		Sources:          sourcesFlag.values,
		WorkspaceRaw:     workspace,
		Roles:            rolesFlag.values,
		Kinds:            kindsFlag.values,
		After:            after,
		Before:           before,
		IncludeTools:     includeTools,
		IncludeReasoning: includeReasoning,
		FirstTime:        firstTime,
		Limit:            limit,
		HitsPerConv:      hitsPerConv,
		JSON:             asJSON,
	}
	if queryText == "" {
		return errors.New("search requires a non-empty query")
	}

	sources, err := parseSources(sourcesFlag.values)
	if err != nil {
		return err
	}
	roles, err := parseRoles(rolesFlag.values)
	if err != nil {
		return err
	}
	kinds, err := parseKinds(kindsFlag.values)
	if err != nil {
		return err
	}

	resolvedWorkspace, err := a.resolveWorkspaceFilter(workspace)
	if err != nil {
		return err
	}
	params.Workspace = resolvedWorkspace

	cfg, err := a.loadConfig(configPath, dbPath, "")
	if err != nil {
		return err
	}
	resolvedLogPath = cfg.RunLogPath

	store, err := storage.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer store.Close()

	svc := query.NewSearchService(store)
	result, err := svc.Search(ctx, domain.SearchQuery{
		Query:            queryText,
		Literal:          literal,
		Sources:          sources,
		Workspace:        resolvedWorkspace,
		Roles:            roles,
		Kinds:            kinds,
		After:            after,
		Before:           before,
		IncludeTools:     includeTools,
		IncludeReasoning: includeReasoning,
		Limit:            limit,
		HitsPerConv:      hitsPerConv,
	})
	if err != nil {
		return err
	}

	outcome = &searchLogOutcome{
		Hits:         result.TotalReturned,
		EffectiveFTS: result.EffectiveFTS,
		FallbackUsed: result.FallbackUsed,
	}

	if asJSON {
		out, err := render.FormatJSON(result)
		if err != nil {
			return err
		}
		fmt.Fprint(a.Stdout, out)
		return nil
	}

	fmt.Fprint(a.Stdout, render.FormatSearchText(result, render.SearchFormatOptions{
		ShowReadCommand: firstTime,
	}))
	return nil
}
