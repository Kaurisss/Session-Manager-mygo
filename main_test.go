package main

import (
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

func sampleApp() (*appui.App, *fakePlatform) {
	fp := &fakePlatform{}
	app := appui.NewApp(nil, "", fp)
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

	// Initial render shows both sessions and empty reader prompt
	if !tt.HasText("重构会话阅读器") || !tt.HasText("修复 Windows 终端恢复") {
		t.Fatalf("expected both sample sessions in list, texts=%q", tt.Texts())
	}
	if !tt.HasText("选择一个会话开始阅读") {
		t.Fatalf("expected empty reader prompt before selecting session")
	}

	// Click first session to open reader and populate messages
	if err := tt.Click("重构会话阅读器"); err != nil {
		t.Fatalf("click session failed: %v", err)
	}
	app.SetMessages([]session.SessionMessage{
		session.NewMessageFromBlocks("user", time.Now().UnixMilli()-5000, []session.SessionBlock{
			{Type: session.BlockText, Text: "帮我把会话列表改成虚拟滚动"},
		}),
		session.NewMessageFromBlocks("assistant", time.Now().UnixMilli()-2000, []session.SessionBlock{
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
		session.NewMessageFromBlocks("tool", time.Now().UnixMilli()-1500, []session.SessionBlock{
			{Type: session.BlockToolResult, CallID: "c1", Status: session.ToolSuccess, Preview: "ok", LineCount: 1},
		}),
		session.NewMessageFromBlocks("assistant", time.Now().UnixMilli()-1000, []session.SessionBlock{
			{Type: session.BlockText, Text: "已完成虚拟滚动改造，列表更流畅。"},
		}),
	})
	tt.Frame()

	if !tt.HasText("帮我把会话列表改成虚拟滚动") || !tt.HasText("已完成虚拟滚动改造，列表更流畅。") {
		t.Fatalf("expected turn question and final reply in reader, texts=%q", tt.Texts())
	}

	// Click primary resume button
	termLabel := session.TerminalLabel(app.Prefs.PreferredTerminal)
	if err := tt.Click("在 " + termLabel + " 中恢复"); err != nil {
		t.Fatalf("click resume button failed: %v", err)
	}
	if len(fp.launchedCmd) != 1 || fp.launchedCmd[0] != "claude --resume sess-1" {
		t.Fatalf("expected terminal launch with claude resume command, got %+v", fp.launchedCmd)
	}

	// Filter by search query
	if err := tt.Click("搜索会话"); err != nil {
		t.Fatalf("click search field failed: %v", err)
	}
	tt.Type("Windows")
	if !tt.HasText("修复 Windows 终端恢复") {
		t.Fatalf("expected matching codex session after search, texts=%q", tt.Texts())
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

	// Also verify layout at minimum window size (820x540) without panic
	ttMin := ui.NewTester(app.View, 820, 540)
	ttMin.Frame()
	if !ttMin.HasText("会话管理") {
		t.Fatalf("expected sidebar title at min window size")
	}
}
