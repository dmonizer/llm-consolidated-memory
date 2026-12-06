package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"llm-consolidated-memory/internal/domain"
	"llm-consolidated-memory/internal/lock"
	"llm-consolidated-memory/internal/render"
	"llm-consolidated-memory/internal/storage"
)

func (a *App) runDoctor(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)

	var configPath, dbPath, lockPath string
	var asJSON bool

	fs.StringVar(&configPath, "config", "", "path to config.toml")
	fs.StringVar(&dbPath, "db", "", "override SQLite DB path")
	fs.StringVar(&lockPath, "lock", "", "override ingest lock path")
	fs.BoolVar(&asJSON, "json", false, "output JSON")

	if _, err := parseFlagsInterspersed(fs, args); err != nil {
		return err
	}

	cfg, err := a.loadConfig(configPath, dbPath, lockPath)
	if err != nil {
		return err
	}

	report := domain.DoctorReport{OK: true}
	addCheck := func(name string, ok bool, details string) {
		if !ok {
			report.OK = false
		}
		report.Checks = append(report.Checks, domain.DoctorCheck{
			Name:    name,
			OK:      ok,
			Details: details,
		})
	}

	if _, statErr := os.Stat(cfg.ConfigPath); statErr == nil {
		addCheck("config", true, "loaded "+cfg.ConfigPath)
	} else {
		addCheck("config", true, "using defaults ("+cfg.ConfigPath+" not present)")
	}

	for _, src := range domain.AllSources() {
		sc := cfg.SourceByName(src)
		if !sc.Enabled {
			addCheck("source:"+string(src), true, "disabled")
			continue
		}
		var present, missing []string
		for _, root := range sc.Roots {
			if info, err := os.Stat(root); err == nil && info.IsDir() {
				present = append(present, root)
			} else {
				missing = append(missing, root)
			}
		}
		if len(present) > 0 {
			details := "readable: " + strings.Join(present, ", ")
			if len(missing) > 0 {
				details += " (absent: " + strings.Join(missing, ", ") + ")"
			}
			addCheck("source:"+string(src), true, details)
		} else {
			addCheck("source:"+string(src), false, "no readable roots: "+strings.Join(sc.Roots, ", "))
		}
	}

	fileLock, lockErr := lock.TryAcquire(cfg.LockPath)
	if lockErr != nil {
		addCheck("lock", false, lockErr.Error())
	} else {
		_ = fileLock.Release()
		addCheck("lock", true, "acquirable at "+cfg.LockPath)
	}

	store, dbErr := storage.Open(cfg.DBPath)
	if dbErr != nil {
		addCheck("sqlite", false, dbErr.Error())
	} else {
		defer store.Close()
		if err := store.IntegrityCheck(ctx); err != nil {
			addCheck("sqlite:integrity", false, err.Error())
		} else {
			addCheck("sqlite:integrity", true, "ok ("+cfg.DBPath+")")
		}
		if err := store.FTSIntegrityCheck(ctx); err != nil {
			addCheck("sqlite:fts5", false, err.Error())
		} else {
			addCheck("sqlite:fts5", true, "entries_fts and conversations_fts ok")
		}
	}

	if asJSON {
		out, err := render.FormatJSON(report)
		if err != nil {
			return err
		}
		fmt.Fprint(a.Stdout, out)
	} else {
		fmt.Fprint(a.Stdout, render.FormatDoctorText(report))
	}

	if !report.OK {
		return errors.New("one or more doctor checks failed")
	}
	return nil
}
