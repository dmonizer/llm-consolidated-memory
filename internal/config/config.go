package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"

	"llm-consolidated-memory/internal/domain"
)

const (
	DefaultMaxToolTextBytes    = 32768
	DefaultMaxMessageTextBytes = 131072
)

type SourceConfig struct {
	Enabled bool     `toml:"enabled"`
	Roots   []string `toml:"roots"`
}

type SourcesConfig struct {
	Codex       SourceConfig `toml:"codex"`
	Antigravity SourceConfig `toml:"antigravity"`
	Aiharn      SourceConfig `toml:"aiharn"`
}

type Config struct {
	ConfigPath          string        `toml:"-"`
	DBPath              string        `toml:"db_path"`
	LockPath            string        `toml:"lock_path"`
	RunLogPath          string        `toml:"run_log_path"`
	MaxToolTextBytes    int           `toml:"max_tool_text_bytes"`
	MaxMessageTextBytes int           `toml:"max_message_text_bytes"`
	Sources             SourcesConfig `toml:"sources"`
}

type LoadOptions struct {
	ConfigPath string
	DBPath     string
	LockPath   string
	RunLogPath string
	HomeDir    string
	Getenv     func(string) string
}

func DefaultConfigPath(homeDir string) string {
	return filepath.Join(homeDir, ".llm-consolidated-memory", "config.toml")
}

func Default(homeDir string) Config {
	dataDir := filepath.Join(homeDir, ".local", "share", "llm-consolidated-memory")
	return Config{
		ConfigPath:          DefaultConfigPath(homeDir),
		DBPath:              filepath.Join(dataDir, "memory.sqlite"),
		LockPath:            filepath.Join(dataDir, "ingest.lock"),
		RunLogPath:          filepath.Join(homeDir, ".lcm", "run.log"),
		MaxToolTextBytes:    DefaultMaxToolTextBytes,
		MaxMessageTextBytes: DefaultMaxMessageTextBytes,
		Sources: SourcesConfig{
			Codex: SourceConfig{
				Enabled: true,
				Roots:   []string{filepath.Join(homeDir, ".codex")},
			},
			Antigravity: SourceConfig{
				Enabled: true,
				Roots: []string{
					filepath.Join(homeDir, ".gemini", "antigravity-cli"),
					filepath.Join(homeDir, ".aiharn", "acp", "agy", "antigravity-cli"),
				},
			},
			Aiharn: SourceConfig{
				Enabled: true,
				Roots:   []string{filepath.Join(homeDir, ".aiharn")},
			},
		},
	}
}

func Load(opts LoadOptions) (Config, error) {
	homeDir := opts.HomeDir
	if homeDir == "" {
		var err error
		homeDir, err = os.UserHomeDir()
		if err != nil {
			return Config{}, fmt.Errorf("resolve home dir: %w", err)
		}
	}
	getenv := opts.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}

	cfg := Default(homeDir)

	explicitConfig := false
	cfgPath := opts.ConfigPath
	if cfgPath != "" {
		explicitConfig = true
	} else if envCfg := strings.TrimSpace(getenv("LCM_CONFIG")); envCfg != "" {
		cfgPath = envCfg
		explicitConfig = true
	} else {
		cfgPath = DefaultConfigPath(homeDir)
	}
	cfgPath = ExpandPath(cfgPath, homeDir)
	cfg.ConfigPath = cfgPath

	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) || explicitConfig {
			return Config{}, fmt.Errorf("read config %s: %w", cfgPath, err)
		}
	} else {
		meta, decodeErr := toml.Decode(string(raw), &cfg)
		if decodeErr != nil {
			return Config{}, fmt.Errorf("parse config %s: %w", cfgPath, decodeErr)
		}
		if undecoded := meta.Undecoded(); len(undecoded) > 0 {
			return Config{}, fmt.Errorf("unknown config keys in %s: %v", cfgPath, undecoded)
		}
		if !meta.IsDefined("lock_path") && meta.IsDefined("db_path") {
			expandedDB := ExpandPath(cfg.DBPath, homeDir)
			cfg.LockPath = filepath.Join(filepath.Dir(expandedDB), "ingest.lock")
		}
	}

	if envDB := strings.TrimSpace(getenv("LCM_DB_PATH")); envDB != "" {
		cfg.DBPath = envDB
		if strings.TrimSpace(getenv("LCM_LOCK_PATH")) == "" && opts.LockPath == "" {
			expandedDB := ExpandPath(cfg.DBPath, homeDir)
			cfg.LockPath = filepath.Join(filepath.Dir(expandedDB), "ingest.lock")
		}
	}
	if envLock := strings.TrimSpace(getenv("LCM_LOCK_PATH")); envLock != "" {
		cfg.LockPath = envLock
	}
	if strings.TrimSpace(opts.DBPath) != "" {
		cfg.DBPath = opts.DBPath
		if strings.TrimSpace(opts.LockPath) == "" {
			expandedDB := ExpandPath(cfg.DBPath, homeDir)
			cfg.LockPath = filepath.Join(filepath.Dir(expandedDB), "ingest.lock")
		}
	}
	if strings.TrimSpace(opts.LockPath) != "" {
		cfg.LockPath = opts.LockPath
	}
	if envRunLog, hasEnvRunLog := lookupNonEmpty(getenv, "LCM_RUN_LOG_PATH"); hasEnvRunLog {
		cfg.RunLogPath = envRunLog
	}
	if strings.TrimSpace(opts.RunLogPath) != "" {
		cfg.RunLogPath = opts.RunLogPath
	}

	cfg.expandAllPaths(homeDir)
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c *Config) expandAllPaths(homeDir string) {
	c.DBPath = ExpandPath(c.DBPath, homeDir)
	c.LockPath = ExpandPath(c.LockPath, homeDir)
	c.RunLogPath = ExpandPath(c.RunLogPath, homeDir)
	c.Sources.Codex.Roots = expandRoots(c.Sources.Codex.Roots, homeDir)
	c.Sources.Antigravity.Roots = expandRoots(c.Sources.Antigravity.Roots, homeDir)
	c.Sources.Aiharn.Roots = expandRoots(c.Sources.Aiharn.Roots, homeDir)
}

func lookupNonEmpty(getenv func(string) string, key string) (string, bool) {
	val := strings.TrimSpace(getenv(key))
	if val == "" {
		return "", false
	}
	return val, true
}

func expandRoots(roots []string, homeDir string) []string {
	out := make([]string, 0, len(roots))
	for _, root := range roots {
		expanded := ExpandPath(root, homeDir)
		if expanded != "" {
			out = append(out, expanded)
		}
	}
	return out
}

func ExpandPath(path string, homeDir string) string {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return ""
	}
	if trimmed == "~" {
		return filepath.Clean(homeDir)
	}
	if strings.HasPrefix(trimmed, "~/") {
		return filepath.Join(homeDir, trimmed[2:])
	}
	return filepath.Clean(trimmed)
}

func (c Config) Validate() error {
	if c.DBPath == "" {
		return errors.New("db_path must not be empty")
	}
	if c.LockPath == "" {
		return errors.New("lock_path must not be empty")
	}
	if c.MaxToolTextBytes <= 0 {
		return errors.New("max_tool_text_bytes must be positive")
	}
	if c.MaxMessageTextBytes <= 0 {
		return errors.New("max_message_text_bytes must be positive")
	}
	return nil
}

func (c Config) SourceByName(source domain.Source) SourceConfig {
	switch source {
	case domain.SourceCodex:
		return c.Sources.Codex
	case domain.SourceAntigravity:
		return c.Sources.Antigravity
	case domain.SourceAiharn:
		return c.Sources.Aiharn
	default:
		return SourceConfig{}
	}
}
