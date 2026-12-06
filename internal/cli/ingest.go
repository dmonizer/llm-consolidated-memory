package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"llm-consolidated-memory/internal/config"
	"llm-consolidated-memory/internal/ingest"
	"llm-consolidated-memory/internal/ingest/aiharn"
	"llm-consolidated-memory/internal/ingest/antigravity"
	"llm-consolidated-memory/internal/ingest/codex"
	"llm-consolidated-memory/internal/lock"
	"llm-consolidated-memory/internal/render"
	"llm-consolidated-memory/internal/storage"
)

type lockedIngestJSON struct {
	SkippedLocked bool   `json:"skipped_locked"`
	Message       string `json:"message"`
}

func (a *App) runIngest(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("ingest", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)

	var configPath, dbPath, lockPath string
	var sourcesFlag multiStringFlag
	var full, dryRun, quiet, asJSON bool

	fs.StringVar(&configPath, "config", "", "path to config.toml")
	fs.StringVar(&dbPath, "db", "", "override SQLite DB path")
	fs.StringVar(&lockPath, "lock", "", "override ingest lock path")
	fs.Var(&sourcesFlag, "source", "filter source (codex, antigravity, aiharn)")
	fs.BoolVar(&full, "full", false, "re-ingest all discovered transcripts from byte 0")
	fs.BoolVar(&dryRun, "dry-run", false, "scan and parse without writing to SQLite")
	fs.BoolVar(&quiet, "quiet", false, "suppress non-error output for crontab")
	fs.BoolVar(&asJSON, "json", false, "output JSON report")

	if _, err := parseFlagsInterspersed(fs, args); err != nil {
		return err
	}

	selectedSources, err := parseSources(sourcesFlag.values)
	if err != nil {
		return err
	}

	cfg, err := a.loadConfig(configPath, dbPath, lockPath)
	if err != nil {
		return err
	}

	if !dryRun {
		fileLock, lockErr := lock.TryAcquire(cfg.LockPath)
		if errors.Is(lockErr, lock.ErrLocked) {
			if asJSON {
				out, jerr := render.FormatJSON(lockedIngestJSON{
					SkippedLocked: true,
					Message:       lockErr.Error(),
				})
				if jerr != nil {
					return jerr
				}
				fmt.Fprint(a.Stdout, out)
			} else if !quiet {
				fmt.Fprintln(a.Stdout, "ingest skipped: another ingest run holds the lock")
			}
			return nil
		}
		if lockErr != nil {
			return lockErr
		}
		defer func() {
			_ = fileLock.Release()
		}()
	}

	store, err := storage.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer store.Close()

	adapters := buildAdapters(cfg)
	orch := ingest.NewOrchestrator(store, adapters, ingest.TextLimits{
		MaxToolBytes:    cfg.MaxToolTextBytes,
		MaxMessageBytes: cfg.MaxMessageTextBytes,
	})

	report, err := orch.Run(ctx, ingest.RunOptions{
		Sources: selectedSources,
		Full:    full,
		DryRun:  dryRun,
	})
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

	if !quiet || len(report.Errors) > 0 {
		out := render.FormatIngestText(render.IngestSummary{
			FilesDiscovered:   report.FilesDiscovered,
			FilesUnchanged:    report.FilesUnchanged,
			FilesAppended:     report.FilesAppended,
			FilesReingested:   report.FilesReingested,
			FilesErrored:      report.FilesErrored,
			EntriesInserted:   report.EntriesInserted,
			MalformedLines:    report.MalformedLines,
			MetadataRefreshed: report.MetadataRefreshed,
			DurationMS:        report.DurationMS,
			Errors:            report.Errors,
		})
		if quiet && len(report.Errors) > 0 {
			fmt.Fprint(a.Stderr, out)
		} else {
			fmt.Fprint(a.Stdout, out)
		}
	}
	return nil
}

func buildAdapters(cfg config.Config) []ingest.SourceAdapter {
	var adapters []ingest.SourceAdapter
	if cfg.Sources.Codex.Enabled {
		adapters = append(adapters, codex.NewAdapter(cfg.Sources.Codex.Roots))
	}
	if cfg.Sources.Antigravity.Enabled {
		adapters = append(adapters, antigravity.NewAdapter(cfg.Sources.Antigravity.Roots))
	}
	if cfg.Sources.Aiharn.Enabled {
		adapters = append(adapters, aiharn.NewAdapter(cfg.Sources.Aiharn.Roots))
	}
	return adapters
}
