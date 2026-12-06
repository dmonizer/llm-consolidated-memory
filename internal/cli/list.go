package cli

import (
	"context"
	"flag"
	"fmt"

	"llm-consolidated-memory/internal/domain"
	"llm-consolidated-memory/internal/query"
	"llm-consolidated-memory/internal/render"
	"llm-consolidated-memory/internal/storage"
)

func (a *App) runList(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)

	var configPath, dbPath, workspace, after, before string
	var sourcesFlag multiStringFlag
	var limit int
	var asJSON bool

	fs.StringVar(&configPath, "config", "", "path to config.toml")
	fs.StringVar(&dbPath, "db", "", "override SQLite DB path")
	fs.Var(&sourcesFlag, "source", "filter source (codex, antigravity, aiharn)")
	fs.StringVar(&workspace, "workspace", "", "limit list to workspace directory or name")
	fs.StringVar(&after, "after", "", "filter updated on/after YYYY-MM-DD or RFC3339")
	fs.StringVar(&before, "before", "", "filter updated on/before YYYY-MM-DD or RFC3339")
	fs.IntVar(&limit, "limit", 25, "maximum conversations to list")
	fs.BoolVar(&asJSON, "json", false, "output JSON")

	if _, err := parseFlagsInterspersed(fs, args); err != nil {
		return err
	}

	sources, err := parseSources(sourcesFlag.values)
	if err != nil {
		return err
	}

	resolvedWorkspace, err := a.resolveWorkspaceFilter(workspace)
	if err != nil {
		return err
	}

	cfg, err := a.loadConfig(configPath, dbPath, "")
	if err != nil {
		return err
	}

	store, err := storage.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer store.Close()

	svc := query.NewSearchService(store)
	conversations, err := svc.List(ctx, domain.ListFilter{
		Sources:   sources,
		Workspace: resolvedWorkspace,
		After:     after,
		Before:    before,
		Limit:     limit,
	})
	if err != nil {
		return err
	}

	if asJSON {
		out, err := render.FormatJSON(conversations)
		if err != nil {
			return err
		}
		fmt.Fprint(a.Stdout, out)
		return nil
	}

	fmt.Fprint(a.Stdout, render.FormatListText(conversations))
	return nil
}
