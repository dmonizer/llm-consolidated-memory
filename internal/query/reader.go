package query

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"llm-consolidated-memory/internal/domain"
	"llm-consolidated-memory/internal/render"
	"llm-consolidated-memory/internal/storage"
)

type ReadStore interface {
	ResolveConversation(ctx context.Context, ref string) (domain.Conversation, error)
	ListEntries(ctx context.Context, filter storage.EntryFilter) ([]domain.Entry, error)
}

type ReadService struct {
	store ReadStore
}

func NewReadService(store ReadStore) *ReadService {
	return &ReadService{store: store}
}

func ParseLineRange(spec string) (int, int, error) {
	trimmed := strings.TrimSpace(spec)
	parts := strings.Split(trimmed, ":")
	if len(parts) != 2 {
		parts = strings.Split(trimmed, "-")
	}
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("invalid line range %q: expected START:END", spec)
	}
	start, err := strconv.Atoi(strings.TrimSpace(parts[0]))
	if err != nil || start < 1 {
		return 0, 0, fmt.Errorf("invalid start line in %q", spec)
	}
	end, err := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err != nil || end < start {
		return 0, 0, fmt.Errorf("invalid end line in %q", spec)
	}
	return start, end, nil
}

func (s *ReadService) Read(ctx context.Context, req domain.ReadRequest) (domain.ReadSlice, error) {
	conv, err := s.store.ResolveConversation(ctx, req.ConversationRef)
	if err != nil {
		return domain.ReadSlice{}, err
	}

	mode := req.Mode
	if mode == "" {
		mode = domain.ReadModeSeq
	}

	switch mode {
	case domain.ReadModeRawLines:
		start := req.StartLine
		end := req.EndLine
		if start < 1 {
			start = 1
		}
		if end < start {
			end = start + 49
		}
		rawLines, totalLines, err := ReadRawLines(conv.SourcePath, start, end)
		if err != nil {
			return domain.ReadSlice{}, err
		}
		actualEnd := end
		if actualEnd > totalLines {
			actualEnd = totalLines
		}
		hasMore := actualEnd < totalLines
		nextFrom := 0
		if hasMore {
			nextFrom = actualEnd + 1
		}
		return domain.ReadSlice{
			Conversation: conv,
			Mode:         domain.ReadModeRawLines,
			RawLines:     rawLines,
			TotalEntries: conv.EntryCount,
			TotalLines:   totalLines,
			From:         start,
			To:           actualEnd,
			HasMore:      hasMore,
			NextFrom:     nextFrom,
		}, nil

	case domain.ReadModeLines:
		entries, err := s.store.ListEntries(ctx, storage.EntryFilter{
			ConversationID: conv.ID,
			Roles:          req.Roles,
			Kinds:          req.Kinds,
			HideTools:      req.HideTools,
			HideReasoning:  req.HideReasoning,
		})
		if err != nil {
			return domain.ReadSlice{}, err
		}
		allLines := render.FormatEntryLines(entries, req.MaxEntryChars)
		totalLines := len(allLines)
		start := req.StartLine
		end := req.EndLine
		if start < 1 {
			start = 1
		}
		if end < start {
			end = start + 99
		}
		var sliced []domain.RenderedLine
		if start <= totalLines {
			stop := end
			if stop > totalLines {
				stop = totalLines
			}
			sliced = allLines[start-1 : stop]
			end = stop
		} else {
			end = totalLines
		}
		hasMore := end < totalLines
		nextFrom := 0
		if hasMore {
			nextFrom = end + 1
		}
		return domain.ReadSlice{
			Conversation:  conv,
			Mode:          domain.ReadModeLines,
			RenderedLines: sliced,
			TotalEntries:  conv.EntryCount,
			TotalLines:    totalLines,
			From:          start,
			To:            end,
			HasMore:       hasMore,
			NextFrom:      nextFrom,
		}, nil

	case domain.ReadModeAround:
		center := req.AroundSeq
		if center < 1 {
			center = 1
		}
		ctxWindow := req.Context
		if ctxWindow < 0 {
			ctxWindow = 0
		}
		from := center - ctxWindow
		if from < 1 {
			from = 1
		}
		to := center + ctxWindow
		return s.readBySeq(ctx, conv, domain.ReadModeAround, from, to, req)

	default:
		from := req.FromSeq
		to := req.ToSeq
		if from < 1 {
			from = 1
		}
		if to < from {
			to = from + 29
		}
		return s.readBySeq(ctx, conv, domain.ReadModeSeq, from, to, req)
	}
}

func (s *ReadService) readBySeq(
	ctx context.Context,
	conv domain.Conversation,
	mode domain.ReadMode,
	from int,
	to int,
	req domain.ReadRequest,
) (domain.ReadSlice, error) {
	entries, err := s.store.ListEntries(ctx, storage.EntryFilter{
		ConversationID: conv.ID,
		FromSeq:        from,
		ToSeq:          to,
		Roles:          req.Roles,
		Kinds:          req.Kinds,
		HideTools:      req.HideTools,
		HideReasoning:  req.HideReasoning,
	})
	if err != nil {
		return domain.ReadSlice{}, err
	}
	actualTo := to
	if conv.EntryCount > 0 && actualTo > conv.EntryCount {
		actualTo = conv.EntryCount
	}
	hasMore := actualTo < conv.EntryCount
	nextFrom := 0
	if hasMore {
		nextFrom = actualTo + 1
	}
	return domain.ReadSlice{
		Conversation: conv,
		Mode:         mode,
		Entries:      entries,
		TotalEntries: conv.EntryCount,
		From:         from,
		To:           actualTo,
		HasMore:      hasMore,
		NextFrom:     nextFrom,
	}, nil
}
