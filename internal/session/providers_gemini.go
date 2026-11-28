package session

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func geminiDir() string {
	if env := strings.TrimSpace(os.Getenv("GEMINI_CLI_HOME")); env != "" {
		return ExpandHome(env)
	}
	return filepath.Join(HomeDir(), ".gemini")
}

func geminiRoots() []string {
	return []string{filepath.Join(geminiDir(), "tmp")}
}

func scanGeminiSessions() []SessionMeta {
	tmpDir := filepath.Join(geminiDir(), "tmp")
	entries, err := os.ReadDir(tmpDir)
	if err != nil {
		return nil
	}
	var out []SessionMeta
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		projPath := filepath.Join(tmpDir, entry.Name())
		chatsDir := filepath.Join(projPath, "chats")
		chatEntries, err := os.ReadDir(chatsDir)
		if err != nil {
			continue
		}
		var projectDir string
		if b, err := os.ReadFile(filepath.Join(projPath, ".project_root")); err == nil {
			projectDir = strings.TrimSpace(string(b))
		}
		for _, ce := range chatEntries {
			if ce.IsDir() {
				continue
			}
			p := filepath.Join(chatsDir, ce.Name())
			if !isGeminiSessionFile(p) {
				continue
			}
			if meta, ok := parseGeminiSessionMeta(p, projectDir); ok {
				out = append(out, meta)
			}
		}
	}
	return out
}

func isGeminiSessionFile(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".jsonl" {
		return true
	}
	if ext == ".json" {
		jsonl := strings.TrimSuffix(path, filepath.Ext(path)) + ".jsonl"
		_, err := os.Stat(jsonl)
		return err != nil
	}
	return false
}

// parseGeminiDocument replays Gemini CLI's JSON or JSONL conversation format into a unified object.
func parseGeminiDocument(data []byte) (map[string]any, bool) {
	var single map[string]any
	if json.Unmarshal(data, &single) == nil && single != nil {
		if _, ok := single["messages"]; !ok {
			single["messages"] = []any{}
		}
		return single, true
	}

	meta := make(map[string]any)
	var msgOrder []string
	msgByID := make(map[string]map[string]any)
	upsert := func(m map[string]any) {
		id := asString(m["id"])
		if id == "" {
			return
		}
		if _, exists := msgByID[id]; !exists {
			msgOrder = append(msgOrder, id)
		}
		msgByID[id] = m
	}

	seen := false
	for _, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		var rec map[string]any
		if json.Unmarshal([]byte(line), &rec) != nil || rec == nil {
			continue
		}
		seen = true
		if rewindID := asString(rec["$rewindTo"]); rewindID != "" {
			cut := 0
			for i, id := range msgOrder {
				if id == rewindID {
					cut = i
					break
				}
			}
			for _, id := range msgOrder[cut:] {
				delete(msgByID, id)
			}
			msgOrder = msgOrder[:cut]
		} else if asString(rec["id"]) != "" {
			upsert(rec)
		} else if setMap, ok := rec["$set"].(map[string]any); ok {
			if list, ok := setMap["messages"].([]any); ok {
				msgOrder = nil
				clear(msgByID)
				for _, item := range list {
					if m, ok := item.(map[string]any); ok {
						upsert(m)
					}
				}
				delete(setMap, "messages")
			}
			for k, v := range setMap {
				meta[k] = v
			}
		} else if asString(rec["sessionId"]) != "" {
			if list, ok := rec["messages"].([]any); ok {
				for _, item := range list {
					if m, ok := item.(map[string]any); ok {
						upsert(m)
					}
				}
				delete(rec, "messages")
			}
			for k, v := range rec {
				meta[k] = v
			}
		}
	}
	if !seen {
		return nil, false
	}
	msgs := make([]any, 0, len(msgOrder))
	for _, id := range msgOrder {
		msgs = append(msgs, msgByID[id])
	}
	meta["messages"] = msgs
	return meta, true
}

func isGeminiInjectedUser(text string) bool {
	t := strings.TrimSpace(text)
	return strings.HasPrefix(t, "<session_context>") || strings.HasPrefix(t, "<hook_context>")
}

func parseGeminiSessionMeta(path, projectDir string) (SessionMeta, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return SessionMeta{}, false
	}
	doc, ok := parseGeminiDocument(raw)
	if !ok {
		return SessionMeta{}, false
	}
	sessionID := asString(doc["sessionId"])
	if sessionID == "" {
		sessionID = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	createdAt := ParseTimestampMS(doc["startTime"])
	lastActiveAt := ParseTimestampMS(doc["lastUpdated"])

	var firstUser, summary string
	if msgs, ok := doc["messages"].([]any); ok {
		for _, item := range msgs {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			ts := ParseTimestampMS(m["timestamp"])
			if ts > 0 {
				if createdAt == 0 {
					createdAt = ts
				}
				if ts > lastActiveAt {
					lastActiveAt = ts
				}
			}
			typ := asString(m["type"])
			txt := strings.TrimSpace(ExtractText(m["content"]))
			if txt == "" {
				continue
			}
			if typ == "user" && firstUser == "" && !strings.HasPrefix(txt, "/") && !strings.HasPrefix(txt, "?") && !isGeminiInjectedUser(txt) {
				firstUser = txt
			}
			if (typ == "user" || typ == "gemini") && !isGeminiInjectedUser(txt) {
				summary = txt
			}
		}
	}
	if lastActiveAt == 0 {
		if info, err := os.Stat(path); err == nil {
			lastActiveAt = info.ModTime().UnixMilli()
		}
	}
	title := strings.TrimSpace(asString(doc["summary"]))
	if title == "" {
		title = firstUser
	}
	if title == "" {
		title = PathBaseName(projectDir)
	}
	return SessionMeta{
		ProviderID:    "gemini",
		SessionID:     sessionID,
		Title:         TruncateRunes(title, TitleMaxChars),
		Summary:       TruncateRunes(summary, SummaryMaxChars),
		ProjectDir:    projectDir,
		CreatedAt:     createdAt,
		LastActiveAt:  lastActiveAt,
		SourcePath:    path,
		ResumeCommand: fmt.Sprintf("gemini --resume %s", sessionID),
	}, true
}

func loadGeminiMessages(path string) ([]SessionMessage, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	doc, ok := parseGeminiDocument(raw)
	if !ok {
		return nil, fmt.Errorf("failed to parse Gemini session: %s", path)
	}
	msgs, _ := doc["messages"].([]any)
	var out []SessionMessage
	for _, item := range msgs {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		ts := ParseTimestampMS(m["timestamp"])
		id := asString(m["id"])
		switch asString(m["type"]) {
		case "user":
			txt := strings.TrimSpace(ExtractText(m["content"]))
			if txt == "" {
				continue
			}
			msg := NewMessageFromBlocks("user", ts, []SessionBlock{{Type: BlockText, Text: txt}})
			msg.ID = id
			msg.Injected = isGeminiInjectedUser(txt)
			out = append(out, msg)

		case "gemini":
			var blocks []SessionBlock
			if thoughts, ok := m["thoughts"].([]any); ok && len(thoughts) > 0 {
				var subjects, bodies []string
				for _, th := range thoughts {
					tm, ok := th.(map[string]any)
					if !ok {
						continue
					}
					sub := strings.TrimSpace(asString(tm["subject"]))
					desc := strings.TrimSpace(asString(tm["description"]))
					if sub != "" {
						subjects = append(subjects, sub)
					}
					if sub != "" && desc != "" {
						bodies = append(bodies, "**"+sub+"**\n\n"+desc)
					} else if desc != "" {
						bodies = append(bodies, desc)
					} else if sub != "" {
						bodies = append(bodies, sub)
					}
				}
				if len(bodies) > 0 {
					full := strings.Join(bodies, "\n\n")
					prev, _, _ := PreviewChars(full, ThinkingPreviewChars)
					blocks = append(blocks, SessionBlock{
						Type:     BlockThinking,
						Summary:  strings.Join(subjects, " · "),
						Text:     prev,
						FullText: full,
					})
				}
			}
			if txt := strings.TrimSpace(ExtractText(m["content"])); txt != "" {
				blocks = append(blocks, SessionBlock{Type: BlockText, Text: txt})
			}
			var toolResults []SessionBlock
			if calls, ok := m["toolCalls"].([]any); ok {
				for idx, rawCall := range calls {
					cm, ok := rawCall.(map[string]any)
					if !ok {
						continue
					}
					callID := asString(cm["id"])
					if callID == "" {
						callID = fmt.Sprintf("gem-%s-%d", id, idx)
					}
					rawName := asString(cm["name"])
					argsMap, _ := cm["args"].(map[string]any)
					kind, server := NormalizeToolKind(rawName)
					title, detail := ExtractToolTitle(kind, rawName, argsMap)
					inPrev, inFull, inLen := FormatJSONPreview(cm["args"])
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
					if res := cm["result"]; res != nil {
						resText := ExtractText(res)
						if resText == "" {
							_, resText, _ = FormatJSONPreview(res)
						}
						status := ToolSuccess
						if strings.EqualFold(asString(cm["status"]), "error") {
							status = ToolError
						} else if strings.EqualFold(asString(cm["status"]), "cancelled") {
							status = ToolInterrupted
						}
						prev, totalLen, lineCount, truncated := PreviewText(resText, ResultPreviewLines, ResultPreviewChars)
						toolResults = append(toolResults, SessionBlock{
							Type:      BlockToolResult,
							CallID:    callID,
							Status:    status,
							Preview:   prev,
							FullText:  resText,
							TotalLen:  totalLen,
							LineCount: lineCount,
							Truncated: truncated,
						})
					}
				}
			}
			if len(blocks) > 0 {
				msg := NewMessageFromBlocks("assistant", ts, blocks)
				msg.ID = id
				if model := asString(m["model"]); model != "" {
					msg.Meta = &MessageMeta{Model: model}
				}
				out = append(out, msg)
			}
			if len(toolResults) > 0 {
				out = append(out, NewMessageFromBlocks("tool", ts, toolResults))
			}

		case "info", "error":
			txt := strings.TrimSpace(ExtractText(m["content"]))
			if txt == "" {
				continue
			}
			evKind := EventInfo
			if asString(m["type"]) == "error" {
				evKind = EventError
			}
			msg := NewMessageFromBlocks("system", ts, []SessionBlock{
				{Type: BlockEvent, EventKind: evKind, Text: txt},
			})
			msg.ID = id
			msg.Injected = evKind == EventInfo
			out = append(out, msg)
		}
	}
	AssignTurnIDs(out)
	return out, nil
}

func deleteGeminiSession(validatedPath, _ string) error {
	return os.Remove(validatedPath)
}
