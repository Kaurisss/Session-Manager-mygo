package session

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func piSessionRoot() string {
	if env := strings.TrimSpace(os.Getenv("PI_CODING_AGENT_SESSION_DIR")); env != "" && filepath.IsAbs(ExpandHome(env)) {
		return ExpandHome(env)
	}
	return filepath.Join(HomeDir(), ".pi", "agent", "sessions")
}

func ompSessionRoot() string {
	if env := strings.TrimSpace(os.Getenv("PI_CODING_AGENT_SESSION_DIR")); env != "" && filepath.IsAbs(ExpandHome(env)) {
		return ExpandHome(env)
	}
	return filepath.Join(HomeDir(), ".omp", "agent", "sessions")
}

func openclawAgentsRoot() string {
	if env := strings.TrimSpace(os.Getenv("OPENCLAW_HOME")); env != "" {
		return filepath.Join(ExpandHome(env), "agents")
	}
	return filepath.Join(HomeDir(), ".openclaw", "agents")
}

func scanPiFamilySessions(providerID, root string) []SessionMeta {
	var out []SessionMeta
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if !strings.EqualFold(filepath.Ext(p), ".jsonl") {
			return nil
		}
		if meta, ok := parsePiSessionMeta(providerID, p); ok {
			out = append(out, meta)
		}
		return nil
	})
	return out
}

func parsePiSessionMeta(providerID, path string) (SessionMeta, bool) {
	head, tail, err := ReadHeadTailLines(path, 20, 30)
	if err != nil {
		return SessionMeta{}, false
	}
	var sessionID, cwd, title, firstUser, summary string
	var createdAt, lastActiveAt int64

	for _, line := range head {
		var obj map[string]any
		if json.Unmarshal([]byte(line), &obj) != nil {
			continue
		}
		if ts := ParseTimestampMS(obj["timestamp"]); ts > 0 && createdAt == 0 {
			createdAt = ts
		}
		switch asString(obj["type"]) {
		case "title":
			if t := strings.TrimSpace(asString(obj["title"])); t != "" {
				title = t
			}
		case "session":
			if sessionID == "" {
				sessionID = asString(obj["id"])
			}
			if cwd == "" {
				cwd = asString(obj["cwd"])
			}
			if title == "" {
				title = strings.TrimSpace(asString(obj["title"]))
			}
		case "session_info":
			if name := strings.TrimSpace(asString(obj["name"])); name != "" {
				title = name
			}
		case "message":
			if msg, ok := obj["message"].(map[string]any); ok {
				if asString(msg["role"]) == "user" && firstUser == "" {
					if txt := strings.TrimSpace(ExtractText(msg["content"])); txt != "" {
						firstUser = txt
					}
				}
			}
		}
	}

	for i := len(tail) - 1; i >= 0; i-- {
		var obj map[string]any
		if json.Unmarshal([]byte(tail[i]), &obj) != nil {
			continue
		}
		if lastActiveAt == 0 {
			lastActiveAt = ParseTimestampMS(obj["timestamp"])
		}
		if title == "" && asString(obj["type"]) == "session_info" {
			title = strings.TrimSpace(asString(obj["name"]))
		}
		if summary == "" && asString(obj["type"]) == "message" {
			if msg, ok := obj["message"].(map[string]any); ok {
				if txt := strings.TrimSpace(ExtractText(msg["content"])); txt != "" {
					summary = txt
				}
			}
		}
		if lastActiveAt > 0 && summary != "" {
			break
		}
	}

	if sessionID == "" {
		sessionID = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	if lastActiveAt == 0 {
		if info, err := os.Stat(path); err == nil {
			lastActiveAt = info.ModTime().UnixMilli()
		}
	}
	if title == "" {
		title = firstUser
	}
	if title == "" {
		title = PathBaseName(cwd)
	}
	var resumeCmd string
	switch providerID {
	case "pi":
		resumeCmd = fmt.Sprintf("pi --session %s", ShellEscapePOSIX(path))
	case "omp":
		resumeCmd = fmt.Sprintf("omp --session %s", ShellEscapePOSIX(path))
	}
	return SessionMeta{
		ProviderID:    providerID,
		SessionID:     sessionID,
		Title:         TruncateRunes(title, TitleMaxChars),
		Summary:       TruncateRunes(summary, SummaryMaxChars),
		ProjectDir:    cwd,
		CreatedAt:     createdAt,
		LastActiveAt:  lastActiveAt,
		SourcePath:    path,
		ResumeCommand: resumeCmd,
	}, true
}

func scanOpenClawSessions() []SessionMeta {
	agentsDir := openclawAgentsRoot()
	agents, err := os.ReadDir(agentsDir)
	if err != nil {
		return nil
	}
	var out []SessionMeta
	for _, agent := range agents {
		if !agent.IsDir() {
			continue
		}
		sessDir := filepath.Join(agentsDir, agent.Name(), "sessions")
		entries, err := os.ReadDir(sessDir)
		if err != nil {
			continue
		}
		displayNames := loadOpenClawDisplayNames(sessDir)
		for _, e := range entries {
			if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".jsonl") {
				continue
			}
			p := filepath.Join(sessDir, e.Name())
			meta, ok := parsePiSessionMeta("openclaw", p)
			if !ok {
				continue
			}
			meta.ResumeCommand = "" // OpenClaw sessions are managed by gateway
			if dn := displayNames[meta.SessionID]; dn != "" {
				meta.Title = TruncateRunes(dn, TitleMaxChars)
			}
			out = append(out, meta)
		}
	}
	return out
}

func loadOpenClawDisplayNames(sessDir string) map[string]string {
	m := make(map[string]string)
	raw, err := os.ReadFile(filepath.Join(sessDir, "sessions.json"))
	if err != nil {
		return m
	}
	var idx map[string]map[string]any
	if json.Unmarshal(raw, &idx) != nil {
		return m
	}
	for _, entry := range idx {
		id := asString(entry["sessionId"])
		dn := strings.TrimSpace(asString(entry["displayName"]))
		if id != "" && dn != "" {
			m[id] = dn
		}
	}
	return m
}

// loadPiLikeMessages parses Pi, Oh My Pi, and OpenClaw JSONL transcripts.
func loadPiLikeMessages(path string) ([]SessionMessage, error) {
	var messages []SessionMessage
	err := ForEachJSONL(path, func(obj map[string]any) {
		ts := ParseTimestampMS(obj["timestamp"])
		id := asString(obj["id"])
		switch asString(obj["type"]) {
		case "compaction":
			txt := strings.TrimSpace(asString(obj["summary"]))
			if txt == "" {
				txt = "Context compacted"
			}
			messages = append(messages, NewMessageFromBlocks("system", ts, []SessionBlock{
				{Type: BlockEvent, EventKind: EventCompaction, Text: txt},
			}))
		case "model_change":
			model := asString(obj["modelId"])
			if prov := asString(obj["provider"]); prov != "" && model != "" {
				model = prov + "/" + model
			}
			if model == "" {
				model = asString(obj["model"])
			}
			if model != "" {
				messages = append(messages, NewMessageFromBlocks("system", ts, []SessionBlock{
					{Type: BlockEvent, EventKind: EventModelChange, Text: model},
				}))
			}
		case "thinking_level_change":
			if lvl := asString(obj["thinkingLevel"]); lvl != "" {
				messages = append(messages, NewMessageFromBlocks("system", ts, []SessionBlock{
					{Type: BlockEvent, EventKind: EventThinkingLevel, Text: lvl},
				}))
			}
		case "message":
			msgMap, ok := obj["message"].(map[string]any)
			if !ok {
				return
			}
			role := asString(msgMap["role"])
			if role == "" {
				return
			}
			if role == "toolResult" {
				callID := asString(msgMap["toolCallId"])
				txt := ExtractText(msgMap["content"])
				prev, totalLen, lineCount, truncated := PreviewText(txt, ResultPreviewLines, ResultPreviewChars)
				status := ToolSuccess
				if asBool(msgMap["isError"]) {
					status = ToolError
				}
				m := NewMessageFromBlocks("tool", ts, []SessionBlock{
					{
						Type:      BlockToolResult,
						CallID:    callID,
						Status:    status,
						Preview:   prev,
						FullText:  txt,
						TotalLen:  totalLen,
						LineCount: lineCount,
						Truncated: truncated,
					},
				})
				m.ID = id
				messages = append(messages, m)
				return
			}
			if role == "bashExecution" {
				cmd := asString(msgMap["command"])
				out := asString(msgMap["output"])
				callID := "bash-" + id
				messages = append(messages, NewMessageFromBlocks("assistant", ts, []SessionBlock{
					{
						Type:     BlockToolCall,
						CallID:   callID,
						RawName:  "bash",
						ToolKind: ToolShell,
						Title:    TruncateRunes(cmd, 200),
						ByUser:   true,
					},
				}))
				prev, totalLen, lineCount, truncated := PreviewText(out, ResultPreviewLines, ResultPreviewChars)
				status := ToolSuccess
				var exitCode *int
				if ec, ok := msgMap["exitCode"].(float64); ok {
					v := int(ec)
					exitCode = &v
					if v != 0 {
						status = ToolError
					}
				}
				messages = append(messages, NewMessageFromBlocks("tool", ts, []SessionBlock{
					{
						Type:      BlockToolResult,
						CallID:    callID,
						Status:    status,
						Preview:   prev,
						FullText:  out,
						TotalLen:  totalLen,
						LineCount: lineCount,
						Truncated: truncated,
						ExitCode:  exitCode,
					},
				}))
				return
			}

			var blocks []SessionBlock
			switch content := msgMap["content"].(type) {
			case string:
				cleaned := stripOpenClawMessageIDSuffix(content)
				if strings.TrimSpace(cleaned) != "" {
					blocks = append(blocks, SessionBlock{Type: BlockText, Text: cleaned})
				}
			case []any:
				for _, rawItem := range content {
					item, ok := rawItem.(map[string]any)
					if !ok {
						continue
					}
					switch asString(item["type"]) {
					case "text":
						cleaned := stripOpenClawMessageIDSuffix(asString(item["text"]))
						if strings.TrimSpace(cleaned) != "" {
							blocks = append(blocks, SessionBlock{Type: BlockText, Text: cleaned})
						}
					case "thinking":
						th := asString(item["thinking"])
						prev, _, _ := PreviewChars(th, ThinkingPreviewChars)
						blocks = append(blocks, SessionBlock{
							Type:     BlockThinking,
							Text:     prev,
							FullText: th,
							Redacted: strings.TrimSpace(th) == "",
						})
					case "toolCall":
						callID := asString(item["id"])
						rawName := asString(item["name"])
						argsMap, _ := item["arguments"].(map[string]any)
						kind, server := NormalizeToolKind(rawName)
						title, detail := ExtractToolTitle(kind, rawName, argsMap)
						inPrev, inFull, inLen := FormatJSONPreview(item["arguments"])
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
			}
			if len(blocks) == 0 {
				return
			}
			m := NewMessageFromBlocks(role, ts, blocks)
			m.ID = id
			if model := asString(msgMap["model"]); model != "" {
				m.Meta = &MessageMeta{Model: model}
			}
			messages = append(messages, m)
		}
	})
	if err != nil {
		return nil, err
	}
	AssignTurnIDs(messages)
	return messages, nil
}

func stripOpenClawMessageIDSuffix(text string) string {
	if idx := strings.LastIndex(text, "\n[message_id:"); idx >= 0 {
		return strings.TrimRight(text[:idx], " \t\r\n")
	}
	return text
}

func deleteSimpleFile(validatedPath string) error {
	return os.Remove(validatedPath)
}
