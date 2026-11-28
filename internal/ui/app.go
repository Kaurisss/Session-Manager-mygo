package appui

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"

	"my-app/internal/session"
)

// Platform abstracts OS interactions so headless tests can supply deterministic fakes.
type Platform interface {
	CopyText(text string)
	ShowInFolder(path string) error
	SaveMarkdownDialog(defaultName string) (string, error)
	LaunchTerminal(targetID, command, cwd string) error
	SetThemeMode(mode string)
	MinimizeWindow()
	ToggleMaximizeWindow()
	IsWindowMaximized() bool
	CloseWindow()
}

// DesktopPlatform implements Platform using MyGo desktop services.
type DesktopPlatform struct {
	Window *mygo.Window
}

func (p DesktopPlatform) CopyText(text string) {
	mygo.Clipboard.WriteText(text)
}

func (p DesktopPlatform) ShowInFolder(path string) error {
	mygo.Shell.ShowItemInFolder(path)
	return nil
}

func (p DesktopPlatform) SaveMarkdownDialog(defaultName string) (string, error) {
	return mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      p.Window,
		Title:       "导出会话为 Markdown",
		DefaultPath: defaultName,
		Filters:     []mygo.FileFilter{{Name: "Markdown", Extensions: []string{"md"}}},
	})
}

func (p DesktopPlatform) LaunchTerminal(targetID, command, cwd string) error {
	return session.LaunchTerminal(targetID, command, cwd)
}

func (p DesktopPlatform) SetThemeMode(mode string) {
	switch mode {
	case "light":
		mygo.Theme.SetSource(mygo.ThemeLight)
	case "dark":
		mygo.Theme.SetSource(mygo.ThemeDark)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
}

func (p DesktopPlatform) MinimizeWindow() {
	if p.Window != nil {
		p.Window.Minimize()
	}
}

func (p DesktopPlatform) ToggleMaximizeWindow() {
	if p.Window != nil {
		p.Window.ToggleMaximize()
	}
}

func (p DesktopPlatform) IsWindowMaximized() bool {
	return p.Window != nil && p.Window.IsMaximized()
}

func (p DesktopPlatform) CloseWindow() {
	if p.Window != nil {
		p.Window.Close()
	}
}

// listRowKind distinguishes group headers and session rows inside the virtualized session list.
type listRowKind int

const (
	listRowProjectHeader listRowKind = iota
	listRowTimeHeader
	listRowSession
)

type listRow struct {
	kind       listRowKind
	key        string
	groupKey   string
	label      string
	subLabel   string
	count      int
	expanded   bool
	session    session.SessionMeta
	contentHit *session.ContentHit
}

// App holds all state for the Session Manager window.
type App struct {
	Manager   *session.Manager
	Platform  Platform
	PrefsPath string
	Window    *mygo.Window

	Prefs session.Preferences

	// Sessions & scanning
	Sessions     []session.SessionMeta
	Scanning     bool
	scanSeq      int
	initialReady bool

	// Sidebar state
	AppFilter        string // "all" or provider ID
	ShowActiveApps   bool
	ShowEmptyApps    bool
	ProviderCounts   map[string]int

	// List pane state
	Query            string
	GroupModeIdx     int // 0 = project, 1 = time
	ExpandedProjects map[string]bool
	ListState        ui.ListState
	SelectedListIdx  int
	SelectionMode    bool
	CheckedKeys      map[string]bool

	// Filtered/grouped rows rebuilt on demand
	orderedSessions     []session.SessionMeta
	cachedProjectGroups []session.ProjectGroup
	listRows            []listRow

	// Async coalesced preferences persistence (never blocks UI thread)
	prefsSaveMu      sync.Mutex
	prefsSavePending *session.Preferences
	prefsSaveRunning bool

	// Full-text content search
	ContentHits        map[string]session.ContentHit
	IndexStatus        session.IndexStatus
	ContentSearching   bool
	ContentSearchError string
	searchCancel       context.CancelFunc
	searchSeq          int
	syncCancel         context.CancelFunc
	debouncedQuery     string
	pendingQuery       string
	pendingQueryAt     time.Time

	// Reader state
	ActiveSession     *session.SessionMeta
	ReaderLoading     bool
	ReaderError       string
	Messages          []session.SessionMessage
	Turns             []session.SessionTurn
	ReaderRows        []session.ReaderRow
	ReaderListState   ui.ListState
	OutlineListState  ui.ListState
	FilterIdx         int // 0 = all, 1 = conversation, 2 = changes
	ShowInjected      bool
	TurnOverrides     map[string]bool
	StepExpanded      map[string]bool
	DiffStates        map[string]*editor.DiffState
	MDOptions         markdown.Options
	loadSeq           int
	pendingJumpMsgIdx int // >= 0 when opened from a content search snippet

	// Reader FindBar state
	FindOpen       bool
	FindQuery      string
	FindMatchIdx   int
	FindHits       []session.ReaderSearchHit
	lastFindMatch  int
	lastFindQuery  string

	// Minimap outline hover state
	HoveredOutlineTurn int
	minimapRailHandle  ui.Handle
	readerBodyHandle   ui.Handle

	// Embedded window chrome buttons (when Win32/Linux native title bar is hidden)
	CustomWindowButtons bool

	// Dialogs
	DeleteDialogOpen bool
	DeleteTargets    []session.SessionMeta
	Deleting         bool
	SourcesModalOpen bool
	PrefsModalOpen   bool

	// Pending async toasts pushed from background goroutines
	pendingToasts []ui.Toast

	// Menu presentation initialized once
	menuInit bool
}

// NewApp constructs an App with defaults and loaded preferences.
func NewApp(mgr *session.Manager, prefsPath string, platform Platform) *App {
	prefs := session.LoadPreferences(prefsPath)
	expanded := make(map[string]bool, len(prefs.ExpandedProjects))
	for _, k := range prefs.ExpandedProjects {
		expanded[k] = true
	}
	groupIdx := 0
	if prefs.GroupMode == "time" {
		groupIdx = 1
	}
	a := &App{
		Manager:           mgr,
		Platform:          platform,
		PrefsPath:         prefsPath,
		Prefs:             prefs,
		AppFilter:         "all",
		ShowActiveApps:    true,
		ShowEmptyApps:     false,
		ProviderCounts:    make(map[string]int),
		GroupModeIdx:      groupIdx,
		ExpandedProjects:  expanded,
		SelectedListIdx:   -1,
		CheckedKeys:       make(map[string]bool),
		ContentHits:       make(map[string]session.ContentHit),
		TurnOverrides:     make(map[string]bool),
		StepExpanded:      make(map[string]bool),
		DiffStates:        make(map[string]*editor.DiffState),
		pendingJumpMsgIdx:  -1,
		lastFindMatch:      -1,
		HoveredOutlineTurn: -1,
	}
	a.MDOptions = markdown.Options{
		WrapCode: true,
	}
	return a
}

// RunUI marshals fn onto the UI thread when a window exists, or runs it directly in headless tests.
func (a *App) RunUI(fn func()) {
	if a.Window != nil {
		a.Window.Update(fn)
		return
	}
	fn()
}

func (a *App) pushToast(t ui.Toast) {
	a.pendingToasts = append(a.pendingToasts, t)
}

func (a *App) savePrefs() {
	keys := make([]string, 0, len(a.ExpandedProjects))
	for k, v := range a.ExpandedProjects {
		if v {
			keys = append(keys, k)
		}
	}
	a.Prefs.ExpandedProjects = keys
	if a.GroupModeIdx == 1 {
		a.Prefs.GroupMode = "time"
	} else {
		a.Prefs.GroupMode = "project"
	}
	if a.PrefsPath == "" {
		return
	}
	snap := a.Prefs
	snap.ExpandedProjects = append([]string(nil), keys...)
	path := a.PrefsPath

	a.prefsSaveMu.Lock()
	a.prefsSavePending = &snap
	if a.prefsSaveRunning {
		a.prefsSaveMu.Unlock()
		return
	}
	a.prefsSaveRunning = true
	a.prefsSaveMu.Unlock()

	go func() {
		for {
			a.prefsSaveMu.Lock()
			next := a.prefsSavePending
			a.prefsSavePending = nil
			if next == nil {
				a.prefsSaveRunning = false
				a.prefsSaveMu.Unlock()
				return
			}
			a.prefsSaveMu.Unlock()
			_ = session.SavePreferences(path, *next)
		}
	}()
}

// StartInitialScan triggers scanning all local providers in the background.
func (a *App) StartInitialScan() {
	if a.initialReady {
		return
	}
	a.initialReady = true
	a.RefreshSessions(false)
}

// RefreshSessions scans all 17 providers off the UI thread and updates the session list.
func (a *App) RefreshSessions(notify bool) {
	if a.Manager == nil {
		return
	}
	a.scanSeq++
	seq := a.scanSeq
	a.Scanning = true
	go func() {
		sessions := a.Manager.ScanSessions()
		a.RunUI(func() {
			if seq != a.scanSeq {
				return
			}
			a.Scanning = false
			a.SetSessions(sessions)
			if notify {
				a.pushToast(ui.Toast{Title: fmt.Sprintf("已刷新会话列表（共 %d 条）", len(sessions))})
			}
			if a.Prefs.ContentSearchEnabled {
				a.SyncContentIndex()
			}
		})
	}()
}

// SetSessions replaces the loaded session slice and rebuilds counts and list rows.
func (a *App) SetSessions(sessions []session.SessionMeta) {
	a.Sessions = sessions
	counts := make(map[string]int)
	validKeys := make(map[string]bool, len(sessions))
	for _, s := range sessions {
		counts[s.ProviderID]++
		validKeys[s.Key()] = true
	}
	a.ProviderCounts = counts

	// Prune checked items that no longer exist
	for k := range a.CheckedKeys {
		if !validKeys[k] {
			delete(a.CheckedKeys, k)
		}
	}
	// Close reader if the active session disappeared
	if a.ActiveSession != nil && !validKeys[a.ActiveSession.Key()] {
		a.ActiveSession = nil
		a.Messages = nil
		a.Turns = nil
		a.ReaderRows = nil
		a.ReaderError = ""
	}
	a.rebuildListRows()
}

func (a *App) rebuildListRows() {
	metaMatches := session.SearchMetadata(a.Sessions, a.AppFilter, a.Query)
	seen := make(map[string]bool, len(metaMatches))
	for _, s := range metaMatches {
		seen[s.Key()] = true
	}
	merged := make([]session.SessionMeta, len(metaMatches))
	copy(merged, metaMatches)

	if len(a.ContentHits) > 0 && strings.TrimSpace(a.Query) != "" {
		for _, s := range a.Sessions {
			if a.AppFilter != "all" && s.ProviderID != a.AppFilter {
				continue
			}
			if seen[s.Key()] {
				continue
			}
			if _, ok := a.ContentHits[s.ContentKey()]; ok {
				merged = append(merged, s)
				seen[s.Key()] = true
			}
		}
		session.SortSessionsByTime(merged)
	}

	if a.GroupModeIdx == 0 {
		a.cachedProjectGroups = session.GroupSessionsByProject(merged, "未知目录", "Codex 聊天")
		a.rebuildProjectListRowsFast()
		return
	}
	a.cachedProjectGroups = nil

	var rows []listRow
	var ordered []session.SessionMeta
	searching := strings.TrimSpace(a.Query) != ""
	groups := session.GroupSessionsByTime(merged, time.Now())
	for _, g := range groups {
		rows = append(rows, listRow{
			kind:  listRowTimeHeader,
			key:   "time:" + string(g.Bucket),
			label: session.TimeBucketLabel(g.Bucket),
			count: len(g.Sessions),
		})
		for _, s := range g.Sessions {
			ordered = append(ordered, s)
			var hitPtr *session.ContentHit
			if searching {
				if h, ok := a.ContentHits[s.ContentKey()]; ok {
					hc := h
					hitPtr = &hc
				}
			}
			rows = append(rows, listRow{
				kind:       listRowSession,
				key:        s.Key(),
				session:    s,
				contentHit: hitPtr,
			})
		}
	}

	a.orderedSessions = ordered
	a.listRows = rows
	a.syncSelectedListIdx()
}

// rebuildProjectListRowsFast flattens already-grouped cachedProjectGroups into listRows
// without re-running metadata search or project grouping (instant expand/collapse).
func (a *App) rebuildProjectListRowsFast() {
	groups := a.cachedProjectGroups
	searching := strings.TrimSpace(a.Query) != ""
	rows := make([]listRow, 0, len(groups)*2)
	ordered := make([]session.SessionMeta, 0, len(a.Sessions))
	for _, g := range groups {
		isOpen := searching || a.ExpandedProjects[g.Key] || len(groups) <= 3
		rows = append(rows, listRow{
			kind:     listRowProjectHeader,
			key:      "proj:" + g.Key,
			groupKey: g.Key,
			label:    g.Label,
			subLabel: session.ShortenHomePath(g.ProjectDir),
			count:    len(g.Sessions),
			expanded: isOpen,
		})
		for _, s := range g.Sessions {
			ordered = append(ordered, s)
			if !isOpen {
				continue
			}
			var hitPtr *session.ContentHit
			if searching {
				if h, ok := a.ContentHits[s.ContentKey()]; ok {
					hc := h
					hitPtr = &hc
				}
			}
			rows = append(rows, listRow{
				kind:       listRowSession,
				key:        s.Key(),
				session:    s,
				contentHit: hitPtr,
			})
		}
	}
	a.orderedSessions = ordered
	a.listRows = rows
	a.syncSelectedListIdx()
}

func (a *App) syncSelectedListIdx() {
	a.SelectedListIdx = -1
	if a.ActiveSession != nil {
		ak := a.ActiveSession.Key()
		for i, r := range a.listRows {
			if r.kind == listRowSession && r.key == ak {
				a.SelectedListIdx = i
				break
			}
		}
	}
}

// OpenSession selects a session and loads its transcript asynchronously.
func (a *App) OpenSession(s session.SessionMeta, jumpMsgIdx int) {
	sc := s
	same := a.ActiveSession != nil && a.ActiveSession.Key() == s.Key()
	a.ActiveSession = &sc
	a.pendingJumpMsgIdx = jumpMsgIdx

	// Update SelectedListIdx
	for i, r := range a.listRows {
		if r.kind == listRowSession && r.key == s.Key() {
			a.SelectedListIdx = i
			break
		}
	}

	if same && !a.ReaderLoading && a.ReaderError == "" && len(a.Messages) > 0 {
		if jumpMsgIdx >= 0 {
			a.applyJumpToMessage(jumpMsgIdx)
		}
		return
	}

	a.loadSeq++
	seq := a.loadSeq
	a.ReaderLoading = true
	a.ReaderError = ""
	a.Messages = nil
	a.Turns = nil
	a.ReaderRows = nil
	a.TurnOverrides = make(map[string]bool)
	a.StepExpanded = make(map[string]bool)
	a.DiffStates = make(map[string]*editor.DiffState)
	a.ReaderListState = ui.ListState{}
	a.OutlineListState = ui.ListState{}

	// If opened from a content search hit, pre-populate FindBar
	if strings.TrimSpace(a.Query) != "" && jumpMsgIdx >= 0 {
		a.FindOpen = true
		a.FindQuery = strings.TrimSpace(a.Query)
		a.FindMatchIdx = 0
	}

	if a.Manager == nil {
		a.ReaderLoading = false
		return
	}
	go func() {
		msgs, _, err := a.Manager.LoadMessages(s.ProviderID, s.SourcePath)
		a.RunUI(func() {
			if seq != a.loadSeq {
				return
			}
			a.ReaderLoading = false
			if err != nil {
				a.ReaderError = err.Error()
				return
			}
			a.SetMessages(msgs)
		})
	}()
}

// SetMessages populates the reader with parsed messages and builds turns/rows.
func (a *App) SetMessages(msgs []session.SessionMessage) {
	a.Messages = msgs
	style := session.GetReaderStyle("")
	if a.ActiveSession != nil {
		style = session.GetReaderStyle(a.ActiveSession.ProviderID)
	}
	a.Turns = session.BuildTurns(msgs, style)
	a.rebuildReaderRows()
	if a.pendingJumpMsgIdx >= 0 {
		idx := a.pendingJumpMsgIdx
		a.pendingJumpMsgIdx = -1
		a.applyJumpToMessage(idx)
	}
}

func (a *App) rebuildReaderRows() {
	filter := session.FilterAll
	switch a.FilterIdx {
	case 1:
		filter = session.FilterConversation
	case 2:
		filter = session.FilterChanges
	}

	forceExpand := make(map[int]bool)
	if a.FindOpen && strings.TrimSpace(a.FindQuery) != "" {
		a.FindHits = session.FindInTurns(a.Turns, a.FindQuery)
		for _, h := range a.FindHits {
			if h.InSteps {
				forceExpand[h.TurnIndex] = true
			}
		}
		if a.FindMatchIdx >= len(a.FindHits) {
			a.FindMatchIdx = 0
		}
	} else {
		a.FindHits = nil
		a.FindMatchIdx = 0
	}

	a.ReaderRows = session.FlattenRows(a.Turns, session.FlattenOptions{
		Filter:        filter,
		ExpandAll:     a.Prefs.ExpandAllTimelines,
		ShowInjected:  a.ShowInjected,
		TurnOverrides: a.TurnOverrides,
		ForceExpand:   forceExpand,
	})
}

func (a *App) applyJumpToMessage(msgIdx int) {
	// If FindHits has a hit on msgIdx, focus it; otherwise scroll to the row owning msgIdx.
	for i, h := range a.FindHits {
		if h.MessageIndex == msgIdx {
			a.FindMatchIdx = i
			a.scrollToRowKey(h.RowKey)
			return
		}
	}
	for i, r := range a.ReaderRows {
		if r.MessageIndex == msgIdx && r.Kind != session.RowTurnDivider {
			a.ReaderListState.ScrollTo(i, ui.Center)
			return
		}
	}
}

func (a *App) scrollToRowKey(rowKey string) {
	for i, r := range a.ReaderRows {
		if r.Key == rowKey {
			a.ReaderListState.ScrollTo(i, ui.Center)
			return
		}
	}
}

// SyncContentIndex builds or updates the FTS5 content index in the background.
func (a *App) SyncContentIndex() {
	if a.Manager == nil || a.Manager.SearchIndex() == nil || !a.Prefs.ContentSearchEnabled {
		return
	}
	if a.syncCancel != nil {
		a.syncCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.syncCancel = cancel
	snapshot := append([]session.SessionMeta(nil), a.Sessions...)
	go func() {
		_ = a.Manager.SearchIndex().Sync(ctx, snapshot, func(st session.IndexStatus) {
			a.RunUI(func() {
				a.IndexStatus = st
				if strings.TrimSpace(a.Query) != "" && a.Prefs.ContentSearchEnabled {
					a.runContentSearch(a.Query)
				}
			})
		})
	}()
}

// ToggleContentSearch enables or disables FTS5 body search and cleans up the index file on disable.
func (a *App) ToggleContentSearch(enabled bool) {
	a.Prefs.ContentSearchEnabled = enabled
	a.savePrefs()
	if !enabled {
		if a.syncCancel != nil {
			a.syncCancel()
		}
		if a.searchCancel != nil {
			a.searchCancel()
		}
		a.ContentHits = make(map[string]session.ContentHit)
		a.IndexStatus = session.IndexStatus{}
		a.ContentSearching = false
		a.ContentSearchError = ""
		a.rebuildListRows()
		if a.Manager != nil && a.Manager.SearchIndex() != nil {
			go func() {
				_ = a.Manager.SearchIndex().Clear()
			}()
		}
		return
	}
	a.SyncContentIndex()
	if strings.TrimSpace(a.Query) != "" {
		a.runContentSearch(a.Query)
	}
}

func (a *App) runContentSearch(query string) {
	q := strings.TrimSpace(query)
	if a.searchCancel != nil {
		a.searchCancel()
		a.searchCancel = nil
	}
	if !a.Prefs.ContentSearchEnabled || q == "" || a.Manager == nil || a.Manager.SearchIndex() == nil {
		a.ContentHits = make(map[string]session.ContentHit)
		a.ContentSearching = false
		a.ContentSearchError = ""
		a.rebuildListRows()
		return
	}
	a.searchSeq++
	seq := a.searchSeq
	ctx, cancel := context.WithCancel(context.Background())
	a.searchCancel = cancel
	a.ContentSearching = true
	a.ContentSearchError = ""
	filter := a.AppFilter
	go func() {
		hits, err := a.Manager.SearchIndex().Search(ctx, q, filter, 200)
		a.RunUI(func() {
			if seq != a.searchSeq {
				return
			}
			a.ContentSearching = false
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				a.ContentSearchError = err.Error()
				return
			}
			m := make(map[string]session.ContentHit, len(hits))
			for _, h := range hits {
				m[h.ProviderID+":"+h.SourcePath] = h
			}
			a.ContentHits = m
			a.rebuildListRows()
		})
	}()
}

// PrevNextIndex returns the index of ActiveSession inside orderedSessions (-1 if none).
func (a *App) activeOrderIndex() int {
	if a.ActiveSession == nil {
		return -1
	}
	k := a.ActiveSession.Key()
	for i, s := range a.orderedSessions {
		if s.Key() == k {
			return i
		}
	}
	return -1
}

// LaunchSession opens a terminal to resume s, falling back to clipboard copy on error.
func (a *App) LaunchSession(c *ui.Context, s session.SessionMeta) {
	if s.ResumeCommand == "" {
		c.Toast(session.NoResumeReason(s))
		return
	}
	target := a.Prefs.PreferredTerminal
	label := session.TerminalLabel(target)
	err := a.Platform.LaunchTerminal(target, s.ResumeCommand, s.ProjectDir)
	if err != nil {
		a.Platform.CopyText(s.ResumeCommand)
		c.AddToast(ui.Toast{
			Title:       fmt.Sprintf("无法打开 %s，已复制恢复命令", label),
			Description: err.Error(),
			Type:        "error",
			Action:      "更换终端",
			OnAction: func() {
				a.PrefsModalOpen = true
			},
		})
		return
	}
	c.Toast(fmt.Sprintf("已在 %s 中恢复会话", label))
}

// CopyText copies text to clipboard and displays a confirmation toast.
func (a *App) CopyText(c *ui.Context, text, toastMsg string) {
	a.Platform.CopyText(text)
	c.Toast(toastMsg)
}

// RequestDelete opens the delete confirmation AlertDialog for the given deletable targets.
func (a *App) RequestDelete(targets []session.SessionMeta) {
	var valid []session.SessionMeta
	for _, s := range targets {
		if session.CanDeleteSession(s) {
			valid = append(valid, s)
		}
	}
	if len(valid) == 0 {
		return
	}
	a.DeleteTargets = valid
	a.DeleteDialogOpen = true
}

// ConfirmDelete performs deletion off the UI thread and updates state.
func (a *App) ConfirmDelete() {
	if len(a.DeleteTargets) == 0 || a.Deleting || a.Manager == nil {
		return
	}
	targets := append([]session.SessionMeta(nil), a.DeleteTargets...)
	a.DeleteTargets = nil
	a.DeleteDialogOpen = false
	a.Deleting = true

	reqs := make([]session.DeleteSessionRequest, len(targets))
	for i, t := range targets {
		reqs[i] = session.DeleteSessionRequest{
			ProviderID: t.ProviderID,
			SessionID:  t.SessionID,
			SourcePath: t.SourcePath,
		}
	}

	go func() {
		outcomes := a.Manager.DeleteSessions(reqs)
		a.RunUI(func() {
			a.Deleting = false
			deletedKeys := make(map[string]bool)
			var firstErr string
			failed := 0
			for _, o := range outcomes {
				if o.Success {
					deletedKeys[o.ProviderID+":"+o.SessionID+":"+o.SourcePath] = true
				} else {
					failed++
					if firstErr == "" {
						firstErr = o.Error
					}
				}
			}
			if len(deletedKeys) > 0 {
				kept := make([]session.SessionMeta, 0, len(a.Sessions))
				for _, s := range a.Sessions {
					if !deletedKeys[s.Key()] {
						kept = append(kept, s)
					}
				}
				a.SetSessions(kept)
				if a.SelectionMode && len(a.CheckedKeys) == 0 {
					a.SelectionMode = false
				}
				a.pushToast(ui.Toast{Title: fmt.Sprintf("已永久删除 %d 个会话", len(deletedKeys))})
			}
			if failed > 0 {
				a.pushToast(ui.Toast{
					Title:       fmt.Sprintf("%d 个会话删除失败", failed),
					Description: firstErr,
					Type:        "error",
				})
			}
		})
	}()
}

// ExportActiveMarkdown opens the native Save dialog off the UI thread and writes Markdown.
func (a *App) ExportActiveMarkdown() {
	if a.ActiveSession == nil || len(a.Turns) == 0 {
		return
	}
	s := *a.ActiveSession
	title := s.DisplayTitle()
	if title == "" && len(a.Turns) > 0 {
		title = a.Turns[0].QuestionPreview()
	}
	info := session.GetProviderInfo(s.ProviderID)
	md := session.TranscriptToMarkdown(title, a.Turns, session.ExportOptions{
		Style:           session.GetReaderStyle(s.ProviderID),
		AppName:         info.DisplayName,
		YouLabel:        "你",
		ProjectDir:      s.ProjectDir,
		IncludeThinking: a.Prefs.IncludeThinking,
	})
	defaultName := session.SafeFileName(title, s.SessionID)
	go func() {
		path, err := a.Platform.SaveMarkdownDialog(defaultName)
		if err != nil {
			a.RunUI(func() {
				a.pushToast(ui.Toast{Title: "导出失败", Description: err.Error(), Type: "error"})
			})
			return
		}
		if path == "" {
			return // cancelled
		}
		if err := os.WriteFile(path, []byte(md), 0o644); err != nil {
			a.RunUI(func() {
				a.pushToast(ui.Toast{Title: "写入文件失败", Description: err.Error(), Type: "error"})
			})
			return
		}
		savedPath := path
		a.RunUI(func() {
			a.pushToast(ui.Toast{
				Title:       "已导出 Markdown",
				Description: session.ShortenHomePath(savedPath),
				Action:      "显示文件",
				OnAction: func() {
					_ = a.Platform.ShowInFolder(savedPath)
				},
			})
		})
	}()
}

// View is the top-level MyGo view function rebuilt on every frame.
func (a *App) View(c *ui.Context) {
	if !a.menuInit {
		a.menuInit = true
		c.SetMenuPresentation(ui.PopoverMenus)
	}

	// Drain toasts queued from background goroutines
	if len(a.pendingToasts) > 0 {
		for _, toast := range a.pendingToasts {
			c.AddToast(toast)
		}
		a.pendingToasts = a.pendingToasts[:0]
	}

	// Global keyboard shortcuts
	if c.Shortcut(ui.Cmd, ui.KeyF) && a.ActiveSession != nil {
		a.FindOpen = true
		a.rebuildReaderRows()
	}
	if c.Shortcut(ui.Cmd, ui.KeyR) {
		a.RefreshSessions(true)
	}

	// Debounce full-text search query (250ms) using virtual view time.
	trimmed := strings.TrimSpace(a.Query)
	if a.Prefs.ContentSearchEnabled && trimmed != a.debouncedQuery {
		if trimmed == "" {
			a.debouncedQuery = ""
			a.pendingQuery = ""
			a.runContentSearch("")
		} else {
			now := c.Now()
			if a.pendingQuery != trimmed {
				a.pendingQuery = trimmed
				a.pendingQueryAt = now
				c.After(250 * time.Millisecond)
			} else if now.Sub(a.pendingQueryAt) >= 250*time.Millisecond {
				a.debouncedQuery = trimmed
				a.runContentSearch(trimmed)
			} else {
				c.After(250*time.Millisecond - now.Sub(a.pendingQueryAt))
			}
		}
	}

	t := c.Theme()
	ui.Column(c).Fill().Background(t.Background).Children(func() {
		a.viewTitleBar(c)
		ui.Divider(c)
		ui.Box(c).Grow(1).FillWidth().Children(func() {
			ui.Split(c, &a.Prefs.SidebarWidth,
				func() { a.viewSidebar(c) },
				func() {
					ui.Split(c, &a.Prefs.ListWidth,
						func() { a.viewListPane(c) },
						func() { a.viewReaderPane(c) },
					).SplitReset(340).Fill()
				},
			).SplitReset(210).Fill()
		})
	})

	a.viewDialogs(c)
}

func (a *App) viewTitleBar(c *ui.Context) {
	t := c.Theme()
	bar := c.TitleBar()
	barHeight := max(bar.Height, float32(36))
	padLeft := max(bar.Left+10, float32(12))
	padRight := float32(0)
	if !a.CustomWindowButtons {
		padRight = max(bar.Right+10, float32(12))
	}

	ui.Row(c).FillWidth().Height(barHeight).Background(t.Surface).AlignItems(ui.Center).Children(func() {
		// Left branding + draggable region
		ui.Row(c).Grow(1).FillHeight().Padding(0, padRight, 0, padLeft).Gap(t.Space(2)).AlignItems(ui.Center).DragWindow().Children(func() {
			RenderAppIcon(c, 18)
			ui.Text(c, "Session Manager").FontSize(t.Rem(0.88)).FontWeight(600)
			if a.Scanning {
				ui.Spinner(c).Label("正在扫描会话")
			} else if len(a.Sessions) > 0 {
				ui.Textf(c, "· %d 个会话", len(a.Sessions)).FontSize(t.Rem(0.78)).TextColor(t.TextMuted)
			}
			ui.Spacer(c)
		})

		// Embedded Win32 / Linux window control buttons (Minimize, Maximize/Restore, Close)
		if a.CustomWindowButtons {
			ui.Row(c).FillHeight().AlignItems(ui.Stretch).Children(func() {
				minBtn := ui.Box(c).Width(42).FillHeight().Center().Label("最小化").Tooltip("最小化")
				if minBtn.Hovered() {
					minBtn.Background(t.SurfaceHover)
				}
				minBtn.Children(func() {
					ui.Icon(c, iconWinMin).Size(11, 11).TextColor(t.Text)
				})
				if minBtn.Clicked() {
					a.Platform.MinimizeWindow()
				}

				maximized := a.Platform.IsWindowMaximized()
				maxLabel := "最大化"
				maxIcon := iconWinMax
				if maximized {
					maxLabel = "还原"
					maxIcon = iconWinRestore
				}
				maxBtn := ui.Box(c).Width(42).FillHeight().Center().MaximizeButton().Label(maxLabel).Tooltip(maxLabel)
				if maxBtn.Hovered() {
					maxBtn.Background(t.SurfaceHover)
				}
				maxBtn.Children(func() {
					ui.Icon(c, maxIcon).Size(11, 11).TextColor(t.Text)
				})
				if maxBtn.Clicked() {
					a.Platform.ToggleMaximizeWindow()
				}

				closeBtn := ui.Box(c).Width(44).FillHeight().Center().Label("关闭窗口").Tooltip("关闭")
				closeFg := t.Text
				if closeBtn.Hovered() {
					closeBtn.Background(ui.Hex("#e81123"))
					closeFg = ui.Hex("#ffffff")
				}
				closeBtn.Children(func() {
					ui.Icon(c, iconWinClose).Size(11, 11).TextColor(closeFg)
				})
				if closeBtn.Clicked() {
					a.Platform.CloseWindow()
				}
			})
		}
	})
}
