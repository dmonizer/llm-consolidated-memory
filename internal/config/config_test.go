package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDefaultsWhenConfigFileAbsent(t *testing.T) {
	home := t.TempDir()
	cfg, err := Load(LoadOptions{
		HomeDir: home,
		Getenv:  func(string) string { return "" },
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	wantCfg := filepath.Join(home, ".llm-consolidated-memory", "config.toml")
	if cfg.ConfigPath != wantCfg {
		t.Fatalf("ConfigPath = %q, want %q", cfg.ConfigPath, wantCfg)
	}
	wantDB := filepath.Join(home, ".local", "share", "llm-consolidated-memory", "memory.sqlite")
	if cfg.DBPath != wantDB {
		t.Fatalf("DBPath = %q, want %q", cfg.DBPath, wantDB)
	}
	wantRunLog := filepath.Join(home, ".lcm", "run.log")
	if cfg.RunLogPath != wantRunLog {
		t.Fatalf("RunLogPath = %q, want %q", cfg.RunLogPath, wantRunLog)
	}
	if len(cfg.Sources.Antigravity.Roots) != 2 {
		t.Fatalf("expected 2 antigravity roots, got %v", cfg.Sources.Antigravity.Roots)
	}
}

func TestLoadFromTOMLAndOverrides(t *testing.T) {
	home := t.TempDir()
	cfgDir := filepath.Join(home, ".llm-consolidated-memory")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	tomlBody := `
db_path = "~/custom/memory.sqlite"
run_log_path = "~/custom/run.log"
max_tool_text_bytes = 4096

[sources.codex]
enabled = false
roots = ["~/my-codex"]

[sources.antigravity]
enabled = true
roots = ["~/agy-a", "~/agy-b"]
`
	cfgFile := filepath.Join(cfgDir, "config.toml")
	if err := os.WriteFile(cfgFile, []byte(tomlBody), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	cfg, err := Load(LoadOptions{
		HomeDir: home,
		Getenv:  func(string) string { return "" },
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	wantDB := filepath.Join(home, "custom", "memory.sqlite")
	wantLock := filepath.Join(home, "custom", "ingest.lock")
	if cfg.DBPath != wantDB || cfg.LockPath != wantLock {
		t.Fatalf("got db=%q lock=%q, want db=%q lock=%q", cfg.DBPath, cfg.LockPath, wantDB, wantLock)
	}
	wantRunLog := filepath.Join(home, "custom", "run.log")
	if cfg.RunLogPath != wantRunLog {
		t.Fatalf("RunLogPath = %q, want %q", cfg.RunLogPath, wantRunLog)
	}
	if cfg.MaxToolTextBytes != 4096 {
		t.Fatalf("MaxToolTextBytes = %d", cfg.MaxToolTextBytes)
	}
	if cfg.Sources.Codex.Enabled {
		t.Fatalf("expected codex disabled")
	}
	if got := cfg.Sources.Codex.Roots[0]; got != filepath.Join(home, "my-codex") {
		t.Fatalf("codex root = %q", got)
	}
	if len(cfg.Sources.Aiharn.Roots) != 1 || !cfg.Sources.Aiharn.Enabled {
		t.Fatalf("expected untouched default aiharn config, got %+v", cfg.Sources.Aiharn)
	}

	overrideDB := filepath.Join(home, "override", "other.sqlite")
	cfg2, err := Load(LoadOptions{
		HomeDir: home,
		DBPath:  overrideDB,
		Getenv:  func(string) string { return "" },
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg2.DBPath != overrideDB {
		t.Fatalf("override DBPath = %q", cfg2.DBPath)
	}
	if cfg2.LockPath != filepath.Join(home, "override", "ingest.lock") {
		t.Fatalf("override LockPath = %q", cfg2.LockPath)
	}

	envRunLog := filepath.Join(home, "env", "usage.log")
	cfg3, err := Load(LoadOptions{
		HomeDir: home,
		Getenv: func(k string) string {
			if k == "LCM_RUN_LOG_PATH" {
				return envRunLog
			}
			return ""
		},
	})
	if err != nil {
		t.Fatalf("unexpected env run log error: %v", err)
	}
	if cfg3.RunLogPath != envRunLog {
		t.Fatalf("env RunLogPath = %q, want %q", cfg3.RunLogPath, envRunLog)
	}
}

func TestLoadExplicitMissingConfigFails(t *testing.T) {
	home := t.TempDir()
	_, err := Load(LoadOptions{
		HomeDir:    home,
		ConfigPath: filepath.Join(home, "missing.toml"),
		Getenv:     func(string) string { return "" },
	})
	if err == nil {
		t.Fatalf("expected error for missing explicit config path")
	}
}

func TestLoadRejectsUnknownKeys(t *testing.T) {
	home := t.TempDir()
	cfgFile := filepath.Join(home, "bad.toml")
	if err := os.WriteFile(cfgFile, []byte("unknown_setting = 123\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	_, err := Load(LoadOptions{
		HomeDir:    home,
		ConfigPath: cfgFile,
		Getenv:     func(string) string { return "" },
	})
	if err == nil {
		t.Fatalf("expected error for unknown config key")
	}
}
