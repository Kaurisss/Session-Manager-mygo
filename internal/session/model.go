package session

import "strings"

// SessionMeta describes a discovered local session across supported AI tools.
type SessionMeta struct {
	ProviderID    string `json:"providerId"`
	SessionID     string `json:"sessionId"`
	Title         string `json:"title,omitempty"`
	Summary       string `json:"summary,omitempty"`
	ProjectDir    string `json:"projectDir,omitempty"`
	CreatedAt     int64  `json:"createdAt,omitempty"`
	LastActiveAt  int64  `json:"lastActiveAt,omitempty"`
	SourcePath    string `json:"sourcePath,omitempty"`
	ResumeCommand string `json:"resumeCommand,omitempty"`
}

// Key uniquely identifies a session row across providers and paths.
func (s SessionMeta) Key() string {
	return s.ProviderID + ":" + s.SessionID + ":" + s.SourcePath
}

// ContentKey matches a session with full-text search hits.
func (s SessionMeta) ContentKey() string {
	return s.ProviderID + ":" + s.SourcePath
}

// SortTime returns the primary timestamp used for ordering (ms since epoch).
func (s SessionMeta) SortTime() int64 {
	if s.LastActiveAt > 0 {
		return s.LastActiveAt
	}
	return s.CreatedAt
}

// DisplayTitle resolves title fallback: explicit title -> project basename -> short ID.
func (s SessionMeta) DisplayTitle() string {
	if t := strings.TrimSpace(s.Title); t != "" {
		return t
	}
	if base := PathBaseName(s.ProjectDir); base != "" {
		return base
	}
	if len(s.SessionID) > 8 {
		return s.SessionID[:8]
	}
	return s.SessionID
}

// LastText returns summary if it differs from DisplayTitle.
func (s SessionMeta) LastText() string {
	sum := strings.TrimSpace(s.Summary)
	if sum == "" || sum == strings.TrimSpace(s.DisplayTitle()) {
		return ""
	}
	return sum
}

// IsArchived reports whether the session lives in an archived_sessions directory.
func (s SessionMeta) IsArchived() bool {
	if s.ProviderID != "codex" && s.ProviderID != "grokbuild" {
		return false
	}
	norm := strings.ReplaceAll(s.SourcePath, "\\", "/")
	return strings.Contains(norm, "/archived_sessions/")
}

// BlockType classifies a structured SessionBlock.
type BlockType string

const (
	BlockText       BlockType = "text"
	BlockThinking   BlockType = "thinking"
	BlockToolCall   BlockType = "tool_call"
	BlockToolResult BlockType = "tool_result"
	BlockImage      BlockType = "image"
	BlockEvent      BlockType = "event"
	BlockStep       BlockType = "step"
)

// ToolKind categorizes tool invocations across providers.
type ToolKind string

const (
	ToolShell  ToolKind = "shell"
	ToolRead   ToolKind = "read"
	ToolSearch ToolKind = "search"
	ToolEdit   ToolKind = "edit"
	ToolWrite  ToolKind = "write"
	ToolWeb    ToolKind = "web"
	ToolMCP    ToolKind = "mcp"
	ToolAgent  ToolKind = "agent"
	ToolAsk    ToolKind = "ask"
	ToolTodo   ToolKind = "todo"
	ToolOther  ToolKind = "other"
)

// ToolStatus represents the outcome of a tool call.
type ToolStatus string

const (
	ToolSuccess     ToolStatus = "success"
	ToolError       ToolStatus = "error"
	ToolInterrupted ToolStatus = "interrupted"
	ToolPending     ToolStatus = "pending"
	ToolUnknown     ToolStatus = "unknown"
)

// EventKind categorizes timeline/session events.
type EventKind string

const (
	EventAborted       EventKind = "aborted"
	EventCompaction    EventKind = "compaction"
	EventModelChange   EventKind = "model_change"
	EventThinkingLevel EventKind = "thinking_level"
	EventHook          EventKind = "hook"
	EventPrLink        EventKind = "pr_link"
	EventSlashCommand  EventKind = "slash_command"
	EventInfo          EventKind = "info"
	EventError         EventKind = "error"
	EventSubAgent      EventKind = "sub_agent"
	EventGoal          EventKind = "goal"
	EventOther         EventKind = "other"
)

// DiffOp classifies a file edit operation.
type DiffOp string

const (
	DiffAdd    DiffOp = "add"
	DiffUpdate DiffOp = "update"
	DiffDelete DiffOp = "delete"
	DiffRename DiffOp = "rename"
)

// DiffFile summarizes changes to one file.
type DiffFile struct {
	Path    string `json:"path"`
	Op      DiffOp `json:"op"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
}

// DiffSummary holds aggregated diff counts and optional before/after or patch text.
type DiffSummary struct {
	Files   []DiffFile `json:"files,omitempty"`
	Added   int        `json:"added"`
	Removed int        `json:"removed"`
	OldText string     `json:"oldText,omitempty"`
	NewText string     `json:"newText,omitempty"`
	Patch   string     `json:"patch,omitempty"`
}

// MessageMeta captures model and token usage attached to an assistant message.
type MessageMeta struct {
	Model            string  `json:"model,omitempty"`
	InputTokens      uint64  `json:"inputTokens,omitempty"`
	OutputTokens     uint64  `json:"outputTokens,omitempty"`
	CacheReadTokens  uint64  `json:"cacheReadTokens,omitempty"`
	CacheWriteTokens uint64  `json:"cacheWriteTokens,omitempty"`
	ReasoningTokens  uint64  `json:"reasoningTokens,omitempty"`
	CostUSD          float64 `json:"costUsd,omitempty"`
	DurationMS       uint64  `json:"durationMs,omitempty"`
	StopReason       string  `json:"stopReason,omitempty"`
}

// SessionBlock is one structured content block inside a SessionMessage.
type SessionBlock struct {
	Type BlockType `json:"type"`

	// Text / Thinking / Event
	Text       string `json:"text,omitempty"`
	Summary    string `json:"summary,omitempty"`
	Redacted   bool   `json:"redacted,omitempty"`
	DurationMS uint64 `json:"durationMs,omitempty"`

	// ToolCall
	CallID        string       `json:"callId,omitempty"`
	RawName       string       `json:"rawName,omitempty"`
	ToolKind      ToolKind     `json:"kind,omitempty"`
	Title         string       `json:"title,omitempty"`
	Detail        string       `json:"detail,omitempty"`
	Server        string       `json:"server,omitempty"`
	InputPreview  string       `json:"inputPreview,omitempty"`
	InputFull     string       `json:"inputFull,omitempty"`
	InputTotalLen int          `json:"inputTotalLen,omitempty"`
	Diff          *DiffSummary `json:"diff,omitempty"`
	ByUser        bool         `json:"byUser,omitempty"`

	// ToolResult
	Status    ToolStatus `json:"status,omitempty"`
	Preview   string     `json:"preview,omitempty"`
	FullText  string     `json:"fullText,omitempty"`
	TotalLen  int        `json:"totalLen,omitempty"`
	LineCount int        `json:"lineCount,omitempty"`
	Truncated bool       `json:"truncated,omitempty"`
	ExitCode  *int       `json:"exitCode,omitempty"`
	SavedPath string     `json:"savedPath,omitempty"`

	// Image
	MediaType string `json:"mediaType,omitempty"`
	ImageSize int    `json:"imageSize,omitempty"`
	ImagePath string `json:"imagePath,omitempty"`
	Alt       string `json:"alt,omitempty"`

	// Event
	EventKind EventKind `json:"eventKind,omitempty"`
	URL       string    `json:"url,omitempty"`

	// Step (OpenCode)
	StepPhase string  `json:"stepPhase,omitempty"`
	Tokens    uint64  `json:"tokens,omitempty"`
	CostUSD   float64 `json:"costUsd,omitempty"`
	Reason    string  `json:"reason,omitempty"`
}

// SessionMessage is a single normalized conversation entry.
type SessionMessage struct {
	Role     string         `json:"role"`
	Content  string         `json:"content,omitempty"`
	TS       int64          `json:"ts,omitempty"`
	ID       string         `json:"id,omitempty"`
	TurnID   string         `json:"turnId,omitempty"`
	Injected bool           `json:"injected,omitempty"`
	Blocks   []SessionBlock `json:"blocks,omitempty"`
	Meta     *MessageMeta   `json:"meta,omitempty"`
}

// IsEmpty reports whether the message has no renderable blocks or text.
func (m SessionMessage) IsEmpty() bool {
	return len(m.Blocks) == 0 && strings.TrimSpace(m.Content) == ""
}

// PlainText joins all Text blocks or falls back to Content.
func (m SessionMessage) PlainText() string {
	if len(m.Blocks) == 0 {
		return m.Content
	}
	var parts []string
	for _, b := range m.Blocks {
		if b.Type == BlockText && strings.TrimSpace(b.Text) != "" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n\n")
}

// NewMessageFromBlocks constructs a SessionMessage with projected plain text.
func NewMessageFromBlocks(role string, ts int64, blocks []SessionBlock) SessionMessage {
	return SessionMessage{
		Role:    role,
		Content: ProjectContent(blocks),
		TS:      ts,
		Blocks:  blocks,
	}
}

// ProjectContent generates the legacy plain-text projection from structured blocks.
func ProjectContent(blocks []SessionBlock) string {
	var parts []string
	for _, b := range blocks {
		var part string
		switch b.Type {
		case BlockText:
			part = b.Text
		case BlockToolCall:
			if b.Title == "" {
				part = "[Tool: " + b.RawName + "]"
			} else {
				part = "[Tool: " + b.RawName + "] " + b.Title
			}
		case BlockToolResult:
			part = b.Preview
		case BlockImage:
			part = "[Image: " + b.MediaType + "]"
		case BlockEvent:
			part = b.Text
		default:
			continue
		}
		if strings.TrimSpace(part) != "" {
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, "\n\n")
}

// DeleteSessionRequest identifies a session to delete.
type DeleteSessionRequest struct {
	ProviderID string
	SessionID  string
	SourcePath string
}

// DeleteSessionOutcome reports the result of deleting one session.
type DeleteSessionOutcome struct {
	ProviderID string
	SessionID  string
	SourcePath string
	Success    bool
	Error      string
}
