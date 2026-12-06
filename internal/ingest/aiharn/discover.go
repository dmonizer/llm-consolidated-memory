package aiharn

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"llm-consolidated-memory/internal/domain"
	"llm-consolidated-memory/internal/ingest"
)

type Adapter struct {
	roots []string
}

func NewAdapter(roots []string) *Adapter {
	copied := make([]string, len(roots))
	copy(copied, roots)
	return &Adapter{roots: copied}
}

func (a *Adapter) Name() domain.Source {
	return domain.SourceAiharn
}

func (a *Adapter) LoadMetadata(context.Context) (ingest.MetadataIndex, error) {
	return ingest.MetadataIndex{}, nil
}

func (a *Adapter) Discover(ctx context.Context) ([]ingest.DiscoveredFile, error) {
	var files []ingest.DiscoveredFile
	for _, root := range a.roots {
		transcriptsDir := filepath.Join(root, "transcripts")
		dirEntries, err := os.ReadDir(transcriptsDir)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		rootLabel := filepath.Base(root)
		for _, de := range dirEntries {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if de.IsDir() || !strings.HasSuffix(de.Name(), ".jsonl") {
				continue
			}
			nativeID := strings.TrimSuffix(de.Name(), ".jsonl")
			files = append(files, ingest.DiscoveredFile{
				Path:           filepath.Join(transcriptsDir, de.Name()),
				RootLabel:      rootLabel,
				Source:         domain.SourceAiharn,
				NativeID:       nativeID,
				ConversationID: domain.ConversationID(domain.SourceAiharn, nativeID),
			})
		}
	}
	sort.Slice(files, func(i, j int) bool {
		return files[i].Path < files[j].Path
	})
	return files, nil
}
