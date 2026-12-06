package ingest

import (
	"context"

	"llm-consolidated-memory/internal/domain"
)

type TextLimits struct {
	MaxToolBytes    int
	MaxMessageBytes int
}

func (l TextLimits) LimitFor(role domain.Role, kind domain.EntryKind) int {
	if role == domain.RoleTool || kind == domain.KindToolCall || kind == domain.KindToolResult {
		if l.MaxToolBytes > 0 {
			return l.MaxToolBytes
		}
		return 32768
	}
	if l.MaxMessageBytes > 0 {
		return l.MaxMessageBytes
	}
	return 131072
}

type DiscoveredFile struct {
	Path           string
	RootLabel      string
	Source         domain.Source
	NativeID       string
	ConversationID string
}

type ConversationMeta struct {
	Title     string
	Preview   string
	Workspace string
	ParentID  string
	Model     string
	StartedAt string
	UpdatedAt string
}

type MetadataIndex map[string]ConversationMeta

type ParseOptions struct {
	StartOffset     int64
	StartLine       int
	StartSeq        int
	Limits          TextLimits
	ExistingCallIDs map[string]struct{}
}

type ParseResult struct {
	ConversationID        string
	NativeID              string
	ParentID              string
	Workspace             string
	Title                 string
	Model                 string
	StartedAt             string
	UpdatedAt             string
	Entries               []domain.Entry
	NewOffset             int64
	LastLineNo            int
	LastSeq               int
	SkippedMalformedLines int
}

type SourceAdapter interface {
	Name() domain.Source
	LoadMetadata(ctx context.Context) (MetadataIndex, error)
	Discover(ctx context.Context) ([]DiscoveredFile, error)
	Parse(ctx context.Context, file DiscoveredFile, opts ParseOptions) (ParseResult, error)
}
