package cli

import (
	"flag"
	"fmt"
	"strings"

	"llm-consolidated-memory/internal/domain"
)

type multiStringFlag struct {
	values []string
}

func (m *multiStringFlag) String() string {
	return strings.Join(m.values, ",")
}

func (m *multiStringFlag) Set(val string) error {
	for _, part := range strings.Split(val, ",") {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			m.values = append(m.values, trimmed)
		}
	}
	return nil
}

func parseSources(raw []string) ([]domain.Source, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	out := make([]domain.Source, 0, len(raw))
	for _, item := range raw {
		src, ok := domain.ParseSource(item)
		if !ok {
			return nil, fmt.Errorf("unknown source %q (valid: codex, antigravity, aiharn)", item)
		}
		out = append(out, src)
	}
	return out, nil
}

func parseRoles(raw []string) ([]domain.Role, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	out := make([]domain.Role, 0, len(raw))
	for _, item := range raw {
		role := domain.Role(strings.ToLower(strings.TrimSpace(item)))
		switch role {
		case domain.RoleUser, domain.RoleAssistant, domain.RoleTool, domain.RoleReasoning, domain.RoleSystem:
			out = append(out, role)
		default:
			return nil, fmt.Errorf("unknown role %q (valid: user, assistant, tool, reasoning, system)", item)
		}
	}
	return out, nil
}

func parseKinds(raw []string) ([]domain.EntryKind, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	out := make([]domain.EntryKind, 0, len(raw))
	for _, item := range raw {
		kind := domain.EntryKind(strings.ToLower(strings.TrimSpace(item)))
		switch kind {
		case domain.KindMessage, domain.KindReasoning, domain.KindToolCall, domain.KindToolResult,
			domain.KindCheckpoint, domain.KindTask, domain.KindSystemPrompt,
			domain.KindSystemContext, domain.KindSystemMessage, domain.KindMeta:
			out = append(out, kind)
		default:
			return nil, fmt.Errorf("unknown kind %q", item)
		}
	}
	return out, nil
}

type boolFlag interface {
	IsBoolFlag() bool
}

func parseFlagsInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	flagArgs := make([]string, 0, len(args))
	posArgs := make([]string, 0, len(args))

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			posArgs = append(posArgs, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			posArgs = append(posArgs, arg)
			continue
		}
		flagArgs = append(flagArgs, arg)
		if strings.Contains(arg, "=") {
			continue
		}
		name := strings.TrimLeft(arg, "-")
		f := fs.Lookup(name)
		if f == nil {
			continue
		}
		if bf, ok := f.Value.(boolFlag); ok && bf.IsBoolFlag() {
			continue
		}
		if i+1 < len(args) {
			i++
			flagArgs = append(flagArgs, args[i])
		}
	}

	if err := fs.Parse(flagArgs); err != nil {
		return nil, err
	}
	posArgs = append(posArgs, fs.Args()...)
	return posArgs, nil
}
