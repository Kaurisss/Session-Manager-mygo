package session

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type agySource struct {
	root       string
	canResume  bool
	privateDir string
}

func agySources() []agySource {
	home := HomeDir()
	geminiDir := filepath.Join(home, ".gemini")
	if env := strings.TrimSpace(os.Getenv("GEMINI_HOME")); env != "" {
		geminiDir = ExpandHome(env)
	}
	sources := []agySource{
		{root: filepath.Join(geminiDir, "antigravity-cli", "brain"), canResume: true},
		{root: filepath.Join(geminiDir, "antigravity", "brain"), canResume: true},
		{root: filepath.Join(geminiDir, "antigravity-acp", "brain"), canResume: false},
	}
	// CC Switch private API-key profiles: ~/.cc-switch/agy/<provider>/antigravity-cli/brain
	keyRoot := filepath.Join(home, ".cc-switch", "agy")
	if entries, err := os.ReadDir(keyRoot); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				dir := filepath.Join(keyRoot, e.Name())
				sources = append(sources, agySource{
					root:       filepath.Join(dir, "antigravity-cli", "brain"),
					canResume:  true,
					privateDir: dir,
				})
			}
		}
	}
	// T3 Code isolated ACP homes
	t3Home := filepath.Join(home, ".t3")
	if env := strings.TrimSpace(os.Getenv("T3CODE_HOME")); env != "" && os.Getenv("CC_SWITCH_TEST_HOME") == "" {
		t3Home = ExpandHome(env)
	}
	for _, stateDir := range []string{"userdata", "dev"} {
		instRoot := filepath.Join(t3Home, stateDir, "providers", "antigravity")
		if entries, err := os.ReadDir(instRoot); err == nil {
			for _, e := range entries {
				if e.IsDir() {
					sources = append(sources, agySource{
						root:      filepath.Join(instRoot, e.Name(), "antigravity-acp", "brain"),
						canResume: false,
					})
				}
			}
		}
	}
	return sources
}

func agyRoots() []string {
	var roots []string
	for _, s := range agySources() {
		roots = append(roots, s.root)
	}
	return roots
}

func isValidAgyID(id string) bool {
	if id == "" {
		return false
	}
	for _, r := range id {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-') {
			return false
		}
	}
	return true
}

func scanAgySessions() []SessionMeta {
	seen := make(map[string]bool)
	var out []SessionMeta

	for _, src := range agySources() {
		entries, err := os.ReadDir(src.root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			id := e.Name()
			if !isValidAgyID(id) || seen[id] {
				continue
			}
			txPath := filepath.Join(src.root, id, ".system_generated", "logs", "transcript_full.jsonl")
			if _, err := os.Stat(txPath); err != nil {
				txPath = filepath.Join(src.root, id, ".system_generated", "logs", "transcript.jsonl")
				if _, err2 := os.Stat(txPath); err2 != nil {
					continue
				}
			}
			meta, ok := parseAgySessionMeta(txPath, id, src)
			if !ok {
				continue
			}
			seen[id] = true
			out = append(out, meta)
		}
	}
	return out
}

func extractAgyUserRequest(raw string) string {
	const startTag = "<USER_REQUEST>"
	const endTag = "</USER_REQUEST>"
	if i := strings.Index(raw, startTag); i >= 0 {
		rest := raw[i+len(startTag):]
		if j := strings.Index(rest, endTag); j >= 0 {
			return strings.TrimSpace(rest[:j])
		}
		return strings.TrimSpace(rest)
	}
	return strings.TrimSpace(raw)
}

func readAgySteps(path string) ([]map[string]any, error) {
	byIdx := make(map[int]map[string]any)
	var keys []int
	fallbackIdx := 0
	err := ForEachJSONL(path, func(obj map[string]any) {
		idx := fallbackIdx
		if v, ok := obj["step_index"].(float64); ok {
			idx = int(v)
		} else {
			fallbackIdx++
		}
		if _, exists := byIdx[idx]; !exists {
			keys = append(keys, idx)
		}
		byIdx[idx] = obj
	})
	if err != nil {
		return nil, err
	}
	sort.Ints(keys)
	rows := make([]map[string]any, 0, len(keys))
	for _, k := range keys {
		rows = append(rows, byIdx[k])
	}
	return rows, nil
}

func parseAgySessionMeta(path, id string, src agySource) (SessionMeta, bool) {
	rows, err := readAgySteps(path)
	if err != nil || len(rows) == 0 {
		return SessionMeta{}, false
	}
	var firstPrompt, lastSummary, projectDir string
	var createdAt, lastActiveAt int64
	hasUser := false

	for _, row := range rows {
		ts := ParseTimestampMS(row["created_at"])
		if ts == 0 {
			ts = ParseTimestampMS(row["timestamp"])
		}
		if ts > 0 {
			if createdAt == 0 || ts < createdAt {
				createdAt = ts
			}
			if ts > lastActiveAt {
				lastActiveAt = ts
			}
		}
		if projectDir == "" {
			if cwd := strings.TrimSpace(asString(row["cwd"])); cwd != "" {
				projectDir = cwd
			}
		}
		typ := asString(row["type"])
		content := asString(row["content"])
		switch typ {
		case "USER_INPUT":
			hasUser = true
			req := extractAgyUserRequest(content)
			if req != "" {
				if firstPrompt == "" {
					firstPrompt = req
				}
				lastSummary = req
			}
		case "PLANNER_RESPONSE":
			if t := strings.TrimSpace(content); t != "" {
				lastSummary = t
			}
		}
	}
	if !hasUser && firstPrompt == "" {
		return SessionMeta{}, false
	}
	if lastActiveAt == 0 {
		if info, err := os.Stat(path); err == nil {
			lastActiveAt = info.ModTime().UnixMilli()
		}
	}
	title := firstPrompt
	if title == "" {
		title = PathBaseName(projectDir)
	}
	if title == "" {
		title = id
	}
	var resumeCmd string
	if src.canResume {
		if src.privateDir != "" {
			resumeCmd = fmt.Sprintf("agy --gemini_dir=%s --conversation=%s", ShellEscapePOSIX(src.privateDir), id)
		} else {
			resumeCmd = fmt.Sprintf("agy --conversation=%s", id)
		}
	}
	return SessionMeta{
		ProviderID:    "agy",
		SessionID:     id,
		Title:         TruncateRunes(title, TitleMaxChars),
		Summary:       TruncateRunes(lastSummary, SummaryMaxChars),
		ProjectDir:    projectDir,
		CreatedAt:     createdAt,
		LastActiveAt:  lastActiveAt,
		SourcePath:    path,
		ResumeCommand: resumeCmd,
	}, true
}

func loadAgyMessages(path string) ([]SessionMessage, error) {
	rows, err := readAgySteps(path)
	if err != nil {
		return nil, err
	}
	var messages []SessionMessage
	for _, row := range rows {
		ts := ParseTimestampMS(row["created_at"])
		if ts == 0 {
			ts = ParseTimestampMS(row["timestamp"])
		}
		typ := asString(row["type"])
		content := asString(row["content"])

		switch typ {
		case "USER_INPUT":
			req := extractAgyUserRequest(content)
			if req == "" {
				continue
			}
			messages = append(messages, NewMessageFromBlocks("user", ts, []SessionBlock{
				{Type: BlockText, Text: req},
			}))

		case "PLANNER_RESPONSE":
			var blocks []SessionBlock
			if thought := strings.TrimSpace(asString(row["thinking"])); thought != "" {
				prev, _, _ := PreviewChars(thought, ThinkingPreviewChars)
				blocks = append(blocks, SessionBlock{
					Type:     BlockThinking,
					Text:     prev,
					FullText: thought,
				})
			}
			if t := strings.TrimSpace(content); t != "" {
				blocks = append(blocks, SessionBlock{Type: BlockText, Text: t})
			}
			if toolCalls, ok := row["tool_calls"].([]any); ok {
				for idx, rawTC := range toolCalls {
					tc, ok := rawTC.(map[string]any)
					if !ok {
						continue
					}
					rawName := asString(tc["name"])
					callID := asString(tc["id"])
					if callID == "" {
						callID = fmt.Sprintf("agy-%v-%d", row["step_index"], idx)
					}
					argsMap, _ := tc["arguments"].(map[string]any)
					kind, server := NormalizeToolKind(rawName)
					title, detail := ExtractToolTitle(kind, rawName, argsMap)
					inPrev, inFull, inLen := FormatJSONPreview(tc["arguments"])
					blocks = append(blocks, SessionBlock{
						Type:          BlockToolCall,
						CallID:        callID,
						RawName:       rawName,
						ToolKind:      kind,
						Title:         title,
						Detail:        detail,
						Server:        server,
						InputPreview:  inPrev,
						InputFull:     inFull,
						InputTotalLen: inLen,
					})
				}
			}
			if len(blocks) == 0 {
				continue
			}
			m := NewMessageFromBlocks("assistant", ts, blocks)
			inTok := asUint64(row["input_tokens"])
			outTok := asUint64(row["output_tokens"])
			cacheTok := asUint64(row["cache_read_tokens"])
			model := asString(row["model"])
			if model != "" || inTok > 0 || outTok > 0 || cacheTok > 0 {
				m.Meta = &MessageMeta{
					Model:           model,
					InputTokens:     inTok,
					OutputTokens:    outTok,
					CacheReadTokens: cacheTok,
				}
			}
			messages = append(messages, m)

		default:
			// Tool execution steps (e.g. RUN_COMMAND, VIEW_FILE, EDIT_FILE, TOOL_RESULT, etc.)
			toolName := asString(row["tool_name"])
			if toolName == "" {
				toolName = typ
			}
			if toolName == "" || toolName == "SYSTEM" || toolName == "CHECKPOINT" {
				continue
			}
			callID := asString(row["tool_call_id"])
			if callID == "" {
				callID = fmt.Sprintf("agy-step-%v", row["step_index"])
			}
			kind, server := NormalizeToolKind(toolName)
			argsMap, _ := row["arguments"].(map[string]any)
			title, detail := ExtractToolTitle(kind, toolName, argsMap)
			if title == toolName && content != "" {
				title = TruncateRunes(firstNonEmptyLine(content), 160)
			}
			inPrev, inFull, inLen := FormatJSONPreview(row["arguments"])
			if asString(row["tool_call_id"]) == "" {
				// Emit paired call + result for standalone step records
				messages = append(messages, NewMessageFromBlocks("assistant", ts, []SessionBlock{
					{
						Type:          BlockToolCall,
						CallID:        callID,
						RawName:       toolName,
						ToolKind:      kind,
						Title:         title,
						Detail:        detail,
						Server:        server,
						InputPreview:  inPrev,
						InputFull:     inFull,
						InputTotalLen: inLen,
					},
				}))
			}
			output := content
			if output == "" {
				output = ExtractText(row["output"])
			}
			status := ToolSuccess
			st := strings.ToUpper(asString(row["status"]))
			if st == "ERROR" || st == "FAILED" {
				status = ToolError
			} else if st == "CANCELED" || st == "CANCELLED" {
				status = ToolInterrupted
			}
			prev, totalLen, lineCount, truncated := PreviewText(output, ResultPreviewLines, ResultPreviewChars)
			messages = append(messages, NewMessageFromBlocks("tool", ts, []SessionBlock{
				{
					Type:      BlockToolResult,
					CallID:    callID,
					Status:    status,
					Preview:   prev,
					FullText:  output,
					TotalLen:  totalLen,
					LineCount: lineCount,
					Truncated: truncated,
				},
			}))
		}
	}
	AssignTurnIDs(messages)
	return messages, nil
}

func deleteAgySession(validatedPath, sessionID string) error {
	norm := strings.ReplaceAll(validatedPath, "\\", "/")
	if !strings.Contains(norm, "/antigravity-cli/brain/") {
		return fmt.Errorf("only Antigravity CLI sessions can be deleted here")
	}
	// validatedPath is <root>/<id>/.system_generated/logs/transcript_full.jsonl
	convDir := filepath.Dir(filepath.Dir(filepath.Dir(validatedPath)))
	if filepath.Base(convDir) != sessionID {
		return fmt.Errorf("Antigravity session ID mismatch: expected %s, got %s", sessionID, filepath.Base(convDir))
	}
	return os.RemoveAll(convDir)
}
