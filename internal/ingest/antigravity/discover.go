package antigravity

import (
	"context"
	"os"
	"path/filepath"
	"sort"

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
	return domain.SourceAntigravity
}

func (a *Adapter) Discover(ctx context.Context) ([]ingest.DiscoveredFile, error) {
	var files []ingest.DiscoveredFile
	seenConvIDs := make(map[string]struct{})

	for _, root := range a.roots {
		brainDir := filepath.Join(root, "brain")
		dirEntries, err := os.ReadDir(brainDir)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		rootLabel := deriveRootLabel(root)
		for _, de := range dirEntries {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if !de.IsDir() {
				continue
			}
			nativeID := de.Name()
			convID := domain.ConversationID(domain.SourceAntigravity, nativeID)
			if _, dup := seenConvIDs[convID]; dup {
				continue
			}

			logsDir := filepath.Join(brainDir, nativeID, ".system_generated", "logs")
			transcriptPath := pickTranscriptFile(logsDir)
			if transcriptPath == "" {
				continue
			}
			seenConvIDs[convID] = struct{}{}
			files = append(files, ingest.DiscoveredFile{
				Path:           transcriptPath,
				RootLabel:      rootLabel,
				Source:         domain.SourceAntigravity,
				NativeID:       nativeID,
				ConversationID: convID,
			})
		}
	}

	sort.Slice(files, func(i, j int) bool {
		return files[i].Path < files[j].Path
	})
	return files, nil
}

func pickTranscriptFile(logsDir string) string {
	fullPath := filepath.Join(logsDir, "transcript_full.jsonl")
	if info, err := os.Stat(fullPath); err == nil && !info.IsDir() {
		return fullPath
	}
	compactPath := filepath.Join(logsDir, "transcript.jsonl")
	if info, err := os.Stat(compactPath); err == nil && !info.IsDir() {
		return compactPath
	}
	return ""
}

func deriveRootLabel(root string) string {
	clean := filepath.Clean(root)
	parent := filepath.Base(filepath.Dir(clean))
	base := filepath.Base(clean)
	if parent != "" && parent != "." && parent != "/" {
		return parent + "/" + base
	}
	return base
}
