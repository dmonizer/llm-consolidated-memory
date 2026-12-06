package cli

import (
	"context"
	"fmt"
	"io"

	"llm-consolidated-memory/internal/config"
	"llm-consolidated-memory/internal/domain"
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
