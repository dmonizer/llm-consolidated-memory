package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"llm-consolidated-memory/internal/config"
	"llm-consolidated-memory/internal/domain"
	"llm-consolidated-memory/internal/runlog"
)

type App struct {
	Stdout  io.Writer
	Stderr  io.Writer
	HomeDir string
	WorkDir string
	Getenv  func(string) string
}

func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	app := &App{
		Stdout: stdout,
		Stderr: stderr,
	}
	return app.Run(ctx, args)
}

func (a *App) Run(ctx context.Context, args []string) int {
	if len(args) == 0 {
		a.printUsage()
		return 1
	}

	cmd := args[0]
	rest := args[1:]

	var err error
	switch cmd {
	case "ingest":
		err = a.runIngest(ctx, rest)
	case "search":
		err = a.runSearch(ctx, rest)
	case "read":
		err = a.runRead(ctx, rest)
	case "list":
		err = a.runList(ctx, rest)
	case "status":
		err = a.runStatus(ctx, rest)
	case "doctor":
		err = a.runDoctor(ctx, rest)
	case "help", "-h", "--help":
		a.printUsage()
		return 0
	default:
		fmt.Fprintf(a.Stderr, "unknown command %q\n\n", cmd)
		a.printUsage()
		return 1
	}

	if err != nil {
		fmt.Fprintf(a.Stderr, "error: %v\n", err)
		return 1
	}
	return 0
}

func (a *App) loadConfig(configPath, dbPath, lockPath string) (config.Config, error) {
	return config.Load(config.LoadOptions{
		ConfigPath: configPath,
		DBPath:     dbPath,
		LockPath:   lockPath,
		HomeDir:    a.HomeDir,
		Getenv:     a.Getenv,
	})
}

func (a *App) resolveWorkspaceFilter(raw string) (string, error) {
	return domain.NormalizeWorkspaceFilter(raw, a.HomeDir, a.WorkDir)
}

func (a *App) currentWorkDir() string {
	if a.WorkDir != "" {
		return a.WorkDir
	}
	wd, err := os.Getwd()
	if err != nil {
		return ""
	}
	return wd
}

func (a *App) fallbackRunLogPath(configPath, dbPath string) string {
	cfg, err := a.loadConfig(configPath, dbPath, "")
	if err == nil {
		return cfg.RunLogPath
	}
	home := a.HomeDir
	if home == "" {
		var homeErr error
		home, homeErr = os.UserHomeDir()
		if homeErr != nil {
			return ""
		}
	}
	if a.Getenv != nil {
		if envPath := a.Getenv("LCM_RUN_LOG_PATH"); envPath != "" {
			return config.ExpandPath(envPath, home)
		}
	} else if envPath := os.Getenv("LCM_RUN_LOG_PATH"); envPath != "" {
		return config.ExpandPath(envPath, home)
	}
	return config.Default(home).RunLogPath
}

func (a *App) writeRunLog(logPath, command string, started time.Time, params any, outcome any, runErr error) {
	if logPath == "" {
		return
	}
	entry := runlog.Entry{
		Timestamp:  started.UTC().Format(time.RFC3339Nano),
		Command:    command,
		DurationMS: time.Since(started).Milliseconds(),
		OK:         runErr == nil,
		WorkDir:    a.currentWorkDir(),
		Params:     params,
		Outcome:    outcome,
	}
	if runErr != nil {
		entry.Error = runErr.Error()
	}
	if err := runlog.Append(logPath, entry); err != nil {
		fmt.Fprintf(a.Stderr, "warning: write run log: %v\n", err)
	}
}

func (a *App) printUsage() {
	fmt.Fprint(a.Stdout, `lcm - LLM Consolidated Memory

Usage:
  lcm ingest  [--config PATH] [--db PATH] [--lock PATH] [--source NAME] [--full] [--dry-run] [--quiet] [--json]
  lcm search  [--workspace DIR] [--first-time] [flags] <query...>
  lcm read    [flags] <conversation_id>
  lcm list    [--source NAME] [--workspace DIR] [--after DATE] [--before DATE] [--limit N] [--json]
  lcm status  [--config PATH] [--db PATH] [--json]
  lcm doctor  [--config PATH] [--db PATH] [--lock PATH] [--json]

Config default: ~/.llm-consolidated-memory/config.toml
DB default:     ~/.local/share/llm-consolidated-memory/memory.sqlite
`)
}
