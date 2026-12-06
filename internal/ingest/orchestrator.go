package ingest

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"syscall"
	"time"

	"llm-consolidated-memory/internal/domain"
	"llm-consolidated-memory/internal/storage"
)

type Store interface {
	BeginTx(ctx context.Context) (*sql.Tx, error)
	GetFileState(ctx context.Context, filePath string) (domain.FileState, bool, error)
	UpsertFileStateTx(ctx context.Context, tx *sql.Tx, fs domain.FileState) error
	GetConversation(ctx context.Context, id string) (domain.Conversation, bool, error)
	UpsertConversationTx(ctx context.Context, tx *sql.Tx, c domain.Conversation) error
	UpdateConversationTitleAndWorkspace(ctx context.Context, id, title, workspace string) error
	DeleteConversationEntriesTx(ctx context.Context, tx *sql.Tx, conversationID string) error
	InsertEntriesTx(ctx context.Context, tx *sql.Tx, entries []domain.Entry) error
	ListExistingToolResultCallIDs(ctx context.Context, conversationID string) (map[string]struct{}, error)
	SummarySamplesTx(ctx context.Context, tx *sql.Tx, conversationID string) (storage.SummarySamples, error)
}

type RunOptions struct {
	Sources []domain.Source
	Full    bool
	DryRun  bool
}

type RunReport struct {
	FilesDiscovered   int      `json:"files_discovered"`
	FilesUnchanged    int      `json:"files_unchanged"`
	FilesAppended     int      `json:"files_appended"`
	FilesReingested   int      `json:"files_reingested"`
	FilesErrored      int      `json:"files_errored"`
	EntriesInserted   int      `json:"entries_inserted"`
	MalformedLines    int      `json:"malformed_lines"`
	MetadataRefreshed int      `json:"metadata_refreshed"`
	DurationMS        int64    `json:"duration_ms"`
	Errors            []string `json:"errors,omitempty"`
}

type Orchestrator struct {
	store    Store
	adapters []SourceAdapter
	limits   TextLimits
	now      func() time.Time
}

func NewOrchestrator(store Store, adapters []SourceAdapter, limits TextLimits) *Orchestrator {
	return &Orchestrator{
		store:    store,
		adapters: adapters,
		limits:   limits,
		now:      time.Now,
	}
}

func (o *Orchestrator) Run(ctx context.Context, opts RunOptions) (RunReport, error) {
	started := o.now()
	report := RunReport{}

	selected := buildSourceSet(opts.Sources)
	for _, adapter := range o.adapters {
		if len(selected) > 0 {
			if _, ok := selected[adapter.Name()]; !ok {
				continue
			}
		}
		if err := o.runAdapter(ctx, adapter, opts, &report); err != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("%s: %v", adapter.Name(), err))
		}
	}

	report.DurationMS = o.now().Sub(started).Milliseconds()
	return report, nil
}

func (o *Orchestrator) runAdapter(ctx context.Context, adapter SourceAdapter, opts RunOptions, report *RunReport) error {
	metaIndex, metaErr := adapter.LoadMetadata(ctx)
	if metaErr != nil {
		report.Errors = append(report.Errors, fmt.Sprintf("%s metadata: %v", adapter.Name(), metaErr))
		metaIndex = MetadataIndex{}
	}

	files, err := adapter.Discover(ctx)
	if err != nil {
		return fmt.Errorf("discover files: %w", err)
	}
	report.FilesDiscovered += len(files)

	for _, file := range files {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		o.ingestFile(ctx, adapter, file, metaIndex[file.NativeID], opts, report)
	}
	return nil
}

type fileIdentity struct {
	inode   uint64
	device  uint64
	size    int64
	mtimeNS int64
}

func statFileIdentity(path string) (fileIdentity, error) {
	info, err := os.Stat(path)
	if err != nil {
		return fileIdentity{}, err
	}
	id := fileIdentity{
		size:    info.Size(),
		mtimeNS: info.ModTime().UnixNano(),
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		id.inode = st.Ino
		id.device = uint64(st.Dev)
	}
	return id, nil
}

func (o *Orchestrator) ingestFile(
	ctx context.Context,
	adapter SourceAdapter,
	file DiscoveredFile,
	meta ConversationMeta,
	opts RunOptions,
	report *RunReport,
) {
	fid, err := statFileIdentity(file.Path)
	if err != nil {
		report.FilesErrored++
		report.Errors = append(report.Errors, fmt.Sprintf("stat %s: %v", file.Path, err))
		return
	}

	prev, hasPrev, err := o.store.GetFileState(ctx, file.Path)
	if err != nil {
		report.FilesErrored++
		report.Errors = append(report.Errors, fmt.Sprintf("get state %s: %v", file.Path, err))
		return
	}

	if !opts.Full && hasPrev && prev.Status == domain.FileStatusOK &&
		prev.Inode == fid.inode && prev.Device == fid.device &&
		prev.FileSize == fid.size && prev.MtimeNS == fid.mtimeNS {
		report.FilesUnchanged++
		o.refreshMetadataIfNeeded(ctx, prev.ConversationID, meta, opts.DryRun, report)
		return
	}

	reingest := opts.Full || !hasPrev || prev.Status != domain.FileStatusOK ||
		prev.Inode != fid.inode || prev.Device != fid.device ||
		fid.size < prev.ByteOffset

	parseOpts := ParseOptions{
		Limits: o.limits,
	}
	if !reingest {
		parseOpts.StartOffset = prev.ByteOffset
		parseOpts.StartLine = prev.LastLineNo
		parseOpts.StartSeq = prev.LastSeq
		if adapter.Name() == domain.SourceAiharn {
			callIDs, callErr := o.store.ListExistingToolResultCallIDs(ctx, prev.ConversationID)
			if callErr == nil {
				parseOpts.ExistingCallIDs = callIDs
			}
		}
	}

	parsed, err := adapter.Parse(ctx, file, parseOpts)
	if err != nil {
		report.FilesErrored++
		report.Errors = append(report.Errors, fmt.Sprintf("parse %s: %v", file.Path, err))
		if !opts.DryRun {
			o.recordFileError(ctx, file, fid, prev, err)
		}
		return
	}

	report.MalformedLines += parsed.SkippedMalformedLines
	report.EntriesInserted += len(parsed.Entries)
	if reingest {
		report.FilesReingested++
	} else {
		report.FilesAppended++
	}
	if opts.DryRun {
		return
	}

	convID := parsed.ConversationID
	if convID == "" {
		convID = file.ConversationID
	}
	nativeID := parsed.NativeID
	if nativeID == "" {
		nativeID = file.NativeID
	}

	if err := o.commitFile(ctx, file, fid, meta, parsed, convID, nativeID, reingest); err != nil {
		report.FilesErrored++
		report.Errors = append(report.Errors, fmt.Sprintf("commit %s: %v", file.Path, err))
	}
}

func (o *Orchestrator) commitFile(
	ctx context.Context,
	file DiscoveredFile,
	fid fileIdentity,
	meta ConversationMeta,
	parsed ParseResult,
	convID string,
	nativeID string,
	reingest bool,
) error {
	existingConv, hasConv, err := o.store.GetConversation(ctx, convID)
	if err != nil {
		return err
	}

	tx, err := o.store.BeginTx(ctx)
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	if reingest {
		if err := o.store.DeleteConversationEntriesTx(ctx, tx, convID); err != nil {
			return err
		}
	}

	baseConv := domain.Conversation{
		ID:         convID,
		Source:     file.Source,
		NativeID:   nativeID,
		ParentID:   firstNonEmpty(parsed.ParentID, meta.ParentID, existingConv.ParentID),
		SourcePath: file.Path,
		Workspace:  firstNonEmpty(domain.NormalizeWorkspace(parsed.Workspace), domain.NormalizeWorkspace(meta.Workspace), existingConv.Workspace),
		Title:      firstNonEmpty(meta.Title, parsed.Title, existingConv.Title),
		Model:      firstNonEmpty(parsed.Model, meta.Model, existingConv.Model),
		StartedAt:  earliestNonEmpty(parsed.StartedAt, meta.StartedAt, existingConv.StartedAt),
		UpdatedAt:  latestNonEmpty(parsed.UpdatedAt, meta.UpdatedAt, existingConv.UpdatedAt, time.Unix(0, fid.mtimeNS).UTC().Format(time.RFC3339Nano)),
	}
	if hasConv && existingConv.SummarySource == domain.SummaryLLM {
		baseConv.Summary = existingConv.Summary
		baseConv.SummarySource = existingConv.SummarySource
		baseConv.SummarizedThroughSeq = existingConv.SummarizedThroughSeq
	}

	if err := o.store.UpsertConversationTx(ctx, tx, baseConv); err != nil {
		return err
	}

	for i := range parsed.Entries {
		parsed.Entries[i].ConversationID = convID
	}
	if err := o.store.InsertEntriesTx(ctx, tx, parsed.Entries); err != nil {
		return err
	}

	samples, err := o.store.SummarySamplesTx(ctx, tx, convID)
	if err != nil {
		return err
	}

	baseConv.EntryCount = samples.EntryCount
	baseConv.UserTurnCount = samples.UserTurnCount
	baseConv.Title = BuildTitle(meta.Title, firstNonEmpty(parsed.Title, existingConv.Title), samples.FirstUserText, nativeID)
	if baseConv.SummarySource != domain.SummaryLLM {
		summary, summarySource := BuildExtractiveSummary(baseConv.Title, meta.Preview, baseConv.Workspace, samples)
		baseConv.Summary = summary
		baseConv.SummarySource = summarySource
		baseConv.SummarizedThroughSeq = parsed.LastSeq
	}

	if err := o.store.UpsertConversationTx(ctx, tx, baseConv); err != nil {
		return err
	}

	nowStr := o.now().UTC().Format(time.RFC3339Nano)
	fileState := domain.FileState{
		FilePath:       file.Path,
		Source:         file.Source,
		RootLabel:      file.RootLabel,
		ConversationID: convID,
		Inode:          fid.inode,
		Device:         fid.device,
		FileSize:       fid.size,
		MtimeNS:        fid.mtimeNS,
		ByteOffset:     parsed.NewOffset,
		LastLineNo:     parsed.LastLineNo,
		LastSeq:        parsed.LastSeq,
		Status:         domain.FileStatusOK,
		UpdatedAt:      nowStr,
	}
	if err := o.store.UpsertFileStateTx(ctx, tx, fileState); err != nil {
		return err
	}

	return tx.Commit()
}

func (o *Orchestrator) refreshMetadataIfNeeded(
	ctx context.Context,
	convID string,
	meta ConversationMeta,
	dryRun bool,
	report *RunReport,
) {
	if convID == "" || (meta.Title == "" && meta.Workspace == "") {
		return
	}
	conv, found, err := o.store.GetConversation(ctx, convID)
	if err != nil || !found {
		return
	}
	nextTitle := domain.CompactSnippetText(meta.Title, 96)
	nextWorkspace := domain.NormalizeWorkspace(meta.Workspace)
	titleChanged := nextTitle != "" && nextTitle != conv.Title
	wsChanged := nextWorkspace != "" && nextWorkspace != conv.Workspace
	if !titleChanged && !wsChanged {
		return
	}
	report.MetadataRefreshed++
	if dryRun {
		return
	}
	if err := o.store.UpdateConversationTitleAndWorkspace(ctx, convID, nextTitle, nextWorkspace); err != nil {
		report.Errors = append(report.Errors, fmt.Sprintf("refresh metadata %s: %v", convID, err))
	}
}

func (o *Orchestrator) recordFileError(
	ctx context.Context,
	file DiscoveredFile,
	fid fileIdentity,
	prev domain.FileState,
	parseErr error,
) {
	tx, err := o.store.BeginTx(ctx)
	if err != nil {
		return
	}
	defer func() {
		_ = tx.Rollback()
	}()
	fs := domain.FileState{
		FilePath:       file.Path,
		Source:         file.Source,
		RootLabel:      file.RootLabel,
		ConversationID: firstNonEmpty(prev.ConversationID, file.ConversationID),
		Inode:          fid.inode,
		Device:         fid.device,
		FileSize:       fid.size,
		MtimeNS:        fid.mtimeNS,
		ByteOffset:     prev.ByteOffset,
		LastLineNo:     prev.LastLineNo,
		LastSeq:        prev.LastSeq,
		Status:         domain.FileStatusError,
		LastError:      parseErr.Error(),
		UpdatedAt:      o.now().UTC().Format(time.RFC3339Nano),
	}
	if err := o.store.UpsertFileStateTx(ctx, tx, fs); err == nil {
		_ = tx.Commit()
	}
}

func buildSourceSet(sources []domain.Source) map[domain.Source]struct{} {
	set := make(map[domain.Source]struct{}, len(sources))
	for _, s := range sources {
		set[s] = struct{}{}
	}
	return set
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func earliestNonEmpty(values ...string) string {
	best := ""
	for _, v := range values {
		if v == "" {
			continue
		}
		if best == "" || v < best {
			best = v
		}
	}
	return best
}

func latestNonEmpty(values ...string) string {
	best := ""
	for _, v := range values {
		if v == "" {
			continue
		}
		if best == "" || v > best {
			best = v
		}
	}
	return best
}
