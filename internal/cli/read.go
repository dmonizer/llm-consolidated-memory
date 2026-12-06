package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"llm-consolidated-memory/internal/domain"
	"llm-consolidated-memory/internal/query"
	"llm-consolidated-memory/internal/render"
	"llm-consolidated-memory/internal/storage"
)

func (a *App) runRead(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("read", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)

	var configPath, dbPath, linesRange, rawLinesRange string
	var rolesFlag, kindsFlag multiStringFlag
	var fromSeq, toSeq, aroundSeq, contextWindow, maxEntryChars int
	var hideTools, hideReasoning, asJSON bool

	fs.StringVar(&configPath, "config", "", "path to config.toml")
	fs.StringVar(&dbPath, "db", "", "override SQLite DB path")
	fs.IntVar(&fromSeq, "from", 0, "start entry sequence number (1-based)")
	fs.IntVar(&toSeq, "to", 0, "end entry sequence number (1-based)")
	fs.IntVar(&aroundSeq, "around", 0, "center entry sequence number for window read")
	fs.IntVar(&contextWindow, "context", 5, "number of entries before and after --around")
	fs.StringVar(&linesRange, "lines", "", "rendered line range START:END (1-based)")
	fs.StringVar(&rawLinesRange, "raw-lines", "", "raw JSONL source file line range START:END (1-based)")
	fs.Var(&rolesFlag, "role", "filter role (user, assistant, tool, reasoning, system)")
	fs.Var(&kindsFlag, "kind", "filter kind")
	fs.BoolVar(&hideTools, "hide-tools", false, "omit tool calls and outputs")
	fs.BoolVar(&hideReasoning, "hide-reasoning", false, "omit reasoning entries")
	fs.IntVar(&maxEntryChars, "max-entry-chars", 0, "cap rendered characters per entry")
	fs.BoolVar(&asJSON, "json", false, "output JSON")

	posArgs, err := parseFlagsInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(posArgs) != 1 {
		return errors.New("read requires exactly one <conversation_id>")
	}

	modeCount := 0
	if aroundSeq > 0 {
		modeCount++
	}
	if linesRange != "" {
		modeCount++
	}
	if rawLinesRange != "" {
		modeCount++
	}
	if modeCount > 1 {
		return errors.New("specify only one of --around, --lines, or --raw-lines")
	}

	roles, err := parseRoles(rolesFlag.values)
	if err != nil {
		return err
	}
	kinds, err := parseKinds(kindsFlag.values)
	if err != nil {
		return err
	}

	req := domain.ReadRequest{
		ConversationRef: posArgs[0],
		Mode:            domain.ReadModeSeq,
		FromSeq:         fromSeq,
		ToSeq:           toSeq,
		Roles:           roles,
		Kinds:           kinds,
		HideTools:       hideTools,
		HideReasoning:   hideReasoning,
		MaxEntryChars:   maxEntryChars,
	}

	switch {
	case rawLinesRange != "":
		start, end, parseErr := query.ParseLineRange(rawLinesRange)
		if parseErr != nil {
			return parseErr
		}
		req.Mode = domain.ReadModeRawLines
		req.StartLine = start
		req.EndLine = end
	case linesRange != "":
		start, end, parseErr := query.ParseLineRange(linesRange)
		if parseErr != nil {
			return parseErr
		}
		req.Mode = domain.ReadModeLines
		req.StartLine = start
		req.EndLine = end
	case aroundSeq > 0:
		req.Mode = domain.ReadModeAround
		req.AroundSeq = aroundSeq
		req.Context = contextWindow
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

	svc := query.NewReadService(store)
	slice, err := svc.Read(ctx, req)
	if err != nil {
		return err
	}

	if asJSON {
		out, err := render.FormatJSON(slice)
		if err != nil {
			return err
		}
		fmt.Fprint(a.Stdout, out)
		return nil
	}

	fmt.Fprint(a.Stdout, render.FormatReadSliceText(slice, maxEntryChars))
	return nil
}
