package session

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// ── Grok Build ───────────────────────────────────────────────────────────────

func grokRoots() []string {
	dir := filepath.Join(HomeDir(), ".grok")
	return []string{filepath.Join(dir, "sessions"), filepath.Join(dir, "archived_sessions")}
}

func scanGrokSessions() []SessionMeta {
	var out []SessionMeta
	for _, root := range grokRoots() {
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.EqualFold(d.Name(), "summary.json") {
				return nil
			}
			raw, err := os.ReadFile(p)
			if err != nil {
				return nil
			}
			var doc map[string]any
			if json.Unmarshal(raw, &doc) != nil {
				return nil
			}
			info, _ := doc["info"].(map[string]any)
			id := asString(info["id"])
			if id == "" {
				id = filepath.Base(filepath.Dir(p))
			}
			title := strings.TrimSpace(asString(doc["generated_title"]))
			summary := strings.TrimSpace(asString(doc["session_summary"]))
			if title == "" {
				title = summary
			}
			created := ParseTimestampMS(doc["created_at"])
			last := ParseTimestampMS(doc["last_active_at"])
			if last == 0 {
				last = ParseTimestampMS(doc["updated_at"])
			}
			if last == 0 {
				if fi, err := os.Stat(p); err == nil {
					last = fi.ModTime().UnixMilli()
				}
			}
			out = append(out, SessionMeta{
				ProviderID:    "grokbuild",
				SessionID:     id,
				Title:         TruncateRunes(title, TitleMaxChars),
				Summary:       TruncateRunes(summary, SummaryMaxChars),
				ProjectDir:    asString(info["cwd"]),
				CreatedAt:     created,
				LastActiveAt:  last,
				SourcePath:    p,
				ResumeCommand: fmt.Sprintf("grok --resume %s", id),
			})
			return nil
		})
	}
	return out
}

func loadGrokMessages(summaryPath string) ([]SessionMessage, error) {
	chatPath := filepath.Join(filepath.Dir(summaryPath), "chat_history.jsonl")
	return loadOpenAIChatJSONL(chatPath)
}

func deleteGrokSession(validatedSummaryPath string) error {
	return os.RemoveAll(filepath.Dir(validatedSummaryPath))
}

// ── Kimi Code ────────────────────────────────────────────────────────────────

func kimiRoots() []string {
	return []string{filepath.Join(HomeDir(), ".kimi-code", "sessions")}
}

func scanKimiSessions() []SessionMeta {
	root := filepath.Join(HomeDir(), ".kimi-code", "sessions")
	workspaces, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []SessionMeta
	for _, ws := range workspaces {
		if !ws.IsDir() {
			continue
		}
		entries, err := os.ReadDir(filepath.Join(root, ws.Name()))
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			dir := filepath.Join(root, ws.Name(), e.Name())
			wire := filepath.Join(dir, "agents", "main", "wire.jsonl")
			if _, err := os.Stat(wire); err != nil {
				continue
			}
			var state map[string]any
			for _, cand := range []string{filepath.Join(dir, "state.json"), filepath.Join(dir, "session-meta", "state.json")} {
				if b, err := os.ReadFile(cand); err == nil && json.Unmarshal(b, &state) == nil {
					break
				}
			}
			if state == nil || asBool(state["archived"]) {
				continue
			}
			if custom, ok := state["custom"].(map[string]any); ok && asString(custom["session_kind"]) == "child" {
				continue
			}
			cwd := asString(state["cwd"])
			if cwd == "" {
				cwd = asString(state["workDir"])
			}
			if cwd == "" {
				if custom, ok := state["custom"].(map[string]any); ok {
					cwd = asString(custom["cwd"])
				}
			}
			id := e.Name()
			out = append(out, SessionMeta{
				ProviderID:    "kimi",
				SessionID:     id,
				Title:         TruncateRunes(asString(state["title"]), TitleMaxChars),
				Summary:       TruncateRunes(asString(state["lastPrompt"]), SummaryMaxChars),
				ProjectDir:    cwd,
				CreatedAt:     ParseTimestampMS(state["createdAt"]),
				LastActiveAt:  ParseTimestampMS(state["updatedAt"]),
				SourcePath:    wire,
				ResumeCommand: fmt.Sprintf("kimi --session %s", id),
			})
		}
	}
	return out
}

func loadKimiMessages(wirePath string) ([]SessionMessage, error) {
	return loadOpenAIChatJSONL(wirePath)
}

func deleteKimiSession(validatedWirePath string) error {
	// <root>/<ws>/<sessionId>/agents/main/wire.jsonl
	sessDir := filepath.Dir(filepath.Dir(filepath.Dir(validatedWirePath)))
	return os.RemoveAll(sessDir)
}

// ── GitHub Copilot CLI ───────────────────────────────────────────────────────

func copilotRoots() []string {
	return []string{filepath.Join(HomeDir(), ".copilot", "session-state")}
}

func scanCopilotSessions() []SessionMeta {
	root := filepath.Join(HomeDir(), ".copilot", "session-state")
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []SessionMeta
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(root, e.Name())
		evPath := filepath.Join(dir, "events.jsonl")
		if _, err := os.Stat(evPath); err != nil {
			continue
		}
		ws := readSimpleYAMLKV(filepath.Join(dir, "workspace.yaml"))
		head, tail, err := ReadHeadTailLines(evPath, 64, 8)
		if err != nil {
			continue
		}
		id := ws["id"]
		cwd := ws["cwd"]
		created := ParseTimestampMS(ws["created_at"])
		updated := ParseTimestampMS(ws["updated_at"])
		firstPrompt := ""
		for _, line := range head {
			var ev map[string]any
			if json.Unmarshal([]byte(line), &ev) != nil {
				continue
			}
			data, _ := ev["data"].(map[string]any)
			switch asString(ev["type"]) {
			case "session.start":
				if id == "" {
					id = asString(data["sessionId"])
				}
				if cwd == "" {
					if ctx, ok := data["context"].(map[string]any); ok {
						cwd = asString(ctx["cwd"])
					}
				}
				if created == 0 {
					created = ParseTimestampMS(data["startTime"])
				}
			case "user.message":
				if firstPrompt == "" && data["parentToolCallId"] == nil {
					firstPrompt = strings.TrimSpace(asString(data["content"]))
				}
			}
		}
		if id == "" {
			id = e.Name()
		}
		var lastEv int64
		for i := len(tail) - 1; i >= 0; i-- {
			var ev map[string]any
			if json.Unmarshal([]byte(tail[i]), &ev) == nil {
				if ts := ParseTimestampMS(ev["timestamp"]); ts > 0 {
					lastEv = ts
					break
				}
			}
		}
		if updated > lastEv {
			lastEv = updated
		}
		if lastEv == 0 {
			lastEv = created
		}
		title := ws["name"]
		if title == "" {
			title = firstPrompt
		}
		summary := ws["summary"]
		if summary == "" {
			summary = firstPrompt
		}
		out = append(out, SessionMeta{
			ProviderID:    "copilot",
			SessionID:     id,
			Title:         TruncateRunes(title, TitleMaxChars),
			Summary:       TruncateRunes(summary, SummaryMaxChars),
			ProjectDir:    cwd,
			CreatedAt:     created,
			LastActiveAt:  lastEv,
			SourcePath:    evPath,
			ResumeCommand: fmt.Sprintf("copilot --resume %s", id),
		})
	}
	return out
}

func loadCopilotMessages(path string) ([]SessionMessage, error) {
	var messages []SessionMessage
	err := ForEachJSONL(path, func(ev map[string]any) {
		data, _ := ev["data"].(map[string]any)
		if data == nil || data["parentToolCallId"] != nil {
			return
		}
		ts := ParseTimestampMS(ev["timestamp"])
		switch asString(ev["type"]) {
		case "user.message":
			if txt := strings.TrimSpace(asString(data["content"])); txt != "" {
				m := NewMessageFromBlocks("user", ts, []SessionBlock{{Type: BlockText, Text: txt}})
				m.ID = asString(data["messageId"])
				messages = append(messages, m)
			}
		case "assistant.message":
			var blocks []SessionBlock
			if txt := strings.TrimSpace(asString(data["content"])); txt != "" {
				blocks = append(blocks, SessionBlock{Type: BlockText, Text: txt})
			}
			if reqs, ok := data["toolRequests"].([]any); ok {
				for _, r := range reqs {
					rm, ok := r.(map[string]any)
					if !ok {
						continue
					}
					rawName := asString(rm["name"])
					argsMap, _ := rm["arguments"].(map[string]any)
					kind, server := NormalizeToolKind(rawName)
					title, detail := ExtractToolTitle(kind, rawName, argsMap)
					inPrev, inFull, inLen := FormatJSONPreview(rm["arguments"])
					blocks = append(blocks, SessionBlock{
						Type:          BlockToolCall,
						CallID:        asString(rm["toolCallId"]),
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
			if len(blocks) > 0 {
				messages = append(messages, NewMessageFromBlocks("assistant", ts, blocks))
			}
		case "tool.execution_complete":
			callID := asString(data["toolCallId"])
			res := ExtractText(data["result"])
			status := ToolSuccess
			if !asBool(data["success"]) && data["success"] != nil {
				status = ToolError
			}
			prev, totalLen, lineCount, truncated := PreviewText(res, ResultPreviewLines, ResultPreviewChars)
			messages = append(messages, NewMessageFromBlocks("tool", ts, []SessionBlock{
				{
					Type:      BlockToolResult,
					CallID:    callID,
					Status:    status,
					Preview:   prev,
					FullText:  res,
					TotalLen:  totalLen,
					LineCount: lineCount,
					Truncated: truncated,
				},
			}))
		}
	})
	if err != nil {
		return nil, err
	}
	AssignTurnIDs(messages)
	return messages, nil
}

// ── CodeBuddy & WorkBuddy ────────────────────────────────────────────────────

func codebuddyRoots() []string {
	return []string{filepath.Join(HomeDir(), ".codebuddy", "projects")}
}

func workbuddyRoots() []string {
	return []string{filepath.Join(HomeDir(), ".workbuddy", "projects")}
}

func scanBuddySessions(providerID, projectsRoot string, hasResume bool) []SessionMeta {
	projects, err := os.ReadDir(projectsRoot)
	if err != nil {
		return nil
	}
	var out []SessionMeta
	for _, proj := range projects {
		if !proj.IsDir() {
			continue
		}
		entries, err := os.ReadDir(filepath.Join(projectsRoot, proj.Name()))
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".jsonl") {
				continue
			}
			p := filepath.Join(projectsRoot, proj.Name(), e.Name())
			head, tail, err := ReadHeadTailLines(p, 20, 30)
			if err != nil {
				continue
			}
			var id, cwd, aiTitle, firstUser, summary string
			var created, last int64
			for _, line := range head {
				var rec map[string]any
				if json.Unmarshal([]byte(line), &rec) != nil {
					continue
				}
				if id == "" {
					id = asString(rec["sessionId"])
				}
				if cwd == "" {
					cwd = asString(rec["cwd"])
				}
				if created == 0 {
					created = ParseTimestampMS(rec["timestamp"])
				}
				if asString(rec["type"]) == "ai-title" {
					aiTitle = strings.TrimSpace(asString(rec["aiTitle"]))
				}
				if firstUser == "" && asString(rec["type"]) == "message" && asString(rec["role"]) == "user" {
					txt := extractBuddyUserText(ExtractText(rec["content"]))
					if txt != "" {
						firstUser = txt
					}
				}
			}
			for i := len(tail) - 1; i >= 0; i-- {
				var rec map[string]any
				if json.Unmarshal([]byte(tail[i]), &rec) != nil {
					continue
				}
				if last == 0 {
					last = ParseTimestampMS(rec["timestamp"])
				}
				if aiTitle == "" && asString(rec["type"]) == "ai-title" {
					aiTitle = strings.TrimSpace(asString(rec["aiTitle"]))
				}
				if summary == "" && asString(rec["type"]) == "message" {
					txt := extractBuddyUserText(ExtractText(rec["content"]))
					if txt != "" {
						summary = txt
					}
				}
			}
			if id == "" {
				id = strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
			}
			title := aiTitle
			if title == "" {
				title = firstUser
			}
			var resumeCmd string
			if hasResume {
				resumeCmd = fmt.Sprintf("codebuddy --resume %s", id)
			}
			out = append(out, SessionMeta{
				ProviderID:    providerID,
				SessionID:     id,
				Title:         TruncateRunes(title, TitleMaxChars),
				Summary:       TruncateRunes(summary, SummaryMaxChars),
				ProjectDir:    cwd,
				CreatedAt:     created,
				LastActiveAt:  last,
				SourcePath:    p,
				ResumeCommand: resumeCmd,
			})
		}
	}
	return out
}

func extractBuddyUserText(raw string) string {
	const sTag, eTag = "<user_query>", "</user_query>"
	if i := strings.Index(raw, sTag); i >= 0 {
		rest := raw[i+len(sTag):]
		if j := strings.Index(rest, eTag); j >= 0 {
			return strings.TrimSpace(rest[:j])
		}
	}
	return strings.TrimSpace(raw)
}

func loadBuddyMessages(path string) ([]SessionMessage, error) {
	var messages []SessionMessage
	err := ForEachJSONL(path, func(rec map[string]any) {
		ts := ParseTimestampMS(rec["timestamp"])
		id := asString(rec["id"])
		switch asString(rec["type"]) {
		case "message":
			role := asString(rec["role"])
			if role != "user" && role != "assistant" {
				return
			}
			txt := ExtractText(rec["content"])
			if role == "user" {
				txt = extractBuddyUserText(txt)
			}
			if strings.TrimSpace(txt) == "" {
				return
			}
			m := NewMessageFromBlocks(role, ts, []SessionBlock{{Type: BlockText, Text: txt}})
			m.ID = id
			if pd, ok := rec["providerData"].(map[string]any); ok && asBool(pd["isMeta"]) {
				m.Injected = true
			}
			messages = append(messages, m)
		case "reasoning":
			txt := ExtractText(rec["rawContent"])
			if strings.TrimSpace(txt) == "" {
				return
			}
			prev, _, _ := PreviewChars(txt, ThinkingPreviewChars)
			messages = append(messages, NewMessageFromBlocks("assistant", ts, []SessionBlock{
				{Type: BlockThinking, Text: prev, FullText: txt},
			}))
		case "function_call":
			rawName := asString(rec["name"])
			argStr := asString(rec["arguments"])
			var argMap map[string]any
			_ = json.Unmarshal([]byte(argStr), &argMap)
			kind, server := NormalizeToolKind(rawName)
			title, detail := ExtractToolTitle(kind, rawName, argMap)
			inPrev, inFull, inLen := FormatJSONPreview(argStr)
			if argMap != nil {
				inPrev, inFull, inLen = FormatJSONPreview(argMap)
			}
			messages = append(messages, NewMessageFromBlocks("assistant", ts, []SessionBlock{
				{
					Type:          BlockToolCall,
					CallID:        asString(rec["callId"]),
					RawName:       rawName,
					ToolKind:      kind,
					Title:         title,
					Detail:        detail,
					Server:        server,
					InputPreview:  inPrev,
					InputFull:     inFull,
					InputTotalLen: inLen,
				},
			}))
		case "function_call_result":
			txt := ExtractText(rec["output"])
			prev, totalLen, lineCount, truncated := PreviewText(txt, ResultPreviewLines, ResultPreviewChars)
			status := ToolSuccess
			if strings.EqualFold(asString(rec["status"]), "error") {
				status = ToolError
			}
			messages = append(messages, NewMessageFromBlocks("tool", ts, []SessionBlock{
				{
					Type:      BlockToolResult,
					CallID:    asString(rec["callId"]),
					Status:    status,
					Preview:   prev,
					FullText:  txt,
					TotalLen:  totalLen,
					LineCount: lineCount,
					Truncated: truncated,
				},
			}))
		}
	})
	if err != nil {
		return nil, err
	}
	AssignTurnIDs(messages)
	return messages, nil
}

// ── DeepSeek Harness ─────────────────────────────────────────────────────────

func dshRoots() []string {
	return []string{filepath.Join(HomeDir(), ".dsh", "sessions")}
}

func scanDshSessions() []SessionMeta {
	root := filepath.Join(HomeDir(), ".dsh", "sessions")
	projects, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []SessionMeta
	for _, proj := range projects {
		if !proj.IsDir() {
			continue
		}
		sessions, err := os.ReadDir(filepath.Join(root, proj.Name()))
		if err != nil {
			continue
		}
		for _, sess := range sessions {
			if !sess.IsDir() {
				continue
			}
			sessDir := filepath.Join(root, proj.Name(), sess.Name())
			bestPath := pickLatestDshGeneration(sessDir)
			if bestPath == "" {
				continue
			}
			head, tail, err := ReadHeadTailLines(bestPath, 15, 20)
			if err != nil {
				continue
			}
			var cwd, firstUser, summary string
			var created, last int64
			for _, line := range head {
				var obj map[string]any
				if json.Unmarshal([]byte(line), &obj) != nil {
					continue
				}
				if created == 0 {
					created = ParseTimestampMS(obj["timestamp"])
				}
				if cwd == "" {
					cwd = asString(obj["cwd"])
				}
				if firstUser == "" && asString(obj["role"]) == "user" {
					firstUser = strings.TrimSpace(ExtractText(obj["content"]))
				}
			}
			for i := len(tail) - 1; i >= 0; i-- {
				var obj map[string]any
				if json.Unmarshal([]byte(tail[i]), &obj) != nil {
					continue
				}
				if last == 0 {
					last = ParseTimestampMS(obj["timestamp"])
				}
				if summary == "" {
					if t := strings.TrimSpace(ExtractText(obj["content"])); t != "" {
						summary = t
					}
				}
			}
			if last == 0 {
				if fi, err := os.Stat(bestPath); err == nil {
					last = fi.ModTime().UnixMilli()
				}
			}
			out = append(out, SessionMeta{
				ProviderID:   "dsh",
				SessionID:    sess.Name(),
				Title:        TruncateRunes(firstUser, TitleMaxChars),
				Summary:      TruncateRunes(summary, SummaryMaxChars),
				ProjectDir:   cwd,
				CreatedAt:    created,
				LastActiveAt: last,
				SourcePath:   bestPath,
			})
		}
	}
	return out
}

func pickLatestDshGeneration(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	type cand struct {
		gen  int
		path string
	}
	var cands []cand
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasPrefix(name, "session.v") {
			continue
		}
		rest := strings.TrimPrefix(name, "session.v")
		rest = strings.TrimSuffix(rest, ".jsonl.zstd")
		rest = strings.TrimSuffix(rest, ".jsonl")
		if g, err := strconv.Atoi(rest); err == nil {
			cands = append(cands, cand{gen: g, path: filepath.Join(dir, name)})
		}
	}
	if len(cands) == 0 {
		return ""
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].gen > cands[j].gen })
	return cands[0].path
}

func loadDshMessages(path string) ([]SessionMessage, error) {
	return loadOpenAIChatJSONL(path)
}

// ── Hermes JSONL ─────────────────────────────────────────────────────────────

func hermesRoots() []string {
	return []string{filepath.Join(HomeDir(), ".hermes", "sessions")}
}

func scanHermesJSONLSessions() []SessionMeta {
	root := filepath.Join(HomeDir(), ".hermes", "sessions")
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []SessionMeta
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".jsonl") {
			continue
		}
		p := filepath.Join(root, e.Name())
		head, tail, err := ReadHeadTailLines(p, 15, 20)
		if err != nil {
			continue
		}
		id := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
		var firstUser, summary string
		var created, last int64
		for _, line := range head {
			var obj map[string]any
			if json.Unmarshal([]byte(line), &obj) != nil {
				continue
			}
			if created == 0 {
				created = ParseTimestampMS(obj["timestamp"])
			}
			if firstUser == "" && asString(obj["role"]) == "user" {
				firstUser = strings.TrimSpace(ExtractText(obj["content"]))
			}
		}
		for i := len(tail) - 1; i >= 0; i-- {
			var obj map[string]any
			if json.Unmarshal([]byte(tail[i]), &obj) != nil {
				continue
			}
			if last == 0 {
				last = ParseTimestampMS(obj["timestamp"])
			}
			if summary == "" {
				if t := strings.TrimSpace(ExtractText(obj["content"])); t != "" {
					summary = t
				}
			}
		}
		if last == 0 {
			if fi, err := os.Stat(p); err == nil {
				last = fi.ModTime().UnixMilli()
			}
		}
		out = append(out, SessionMeta{
			ProviderID:   "hermes",
			SessionID:    id,
			Title:        TruncateRunes(firstUser, TitleMaxChars),
			Summary:      TruncateRunes(summary, SummaryMaxChars),
			CreatedAt:    created,
			LastActiveAt: last,
			SourcePath:   p,
		})
	}
	return out
}

func loadHermesJSONLMessages(path string) ([]SessionMessage, error) {
	return loadOpenAIChatJSONL(path)
}

// ── OpenCode legacy JSON storage ─────────────────────────────────────────────

func openCodeBaseDir() string {
	if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
		return filepath.Join(ExpandHome(xdg), "opencode")
	}
	return filepath.Join(HomeDir(), ".local", "share", "opencode")
}

func openCodeRoots() []string {
	return []string{filepath.Join(openCodeBaseDir(), "storage")}
}

func scanOpenCodeJSONSessions() []SessionMeta {
	storage := filepath.Join(openCodeBaseDir(), "storage")
	sessRoot := filepath.Join(storage, "session")
	var out []SessionMeta
	_ = filepath.WalkDir(sessRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.EqualFold(filepath.Ext(p), ".json") {
			return nil
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		var doc map[string]any
		if json.Unmarshal(raw, &doc) != nil {
			return nil
		}
		id := asString(doc["id"])
		if id == "" {
			return nil
		}
		timeMap, _ := doc["time"].(map[string]any)
		created := ParseTimestampMS(timeMap["created"])
		updated := ParseTimestampMS(timeMap["updated"])
		msgDir := filepath.Join(storage, "message", id)
		out = append(out, SessionMeta{
			ProviderID:    "opencode",
			SessionID:     id,
			Title:         TruncateRunes(asString(doc["title"]), TitleMaxChars),
			ProjectDir:    asString(doc["directory"]),
			CreatedAt:     created,
			LastActiveAt:  updated,
			SourcePath:    msgDir,
			ResumeCommand: fmt.Sprintf("opencode -s %s", id),
		})
		return nil
	})
	return out
}

func loadOpenCodeJSONMessages(msgDir string) ([]SessionMessage, error) {
	entries, err := os.ReadDir(msgDir)
	if err != nil {
		return nil, err
	}
	storage := filepath.Dir(filepath.Dir(msgDir))
	type rawMsg struct {
		ts  int64
		msg SessionMessage
	}
	var items []rawMsg
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(msgDir, e.Name()))
		if err != nil {
			continue
		}
		var doc map[string]any
		if json.Unmarshal(b, &doc) != nil {
			continue
		}
		msgID := asString(doc["id"])
		role := asString(doc["role"])
		if role == "" {
			role = "assistant"
		}
		timeMap, _ := doc["time"].(map[string]any)
		ts := ParseTimestampMS(timeMap["created"])
		var blocks []SessionBlock
		partDir := filepath.Join(storage, "part", msgID)
		if parts, err := os.ReadDir(partDir); err == nil {
			for _, pe := range parts {
				if pe.IsDir() || !strings.EqualFold(filepath.Ext(pe.Name()), ".json") {
					continue
				}
				pb, err := os.ReadFile(filepath.Join(partDir, pe.Name()))
				if err != nil {
					continue
				}
				var pdoc map[string]any
				if json.Unmarshal(pb, &pdoc) == nil {
					blocks = append(blocks, parseOpenCodePart(pdoc)...)
				}
			}
		}
		if len(blocks) == 0 {
			continue
		}
		m := NewMessageFromBlocks(role, ts, blocks)
		m.ID = msgID
		items = append(items, rawMsg{ts: ts, msg: m})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].ts < items[j].ts })
	out := make([]SessionMessage, 0, len(items))
	for _, it := range items {
		out = append(out, it.msg)
	}
	AssignTurnIDs(out)
	return out, nil
}

func parseOpenCodePart(p map[string]any) []SessionBlock {
	switch asString(p["type"]) {
	case "text":
		if t := strings.TrimSpace(asString(p["text"])); t != "" {
			return []SessionBlock{{Type: BlockText, Text: t}}
		}
	case "reasoning":
		if t := strings.TrimSpace(asString(p["text"])); t != "" {
			prev, _, _ := PreviewChars(t, ThinkingPreviewChars)
			return []SessionBlock{{Type: BlockThinking, Text: prev, FullText: t}}
		}
	case "tool":
		rawName := asString(p["tool"])
		callID := asString(p["callID"])
		state, _ := p["state"].(map[string]any)
		inputMap, _ := state["input"].(map[string]any)
		kind, server := NormalizeToolKind(rawName)
		title, detail := ExtractToolTitle(kind, rawName, inputMap)
		inPrev, inFull, inLen := FormatJSONPreview(state["input"])
		blocks := []SessionBlock{
			{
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
			},
		}
		if state != nil {
			out := asString(state["output"])
			if out == "" {
				out = asString(state["error"])
			}
			st := ToolPending
			switch asString(state["status"]) {
			case "completed":
				st = ToolSuccess
			case "error":
				st = ToolError
			}
			if out != "" || st != ToolPending {
				prev, totalLen, lineCount, truncated := PreviewText(out, ResultPreviewLines, ResultPreviewChars)
				blocks = append(blocks, SessionBlock{
					Type:      BlockToolResult,
					CallID:    callID,
					Status:    st,
					Preview:   prev,
					FullText:  out,
					TotalLen:  totalLen,
					LineCount: lineCount,
					Truncated: truncated,
				})
			}
		}
		return blocks
	case "step-finish":
		tokens := uint64(0)
		if tok, ok := p["tokens"].(map[string]any); ok {
			tokens = asUint64(tok["input"]) + asUint64(tok["output"])
		}
		return []SessionBlock{
			{
				Type:      BlockStep,
				StepPhase: "finish",
				Tokens:    tokens,
				CostUSD:   asFloat64(p["cost"]),
				Reason:    asString(p["reason"]),
			},
		}
	}
	return nil
}

// ── Shared OpenAI-style JSONL parser (Grok, Kimi, DSH, Hermes JSONL) ─────────

func loadOpenAIChatJSONL(path string) ([]SessionMessage, error) {
	var messages []SessionMessage
	err := ForEachJSONL(path, func(obj map[string]any) {
		ts := ParseTimestampMS(obj["timestamp"])
		role := asString(obj["role"])
		if role == "" {
			role = asString(obj["type"])
		}
		if msg, ok := obj["message"].(map[string]any); ok {
			if r := asString(msg["role"]); r != "" {
				role = r
			}
			obj = msg
		}
		switch role {
		case "user", "assistant", "system":
			var blocks []SessionBlock
			if th := strings.TrimSpace(asString(obj["reasoning_content"])); th != "" {
				prev, _, _ := PreviewChars(th, ThinkingPreviewChars)
				blocks = append(blocks, SessionBlock{Type: BlockThinking, Text: prev, FullText: th})
			}
			if txt := strings.TrimSpace(ExtractText(obj["content"])); txt != "" {
				blocks = append(blocks, SessionBlock{Type: BlockText, Text: txt})
			}
			if tcs, ok := obj["tool_calls"].([]any); ok {
				for _, rawTC := range tcs {
					tc, ok := rawTC.(map[string]any)
					if !ok {
						continue
					}
					fn, _ := tc["function"].(map[string]any)
					rawName := asString(fn["name"])
					if rawName == "" {
						rawName = asString(tc["name"])
					}
					argStr := asString(fn["arguments"])
					var argMap map[string]any
					_ = json.Unmarshal([]byte(argStr), &argMap)
					kind, server := NormalizeToolKind(rawName)
					title, detail := ExtractToolTitle(kind, rawName, argMap)
					inPrev, inFull, inLen := FormatJSONPreview(argStr)
					if argMap != nil {
						inPrev, inFull, inLen = FormatJSONPreview(argMap)
					}
					blocks = append(blocks, SessionBlock{
						Type:          BlockToolCall,
						CallID:        asString(tc["id"]),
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
				return
			}
			m := NewMessageFromBlocks(role, ts, blocks)
			if role == "system" {
				m.Injected = true
			}
			messages = append(messages, m)
		case "tool":
			txt := ExtractText(obj["content"])
			prev, totalLen, lineCount, truncated := PreviewText(txt, ResultPreviewLines, ResultPreviewChars)
			messages = append(messages, NewMessageFromBlocks("tool", ts, []SessionBlock{
				{
					Type:      BlockToolResult,
					CallID:    asString(obj["tool_call_id"]),
					Status:    ToolSuccess,
					Preview:   prev,
					FullText:  txt,
					TotalLen:  totalLen,
					LineCount: lineCount,
					Truncated: truncated,
				},
			}))
		}
	})
	if err != nil {
		return nil, err
	}
	AssignTurnIDs(messages)
	return messages, nil
}

func readSimpleYAMLKV(path string) map[string]string {
	out := make(map[string]string)
	b, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		v = strings.Trim(v, `"'`)
		if k != "" && v != "" {
			out[k] = v
		}
	}
	return out
}
