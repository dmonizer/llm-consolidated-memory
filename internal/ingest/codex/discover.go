package codex

import (
	"context"
	"io/fs"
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
	return domain.SourceCodex
}

func (a *Adapter) Discover(ctx context.Context) ([]ingest.DiscoveredFile, error) {
	var files []ingest.DiscoveredFile
	for _, root := range a.roots {
		sessionsDir := filepath.Join(root, "sessions")
		if _, err := os.Stat(sessionsDir); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		rootLabel := filepath.Base(root)
		err := filepath.WalkDir(sessionsDir, func(path string, d fs.DirEntry, walkErr error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if walkErr != nil {
				return nil
			}
			if d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
				return nil
			}
			nativeID := extractThreadIDFromFilename(d.Name())
			files = append(files, ingest.DiscoveredFile{
				Path:           path,
				RootLabel:      rootLabel,
				Source:         domain.SourceCodex,
				NativeID:       nativeID,
				ConversationID: domain.ConversationID(domain.SourceCodex, nativeID),
			})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Slice(files, func(i, j int) bool {
		return files[i].Path < files[j].Path
	})
	return files, nil
}

func extractThreadIDFromFilename(name string) string {
	stem := strings.TrimSuffix(name, ".jsonl")
	if strings.HasPrefix(stem, "rollout-") {
		rest := strings.TrimPrefix(stem, "rollout-")
		if len(rest) > 20 && rest[19] == '-' {
			return rest[20:]
		}
		return rest
	}
	return stem
}
