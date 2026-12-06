package cli

import (
	"context"
	"flag"
	"fmt"

	"llm-consolidated-memory/internal/render"
	"llm-consolidated-memory/internal/storage"
)

func (a *App) runStatus(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)

	var configPath, dbPath string
	var asJSON bool

	fs.StringVar(&configPath, "config", "", "path to config.toml")
	fs.StringVar(&dbPath, "db", "", "override SQLite DB path")
	fs.BoolVar(&asJSON, "json", false, "output JSON")

	if _, err := parseFlagsInterspersed(fs, args); err != nil {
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

	report, err := store.StatusReport(ctx)
	if err != nil {
		return err
	}

	if asJSON {
		out, err := render.FormatJSON(report)
		if err != nil {
			return err
		}
		fmt.Fprint(a.Stdout, out)
		return nil
	}

	fmt.Fprint(a.Stdout, render.FormatStatusText(report))
	return nil
}
