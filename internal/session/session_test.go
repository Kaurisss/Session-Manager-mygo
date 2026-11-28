package session

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestClaudeScanParseAndDelete(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("CC_SWITCH_TEST_HOME", tmp)
	t.Setenv("CLAUDE_CONFIG_DIR", "")

	projDir := filepath.Join(tmp, ".claude", "projects", "demo-proj")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	sessFile := filepath.Join(projDir, "sess-claude-1.jsonl")
	sidecarDir := filepath.Join(projDir, "sess-claude-1")
	if err := os.MkdirAll(sidecarDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := strings.Join([]string{
		`{"type":"user","uuid":"u1","sessionId":"sess-claude-1","cwd":"/work/demo","timestamp":"2026-10-10T10:00:00Z","message":{"role":"user","content":"Fix the build error"}}`,
		`{"type":"assistant","uuid":"a1","sessionId":"sess-claude-1","timestamp":"2026-10-10T10:00:05Z","message":{"id":"msg_1","role":"assistant","model":"claude-sonnet-4","content":[{"type":"thinking","thinking":"Inspecting Cargo.toml"},{"type":"tool_use","id":"tool_1","name":"Edit","input":{"file_path":"/work/demo/main.go","old_string":"a := 1","new_string":"a := 2"}}]}}`,
		`{"type":"user","uuid":"u2","sessionId":"sess-claude-1","timestamp":"2026-10-10T10:00:07Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"tool_1","content":"updated ok"}]}}`,
		`{"type":"assistant","uuid":"a2","sessionId":"sess-claude-1","timestamp":"2026-10-10T10:00:10Z","message":{"id":"msg_2","role":"assistant","model":"claude-sonnet-4","content":[{"type":"text","text":"Build is now green."}]}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(sessFile, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	mgr := NewManager(filepath.Join(tmp, "index.db"))
	sessions := mgr.ScanSessions()
	if len(sessions) != 1 {
		t.Fatalf("expected 1 session, got %d", len(sessions))
	}
	s := sessions[0]
	if s.ProviderID != "claude" || s.SessionID != "sess-claude-1" || s.Title != "Fix the build error" {
		t.Fatalf("unexpected session meta: %+v", s)
	}
	if s.ResumeCommand != "claude --resume sess-claude-1" {
		t.Fatalf("unexpected resume command: %q", s.ResumeCommand)
	}

	msgs, cached, err := mgr.LoadMessages(s.ProviderID, s.SourcePath)
	if err != nil {
		t.Fatal(err)
	}
	if cached {
		t.Fatalf("first load should not hit cache")
	}
	if len(msgs) != 4 {
		t.Fatalf("expected 4 messages, got %d", len(msgs))
	}

	// Second load should hit LRU cache
	_, cached2, err := mgr.LoadMessages(s.ProviderID, s.SourcePath)
	if err != nil || !cached2 {
		t.Fatalf("expected cache hit on second load, err=%v cached=%v", err, cached2)
	}

	// Turns & Diff & Markdown export
	turns := BuildTurns(msgs, GetReaderStyle("claude"))
	if len(turns) != 1 {
		t.Fatalf("expected 1 turn, got %d", len(turns))
	}
	if turns[0].Question == nil || turns[0].Final == nil {
		t.Fatalf("expected question and final reply in turn: %+v", turns[0])
	}
	if turns[0].DiffFiles != 1 || turns[0].DiffAdded != 1 || turns[0].DiffRemoved != 1 {
		t.Fatalf("unexpected diff stats: files=%d +%d -%d", turns[0].DiffFiles, turns[0].DiffAdded, turns[0].DiffRemoved)
	}

	md := TranscriptToMarkdown(s.Title, turns, ExportOptions{
		Style:   GetReaderStyle("claude"),
		AppName: "Claude Code",
	})
	if !strings.Contains(md, "Fix the build error") || !strings.Contains(md, "Build is now green.") {
		t.Fatalf("unexpected markdown export:\n%s", md)
	}

	// FTS5 content search
	idx := mgr.SearchIndex()
	if err := idx.Sync(context.Background(), sessions, nil); err != nil {
		t.Fatal(err)
	}
	hits, err := idx.Search(context.Background(), "green", "all", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].SourcePath != sessFile {
		t.Fatalf("expected 1 FTS hit, got %+v", hits)
	}
	// Short 2-char query (LIKE fallback) matches indexed assistant text
	shortHits, err := idx.Search(context.Background(), "is", "claude", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(shortHits) != 1 || shortHits[0].SourcePath != sessFile {
		t.Fatalf("expected 1 short-query LIKE hit for 'is', got %+v", shortHits)
	}
	// Tool-only text ("updated ok") is excluded from content index
	toolOnlyHits, err := idx.Search(context.Background(), "ok", "claude", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(toolOnlyHits) != 0 {
		t.Fatalf("expected tool-role output to be excluded from content search, got %+v", toolOnlyHits)
	}

	// Delete session + sidecar and verify FTS index & cache are purged
	if err := mgr.DeleteSession(DeleteSessionRequest{
		ProviderID: s.ProviderID,
		SessionID:  s.SessionID,
		SourcePath: s.SourcePath,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(sessFile); !os.IsNotExist(err) {
		t.Fatalf("expected session file to be removed")
	}
	if _, err := os.Stat(sidecarDir); !os.IsNotExist(err) {
		t.Fatalf("expected sidecar directory to be removed")
	}
	afterDeleteHits, err := idx.Search(context.Background(), "green", "all", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(afterDeleteHits) != 0 {
		t.Fatalf("expected deleted session to be purged from FTS index, got %+v", afterDeleteHits)
	}
	if _, _, err := mgr.LoadMessages(s.ProviderID, s.SourcePath); err == nil {
		t.Fatalf("expected LoadMessages to fail after deleting session (cache must be invalidated)")
	}
	idx.Close()
}

func TestCodexAndAgyParsing(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("CC_SWITCH_TEST_HOME", tmp)
	t.Setenv("CODEX_HOME", "")
	t.Setenv("GEMINI_HOME", "")

	// Codex session
	codexDir := filepath.Join(tmp, ".codex", "sessions", "2026", "10")
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatal(err)
	}
	codexFile := filepath.Join(codexDir, "rollout-11111111-2222-3333-4444-555555555555.jsonl")
	codexBody := strings.Join([]string{
		`{"timestamp":"2026-10-12T08:00:00Z","type":"session_meta","payload":{"id":"11111111-2222-3333-4444-555555555555","cwd":"/repo/app"}}`,
		`{"timestamp":"2026-10-12T08:00:01Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Explain cache invalidation"}]}}`,
		`{"timestamp":"2026-10-12T08:00:02Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Use mtime and size fingerprints."}]}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(codexFile, []byte(codexBody), 0o644); err != nil {
		t.Fatal(err)
	}

	// Antigravity CLI session
	agyLogs := filepath.Join(tmp, ".gemini", "antigravity-cli", "brain", "conv-abc-123", ".system_generated", "logs")
	if err := os.MkdirAll(agyLogs, 0o755); err != nil {
		t.Fatal(err)
	}
	agyFile := filepath.Join(agyLogs, "transcript_full.jsonl")
	agyBody := strings.Join([]string{
		`{"step_index":0,"type":"USER_INPUT","created_at":"2026-10-13T09:00:00Z","content":"<USER_REQUEST>\nBuild native Go app\n</USER_REQUEST>"}`,
		`{"step_index":1,"type":"PLANNER_RESPONSE","created_at":"2026-10-13T09:00:05Z","model":"gemini-pro","content":"Done building the native app."}`,
	}, "\n") + "\n"
	if err := os.WriteFile(agyFile, []byte(agyBody), 0o644); err != nil {
		t.Fatal(err)
	}

	mgr := NewManager("")
	sessions := mgr.ScanSessions()
	if len(sessions) != 2 {
		t.Fatalf("expected 2 sessions (codex + agy), got %d: %+v", len(sessions), sessions)
	}
	// Newest first -> agy (Oct 13) before codex (Oct 12)
	if sessions[0].ProviderID != "agy" || sessions[0].Title != "Build native Go app" {
		t.Fatalf("unexpected first session: %+v", sessions[0])
	}
	if sessions[1].ProviderID != "codex" || sessions[1].Title != "Explain cache invalidation" {
		t.Fatalf("unexpected second session: %+v", sessions[1])
	}

	agyMsgs, _, err := mgr.LoadMessages("agy", agyFile)
	if err != nil || len(agyMsgs) != 2 {
		t.Fatalf("unexpected agy messages: len=%d err=%v", len(agyMsgs), err)
	}
	codexMsgs, _, err := mgr.LoadMessages("codex", codexFile)
	if err != nil || len(codexMsgs) != 2 {
		t.Fatalf("unexpected codex messages: len=%d err=%v", len(codexMsgs), err)
	}
}

func TestRejectsOutsideRootDeletion(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("CC_SWITCH_TEST_HOME", tmp)
	if err := os.MkdirAll(filepath.Join(tmp, ".claude", "projects"), 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(tmp, "secret.jsonl")
	if err := os.WriteFile(outside, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mgr := NewManager("")
	err := mgr.DeleteSession(DeleteSessionRequest{
		ProviderID: "claude",
		SessionID:  "evil",
		SourcePath: outside,
	})
	if err == nil || !strings.Contains(err.Error(), "outside provider roots") {
		t.Fatalf("expected outside-root error, got %v", err)
	}
	if _, statErr := os.Stat(outside); statErr != nil {
		t.Fatalf("outside-root file must remain untouched after rejected delete, stat err=%v", statErr)
	}
}

func TestGroupingAndMetadataSearch(t *testing.T) {
	now := time.Date(2026, 10, 15, 14, 0, 0, 0, time.Local)
	sessions := []SessionMeta{
		{ProviderID: "claude", SessionID: "s1", Title: "Refactor auth", ProjectDir: "/work/alpha", LastActiveAt: now.Add(-10 * time.Minute).UnixMilli()},
		{ProviderID: "codex", SessionID: "s2", Title: "Fix CSS layout", ProjectDir: "/work/alpha/", LastActiveAt: now.Add(-26 * time.Hour).UnixMilli()},
		{ProviderID: "gemini", SessionID: "s3", Title: "Write docs", ProjectDir: "", LastActiveAt: now.Add(-10 * 24 * time.Hour).UnixMilli()},
	}

	pg := GroupSessionsByProject(sessions, "未知目录", "Codex 聊天")
	if len(pg) != 2 {
		t.Fatalf("expected 2 project groups, got %d", len(pg))
	}
	if pg[0].Label != "alpha" || len(pg[0].Sessions) != 2 {
		t.Fatalf("unexpected first project group: %+v", pg[0])
	}
	if pg[1].Label != "未知目录" {
		t.Fatalf("unknown dir should sort last: %+v", pg[1])
	}

	tg := GroupSessionsByTime(sessions, now)
	if len(tg) != 3 || tg[0].Bucket != BucketToday || tg[1].Bucket != BucketYesterday || tg[2].Bucket != BucketEarlier {
		t.Fatalf("unexpected time groups: %+v", tg)
	}

	found := SearchMetadata(sessions, "all", "refactor alpha")
	if len(found) != 1 || found[0].SessionID != "s1" {
		t.Fatalf("unexpected metadata search results: %+v", found)
	}
}
