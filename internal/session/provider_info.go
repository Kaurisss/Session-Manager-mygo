package session

import "strings"

// ProviderInfo describes metadata, default paths, deletion policy, and reader style for a provider.
type ProviderInfo struct {
	ID                string
	DisplayName       string
	DefaultPaths      []string
	NativeDeleteHint  string // Non-empty means CC Switch / Session Manager refuses direct deletion.
	DeleteConsequence string
	NoResumeReason    string
	AccentHex         string
	StyleID           string // "claude", "codex", "gemini", "opencode", "pi", or "generic"
}

// AgentReaderStyle configures reader glyphs, tool verbs, and step-merging rules per agent family.
type AgentReaderStyle struct {
	ID                string
	AccentHex         string
	AssistantGlyph    string
	UserGlyph         string
	StepSuccess       string
	StepError         string
	StepPending       string
	StepInterrupted   string
	ThinkingGlyph     string
	ThinkingLabel     string
	TitleFormat       string // "call" | "verb" | "icon"
	Verbs             map[ToolKind]string
	MergeReadSearch   bool
	MergeMCPSameSrv   bool
	ShowDiffCounts    bool
	ShowStepCost      bool
	MonoTitles        bool
}

// AllProviders lists all 17 AI tools supported by CC Switch Session Manager in canonical order.
var AllProviders = []ProviderInfo{
	{
		ID:                "claude",
		DisplayName:       "Claude Code",
		DefaultPaths:      []string{"~/.claude/projects"},
		DeleteConsequence: "删除会话文件和同名附属目录。Claude Code 的 Agents 面板里可能还会留一条记录。",
		AccentHex:         "#d97757",
		StyleID:           "claude",
	},
	{
		ID:                "codex",
		DisplayName:       "Codex",
		DefaultPaths:      []string{"~/.codex/sessions", "~/.codex/archived_sessions"},
		DeleteConsequence: "只删除这一个会话文件。Codex 桌面版的任务列表里可能仍显示它，点开会提示无法继续。",
		AccentHex:         "#10a37f",
		StyleID:           "codex",
	},
	{
		ID:                "opencode",
		DisplayName:       "OpenCode",
		DefaultPaths:      []string{"~/.local/share/opencode"},
		DeleteConsequence: "从 OpenCode 的本地记录中永久删除。",
		AccentHex:         "#6366f1",
		StyleID:           "opencode",
	},
	{
		ID:                "hermes",
		DisplayName:       "Hermes",
		DefaultPaths:      []string{"~/.hermes/state.db", "~/.hermes/sessions"},
		DeleteConsequence: "从 Hermes 的本地记录中永久删除。",
		NoResumeReason:    "暂不支持从命令行恢复 Hermes 会话",
		AccentHex:         "#8b5cf6",
		StyleID:           "generic",
	},
	{
		ID:                "gemini",
		DisplayName:       "Gemini CLI",
		DefaultPaths:      []string{"~/.gemini/tmp/<project>/chats"},
		DeleteConsequence: "从 Gemini CLI 的本地记录中永久删除。",
		AccentHex:         "#3b82f6",
		StyleID:           "gemini",
	},
	{
		ID:                "pi",
		DisplayName:       "Pi",
		DefaultPaths:      []string{"~/.pi/agent/sessions"},
		DeleteConsequence: "从 Pi 的本地记录中永久删除。",
		AccentHex:         "#ec4899",
		StyleID:           "pi",
	},
	{
		ID:                "omp",
		DisplayName:       "Oh My Pi",
		DefaultPaths:      []string{"~/.omp/agent/sessions"},
		DeleteConsequence: "从 Oh My Pi 的本地记录中永久删除。",
		AccentHex:         "#f43f5e",
		StyleID:           "pi",
	},
	{
		ID:                "grokbuild",
		DisplayName:       "Grok Build",
		DefaultPaths:      []string{"~/.grok/sessions", "~/.grok/archived_sessions"},
		DeleteConsequence: "删除这个会话的整个目录。",
		AccentHex:         "#64748b",
		StyleID:           "generic",
	},
	{
		ID:                "openclaw",
		DisplayName:       "OpenClaw",
		DefaultPaths:      []string{"~/.openclaw/agents/<agent>/sessions"},
		DeleteConsequence: "删除会话文件并清理 sessions.json 索引。",
		NoResumeReason:    "OpenClaw 会话由网关管理，不能在终端恢复",
		AccentHex:         "#f97316",
		StyleID:           "generic",
	},
	{
		ID:               "mcode",
		DisplayName:      "MiniMax Code",
		DefaultPaths:     []string{"~/.minimax"},
		NativeDeleteHint: "请在 MiniMax Code 中删除，以保持运行态与历史一致",
		AccentHex:        "#06b6d4",
		StyleID:          "generic",
	},
	{
		ID:                "kimi",
		DisplayName:       "Kimi Code",
		DefaultPaths:      []string{"~/.kimi-code/sessions"},
		DeleteConsequence: "从 Kimi Code 的本地记录中永久删除。",
		AccentHex:         "#0ea5e9",
		StyleID:           "generic",
	},
	{
		ID:               "codebuddy",
		DisplayName:      "CodeBuddy",
		DefaultPaths:     []string{"~/.codebuddy/projects"},
		NativeDeleteHint: "请在 CodeBuddy 中管理（后台任务与文件历史引用该记录）",
		AccentHex:        "#22c55e",
		StyleID:          "generic",
	},
	{
		ID:               "dsh",
		DisplayName:      "DeepSeek Harness",
		DefaultPaths:     []string{"~/.dsh/sessions/<project>/<session>/session.v*.jsonl[.zstd]"},
		NativeDeleteHint: "请在 DeepSeek Harness 中删除，以保持原生历史一致",
		NoResumeReason:   "DeepSeek Harness 会话请在原生 Web UI 中恢复",
		AccentHex:        "#4f46e5",
		StyleID:          "generic",
	},
	{
		ID:                "agy",
		DisplayName:       "Antigravity",
		DefaultPaths:      []string{"~/.gemini/antigravity-cli/brain/<conversation>/.system_generated/logs", "~/.gemini/antigravity/brain/<conversation>/.system_generated/logs", "~/.gemini/antigravity-acp/brain/<conversation>/.system_generated/logs"},
		DeleteConsequence: "删除 Antigravity CLI 会话目录及相关记录。",
		AccentHex:         "#7c3aed",
		StyleID:           "generic",
	},
	{
		ID:               "copilot",
		DisplayName:      "GitHub Copilot CLI",
		DefaultPaths:     []string{"~/.copilot/session-state"},
		NativeDeleteHint: "请在 GitHub Copilot CLI 中删除，以保持会话索引一致",
		AccentHex:        "#6e40c9",
		StyleID:          "generic",
	},
	{
		ID:               "workbuddy",
		DisplayName:      "WorkBuddy",
		DefaultPaths:     []string{"~/.workbuddy/projects"},
		NativeDeleteHint: "请在 WorkBuddy 中删除，以保持其会话列表与历史一致",
		NoResumeReason:   "WorkBuddy 没有 CLI 恢复命令",
		AccentHex:        "#14b8a6",
		StyleID:          "generic",
	},
	{
		ID:               "zcode",
		DisplayName:      "ZCode",
		DefaultPaths:     []string{"~/.zcode/cli/db/db.sqlite"},
		NativeDeleteHint: "请在 ZCode 中删除，以保持历史和用量记录一致",
		NoResumeReason:   "ZCode 桌面端不提供 CLI 恢复命令",
		AccentHex:        "#eab308",
		StyleID:          "opencode",
	},
}

var providerMap = func() map[string]ProviderInfo {
	m := make(map[string]ProviderInfo, len(AllProviders))
	for _, p := range AllProviders {
		m[p.ID] = p
	}
	return m
}()

// GetProviderInfo returns metadata for providerID, or a generic fallback.
func GetProviderInfo(providerID string) ProviderInfo {
	if info, ok := providerMap[providerID]; ok {
		return info
	}
	return ProviderInfo{
		ID:                providerID,
		DisplayName:       providerID,
		DeleteConsequence: "从本地记录中永久删除。",
		AccentHex:         "#64748b",
		StyleID:           "generic",
	}
}

// NativeDeleteHint returns a non-empty explanation when a session cannot be deleted directly.
func NativeDeleteHint(s SessionMeta) string {
	if s.SourcePath == "" {
		return "该会话没有可删除的本地源文件"
	}
	if s.ProviderID == "agy" {
		norm := strings.ReplaceAll(s.SourcePath, "\\", "/")
		if !strings.Contains(norm, "/antigravity-cli/brain/") {
			return "IDE / ACP 会话的索引由原软件维护，请在对应客户端中删除"
		}
		return ""
	}
	return GetProviderInfo(s.ProviderID).NativeDeleteHint
}

// CanDeleteSession reports whether the app can safely delete this session from disk.
func CanDeleteSession(s SessionMeta) bool {
	return s.SourcePath != "" && NativeDeleteHint(s) == ""
}

// NoResumeReason returns a user-friendly explanation when ResumeCommand is empty.
func NoResumeReason(s SessionMeta) string {
	if s.ResumeCommand != "" {
		return ""
	}
	if r := GetProviderInfo(s.ProviderID).NoResumeReason; r != "" {
		return r
	}
	return "此会话暂不支持命令行恢复"
}

var readerStyles = map[string]AgentReaderStyle{
	"claude": {
		ID:              "claude",
		AccentHex:       "#d97757",
		AssistantGlyph:  "⏺",
		UserGlyph:       ">",
		StepSuccess:     "⏺",
		StepError:       "⏺",
		StepPending:     "⏺",
		StepInterrupted: "⏺",
		ThinkingGlyph:   "✻",
		ThinkingLabel:   "思考过程",
		TitleFormat:     "call",
		Verbs:           map[ToolKind]string{},
		MergeMCPSameSrv: true,
		ShowDiffCounts:  true,
		MonoTitles:      true,
	},
	"codex": {
		ID:              "codex",
		AccentHex:       "#10a37f",
		AssistantGlyph:  "•",
		UserGlyph:       "›",
		StepSuccess:     "•",
		StepError:       "•",
		StepPending:     "•",
		StepInterrupted: "•",
		ThinkingGlyph:   "•",
		ThinkingLabel:   "推理",
		TitleFormat:     "verb",
		Verbs: map[ToolKind]string{
			ToolShell:  "Ran",
			ToolRead:   "Read",
			ToolSearch: "Search",
			ToolEdit:   "Edited",
			ToolWrite:  "Added",
			ToolWeb:    "Searched",
			ToolMCP:    "Called",
			ToolAgent:  "Spawned agent",
			ToolAsk:    "Asked",
			ToolTodo:   "Updated plan",
		},
		MergeReadSearch: true,
		ShowDiffCounts:  true,
		MonoTitles:      false,
	},
	"gemini": {
		ID:              "gemini",
		AccentHex:       "#3b82f6",
		AssistantGlyph:  "✦",
		UserGlyph:       ">",
		StepSuccess:     "✓",
		StepError:       "×",
		StepPending:     "○",
		StepInterrupted: "−",
		ThinkingGlyph:   "✦",
		ThinkingLabel:   "思考",
		TitleFormat:     "verb",
		Verbs: map[ToolKind]string{
			ToolShell:  "Shell",
			ToolRead:   "ReadFile",
			ToolSearch: "Search",
			ToolEdit:   "Edit",
			ToolWrite:  "WriteFile",
			ToolWeb:    "WebFetch",
			ToolMCP:    "MCP",
			ToolAgent:  "Agent",
			ToolAsk:    "Ask",
			ToolTodo:   "Todos",
		},
		ShowDiffCounts: true,
		MonoTitles:     true,
	},
	"opencode": {
		ID:              "opencode",
		AccentHex:       "#6366f1",
		AssistantGlyph:  "",
		UserGlyph:       "",
		StepSuccess:     "✓",
		StepError:       "✗",
		StepPending:     "~",
		StepInterrupted: "✗",
		ThinkingGlyph:   "",
		ThinkingLabel:   "思考",
		TitleFormat:     "icon",
		Verbs: map[ToolKind]string{
			ToolShell:  "Shell",
			ToolRead:   "Read",
			ToolSearch: "Grep",
			ToolEdit:   "Edit",
			ToolWrite:  "Wrote",
			ToolWeb:    "WebFetch",
			ToolAgent:  "Task",
			ToolAsk:    "Asked",
			ToolTodo:   "Todos",
		},
		ShowDiffCounts: true,
		ShowStepCost:   true,
		MonoTitles:     true,
	},
	"pi": {
		ID:              "pi",
		AccentHex:       "#ec4899",
		AssistantGlyph:  "",
		UserGlyph:       "",
		StepSuccess:     "●",
		StepError:       "●",
		StepPending:     "●",
		StepInterrupted: "●",
		ThinkingGlyph:   "",
		ThinkingLabel:   "思考",
		TitleFormat:     "verb",
		Verbs: map[ToolKind]string{
			ToolShell:  "bash",
			ToolRead:   "read",
			ToolSearch: "grep",
			ToolEdit:   "edit",
			ToolWrite:  "write",
			ToolWeb:    "fetch",
		},
		ShowDiffCounts: true,
		MonoTitles:     true,
	},
	"generic": {
		ID:              "generic",
		AccentHex:       "#64748b",
		AssistantGlyph:  "•",
		UserGlyph:       "",
		StepSuccess:     "•",
		StepError:       "•",
		StepPending:     "•",
		StepInterrupted: "•",
		ThinkingGlyph:   "•",
		ThinkingLabel:   "思考",
		TitleFormat:     "verb",
		Verbs: map[ToolKind]string{
			ToolShell:  "运行",
			ToolRead:   "读取",
			ToolSearch: "搜索",
			ToolEdit:   "编辑",
			ToolWrite:  "写入",
			ToolWeb:    "联网",
			ToolMCP:    "调用",
			ToolAgent:  "子代理",
			ToolAsk:    "询问",
			ToolTodo:   "任务",
			ToolOther:  "工具",
		},
		ShowDiffCounts: true,
		MonoTitles:     true,
	},
}

// GetReaderStyle returns the reader styling configuration for a provider.
func GetReaderStyle(providerID string) AgentReaderStyle {
	info := GetProviderInfo(providerID)
	if st, ok := readerStyles[info.StyleID]; ok {
		return st
	}
	return readerStyles["generic"]
}
