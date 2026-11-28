package main

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"my-app/internal/session"
	appui "my-app/internal/ui"
)

type fakePlatform struct {
	copied      []string
	launchedCmd []string
	revealed    []string
	themeMode   string
	minimized   int
	maximized   bool
	closed      int
}

func (f *fakePlatform) CopyText(text string) {
	f.copied = append(f.copied, text)
}

func (f *fakePlatform) ShowInFolder(path string) error {
	f.revealed = append(f.revealed, path)
	return nil
}

func (f *fakePlatform) SaveMarkdownDialog(defaultName string) (string, error) {
	return "", nil
}

func (f *fakePlatform) LaunchTerminal(targetID, command, cwd string) error {
	f.launchedCmd = append(f.launchedCmd, command)
	return nil
}

func (f *fakePlatform) SetThemeMode(mode string) {
	f.themeMode = mode
}

func (f *fakePlatform) MinimizeWindow() {
	f.minimized++
}

func (f *fakePlatform) ToggleMaximizeWindow() {
	f.maximized = !f.maximized
}

func (f *fakePlatform) IsWindowMaximized() bool {
	return f.maximized
}

func (f *fakePlatform) CloseWindow() {
	f.closed++
}

func sampleApp() (*appui.App, *fakePlatform) {
	fp := &fakePlatform{}
	app := appui.NewApp(nil, "", fp)
	app.CustomWindowButtons = true
	now := time.Now().UnixMilli()
	app.SetSessions([]session.SessionMeta{
		{
			ProviderID:    "claude",
			SessionID:     "sess-1",
			Title:         "重构会话阅读器",
			Summary:       "已完成虚拟列表迁移",
			ProjectDir:    "/projects/cc-switch",
			CreatedAt:     now - 3600_000,
			LastActiveAt:  now - 60_000,
			SourcePath:    "/tmp/sess-1.jsonl",
			ResumeCommand: "claude --resume sess-1",
		},
		{
			ProviderID:    "codex",
			SessionID:     "sess-2",
			Title:         "修复 Windows 终端恢复",
			Summary:       "支持 Windows Terminal 和 pwsh",
			ProjectDir:    "/projects/mygo-demo",
			CreatedAt:     now - 7200_000,
			LastActiveAt:  now - 300_000,
			SourcePath:    "/tmp/sess-2.jsonl",
			ResumeCommand: "codex resume sess-2",
		},
	})
	return app, fp
}

func TestSessionManagerHeadlessFlow(t *testing.T) {
	app, fp := sampleApp()
	tt := ui.NewTester(app.View, 1280, 820)

	// Embedded window controls work
	if err := tt.Click("最小化"); err != nil {
		t.Fatalf("click minimize failed: %v", err)
	}
	if fp.minimized != 1 {
		t.Fatalf("expected minimize count 1, got %d", fp.minimized)
	}
	if err := tt.Click("最大化"); err != nil {
		t.Fatalf("click maximize failed: %v", err)
	}
	if !fp.maximized {
		t.Fatalf("expected maximized=true")
	}

	// Verify square icon buttons have equal width and height
	if box, ok := tt.Find("刷新会话列表"); !ok || math.Abs(float64(box.W-box.H)) > 0.5 {
		t.Fatalf("expected square refresh button, got ok=%v box=%+v", ok, box)
	}

	// Initial render shows both sessions and empty reader prompt
	if !tt.HasText("重构会话阅读器") || !tt.HasText("修复 Windows 终端恢复") {
		t.Fatalf("expected both sample sessions in list, texts=%q", tt.Texts())
	}
	if !tt.HasText("选择一个会话开始阅读") {
		t.Fatalf("expected empty reader prompt before selecting session")
	}

	// Click first session to open reader and populate 12 turns so late turns are off-screen
	// (ensures minimap hover preview card truly renders off-screen turn content via pointer tracking).
	if err := tt.Click("重构会话阅读器"); err != nil {
		t.Fatalf("click session failed: %v", err)
	}
	now := time.Now().UnixMilli()
	msgs := []session.SessionMessage{
		session.NewMessageFromBlocks("user", now-60000, []session.SessionBlock{
			{Type: session.BlockText, Text: "帮我把会话列表改成虚拟滚动"},
		}),
		session.NewMessageFromBlocks("assistant", now-58000, []session.SessionBlock{
			{
				Type:         session.BlockToolCall,
				CallID:       "c1",
				RawName:      "Edit",
				ToolKind:     session.ToolEdit,
				Title:        "src/SessionList.tsx",
				InputPreview: `{"file_path":"src/SessionList.tsx"}`,
				Diff: &session.DiffSummary{
					Files:   []session.DiffFile{{Path: "src/SessionList.tsx", Op: session.DiffUpdate, Added: 2, Removed: 1}},
					Added:   2,
					Removed: 1,
					OldText: "old line",
					NewText: "new line 1\nnew line 2",
				},
			},
		}),
		session.NewMessageFromBlocks("tool", now-57000, []session.SessionBlock{
			{Type: session.BlockToolResult, CallID: "c1", Status: session.ToolSuccess, Preview: "ok", LineCount: 1},
		}),
		session.NewMessageFromBlocks("assistant", now-56000, []session.SessionBlock{
			{Type: session.BlockText, Text: "已完成虚拟滚动改造，列表更流畅。"},
		}),
	}
	for i := 2; i <= 11; i++ {
		ts := now - int64((13-i)*4000)
		msgs = append(msgs,
			session.NewMessageFromBlocks("user", ts, []session.SessionBlock{
				{Type: session.BlockText, Text: fmt.Sprintf("第 %d 轮常规讨论问题", i)},
			}),
			session.NewMessageFromBlocks("assistant", ts+1000, []session.SessionBlock{
				{Type: session.BlockText, Text: fmt.Sprintf("第 %d 轮详细回复内容，用于拉长阅读器滚动高度以便验证虚拟化与目录跳转。\n\n第二段补充说明。", i)},
			}),
		)
	}
	msgs = append(msgs,
		session.NewMessageFromBlocks("user", now-2000, []session.SessionBlock{
			{Type: session.BlockText, Text: "第十二轮独特提问"},
		}),
		session.NewMessageFromBlocks("assistant", now-1000, []session.SessionBlock{
			{Type: session.BlockText, Text: "第十二轮独有回复摘要"},
		}),
	)
	app.SetMessages(msgs)
	tt.Frame()

	if !tt.HasText("帮我把会话列表改成虚拟滚动") || !tt.HasText("已完成虚拟滚动改造，列表更流畅。") {
		t.Fatalf("expected turn 1 question and final reply in reader, texts=%q", tt.Texts())
	}
	if tt.HasText("第十二轮独有回复摘要") {
		t.Fatalf("precondition failed: turn 12 reply should be scrolled off-screen before hovering minimap")
	}

	// Verify reader square icon buttons are square
	for _, name := range []string{"上一个会话", "下一个会话", "更多会话操作", "会话内查找", "对话目录"} {
		if box, ok := tt.Find(name); !ok || math.Abs(float64(box.W-box.H)) > 0.5 {
			t.Fatalf("expected square icon button %q, got ok=%v box=%+v", name, ok, box)
		}
	}

	// Verify floating minimap rail is vertically centered and responds to real pointer hover & click
	railBox, ok := tt.Find("对话目录导航")
	if !ok {
		t.Fatalf("expected floating minimap rail to be rendered")
	}
	railCenterY := railBox.Y + railBox.H/2
	if math.Abs(float64(railCenterY-460)) > 140 {
		t.Fatalf("expected minimap rail vertically centered in reader, got box=%+v centerY=%.1f", railBox, railCenterY)
	}

	// Hover bottom tick of minimap rail via real pointer movement (exercises PointerPosition)
	lastTickX := railBox.X + railBox.W/2
	lastTickY := railBox.Y + railBox.H - 10
	tt.Move(lastTickX, lastTickY)
	if app.HoveredOutlineTurn != 11 {
		t.Fatalf("expected real pointer hover on last tick to track turn 11, got %d", app.HoveredOutlineTurn)
	}
	if !tt.HasText("第十二轮独特提问") || !tt.HasText("第十二轮独有回复摘要") {
		t.Fatalf("expected off-screen turn 12 preview card via minimap hover, texts=%q", tt.Texts())
	}

	// Clicking the hovered tick jumps the reader to turn 12; moving pointer away dismisses the preview card
	tt.ClickAt(lastTickX, lastTickY)
	tt.Move(10, 10)
	if app.HoveredOutlineTurn != -1 {
		t.Fatalf("expected minimap hover state to clear after pointer leaves, got %d", app.HoveredOutlineTurn)
	}
	if !tt.HasText("第十二轮独有回复摘要") {
		t.Fatalf("expected reader to scroll to turn 12 after clicking minimap tick")
	}

	// Verify clicking a sidebar provider filters the list cleanly
	if err := tt.Click("Codex"); err != nil {
		t.Fatalf("click sidebar provider Codex failed: %v", err)
	}
	if app.AppFilter != "codex" {
		t.Fatalf("expected AppFilter=codex, got %q", app.AppFilter)
	}
	if err := tt.Click("全部应用"); err != nil {
		t.Fatalf("click sidebar All failed: %v", err)
	}
	if app.AppFilter != "all" {
		t.Fatalf("expected AppFilter=all, got %q", app.AppFilter)
	}

	// Click primary resume button
	termLabel := session.TerminalLabel(app.Prefs.PreferredTerminal)
	if err := tt.Click("在 " + termLabel + " 中恢复"); err != nil {
		t.Fatalf("click resume button failed: %v", err)
	}
	if len(fp.launchedCmd) != 1 || fp.launchedCmd[0] != "claude --resume sess-1" {
		t.Fatalf("expected terminal launch with claude resume command, got %+v", fp.launchedCmd)
	}

	// Filter by search query: matching session remains AND non-matching list summary disappears
	if err := tt.Click("搜索会话"); err != nil {
		t.Fatalf("click search field failed: %v", err)
	}
	tt.Type("Windows")
	if !tt.HasText("修复 Windows 终端恢复") {
		t.Fatalf("expected matching codex session after search, texts=%q", tt.Texts())
	}
	if tt.HasText("已完成虚拟列表迁移") {
		t.Fatalf("expected non-matching claude session summary to be filtered out of list")
	}

	// Open and close "会话记录在哪里" modal
	if err := tt.Click("会话记录位置"); err != nil {
		t.Fatalf("click sources button failed: %v", err)
	}
	if !tt.HasText("会话记录在哪里") {
		t.Fatalf("expected sources modal to open")
	}
	if err := tt.Click("关闭"); err != nil {
		t.Fatalf("click close sources modal failed: %v", err)
	}

	// Open Preferences modal
	if err := tt.Click("偏好设置"); err != nil {
		t.Fatalf("click prefs button failed: %v", err)
	}
	if !tt.HasText("终端与偏好设置") {
		t.Fatalf("expected preferences modal to open")
	}
	if err := tt.Click("完成"); err != nil {
		t.Fatalf("click close prefs modal failed: %v", err)
	}

	// Verify layout at minimum window size (820x540) without panic
	ttMin := ui.NewTester(app.View, 820, 540)
	ttMin.Frame()
	if !ttMin.HasText("Session Manager") {
		t.Fatalf("expected titlebar branding at min window size")
	}
}

func TestProjectGroupExpandIsImmediateAndPersistsAsync(t *testing.T) {
	fp := &fakePlatform{}
	prefsPath := filepath.Join(t.TempDir(), "preferences.json")
	app := appui.NewApp(nil, prefsPath, fp)
	now := time.Now().UnixMilli()
	// 5 distinct project groups (> 3) so groups start collapsed
	app.SetSessions([]session.SessionMeta{
		{ProviderID: "claude", SessionID: "s1", Title: "Alpha 会话", ProjectDir: "/work/alpha", LastActiveAt: now - 1000},
		{ProviderID: "claude", SessionID: "s2", Title: "Beta 会话", ProjectDir: "/work/beta", LastActiveAt: now - 2000},
		{ProviderID: "codex", SessionID: "s3", Title: "Gamma 会话", ProjectDir: "/work/gamma", LastActiveAt: now - 3000},
		{ProviderID: "codex", SessionID: "s4", Title: "Delta 会话", ProjectDir: "/work/delta", LastActiveAt: now - 4000},
		{ProviderID: "gemini", SessionID: "s5", Title: "Epsilon 会话", ProjectDir: "/work/epsilon", LastActiveAt: now - 5000},
	})
	tt := ui.NewTester(app.View, 1280, 820)
	if tt.HasText("Alpha 会话") {
		t.Fatalf("expected collapsed project group not to render child session initially")
	}

	// Clicking a collapsed header must expand in the SAME frame (no extra Frame() needed)
	if err := tt.Click("alpha"); err != nil {
		t.Fatalf("click collapsed project header alpha failed: %v", err)
	}
	if !tt.HasText("Alpha 会话") {
		t.Fatalf("expected Alpha 会话 immediately after clicking project header, texts=%q", tt.Texts())
	}

	// Rapid consecutive toggles exercise coalesced async savePrefs(): expand beta, then collapse alpha
	if err := tt.Click("beta"); err != nil {
		t.Fatalf("click collapsed project header beta failed: %v", err)
	}
	if !tt.HasText("Beta 会话") {
		t.Fatalf("expected Beta 会话 immediately after clicking beta header")
	}
	if err := tt.Click("alpha"); err != nil {
		t.Fatalf("click expanded project header alpha failed: %v", err)
	}
	if tt.HasText("Alpha 会话") {
		t.Fatalf("expected Alpha 会话 to collapse immediately after second click")
	}

	// Wait for coalesced async preferences write to land on disk with final state (only beta expanded)
	deadline := time.Now().Add(2 * time.Second)
	for {
		loaded := session.LoadPreferences(prefsPath)
		if len(loaded.ExpandedProjects) == 1 && strings.Contains(loaded.ExpandedProjects[0], "beta") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected async preferences persistence to settle with only beta expanded, got %+v", loaded.ExpandedProjects)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
