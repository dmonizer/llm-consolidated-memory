package domain

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

func TruncateUTF8(text string, maxBytes int) (string, bool) {
	if maxBytes <= 0 || len(text) <= maxBytes {
		return text, false
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut], true
}

func NormalizeWorkspace(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, "file://") {
		parsed, err := url.Parse(trimmed)
		if err == nil && parsed.Path != "" {
			if unescaped, unerr := url.PathUnescape(parsed.Path); unerr == nil {
				trimmed = unescaped
			} else {
				trimmed = parsed.Path
			}
		} else {
			trimmed = strings.TrimPrefix(trimmed, "file://")
		}
	}
	return filepath.Clean(trimmed)
}

func NormalizeWorkspaceFilter(raw, homeDir, workDir string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if strings.HasPrefix(trimmed, "file://") {
		return NormalizeWorkspace(trimmed), nil
	}
	if trimmed == "~" || strings.HasPrefix(trimmed, "~/") {
		if homeDir == "" {
			var err error
			homeDir, err = os.UserHomeDir()
			if err != nil {
				return "", fmt.Errorf("resolve home directory for workspace %q: %w", raw, err)
			}
		}
		if trimmed == "~" {
			return filepath.Clean(homeDir), nil
		}
		return filepath.Join(homeDir, trimmed[2:]), nil
	}
	if filepath.IsAbs(trimmed) {
		return filepath.Clean(trimmed), nil
	}
	if trimmed == "." || trimmed == ".." ||
		strings.HasPrefix(trimmed, "./") ||
		strings.HasPrefix(trimmed, "../") ||
		strings.ContainsRune(trimmed, '/') {
		if workDir == "" {
			var err error
			workDir, err = os.Getwd()
			if err != nil {
				return "", fmt.Errorf("resolve working directory for workspace %q: %w", raw, err)
			}
		}
		return filepath.Clean(filepath.Join(workDir, trimmed)), nil
	}
	return trimmed, nil
}

func CleanWhitespace(text string) string {
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	lines := strings.Split(normalized, "\n")
	out := make([]string, 0, len(lines))
	blankCount := 0
	for _, line := range lines {
		trimmedRight := strings.TrimRight(line, " \t")
		if trimmedRight == "" {
			blankCount++
			if blankCount <= 2 {
				out = append(out, "")
			}
			continue
		}
		blankCount = 0
		out = append(out, trimmedRight)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func CompactSnippetText(text string, maxRunes int) string {
	fields := strings.Fields(text)
	joined := strings.Join(fields, " ")
	if maxRunes <= 0 {
		return joined
	}
	runes := []rune(joined)
	if len(runes) <= maxRunes {
		return joined
	}
	if maxRunes <= 3 {
		return string(runes[:maxRunes])
	}
	return strings.TrimSpace(string(runes[:maxRunes-3])) + "..."
}

func NormalizeTimestamp(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05-07:00",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
		"2006-01-02T15-04-05.999999999Z",
		"2006-01-02T15-04-05Z",
		"2006-01-02T15-04-05",
	}
	for _, layout := range layouts {
		if parsed, err := time.Parse(layout, trimmed); err == nil {
			return parsed.UTC().Format(time.RFC3339Nano)
		}
	}
	return trimmed
}

func UnixSecondsToTimestamp(sec int64) string {
	if sec <= 0 {
		return ""
	}
	return time.Unix(sec, 0).UTC().Format(time.RFC3339Nano)
}

func ParseTimeFilter(raw string, endOfDay bool) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if parsed, err := time.Parse(time.RFC3339Nano, trimmed); err == nil {
		return parsed.UTC().Format(time.RFC3339Nano), nil
	}
	if parsed, err := time.Parse(time.RFC3339, trimmed); err == nil {
		return parsed.UTC().Format(time.RFC3339Nano), nil
	}
	if parsed, err := time.Parse("2006-01-02", trimmed); err == nil {
		if endOfDay {
			parsed = parsed.Add(24*time.Hour - time.Nanosecond)
		}
		return parsed.UTC().Format(time.RFC3339Nano), nil
	}
	return "", fmt.Errorf("invalid time filter %q: expected YYYY-MM-DD or RFC3339", raw)
}
