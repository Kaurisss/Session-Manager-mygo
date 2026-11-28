package session

import (
	"fmt"
	"strings"
)

// ReaderFilter controls which rows appear in the Session Reader.
type ReaderFilter string

const (
	FilterAll          ReaderFilter = "all"
	FilterConversation ReaderFilter = "conversation"
	FilterChanges      ReaderFilter = "changes"
)

// StepKind identifies the type of a TimelineStep.
type StepKind string

const (
	StepTool     StepKind = "tool"
	StepThinking StepKind = "thinking"
	StepNote     StepKind = "note"
	StepImage    StepKind = "image"
	StepEvent    StepKind = "event"
	StepMerged   StepKind = "merged"
)

// TimelineStep is one step in an agent's execution timeline within a turn.
type TimelineStep struct {
	ID                 string
	Kind               StepKind
	MessageIndex       int
	ResultMessageIndex int
	Call               *SessionBlock
	Result             *SessionBlock
	Thinking           *SessionBlock
	Event              *SessionBlock
	Image              *SessionBlock
	NoteText           string
	Status             ToolStatus
	MergeKind          string // "explored" | "mcp"
	Server             string
	Children           []TimelineStep
	Tokens             uint64
	CostUSD            float64
}

// IsFailure reports whether a step failed or was interrupted.
func (s TimelineStep) IsFailure() bool {
	return s.Status == ToolError || s.Status == ToolInterrupted
}

// HasDiff reports whether a step contains file edits or writes.
func (s TimelineStep) HasDiff() bool {
	if s.Call != nil && (s.Call.Diff != nil || s.Call.ToolKind == ToolEdit || s.Call.ToolKind == ToolWrite) {
		return true
	}
	for _, ch := range s.Children {
		if ch.HasDiff() {
			return true
		}
	}
	return false
}

// TurnQuestion is the user's prompt starting a turn.
type TurnQuestion struct {
	MessageIndex int
	Text         string
	Images       []SessionBlock
	TS           int64
}

// TurnFinal is the agent's final response for a turn.
type TurnFinal struct {
	MessageIndex int
	Text         string
	Images       []SessionBlock
	TS           int64
	Model        string
	Tokens       uint64
	CostUSD      float64
}

// SessionTurn groups one user prompt, the agent's intermediate steps, events, and final reply.
type SessionTurn struct {
	Key               string
	Index             int
	FirstMessageIndex int
	LastMessageIndex  int
	Question          *TurnQuestion
	LeadingEvents     []SessionBlock
	Steps             []TimelineStep
	Final             *TurnFinal
	TrailingEvents    []SessionBlock
	InjectedIndices   []int
	Aborted           bool
	TS                int64
	ErrorCount        int
	DiffAdded         int
	DiffRemoved       int
	DiffFiles         int
}

// QuestionPreview returns a short 1-line summary for the Turn Outline.
func (t SessionTurn) QuestionPreview() string {
	if t.Question != nil && strings.TrimSpace(t.Question.Text) != "" {
		return TruncateRunes(t.Question.Text, 72)
	}
	if t.Final != nil && strings.TrimSpace(t.Final.Text) != "" {
		return TruncateRunes(t.Final.Text, 72)
	}
	return fmt.Sprintf("第 %d 轮", t.Index+1)
}

// BuildTurns structures flat SessionMessages into Turns with paired tool calls/results and merged step runs.
func BuildTurns(messages []SessionMessage, style AgentReaderStyle) []SessionTurn {
	if len(messages) == 0 {
		return nil
	}

	type msgRange struct {
		key   string
		start int
		end   int
	}
	var groups []msgRange
	seen := make(map[string]int)
	autoTurn := 0
	lastID := ""

	for i, m := range messages {
		id := m.TurnID
		if id == "" {
			if m.Role == "user" && !m.Injected && !m.IsEmpty() {
				autoTurn++
			}
			id = fmt.Sprintf("auto-%d", autoTurn)
		}
		if len(groups) > 0 && lastID == id {
			groups[len(groups)-1].end = i
			continue
		}
		lastID = id
		cnt := seen[id]
		seen[id] = cnt + 1
		key := id
		if cnt > 0 {
			key = fmt.Sprintf("%s#%d", id, cnt)
		}
		groups = append(groups, msgRange{key: key, start: i, end: i})
	}

	turns := make([]SessionTurn, 0, len(groups))
	for _, g := range groups {
		turn := buildSingleTurn(g.key, len(turns), messages, g.start, g.end, style)
		// Skip turns that contain only injected messages if nothing else is visible
		if turn.Question == nil && turn.Final == nil && len(turn.Steps) == 0 && len(turn.LeadingEvents) == 0 && len(turn.TrailingEvents) == 0 && len(turn.InjectedIndices) == 0 {
			continue
		}
		turns = append(turns, turn)
	}
	return turns
}

func buildSingleTurn(key string, turnIdx int, messages []SessionMessage, start, end int, style AgentReaderStyle) SessionTurn {
	turn := SessionTurn{
		Key:               key,
		Index:             turnIdx,
		FirstMessageIndex: start,
		LastMessageIndex:  end,
	}

	callIdxByID := make(map[string]int)
	var rawSteps []TimelineStep
	stepSeq := 0
	nextStepID := func() string {
		stepSeq++
		return fmt.Sprintf("%s:s%d", key, stepSeq)
	}

	// Track candidate final assistant text (the last assistant text with no subsequent tool call)
	type pendingFinal struct {
		msgIdx int
		text   string
		images []SessionBlock
		ts     int64
		model  string
		tokens uint64
		cost   float64
	}
	var candidateFinal *pendingFinal

	flushCandidateToNote := func() {
		if candidateFinal == nil {
			return
		}
		if strings.TrimSpace(candidateFinal.text) != "" {
			rawSteps = append(rawSteps, TimelineStep{
				ID:           nextStepID(),
				Kind:         StepNote,
				MessageIndex: candidateFinal.msgIdx,
				NoteText:     candidateFinal.text,
				Status:       ToolSuccess,
			})
		}
		for _, img := range candidateFinal.images {
			im := img
			rawSteps = append(rawSteps, TimelineStep{
				ID:           nextStepID(),
				Kind:         StepImage,
				MessageIndex: candidateFinal.msgIdx,
				Image:        &im,
				Status:       ToolSuccess,
			})
		}
		candidateFinal = nil
	}

	for i := start; i <= end; i++ {
		m := messages[i]
		if m.Injected {
			turn.InjectedIndices = append(turn.InjectedIndices, i)
			continue
		}
		blocks := m.Blocks
		if len(blocks) == 0 && strings.TrimSpace(m.Content) != "" {
			if m.Role == "tool" {
				blocks = []SessionBlock{{Type: BlockToolResult, Status: ToolUnknown, Preview: m.Content, FullText: m.Content, TotalLen: len(m.Content)}}
			} else {
				blocks = []SessionBlock{{Type: BlockText, Text: m.Content}}
			}
		}

		if m.Role == "user" && turn.Question == nil {
			var texts []string
			var imgs []SessionBlock
			for _, b := range blocks {
				switch b.Type {
				case BlockText:
					if strings.TrimSpace(b.Text) != "" {
						texts = append(texts, b.Text)
					}
				case BlockImage:
					imgs = append(imgs, b)
				}
			}
			if len(texts) > 0 || len(imgs) > 0 {
				turn.Question = &TurnQuestion{
					MessageIndex: i,
					Text:         strings.Join(texts, "\n\n"),
					Images:       imgs,
					TS:           m.TS,
				}
				turn.TS = m.TS
				continue
			}
		}

		for _, b := range blocks {
			blk := b
			switch blk.Type {
			case BlockThinking:
				flushCandidateToNote()
				rawSteps = append(rawSteps, TimelineStep{
					ID:           nextStepID(),
					Kind:         StepThinking,
					MessageIndex: i,
					Thinking:     &blk,
					Status:       ToolSuccess,
				})
			case BlockToolCall:
				flushCandidateToNote()
				id := nextStepID()
				idx := len(rawSteps)
				rawSteps = append(rawSteps, TimelineStep{
					ID:           id,
					Kind:         StepTool,
					MessageIndex: i,
					Call:         &blk,
					Status:       ToolPending,
				})
				if blk.CallID != "" {
					callIdxByID[blk.CallID] = idx
				}
			case BlockToolResult:
				if blk.CallID != "" {
					if idx, ok := callIdxByID[blk.CallID]; ok {
						rawSteps[idx].Result = &blk
						rawSteps[idx].ResultMessageIndex = i
						rawSteps[idx].Status = blk.Status
						continue
					}
				}
				flushCandidateToNote()
				rawSteps = append(rawSteps, TimelineStep{
					ID:                 nextStepID(),
					Kind:               StepTool,
					MessageIndex:       i,
					ResultMessageIndex: i,
					Result:             &blk,
					Status:             blk.Status,
				})
			case BlockText:
				if m.Role == "assistant" {
					if strings.TrimSpace(blk.Text) == "" {
						continue
					}
					if candidateFinal != nil && candidateFinal.msgIdx == i {
						candidateFinal.text += "\n\n" + blk.Text
					} else {
						flushCandidateToNote()
						pf := &pendingFinal{
							msgIdx: i,
							text:   blk.Text,
							ts:     m.TS,
						}
						if m.Meta != nil {
							pf.model = m.Meta.Model
							pf.tokens = m.Meta.InputTokens + m.Meta.OutputTokens
							pf.cost = m.Meta.CostUSD
						}
						candidateFinal = pf
					}
				} else if m.Role == "user" && turn.Question != nil && strings.TrimSpace(blk.Text) != "" {
					turn.Question.Text += "\n\n" + blk.Text
				}
			case BlockImage:
				if m.Role == "assistant" && candidateFinal != nil {
					candidateFinal.images = append(candidateFinal.images, blk)
				} else {
					rawSteps = append(rawSteps, TimelineStep{
						ID:           nextStepID(),
						Kind:         StepImage,
						MessageIndex: i,
						Image:        &blk,
						Status:       ToolSuccess,
					})
				}
			case BlockEvent:
				if blk.EventKind == EventAborted {
					turn.Aborted = true
				}
				if turn.Question == nil && len(rawSteps) == 0 {
					turn.LeadingEvents = append(turn.LeadingEvents, blk)
				} else if candidateFinal != nil || blk.EventKind == EventAborted || blk.EventKind == EventPrLink || blk.EventKind == EventHook {
					turn.TrailingEvents = append(turn.TrailingEvents, blk)
				} else {
					rawSteps = append(rawSteps, TimelineStep{
						ID:           nextStepID(),
						Kind:         StepEvent,
						MessageIndex: i,
						Event:        &blk,
						Status:       ToolSuccess,
					})
				}
			case BlockStep:
				if blk.StepPhase == "finish" && (blk.Tokens > 0 || blk.CostUSD > 0) {
					if candidateFinal != nil {
						candidateFinal.tokens += blk.Tokens
						candidateFinal.cost += blk.CostUSD
					} else if len(rawSteps) > 0 {
						rawSteps[len(rawSteps)-1].Tokens += blk.Tokens
						rawSteps[len(rawSteps)-1].CostUSD += blk.CostUSD
					}
				}
			}
		}
	}

	if candidateFinal != nil {
		turn.Final = &TurnFinal{
			MessageIndex: candidateFinal.msgIdx,
			Text:         candidateFinal.text,
			Images:       candidateFinal.images,
			TS:           candidateFinal.ts,
			Model:        candidateFinal.model,
			Tokens:       candidateFinal.tokens,
			CostUSD:      candidateFinal.cost,
		}
		if turn.TS == 0 {
			turn.TS = candidateFinal.ts
		}
	}

	// Merge consecutive read/search (Codex) or same-server MCP (Claude) steps
	turn.Steps = mergeTimelineSteps(rawSteps, style)
	for _, s := range turn.Steps {
		if s.IsFailure() {
			turn.ErrorCount++
		}
		if s.Call != nil && s.Call.Diff != nil {
			turn.DiffAdded += s.Call.Diff.Added
			turn.DiffRemoved += s.Call.Diff.Removed
			turn.DiffFiles += len(s.Call.Diff.Files)
		}
	}
	return turn
}

func mergeTimelineSteps(steps []TimelineStep, style AgentReaderStyle) []TimelineStep {
	if !style.MergeReadSearch && !style.MergeMCPSameSrv {
		return steps
	}
	var out []TimelineStep
	i := 0
	for i < len(steps) {
		cur := steps[i]
		if style.MergeReadSearch && isReadSearchStep(cur) {
			j := i + 1
			for j < len(steps) && isReadSearchStep(steps[j]) {
				j++
			}
			if j-i >= 2 {
				children := append([]TimelineStep(nil), steps[i:j]...)
				out = append(out, TimelineStep{
					ID:           cur.ID + ":merged",
					Kind:         StepMerged,
					MessageIndex: cur.MessageIndex,
					MergeKind:    "explored",
					Children:     children,
					Status:       mergedStatus(children),
				})
				i = j
				continue
			}
		}
		if style.MergeMCPSameSrv && cur.Kind == StepTool && cur.Call != nil && cur.Call.ToolKind == ToolMCP && cur.Call.Server != "" {
			srv := cur.Call.Server
			j := i + 1
			for j < len(steps) && steps[j].Kind == StepTool && steps[j].Call != nil && steps[j].Call.ToolKind == ToolMCP && steps[j].Call.Server == srv {
				j++
			}
			if j-i >= 2 {
				children := append([]TimelineStep(nil), steps[i:j]...)
				out = append(out, TimelineStep{
					ID:           cur.ID + ":mcp",
					Kind:         StepMerged,
					MessageIndex: cur.MessageIndex,
					MergeKind:    "mcp",
					Server:       srv,
					Children:     children,
					Status:       mergedStatus(children),
				})
				i = j
				continue
			}
		}
		out = append(out, cur)
		i++
	}
	return out
}

func isReadSearchStep(s TimelineStep) bool {
	return s.Kind == StepTool && s.Call != nil && (s.Call.ToolKind == ToolRead || s.Call.ToolKind == ToolSearch) && !s.IsFailure()
}

func mergedStatus(children []TimelineStep) ToolStatus {
	for _, c := range children {
		if c.Status == ToolError {
			return ToolError
		}
		if c.Status == ToolInterrupted {
			return ToolInterrupted
		}
	}
	return ToolSuccess
}

// FormatStepTitle formats a step's title according to the agent's native style.
func FormatStepTitle(step TimelineStep, style AgentReaderStyle, projectDir string) string {
	switch step.Kind {
	case StepMerged:
		if step.MergeKind == "explored" {
			return fmt.Sprintf("Explored %d files / searches", len(step.Children))
		}
		return fmt.Sprintf("Called %s %d times", step.Server, len(step.Children))
	case StepThinking:
		if step.Thinking != nil && step.Thinking.Summary != "" {
			return style.ThinkingLabel + " · " + TruncateRunes(step.Thinking.Summary, 80)
		}
		if step.Thinking != nil && step.Thinking.Redacted {
			return style.ThinkingLabel + "（已隐藏）"
		}
		return style.ThinkingLabel
	case StepNote:
		return TruncateRunes(step.NoteText, 120)
	case StepImage:
		if step.Image != nil && step.Image.Alt != "" {
			return "[图片] " + step.Image.Alt
		}
		return "[图片]"
	case StepEvent:
		if step.Event != nil {
			return DescribeEvent(*step.Event)
		}
		return "事件"
	case StepTool:
		if step.Call == nil {
			return "工具输出"
		}
		arg := step.Call.Title
		if projectDir != "" && strings.HasPrefix(arg, projectDir) {
			rel := strings.TrimPrefix(strings.TrimPrefix(arg, projectDir), "/")
			rel = strings.TrimPrefix(rel, `\`)
			if rel != "" {
				arg = rel
			}
		}
		if style.TitleFormat == "call" {
			name := step.Call.RawName
			if name == "Edit" {
				name = "Update"
			}
			if arg != "" && arg != name {
				return fmt.Sprintf("%s(%s)", name, TruncateRunes(arg, 120))
			}
			return name
		}
		verb := style.Verbs[step.Call.ToolKind]
		if verb == "" {
			verb = step.Call.RawName
		}
		if arg != "" && arg != verb {
			return verb + " " + TruncateRunes(arg, 120)
		}
		return verb
	}
	return ""
}

// DescribeEvent turns an Event block into a concise human-readable label.
func DescribeEvent(b SessionBlock) string {
	switch b.EventKind {
	case EventAborted:
		if b.Text != "" {
			return "已中断：" + b.Text
		}
		return "已中断"
	case EventCompaction:
		if b.Text != "" {
			return "上下文已压缩：" + TruncateRunes(b.Text, 120)
		}
		return "上下文已压缩"
	case EventModelChange:
		return "切换模型：" + b.Text
	case EventThinkingLevel:
		return "思考强度：" + b.Text
	case EventPrLink:
		if b.URL != "" {
			return b.Text + " (" + b.URL + ")"
		}
		return b.Text
	case EventHook:
		return "Hook 错误：" + TruncateRunes(b.Text, 120)
	case EventGoal:
		return "目标更新：" + TruncateRunes(b.Text, 120)
	case EventError:
		return "错误：" + TruncateRunes(b.Text, 120)
	default:
		if b.Text != "" {
			return TruncateRunes(b.Text, 120)
		}
		return string(b.EventKind)
	}
}

// SummarizeTurnTimeline builds the collapsed summary label for a turn's execution steps.
func SummarizeTurnTimeline(turn SessionTurn) string {
	toolCount := 0
	thinkCount := 0
	for _, s := range turn.Steps {
		switch s.Kind {
		case StepThinking:
			thinkCount++
		case StepMerged:
			toolCount += len(s.Children)
		case StepTool:
			toolCount++
		}
	}
	var parts []string
	if toolCount > 0 {
		parts = append(parts, fmt.Sprintf("%d 个步骤", toolCount))
	}
	if thinkCount > 0 {
		parts = append(parts, fmt.Sprintf("%d 段思考", thinkCount))
	}
	if turn.DiffFiles > 0 {
		parts = append(parts, fmt.Sprintf("改动 %d 个文件 (+%d −%d)", turn.DiffFiles, turn.DiffAdded, turn.DiffRemoved))
	}
	if turn.ErrorCount > 0 {
		parts = append(parts, fmt.Sprintf("%d 处失败", turn.ErrorCount))
	}
	if len(parts) == 0 {
		return fmt.Sprintf("执行过程（%d 项）", len(turn.Steps))
	}
	return strings.Join(parts, " · ")
}

// ReaderRowKind classifies a flattened virtual-list row in SessionReader.
type ReaderRowKind string

const (
	RowTurnDivider ReaderRowKind = "turn_divider"
	RowEvent       ReaderRowKind = "event"
	RowInjected    ReaderRowKind = "injected"
	RowQuestion    ReaderRowKind = "question"
	RowTimeline    ReaderRowKind = "timeline"
	RowStep        ReaderRowKind = "step"
	RowFinal       ReaderRowKind = "final"
)

// ReaderRow is one virtualized item rendered by ui.List in SessionReader.
type ReaderRow struct {
	Key          string
	Kind         ReaderRowKind
	TurnIndex    int
	StepIndex    int
	MessageIndex int
	Event        *SessionBlock
	Step         *TimelineStep
	Expanded     bool
}

// FlattenOptions configures how turns flatten into virtualized rows.
type FlattenOptions struct {
	Filter        ReaderFilter
	ExpandAll     bool
	ShowInjected  bool
	TurnOverrides map[string]bool
	ForceExpand   map[int]bool // turn indices forced open (e.g. search hit inside steps)
}

// FlattenRows converts turns into the flat slice of ReaderRows for ui.List.
func FlattenRows(turns []SessionTurn, opts FlattenOptions) []ReaderRow {
	var rows []ReaderRow
	for ti := range turns {
		turn := &turns[ti]
		if opts.Filter == FilterChanges {
			hasChanges := false
			for _, s := range turn.Steps {
				if s.HasDiff() {
					hasChanges = true
					break
				}
			}
			if !hasChanges {
				continue
			}
		}

		if len(rows) > 0 {
			rows = append(rows, ReaderRow{
				Key:       turn.Key + ":div",
				Kind:      RowTurnDivider,
				TurnIndex: ti,
			})
		}

		if opts.ShowInjected {
			for _, msgIdx := range turn.InjectedIndices {
				rows = append(rows, ReaderRow{
					Key:          fmt.Sprintf("%s:inj:%d", turn.Key, msgIdx),
					Kind:         RowInjected,
					TurnIndex:    ti,
					MessageIndex: msgIdx,
				})
			}
		}

		for ei := range turn.LeadingEvents {
			ev := turn.LeadingEvents[ei]
			rows = append(rows, ReaderRow{
				Key:       fmt.Sprintf("%s:lev:%d", turn.Key, ei),
				Kind:      RowEvent,
				TurnIndex: ti,
				Event:     &ev,
			})
		}

		if turn.Question != nil {
			rows = append(rows, ReaderRow{
				Key:          turn.Key + ":q",
				Kind:         RowQuestion,
				TurnIndex:    ti,
				MessageIndex: turn.Question.MessageIndex,
			})
		}

		if opts.Filter != FilterConversation && len(turn.Steps) > 0 {
			expanded := opts.ExpandAll || opts.ForceExpand[ti]
			if ov, ok := opts.TurnOverrides[turn.Key]; ok {
				expanded = ov
			}
			if opts.Filter == FilterChanges {
				expanded = true
			}
			rows = append(rows, ReaderRow{
				Key:       turn.Key + ":tl",
				Kind:      RowTimeline,
				TurnIndex: ti,
				Expanded:  expanded,
			})
			if expanded {
				for si := range turn.Steps {
					st := turn.Steps[si]
					if opts.Filter == FilterChanges && !st.HasDiff() {
						continue
					}
					rows = append(rows, ReaderRow{
						Key:          st.ID,
						Kind:         RowStep,
						TurnIndex:    ti,
						StepIndex:    si,
						MessageIndex: st.MessageIndex,
						Step:         &st,
					})
				}
			}
		}

		if turn.Final != nil && opts.Filter != FilterChanges {
			rows = append(rows, ReaderRow{
				Key:          turn.Key + ":final",
				Kind:         RowFinal,
				TurnIndex:    ti,
				MessageIndex: turn.Final.MessageIndex,
			})
		}

		for ei := range turn.TrailingEvents {
			ev := turn.TrailingEvents[ei]
			rows = append(rows, ReaderRow{
				Key:       fmt.Sprintf("%s:tev:%d", turn.Key, ei),
				Kind:      RowEvent,
				TurnIndex: ti,
				Event:     &ev,
			})
		}
	}
	return rows
}

// ReaderSearchHit locates a match inside the flattened turns for in-session FindBar navigation.
type ReaderSearchHit struct {
	TurnIndex    int
	RowKey       string
	MessageIndex int
	InSteps      bool
}

// FindInTurns locates every turn/row matching query (case-insensitive).
func FindInTurns(turns []SessionTurn, query string) []ReaderSearchHit {
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		return nil
	}
	var hits []ReaderSearchHit
	for ti, turn := range turns {
		if turn.Question != nil && strings.Contains(strings.ToLower(turn.Question.Text), needle) {
			hits = append(hits, ReaderSearchHit{
				TurnIndex:    ti,
				RowKey:       turn.Key + ":q",
				MessageIndex: turn.Question.MessageIndex,
			})
		}
		for _, st := range turn.Steps {
			hay := stepSearchText(st)
			if hay != "" && strings.Contains(strings.ToLower(hay), needle) {
				hits = append(hits, ReaderSearchHit{
					TurnIndex:    ti,
					RowKey:       st.ID,
					MessageIndex: st.MessageIndex,
					InSteps:      true,
				})
			}
		}
		if turn.Final != nil && strings.Contains(strings.ToLower(turn.Final.Text), needle) {
			hits = append(hits, ReaderSearchHit{
				TurnIndex:    ti,
				RowKey:       turn.Key + ":final",
				MessageIndex: turn.Final.MessageIndex,
			})
		}
	}
	return hits
}

func stepSearchText(st TimelineStep) string {
	var parts []string
	if st.NoteText != "" {
		parts = append(parts, st.NoteText)
	}
	if st.Thinking != nil {
		parts = append(parts, st.Thinking.Summary, st.Thinking.FullText, st.Thinking.Text)
	}
	if st.Call != nil {
		parts = append(parts, st.Call.RawName, st.Call.Title, st.Call.InputPreview)
	}
	if st.Result != nil {
		parts = append(parts, st.Result.Preview)
	}
	if st.Event != nil {
		parts = append(parts, st.Event.Text)
	}
	for _, ch := range st.Children {
		parts = append(parts, stepSearchText(ch))
	}
	return strings.Join(parts, "\n")
}
