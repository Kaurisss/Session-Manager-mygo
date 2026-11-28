package session

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func claudeConfigDir() string {
	if env := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); env != "" {
		return ExpandHome(env)
	}
	return filepath.Join(HomeDir(), ".claude")
}

func claudeRoots() []string {
	return []string{filepath.Join(claudeConfigDir(), "projects")}
}

func scanClaudeSessions() []SessionMeta {
	root := filepath.Join(claudeConfigDir(), "projects")
	var files []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if strings.EqualFold(filepath.Ext(p), ".jsonl") && !isClaudeAgentFile(p) {
			files = append(files, p)
		}
		return nil
	})
	var out []SessionMeta
	for _, f := range files {
		if meta, ok := parseClaudeSessionMeta(f); ok {
			out = append(out, meta)
		}
	}
	return out
}

func isClaudeAgentFile(path string) bool {
	base := filepath.Base(path)
	return strings.HasPrefix(base, "agent-") || base == "journal.jsonl"
}

func isClaudeInjectedText(text string) bool {
	t := strings.TrimSpace(text)
	for _, prefix := range []string{
		"<system-reminder>",
		"<local-command-caveat>",
		"<command-message>",
		"<command-args>",
		"<local-command-stdout>",
		"<task-notification>",
	} {
		if strings.HasPrefix(t, prefix) {
			return true
		}
	}
	return false
}

func claudeLastRelocatedCwd(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return ""
	}
	const window = 64 * 1024
	start := int64(0)
	if info.Size() > window {
		start = info.Size() - window
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return ""
	}
	buf, err := io.ReadAll(io.LimitReader(f, window+1))
	if err != nil {
		return ""
	}
	lines := strings.Split(string(buf), "\n")
	if start > 0 && len(lines) > 0 {
		lines = lines[1:]
	}
	for i := len(lines) - 1; i >= 0; i-- {
		line := lines[i]
		if !strings.Contains(line, `"relocated"`) {
			continue
		}
		var obj map[string]any
		if json.Unmarshal([]byte(line), &obj) == nil && asString(obj["type"]) == "relocated" {
			if cwd := strings.TrimSpace(asString(obj["relocatedCwd"])); cwd != "" {
				return cwd
			}
		}
	}
	return ""
}

func parseClaudeSessionMeta(path string) (SessionMeta, bool) {
	head, tail, err := ReadHeadTailLines(path, 15, 30)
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
		if sessionID == "" {
			sessionID = asString(obj["sessionId"])
		}
		if projectDir == "" {
			projectDir = asString(obj["cwd"])
		}
		if createdAt == 0 {
			createdAt = ParseTimestampMS(obj["timestamp"])
		}
		if firstUser == "" {
			isUser := asString(obj["type"]) == "user"
			if msg, ok := obj["message"].(map[string]any); ok {
				if asString(msg["role"]) == "user" {
					isUser = true
				}
				if isUser {
					text := strings.TrimSpace(ExtractText(msg["content"]))
					if text != "" && !strings.HasPrefix(text, "<command-name>") && !isClaudeInjectedText(text) {
						firstUser = text
					}
				}
			}
		}
	}

	var lastActiveAt int64
	var summary, customTitle string
	for i := len(tail) - 1; i >= 0; i-- {
		var obj map[string]any
		if json.Unmarshal([]byte(tail[i]), &obj) != nil {
			continue
		}
		if lastActiveAt == 0 {
			lastActiveAt = ParseTimestampMS(obj["timestamp"])
		}
		if customTitle == "" && asString(obj["type"]) == "custom-title" {
			customTitle = strings.TrimSpace(asString(obj["customTitle"]))
		}
		if summary == "" && !asBool(obj["isMeta"]) {
			if msg, ok := obj["message"].(map[string]any); ok {
				text := strings.TrimSpace(ExtractText(msg["content"]))
				if text != "" && !strings.HasPrefix(text, "<command-name>") && !isClaudeInjectedText(text) {
					summary = text
				}
			}
		}
		if lastActiveAt > 0 && summary != "" && customTitle != "" {
			break
		}
	}

	if relocated := claudeLastRelocatedCwd(path); relocated != "" {
		projectDir = relocated
	}
	if sessionID == "" {
		sessionID = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	if sessionID == "" {
		return SessionMeta{}, false
	}

	title := customTitle
	if title == "" {
		title = firstUser
	}
	if title == "" {
		title = PathBaseName(projectDir)
	}
	title = TruncateRunes(title, TitleMaxChars)
	summary = TruncateRunes(summary, SummaryMaxChars)
	if lastActiveAt == 0 {
		if info, err := os.Stat(path); err == nil {
			lastActiveAt = info.ModTime().UnixMilli()
		}
	}

	return SessionMeta{
		ProviderID:    "claude",
		SessionID:     sessionID,
		Title:         title,
		Summary:       summary,
		ProjectDir:    projectDir,
		CreatedAt:     createdAt,
		LastActiveAt:  lastActiveAt,
		SourcePath:    path,
		ResumeCommand: fmt.Sprintf("claude --resume %s", sessionID),
	}, true
}

func loadClaudeMessages(path string) ([]SessionMessage, error) {
	type callRef struct {
		msgIdx   int
		blockIdx int
		ts       int64
		name     string
	}
	var messages []SessionMessage
	calls := make(map[string]callRef)
	seenPRs := make(map[string]bool)
	lastAPIID := ""

	err := ForEachJSONL(path, func(rec map[string]any) {
		if asBool(rec["isSidechain"]) || asBool(rec["isMeta"]) {
			return
		}
		ts := ParseTimestampMS(rec["timestamp"])
		kind := asString(rec["type"])
		uuid := asString(rec["uuid"])

		switch kind {
		case "system":
			subtype := asString(rec["subtype"])
			switch subtype {
			case "compact_boundary":
				text := strings.TrimSpace(asString(rec["content"]))
				if text == "" {
					text = "Conversation compacted"
				}
				messages = append(messages, NewMessageFromBlocks("system", ts, []SessionBlock{
					{Type: BlockEvent, EventKind: EventCompaction, Text: text},
				}))
			case "stop_hook_summary":
				if errs, ok := rec["hookErrors"].([]any); ok && len(errs) > 0 {
					var lines []string
					for _, e := range errs {
						if s := strings.TrimSpace(fmt.Sprint(e)); s != "" {
							lines = append(lines, s)
						}
					}
					if len(lines) > 0 {
						messages = append(messages, NewMessageFromBlocks("system", ts, []SessionBlock{
							{Type: BlockEvent, EventKind: EventHook, Text: strings.Join(lines, "\n")},
						}))
					}
				}
			}
			lastAPIID = ""
		case "pr-link":
			url := strings.TrimSpace(asString(rec["prUrl"]))
			if url != "" && !seenPRs[url] {
				seenPRs[url] = true
				label := "PR"
				if num := rec["prNumber"]; num != nil {
					label = fmt.Sprintf("PR #%v", num)
				}
				messages = append(messages, NewMessageFromBlocks("system", ts, []SessionBlock{
					{Type: BlockEvent, EventKind: EventPrLink, Text: label, URL: url},
				}))
			}
			lastAPIID = ""
		case "user", "assistant", "":
			msgMap, ok := rec["message"].(map[string]any)
			if !ok {
				return
			}
			role := asString(msgMap["role"])
			if role == "" {
				role = kind
			}
			if role == "" {
				return
			}
			if asBool(rec["isCompactSummary"]) {
				summary := strings.TrimSpace(ExtractText(msgMap["content"]))
				if summary != "" {
					messages = append(messages, NewMessageFromBlocks("system", ts, []SessionBlock{
						{Type: BlockEvent, EventKind: EventCompaction, Text: summary},
					}))
				}
				lastAPIID = ""
				return
			}

			if role == "user" {
				lastAPIID = ""
				var userBlocks []SessionBlock
				var toolBlocks []SessionBlock
				switch content := msgMap["content"].(type) {
				case string:
					if strings.TrimSpace(content) != "" {
						userBlocks = append(userBlocks, SessionBlock{Type: BlockText, Text: content})
					}
				case []any:
					for _, rawItem := range content {
						item, ok := rawItem.(map[string]any)
						if !ok {
							continue
						}
						switch asString(item["type"]) {
						case "text":
							if t := asString(item["text"]); strings.TrimSpace(t) != "" {
								userBlocks = append(userBlocks, SessionBlock{Type: BlockText, Text: t})
							}
						case "image":
							src, _ := item["source"].(map[string]any)
							mt := asString(src["media_type"])
							if mt == "" {
								mt = "image/png"
							}
							userBlocks = append(userBlocks, SessionBlock{
								Type:      BlockImage,
								MediaType: mt,
								ImageSize: len(asString(src["data"])) * 3 / 4,
							})
						case "tool_result":
							callID := asString(item["tool_use_id"])
							text := extractClaudeToolResultText(item["content"])
							preview, totalLen, lineCount, truncated := PreviewText(text, ResultPreviewLines, ResultPreviewChars)
							status := ToolSuccess
							if asBool(item["is_error"]) {
								status = ToolError
								if strings.Contains(strings.ToLower(text), "interrupt") || strings.Contains(strings.ToLower(text), "rejected") {
									status = ToolInterrupted
								}
							}
							var dur uint64
							if slot, ok := calls[callID]; ok && slot.ts > 0 && ts >= slot.ts {
								dur = uint64(ts - slot.ts)
							}
							toolBlocks = append(toolBlocks, SessionBlock{
								Type:       BlockToolResult,
								CallID:     callID,
								Status:     status,
								Preview:    preview,
								FullText:   text,
								TotalLen:   totalLen,
								LineCount:  lineCount,
								Truncated:  truncated,
								DurationMS: dur,
							})
						}
					}
				}
				if len(toolBlocks) > 0 {
					m := NewMessageFromBlocks("tool", ts, toolBlocks)
					m.ID = uuid
					messages = append(messages, m)
				}
				if len(userBlocks) > 0 {
					m := NewMessageFromBlocks("user", ts, userBlocks)
					m.ID = uuid
					if len(userBlocks) == 1 && userBlocks[0].Type == BlockText && isClaudeInjectedText(userBlocks[0].Text) {
						m.Injected = true
					}
					messages = append(messages, m)
				}
				return
			}

			// Assistant message
			var blocks []SessionBlock
			var newCalls []struct {
				blockIdx int
				id       string
				name     string
			}
			thinkingMS := asUint64(rec["thinkingDurationMs"])
			switch content := msgMap["content"].(type) {
			case string:
				if strings.TrimSpace(content) != "" {
					blocks = append(blocks, SessionBlock{Type: BlockText, Text: content})
				}
			case []any:
				for _, rawItem := range content {
					item, ok := rawItem.(map[string]any)
					if !ok {
						continue
					}
					switch asString(item["type"]) {
					case "text":
						if t := asString(item["text"]); strings.TrimSpace(t) != "" {
							blocks = append(blocks, SessionBlock{Type: BlockText, Text: t})
						}
					case "thinking", "redacted_thinking":
						text := asString(item["thinking"])
						redacted := asString(item["type"]) == "redacted_thinking" || strings.TrimSpace(text) == ""
						prev, _, _ := PreviewChars(text, ThinkingPreviewChars)
						blocks = append(blocks, SessionBlock{
							Type:       BlockThinking,
							Text:       prev,
							FullText:   text,
							Redacted:   redacted,
							DurationMS: thinkingMS,
						})
					case "tool_use", "server_tool_use":
						id := asString(item["id"])
						rawName := asString(item["name"])
						inputMap, _ := item["input"].(map[string]any)
						toolKind, server := NormalizeToolKind(rawName)
						title, detail := ExtractToolTitle(toolKind, rawName, inputMap)
						inPrev, inFull, inLen := FormatJSONPreview(item["input"])
						var diff *DiffSummary
						if toolKind == ToolEdit || toolKind == ToolWrite {
							diff = buildClaudeDiff(toolKind, inputMap)
						}
						idx := len(blocks)
						blocks = append(blocks, SessionBlock{
							Type:          BlockToolCall,
							CallID:        id,
							RawName:       rawName,
							ToolKind:      toolKind,
							Title:         title,
							Detail:        detail,
							Server:        server,
							InputPreview:  inPrev,
							InputFull:     inFull,
							InputTotalLen: inLen,
							Diff:          diff,
						})
						if id != "" {
							newCalls = append(newCalls, struct {
								blockIdx int
								id       string
								name     string
							}{idx, id, rawName})
						}
					}
				}
			}
			if len(blocks) == 0 {
				return
			}
			meta := extractClaudeMeta(msgMap)
			apiID := asString(msgMap["id"])
			if apiID != "" && apiID == lastAPIID && len(messages) > 0 && messages[len(messages)-1].Role == "assistant" {
				lastIdx := len(messages) - 1
				base := len(messages[lastIdx].Blocks)
				messages[lastIdx].Blocks = append(messages[lastIdx].Blocks, blocks...)
				messages[lastIdx].Content = ProjectContent(messages[lastIdx].Blocks)
				if meta != nil {
					messages[lastIdx].Meta = meta
				}
				for _, c := range newCalls {
					calls[c.id] = callRef{msgIdx: lastIdx, blockIdx: base + c.blockIdx, ts: ts, name: c.name}
				}
			} else {
				m := NewMessageFromBlocks("assistant", ts, blocks)
				m.ID = uuid
				m.Meta = meta
				msgIdx := len(messages)
				messages = append(messages, m)
				lastAPIID = apiID
				for _, c := range newCalls {
					calls[c.id] = callRef{msgIdx: msgIdx, blockIdx: c.blockIdx, ts: ts, name: c.name}
				}
			}
		}
	})
	if err != nil {
		return nil, err
	}
	AssignTurnIDs(messages)
	return messages, nil
}

func extractClaudeToolResultText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []any:
		var parts []string
		for _, item := range x {
			if m, ok := item.(map[string]any); ok {
				if t := asString(m["text"]); t != "" {
					parts = append(parts, t)
				}
			} else if s, ok := item.(string); ok {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, "\n")
	default:
		return ExtractText(v)
	}
}

func buildClaudeDiff(kind ToolKind, input map[string]any) *DiffSummary {
	if input == nil {
		return nil
	}
	filePath := asString(input["file_path"])
	if filePath == "" {
		filePath = asString(input["path"])
	}
	if filePath == "" {
		return nil
	}
	if kind == ToolWrite {
		content := asString(input["content"])
		added := len(splitNonEmptyLines(content))
		return &DiffSummary{
			Files:   []DiffFile{{Path: filePath, Op: DiffAdd, Added: added}},
			Added:   added,
			NewText: content,
		}
	}
	oldStr := asString(input["old_string"])
	newStr := asString(input["new_string"])
	if oldStr == "" && newStr == "" {
		return nil
	}
	added, removed := countLinesChanged(oldStr, newStr)
	return &DiffSummary{
		Files:   []DiffFile{{Path: filePath, Op: DiffUpdate, Added: added, Removed: removed}},
		Added:   added,
		Removed: removed,
		OldText: oldStr,
		NewText: newStr,
	}
}

func extractClaudeMeta(msg map[string]any) *MessageMeta {
	model := asString(msg["model"])
	stopReason := asString(msg["stop_reason"])
	usage, _ := msg["usage"].(map[string]any)
	if model == "" && stopReason == "" && usage == nil {
		return nil
	}
	meta := &MessageMeta{
		Model:      model,
		StopReason: stopReason,
	}
	if usage != nil {
		meta.InputTokens = asUint64(usage["input_tokens"])
		meta.OutputTokens = asUint64(usage["output_tokens"])
		meta.CacheReadTokens = asUint64(usage["cache_read_input_tokens"])
		meta.CacheWriteTokens = asUint64(usage["cache_creation_input_tokens"])
	}
	return meta
}

func deleteClaudeSession(validatedPath, sessionID string) error {
	meta, ok := parseClaudeSessionMeta(validatedPath)
	if !ok {
		return fmt.Errorf("failed to verify Claude session metadata: %s", validatedPath)
	}
	if meta.SessionID != sessionID {
		return fmt.Errorf("Claude session ID mismatch: expected %s, got %s", sessionID, meta.SessionID)
	}
	sidecar := strings.TrimSuffix(validatedPath, filepath.Ext(validatedPath))
	if _, err := os.Stat(sidecar); err == nil {
		if err := os.RemoveAll(sidecar); err != nil {
			return fmt.Errorf("failed to delete Claude sidecar %s: %w", sidecar, err)
		}
	}
	return os.Remove(validatedPath)
}
