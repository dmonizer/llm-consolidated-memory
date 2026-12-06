package domain

import "strings"

type Source string

const (
	SourceCodex       Source = "codex"
	SourceAntigravity Source = "antigravity"
	SourceAiharn      Source = "aiharn"
)

func AllSources() []Source {
	return []Source{SourceCodex, SourceAntigravity, SourceAiharn}
}

func ParseSource(raw string) (Source, bool) {
	switch Source(strings.ToLower(strings.TrimSpace(raw))) {
	case SourceCodex:
		return SourceCodex, true
	case SourceAntigravity:
		return SourceAntigravity, true
	case SourceAiharn:
		return SourceAiharn, true
	default:
		return "", false
	}
}

func ConversationID(source Source, nativeID string) string {
	return string(source) + ":" + nativeID
}

type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
	RoleReasoning Role = "reasoning"
	RoleSystem    Role = "system"
)

type EntryKind string

const (
	KindMessage       EntryKind = "message"
	KindReasoning     EntryKind = "reasoning"
	KindToolCall      EntryKind = "tool_call"
	KindToolResult    EntryKind = "tool_result"
	KindCheckpoint    EntryKind = "checkpoint"
	KindTask          EntryKind = "task"
	KindSystemPrompt  EntryKind = "system_prompt"
	KindSystemContext EntryKind = "system_context"
	KindSystemMessage EntryKind = "system_message"
	KindMeta          EntryKind = "meta"
)

type SummarySource string

const (
	SummaryNone       SummarySource = "none"
	SummaryNative     SummarySource = "native"
	SummaryExtractive SummarySource = "extractive"
	SummaryLLM        SummarySource = "llm"
)

type FileStatus string

const (
	FileStatusOK    FileStatus = "ok"
	FileStatusError FileStatus = "error"
)

type Conversation struct {
	ID                   string        `json:"id"`
	Source               Source        `json:"source"`
	NativeID             string        `json:"native_id"`
	ParentID             string        `json:"parent_id,omitempty"`
	SourcePath           string        `json:"source_path"`
	Workspace            string        `json:"workspace,omitempty"`
	Title                string        `json:"title,omitempty"`
	Summary              string        `json:"summary,omitempty"`
	SummarySource        SummarySource `json:"summary_source"`
	SummarizedThroughSeq int           `json:"summarized_through_seq"`
	Model                string        `json:"model,omitempty"`
	StartedAt            string        `json:"started_at,omitempty"`
	UpdatedAt            string        `json:"updated_at,omitempty"`
	EntryCount           int           `json:"entry_count"`
	UserTurnCount        int           `json:"user_turn_count"`
	MetadataJSON         string        `json:"metadata_json,omitempty"`
}

type Entry struct {
	ID               int64     `json:"id,omitempty"`
	ConversationID   string    `json:"conversation_id"`
	Seq              int       `json:"seq"`
	SourceLine       int       `json:"source_line"`
	SourceByteOffset int64     `json:"source_byte_offset"`
	Timestamp        string    `json:"timestamp,omitempty"`
	Role             Role      `json:"role"`
	Kind             EntryKind `json:"kind"`
	AgentID          string    `json:"agent_id,omitempty"`
	ToolName         string    `json:"tool_name,omitempty"`
	CallID           string    `json:"call_id,omitempty"`
	Text             string    `json:"text"`
	Truncated        bool      `json:"truncated,omitempty"`
	Searchable       bool      `json:"searchable"`
}

type FileState struct {
	FilePath       string     `json:"file_path"`
	Source         Source     `json:"source"`
	RootLabel      string     `json:"root_label"`
	ConversationID string     `json:"conversation_id"`
	Inode          uint64     `json:"inode"`
	Device         uint64     `json:"device"`
	FileSize       int64      `json:"file_size"`
	MtimeNS        int64      `json:"mtime_ns"`
	ByteOffset     int64      `json:"byte_offset"`
	LastLineNo     int        `json:"last_line_no"`
	LastSeq        int        `json:"last_seq"`
	Status         FileStatus `json:"status"`
	LastError      string     `json:"last_error,omitempty"`
	UpdatedAt      string     `json:"updated_at"`
}

type Anchor struct {
	Seq        int       `json:"seq"`
	SourceLine int       `json:"source_line"`
	Timestamp  string    `json:"timestamp,omitempty"`
	Role       Role      `json:"role"`
	Kind       EntryKind `json:"kind"`
	ToolName   string    `json:"tool_name,omitempty"`
	Snippet    string    `json:"snippet"`
	Score      float64   `json:"score"`
}

type SearchQuery struct {
	Query            string
	Literal          bool
	Sources          []Source
	Workspace        string
	Roles            []Role
	Kinds            []EntryKind
	After            string
	Before           string
	IncludeTools     bool
	IncludeReasoning bool
	Limit            int
	HitsPerConv      int
}

type SearchHit struct {
	Conversation Conversation `json:"conversation"`
	Score        float64      `json:"score"`
	Anchors      []Anchor     `json:"anchors"`
}

type SearchResult struct {
	Query         string      `json:"query"`
	EffectiveFTS  string      `json:"effective_fts"`
	FallbackUsed  bool        `json:"fallback_used,omitempty"`
	TotalReturned int         `json:"total_returned"`
	Hits          []SearchHit `json:"hits"`
}

type ListFilter struct {
	Sources   []Source
	Workspace string
	After     string
	Before    string
	Limit     int
}

type ReadMode string

const (
	ReadModeSeq      ReadMode = "seq"
	ReadModeAround   ReadMode = "around"
	ReadModeLines    ReadMode = "lines"
	ReadModeRawLines ReadMode = "raw_lines"
)

type ReadRequest struct {
	ConversationRef  string
	Mode             ReadMode
	FromSeq          int
	ToSeq            int
	AroundSeq        int
	Context          int
	StartLine        int
	EndLine          int
	Roles            []Role
	Kinds            []EntryKind
	HideTools        bool
	HideReasoning    bool
	MaxEntryChars    int
}

type RenderedLine struct {
	LineNumber int    `json:"line_number"`
	Text       string `json:"text"`
}

type RawLine struct {
	LineNumber int    `json:"line_number"`
	ByteOffset int64  `json:"byte_offset"`
	Text       string `json:"text"`
}

type ReadSlice struct {
	Conversation  Conversation   `json:"conversation"`
	Mode          ReadMode       `json:"mode"`
	Entries       []Entry        `json:"entries,omitempty"`
	RenderedLines []RenderedLine `json:"rendered_lines,omitempty"`
	RawLines      []RawLine      `json:"raw_lines,omitempty"`
	TotalEntries  int            `json:"total_entries"`
	TotalLines    int            `json:"total_lines,omitempty"`
	From          int            `json:"from"`
	To            int            `json:"to"`
	HasMore       bool           `json:"has_more"`
	NextFrom      int            `json:"next_from,omitempty"`
}

type SourceStats struct {
	Source            Source `json:"source"`
	ConversationCount int    `json:"conversation_count"`
	EntryCount        int    `json:"entry_count"`
	FileCount         int    `json:"file_count"`
	ErrorFileCount    int    `json:"error_file_count"`
	LastUpdatedAt     string `json:"last_updated_at,omitempty"`
}

type StatusReport struct {
	DBPath            string        `json:"db_path"`
	DBSizeBytes       int64         `json:"db_size_bytes"`
	TotalConversations int          `json:"total_conversations"`
	TotalEntries      int           `json:"total_entries"`
	Sources           []SourceStats `json:"sources"`
	ErroredFiles      []FileState   `json:"errored_files,omitempty"`
}

type DoctorCheck struct {
	Name    string `json:"name"`
	OK      bool   `json:"ok"`
	Details string `json:"details"`
}

type DoctorReport struct {
	OK     bool          `json:"ok"`
	Checks []DoctorCheck `json:"checks"`
}
