package session

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var uuidRegexp = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)

func codexConfigDir() string {
	if env := strings.TrimSpace(os.Getenv("CODEX_HOME")); env != "" {
		return ExpandHome(env)
	}
	return filepath.Join(HomeDir(), ".codex")
}

func codexRoots() []string {
	cfg := codexConfigDir()
	return []string{
		filepath.Join(cfg, "sessions"),
		filepath.Join(cfg, "archived_sessions"),
	}
}

func scanCodexSessions() []SessionMeta {
	cfg := codexConfigDir()
	titles := loadCodexThreadTitles(cfg)

	seenStem := make(map[string]string)
	var ordered []string
	for _, root := range codexRoots() {
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			lower := strings.ToLower(p)
			if !strings.HasSuffix(lower, ".jsonl") && !strings.HasSuffix(lower, ".jsonl.zst") {
				return nil
			}
			stem := strings.TrimSuffix(p, ".zst")
			if prev, exists := seenStem[stem]; exists {
				// Prefer uncompressed .jsonl if both exist.
				if strings.HasSuffix(strings.ToLower(prev), ".zst") && !strings.HasSuffix(lower, ".zst") {
					seenStem[stem] = p
				}
				return nil
			}
			seenStem[stem] = p
			ordered = append(ordered, stem)
			return nil
		})
	}

	var out []SessionMeta
	for _, stem := range ordered {
		p := seenStem[stem]
		meta, ok := parseCodexSessionMeta(p)
		if !ok {
			continue
		}
		if t, found := titles[meta.SessionID]; found && strings.TrimSpace(t) != "" {
			meta.Title = TruncateRunes(t, TitleMaxChars)
		}
		out = append(out, meta)
	}
	return out
}

func loadCodexThreadTitles(cfgDir string) map[string]string {
	titles := make(map[string]string)
	indexPath := filepath.Join(cfgDir, "session_index.jsonl")
	_ = ForEachJSONL(indexPath, func(obj map[string]any) {
		id := strings.TrimSpace(asString(obj["id"]))
		name := strings.TrimSpace(asString(obj["thread_name"]))
		if id != "" && name != "" {
			titles[id] = name
		}
	})
	for id, name := range loadCodexSQLiteTitles(cfgDir) {
		titles[id] = name
	}
	return titles
}

func isCodexInjectedUser(text string) bool {
	t := strings.TrimSpace(text)
	for _, prefix := range []string{
		"# AGENTS.md instructions",
		"<environment_context>",
		"<user_instructions>",
		"<turn_aborted>",
		"<permissions instructions>",
		"# Context from my IDE setup:",
	} {
		if strings.HasPrefix(t, prefix) {
			return true
		}
	}
	return false
}

func parseCodexSessionMeta(path string) (SessionMeta, bool) {
	head, tail, err := ReadHeadTailLines(path, 25, 30)
	if err != nil {
		return SessionMeta{}, false
	}

	var sessionID, projectDir, firstUser string
	var createdAt int64

	for _, line := range head {
		var obj map[string]any
		if json.Unmarshal([]byte(line), &obj) != nil {
			continue
		}
		if createdAt == 0 {
			createdAt = ParseTimestampMS(obj["timestamp"])
		}
		typ := asString(obj["type"])
		payload, _ := obj["payload"].(map[string]any)
		switch typ {
		case "session_meta":
			if payload != nil {
				if sessionID == "" {
					sessionID = asString(payload["id"])
				}
				if projectDir == "" {
					projectDir = asString(payload["cwd"])
				}
				if createdAt == 0 {
					createdAt = ParseTimestampMS(payload["timestamp"])
				}
			}
		case "response_item":
			if firstUser == "" && payload != nil && asString(payload["type"]) == "message" && asString(payload["role"]) == "user" {
				text := strings.TrimSpace(ExtractText(payload["content"]))
				if text != "" && !isCodexInjectedUser(text) {
					firstUser = text
				}
			}
		case "event_msg":
			if firstUser == "" && payload != nil && asString(payload["type"]) == "user_message" {
				text := strings.TrimSpace(asString(payload["message"]))
				if text != "" && !isCodexInjectedUser(text) {
					firstUser = text
				}
			}
		}
	}

	var lastActiveAt int64
	var summary string
	for i := len(tail) - 1; i >= 0; i-- {
		var obj map[string]any
		if json.Unmarshal([]byte(tail[i]), &obj) != nil {
			continue
		}
		if lastActiveAt == 0 {
			lastActiveAt = ParseTimestampMS(obj["timestamp"])
		}
		if summary == "" && asString(obj["type"]) == "response_item" {
			if payload, ok := obj["payload"].(map[string]any); ok && asString(payload["type"]) == "message" {
				role := asString(payload["role"])
				if role == "assistant" || role == "user" {
					text := strings.TrimSpace(ExtractText(payload["content"]))
					if text != "" && !isCodexInjectedUser(text) {
						summary = text
					}
				}
			}
		}
		if lastActiveAt > 0 && summary != "" {
			break
		}
	}

	if sessionID == "" {
		if m := uuidRegexp.FindString(filepath.Base(path)); m != "" {
			sessionID = m
		} else {
			sessionID = strings.TrimSuffix(strings.TrimSuffix(filepath.Base(path), ".zst"), ".jsonl")
		}
	}
	if sessionID == "" {
		return SessionMeta{}, false
	}
	if lastActiveAt == 0 {
		if info, err := os.Stat(path); err == nil {
			lastActiveAt = info.ModTime().UnixMilli()
		}
	}

	title := firstUser
	if title == "" {
		title = PathBaseName(projectDir)
	}
	return SessionMeta{
		ProviderID:    "codex",
		SessionID:     sessionID,
		Title:         TruncateRunes(title, TitleMaxChars),
		Summary:       TruncateRunes(summary, SummaryMaxChars),
		ProjectDir:    projectDir,
		CreatedAt:     createdAt,
		LastActiveAt:  lastActiveAt,
		SourcePath:    path,
		ResumeCommand: fmt.Sprintf("codex resume %s", sessionID),
	}, true
}

func loadCodexMessages(path string) ([]SessionMessage, error) {
	if _, err := os.Stat(path); err != nil {
		// Handle .jsonl <-> .jsonl.zst compression switch transparently.
		alt := path + ".zst"
		if strings.HasSuffix(strings.ToLower(path), ".zst") {
			alt = strings.TrimSuffix(path, ".zst")
		}
		if _, err2 := os.Stat(alt); err2 == nil {
			path = alt
		}
	}

	var messages []SessionMessage
	currentTurnID := ""
	currentModel := ""

	err := ForEachJSONL(path, func(rec map[string]any) {
		ts := ParseTimestampMS(rec["timestamp"])
		typ := asString(rec["type"])
		payload, _ := rec["payload"].(map[string]any)
		if payload == nil {
			return
		}

		switch typ {
		case "turn_context":
			if tid := asString(payload["turn_id"]); tid != "" {
				currentTurnID = tid
			}
			if m := asString(payload["model"]); m != "" {
				currentModel = m
			}
		case "compacted":
			msg := strings.TrimSpace(asString(payload["message"]))
			if msg == "" {
				msg = "Context compacted"
			}
			m := NewMessageFromBlocks("system", ts, []SessionBlock{
				{Type: BlockEvent, EventKind: EventCompaction, Text: msg},
			})
			m.TurnID = currentTurnID
			messages = append(messages, m)
		case "event_msg":
			sub := asString(payload["type"])
			switch sub {
			case "task_started":
				if tid := asString(payload["turn_id"]); tid != "" {
					currentTurnID = tid
				}
			case "turn_aborted":
				reason := strings.TrimSpace(fmt.Sprint(payload["reason"]))
				if reason == "<nil>" || reason == "" {
					reason = "Turn aborted"
				}
				m := NewMessageFromBlocks("system", ts, []SessionBlock{
					{Type: BlockEvent, EventKind: EventAborted, Text: reason},
				})
				m.TurnID = currentTurnID
				messages = append(messages, m)
			case "thread_settings_applied":
				if tsMap, ok := payload["thread_settings"].(map[string]any); ok {
					if model := asString(tsMap["model"]); model != "" && model != currentModel {
						currentModel = model
						m := NewMessageFromBlocks("system", ts, []SessionBlock{
							{Type: BlockEvent, EventKind: EventModelChange, Text: model},
						})
						m.TurnID = currentTurnID
						messages = append(messages, m)
					}
				}
			case "thread_goal_updated":
				if goal, ok := payload["goal"].(map[string]any); ok {
					obj := strings.TrimSpace(asString(goal["objective"]))
					if obj != "" {
						m := NewMessageFromBlocks("system", ts, []SessionBlock{
							{Type: BlockEvent, EventKind: EventGoal, Text: obj},
						})
						m.TurnID = currentTurnID
						messages = append(messages, m)
					}
				}
			}
		case "response_item":
			sub := asString(payload["type"])
			switch sub {
			case "message":
				role := asString(payload["role"])
				if role == "" {
					return
				}
				blocks := extractCodexContentBlocks(payload["content"])
				if len(blocks) == 0 {
					return
				}
				injected := role == "developer" || role == "system"
				if role == "developer" {
					role = "system"
				}
				if role == "user" {
					allInjected := true
					for _, b := range blocks {
						if b.Type != BlockText || !isCodexInjectedUser(b.Text) {
							allInjected = false
							break
						}
					}
					if allInjected {
						injected = true
					}
				}
				m := NewMessageFromBlocks(role, ts, blocks)
				m.ID = asString(payload["id"])
				m.TurnID = currentTurnID
				m.Injected = injected
				if role == "assistant" && currentModel != "" {
					m.Meta = &MessageMeta{Model: currentModel}
				}
				messages = append(messages, m)

			case "reasoning":
				var summaryParts, textParts []string
				if sList, ok := payload["summary"].([]any); ok {
					for _, item := range sList {
						if t := strings.TrimSpace(ExtractText(item)); t != "" {
							summaryParts = append(summaryParts, t)
						}
					}
				}
				if cList, ok := payload["content"].([]any); ok {
					for _, item := range cList {
						if t := strings.TrimSpace(ExtractText(item)); t != "" {
							textParts = append(textParts, t)
						}
					}
				}
				sum := strings.Join(summaryParts, "\n")
				full := strings.Join(textParts, "\n")
				prev, _, _ := PreviewChars(full, ThinkingPreviewChars)
				if sum == "" && full == "" {
					// encrypted_content only
					if asString(payload["encrypted_content"]) == "" {
						return
					}
				}
				m := NewMessageFromBlocks("assistant", ts, []SessionBlock{
					{
						Type:     BlockThinking,
						Summary:  sum,
						Text:     prev,
						FullText: full,
						Redacted: full == "" && sum == "",
					},
				})
				m.TurnID = currentTurnID
				messages = append(messages, m)

			case "function_call":
				rawName := asString(payload["name"])
				if ns := asString(payload["namespace"]); ns != "" && !strings.HasPrefix(rawName, ns) {
					rawName = ns + "." + rawName
				}
				callID := asString(payload["call_id"])
				argStr := asString(payload["arguments"])
				var inputMap map[string]any
				_ = json.Unmarshal([]byte(argStr), &inputMap)
				toolKind, server := NormalizeToolKind(rawName)
				title, detail := ExtractToolTitle(toolKind, rawName, inputMap)
				inPrev, inFull, inLen := FormatJSONPreview(argStr)
				if inputMap != nil {
					inPrev, inFull, inLen = FormatJSONPreview(inputMap)
				}
				m := NewMessageFromBlocks("assistant", ts, []SessionBlock{
					{
						Type:          BlockToolCall,
						CallID:        callID,
						RawName:       rawName,
						ToolKind:      toolKind,
						Title:         title,
						Detail:        detail,
						Server:        server,
						InputPreview:  inPrev,
						InputFull:     inFull,
						InputTotalLen: inLen,
					},
				})
				m.TurnID = currentTurnID
				if currentModel != "" {
					m.Meta = &MessageMeta{Model: currentModel}
				}
				messages = append(messages, m)

			case "custom_tool_call":
				rawName := asString(payload["name"])
				callID := asString(payload["call_id"])
				inputStr := asString(payload["input"])
				toolKind, server := NormalizeToolKind(rawName)
				title := rawName
				var diff *DiffSummary
				if rawName == "apply_patch" {
					toolKind = ToolEdit
					diff, title = parseApplyPatchSummary(inputStr)
				} else if firstLine := firstNonEmptyLine(inputStr); firstLine != "" {
					title = TruncateRunes(firstLine, 160)
				}
				inPrev, inFull, inLen := FormatJSONPreview(inputStr)
				m := NewMessageFromBlocks("assistant", ts, []SessionBlock{
					{
						Type:          BlockToolCall,
						CallID:        callID,
						RawName:       rawName,
						ToolKind:      toolKind,
						Title:         title,
						Server:        server,
						InputPreview:  inPrev,
						InputFull:     inFull,
						InputTotalLen: inLen,
						Diff:          diff,
					},
				})
				m.TurnID = currentTurnID
				messages = append(messages, m)

			case "function_call_output", "custom_tool_call_output":
				callID := asString(payload["call_id"])
				outText := ExtractText(payload["output"])
				body, exitCode, failed := parseCodexToolOutput(outText)
				preview, totalLen, lineCount, truncated := PreviewText(body, ResultPreviewLines, ResultPreviewChars)
				status := ToolSuccess
				if failed || (exitCode != nil && *exitCode != 0) {
					status = ToolError
				}
				m := NewMessageFromBlocks("tool", ts, []SessionBlock{
					{
						Type:      BlockToolResult,
						CallID:    callID,
						Status:    status,
						Preview:   preview,
						FullText:  body,
						TotalLen:  totalLen,
						LineCount: lineCount,
						Truncated: truncated,
						ExitCode:  exitCode,
					},
				})
				m.TurnID = currentTurnID
				messages = append(messages, m)

			case "web_search_call":
				callID := asString(payload["call_id"])
				action, _ := payload["action"].(map[string]any)
				q := asString(action["query"])
				if q == "" {
					q = asString(action["url"])
				}
				if q == "" {
					q = "web search"
				}
				inPrev, inFull, inLen := FormatJSONPreview(action)
				m := NewMessageFromBlocks("assistant", ts, []SessionBlock{
					{
						Type:          BlockToolCall,
						CallID:        callID,
						RawName:       "web_search",
						ToolKind:      ToolWeb,
						Title:         TruncateRunes(q, 160),
						InputPreview:  inPrev,
						InputFull:     inFull,
						InputTotalLen: inLen,
					},
				})
				m.TurnID = currentTurnID
				messages = append(messages, m)
			}
		}
	})
	if err != nil {
		return nil, err
	}
	AssignTurnIDs(messages)
	return messages, nil
}

func extractCodexContentBlocks(v any) []SessionBlock {
	switch x := v.(type) {
	case string:
		if strings.TrimSpace(x) == "" {
			return nil
		}
		return []SessionBlock{{Type: BlockText, Text: x}}
	case []any:
		var blocks []SessionBlock
		for _, item := range x {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			typ := asString(m["type"])
			switch typ {
			case "input_image", "image":
				blocks = append(blocks, SessionBlock{
					Type:      BlockImage,
					MediaType: "image/png",
					Alt:       "image",
				})
			default:
				if t := asString(m["text"]); strings.TrimSpace(t) != "" {
					blocks = append(blocks, SessionBlock{Type: BlockText, Text: t})
				}
			}
		}
		return blocks
	}
	return nil
}

func parseCodexToolOutput(raw string) (body string, exitCode *int, failed bool) {
	// Handle legacy JSON {"output": "...", "metadata": {"exit_code": 0}}
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "{") {
		var obj map[string]any
		if json.Unmarshal([]byte(trimmed), &obj) == nil {
			if out, ok := obj["output"].(string); ok {
				body = out
				if meta, ok := obj["metadata"].(map[string]any); ok {
					if ec, ok := meta["exit_code"].(float64); ok {
						v := int(ec)
						exitCode = &v
					}
				}
				return body, exitCode, exitCode != nil && *exitCode != 0
			}
		}
	}

	// Parse header lines like "Process exited with code 1\nOutput:\n..."
	lines := strings.Split(raw, "\n")
	startIdx := 0
	for i := 0; i < len(lines) && i < 6; i++ {
		l := strings.TrimSpace(lines[i])
		if strings.HasPrefix(l, "Process exited with code ") {
			var code int
			if _, err := fmt.Sscanf(l, "Process exited with code %d", &code); err == nil {
				exitCode = &code
				if code != 0 {
					failed = true
				}
			}
		} else if l == "Output:" {
			startIdx = i + 1
			break
		}
	}
	if startIdx > 0 && startIdx <= len(lines) {
		body = strings.Join(lines[startIdx:], "\n")
	} else {
		body = raw
	}
	return body, exitCode, failed
}

func parseApplyPatchSummary(patch string) (*DiffSummary, string) {
	var files []DiffFile
	totalAdd, totalRem := 0, 0
	var cur *DiffFile
	for _, line := range strings.Split(patch, "\n") {
		switch {
		case strings.HasPrefix(line, "*** Add File: "):
			files = append(files, DiffFile{Path: strings.TrimSpace(strings.TrimPrefix(line, "*** Add File: ")), Op: DiffAdd})
			cur = &files[len(files)-1]
		case strings.HasPrefix(line, "*** Update File: "):
			files = append(files, DiffFile{Path: strings.TrimSpace(strings.TrimPrefix(line, "*** Update File: ")), Op: DiffUpdate})
			cur = &files[len(files)-1]
		case strings.HasPrefix(line, "*** Delete File: "):
			files = append(files, DiffFile{Path: strings.TrimSpace(strings.TrimPrefix(line, "*** Delete File: ")), Op: DiffDelete})
			cur = &files[len(files)-1]
		case cur != nil && strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++"):
			cur.Added++
			totalAdd++
		case cur != nil && strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---"):
			cur.Removed++
			totalRem++
		}
	}
	title := "apply_patch"
	if len(files) == 1 {
		title = files[0].Path
	} else if len(files) > 1 {
		title = fmt.Sprintf("%s (+%d files)", files[0].Path, len(files)-1)
	}
	if len(files) == 0 {
		return nil, title
	}
	return &DiffSummary{
		Files:   files,
		Added:   totalAdd,
		Removed: totalRem,
		Patch:   patch,
	}, title
}

func firstNonEmptyLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(l); t != "" {
			return t
		}
	}
	return ""
}

func deleteCodexSession(validatedPath, sessionID string) error {
	meta, ok := parseCodexSessionMeta(validatedPath)
	if !ok {
		return fmt.Errorf("failed to verify Codex session metadata: %s", validatedPath)
	}
	if meta.SessionID != sessionID {
		return fmt.Errorf("Codex session ID mismatch: expected %s, got %s", sessionID, meta.SessionID)
	}
	return os.Remove(validatedPath)
}
