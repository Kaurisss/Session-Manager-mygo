package session

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

func sqliteFileURI(path, rawQuery string) string {
	slashed := filepath.ToSlash(path)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	u := &url.URL{
		Scheme:   "file",
		Path:     slashed,
		RawQuery: rawQuery,
	}
	return u.String()
}

func openSQLiteReadOnly(path string) (*sql.DB, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", sqliteFileURI(path, "mode=ro&_pragma=busy_timeout(2000)"))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func openSQLiteReadWrite(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", sqliteFileURI(path, "_pragma=busy_timeout(2000)&_pragma=journal_mode(WAL)"))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

func sqliteTableExists(db *sql.DB, table string) bool {
	var exists int
	err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name=?)", table).Scan(&exists)
	return err == nil && exists == 1
}

// ── Codex SQLite thread titles ───────────────────────────────────────────────

func loadCodexSQLiteTitles(cfgDir string) map[string]string {
	titles := make(map[string]string)
	entries, err := os.ReadDir(cfgDir)
	if err != nil {
		return titles
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasPrefix(name, "state") || !strings.HasSuffix(name, ".sqlite") {
			continue
		}
		db, err := openSQLiteReadOnly(filepath.Join(cfgDir, name))
		if err != nil {
			continue
		}
		rows, err := db.Query("SELECT id, title FROM threads WHERE title <> '' AND (first_user_message IS NULL OR TRIM(title) <> TRIM(first_user_message))")
		if err == nil {
			for rows.Next() {
				var id, title string
				if rows.Scan(&id, &title) == nil {
					id = strings.TrimSpace(id)
					title = strings.TrimSpace(title)
					if id != "" && title != "" {
						titles[id] = title
					}
				}
			}
			_ = rows.Close()
		}
		_ = db.Close()
	}
	return titles
}

// ── OpenCode SQLite (V1 & V2) ────────────────────────────────────────────────

func openCodeDBPath() string {
	return filepath.Join(openCodeBaseDir(), "opencode.db")
}

func scanOpenCodeSessions() []SessionMeta {
	sqlSessions := scanOpenCodeSQLiteSessions()
	jsonSessions := scanOpenCodeJSONSessions()
	if len(sqlSessions) == 0 {
		return jsonSessions
	}
	if len(jsonSessions) == 0 {
		return sqlSessions
	}
	seen := make(map[string]bool, len(sqlSessions))
	for _, s := range sqlSessions {
		seen[s.SessionID] = true
	}
	out := sqlSessions
	for _, s := range jsonSessions {
		if !seen[s.SessionID] {
			out = append(out, s)
		}
	}
	return out
}

func scanOpenCodeSQLiteSessions() []SessionMeta {
	dbPath := openCodeDBPath()
	db, err := openSQLiteReadOnly(dbPath)
	if err != nil {
		return nil
	}
	defer db.Close()

	var out []SessionMeta
	if sqliteTableExists(db, "session_v2") {
		rows, err := db.Query("SELECT id, COALESCE(title,''), COALESCE(directory,''), COALESCE(time_created,0), COALESCE(time_updated,0) FROM session_v2 WHERE time_archived IS NULL ORDER BY time_updated DESC")
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var id, title, dir string
				var created, updated int64
				if rows.Scan(&id, &title, &dir, &created, &updated) == nil && id != "" {
					out = append(out, SessionMeta{
						ProviderID:    "opencode",
						SessionID:     id,
						Title:         TruncateRunes(title, TitleMaxChars),
						ProjectDir:    dir,
						CreatedAt:     normalizeEpochMS(float64(created)),
						LastActiveAt:  normalizeEpochMS(float64(updated)),
						SourcePath:    fmt.Sprintf("sqlite:%s:%s", dbPath, id),
						ResumeCommand: fmt.Sprintf("opencode -s %s", id),
					})
				}
			}
		}
		return out
	}
	if sqliteTableExists(db, "session") {
		rows, err := db.Query("SELECT id, COALESCE(title,''), COALESCE(directory,''), COALESCE(time_created,0), COALESCE(time_updated,0) FROM session WHERE parent_id IS NULL ORDER BY time_updated DESC")
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var id, title, dir string
				var created, updated int64
				if rows.Scan(&id, &title, &dir, &created, &updated) == nil && id != "" {
					out = append(out, SessionMeta{
						ProviderID:    "opencode",
						SessionID:     id,
						Title:         TruncateRunes(title, TitleMaxChars),
						ProjectDir:    dir,
						CreatedAt:     normalizeEpochMS(float64(created)),
						LastActiveAt:  normalizeEpochMS(float64(updated)),
						SourcePath:    fmt.Sprintf("sqlite:%s:%s", dbPath, id),
						ResumeCommand: fmt.Sprintf("opencode -s %s", id),
					})
				}
			}
		}
	}
	return out
}

func parseSQLiteSource(source string) (dbPath, sessionID string, ok bool) {
	rest, trimmed := strings.CutPrefix(source, "sqlite:")
	if !trimmed {
		return "", "", false
	}
	idx := strings.LastIndex(rest, ":")
	if idx <= 0 || idx >= len(rest)-1 {
		return "", "", false
	}
	return rest[:idx], rest[idx+1:], true
}

func loadOpenCodeSQLiteMessages(source string) ([]SessionMessage, error) {
	dbPath, sessionID, ok := parseSQLiteSource(source)
	if !ok {
		return nil, fmt.Errorf("invalid OpenCode SQLite source: %s", source)
	}
	db, err := openSQLiteReadOnly(dbPath)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	if sqliteTableExists(db, "session_message") {
		rows, err := db.Query("SELECT id, data, COALESCE(time_created,0) FROM session_message WHERE session_id = ? ORDER BY time_created ASC, rowid ASC", sessionID)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []SessionMessage
		for rows.Next() {
			var id, raw string
			var ts int64
			if rows.Scan(&id, &raw, &ts) != nil {
				continue
			}
			var doc map[string]any
			if json.Unmarshal([]byte(raw), &doc) != nil {
				continue
			}
			role := asString(doc["role"])
			if role == "" {
				role = "assistant"
			}
			var blocks []SessionBlock
			if parts, ok := doc["parts"].([]any); ok {
				for _, rp := range parts {
					if pm, ok := rp.(map[string]any); ok {
						blocks = append(blocks, parseOpenCodePart(pm)...)
					}
				}
			} else if txt := strings.TrimSpace(ExtractText(doc["content"])); txt != "" {
				blocks = append(blocks, SessionBlock{Type: BlockText, Text: txt})
			}
			if len(blocks) == 0 {
				continue
			}
			m := NewMessageFromBlocks(role, normalizeEpochMS(float64(ts)), blocks)
			m.ID = id
			out = append(out, m)
		}
		AssignTurnIDs(out)
		return out, nil
	}

	return loadOpenCodeV1Messages(db, sessionID)
}

func loadOpenCodeV1Messages(db *sql.DB, sessionID string) ([]SessionMessage, error) {
	rows, err := db.Query("SELECT id, data, COALESCE(time_created,0) FROM message WHERE session_id = ? ORDER BY time_created ASC, rowid ASC", sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type msgRow struct {
		id   string
		role string
		ts   int64
	}
	var mrows []msgRow
	for rows.Next() {
		var id, raw string
		var ts int64
		if rows.Scan(&id, &raw, &ts) != nil {
			continue
		}
		var doc map[string]any
		_ = json.Unmarshal([]byte(raw), &doc)
		role := asString(doc["role"])
		if role == "" {
			role = "assistant"
		}
		mrows = append(mrows, msgRow{id: id, role: role, ts: normalizeEpochMS(float64(ts))})
	}
	partsByMsg := make(map[string][]SessionBlock)
	if sqliteTableExists(db, "part") {
		prows, err := db.Query("SELECT message_id, data FROM part WHERE session_id = ? ORDER BY time_created ASC, rowid ASC", sessionID)
		if err == nil {
			defer prows.Close()
			for prows.Next() {
				var msgID, raw string
				if prows.Scan(&msgID, &raw) != nil {
					continue
				}
				var pdoc map[string]any
				if json.Unmarshal([]byte(raw), &pdoc) == nil {
					partsByMsg[msgID] = append(partsByMsg[msgID], parseOpenCodePart(pdoc)...)
				}
			}
		}
	}
	var out []SessionMessage
	for _, mr := range mrows {
		blocks := partsByMsg[mr.id]
		if len(blocks) == 0 {
			continue
		}
		m := NewMessageFromBlocks(mr.role, mr.ts, blocks)
		m.ID = mr.id
		out = append(out, m)
	}
	AssignTurnIDs(out)
	return out, nil
}

func deleteOpenCodeSQLiteSession(source, sessionID string) error {
	dbPath, srcID, ok := parseSQLiteSource(source)
	if !ok || srcID != sessionID {
		return fmt.Errorf("invalid OpenCode SQLite delete target")
	}
	db, err := openSQLiteReadWrite(dbPath)
	if err != nil {
		return err
	}
	defer db.Close()
	if sqliteTableExists(db, "session_v2") {
		_, _ = db.Exec("DELETE FROM session_message WHERE session_id = ?", sessionID)
		_, err = db.Exec("DELETE FROM session_v2 WHERE id = ?", sessionID)
		return err
	}
	_, _ = db.Exec("DELETE FROM part WHERE session_id = ?", sessionID)
	_, _ = db.Exec("DELETE FROM message WHERE session_id = ?", sessionID)
	_, err = db.Exec("DELETE FROM session WHERE id = ?", sessionID)
	return err
}

// ── Hermes SQLite + JSONL ────────────────────────────────────────────────────

func hermesDBPath() string {
	return filepath.Join(HomeDir(), ".hermes", "state.db")
}

func scanHermesSessions() []SessionMeta {
	sqlSessions := scanHermesSQLiteSessions()
	jsonlSessions := scanHermesJSONLSessions()
	if len(sqlSessions) == 0 {
		return jsonlSessions
	}
	if len(jsonlSessions) == 0 {
		return sqlSessions
	}
	seen := make(map[string]bool, len(sqlSessions))
	for _, s := range sqlSessions {
		seen[s.SessionID] = true
	}
	out := sqlSessions
	for _, s := range jsonlSessions {
		if !seen[s.SessionID] {
			out = append(out, s)
		}
	}
	return out
}

func scanHermesSQLiteSessions() []SessionMeta {
	dbPath := hermesDBPath()
	db, err := openSQLiteReadOnly(dbPath)
	if err != nil {
		return nil
	}
	defer db.Close()
	if !sqliteTableExists(db, "sessions") {
		return nil
	}
	rows, err := db.Query("SELECT id, COALESCE(title,''), COALESCE(started_at,0), COALESCE(ended_at,0) FROM sessions ORDER BY COALESCE(ended_at, started_at) DESC LIMIT 500")
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []SessionMeta
	for rows.Next() {
		var id, title string
		var started, ended any
		if rows.Scan(&id, &title, &started, &ended) != nil || id == "" {
			continue
		}
		c := ParseTimestampMS(started)
		l := ParseTimestampMS(ended)
		if l == 0 {
			l = c
		}
		out = append(out, SessionMeta{
			ProviderID:   "hermes",
			SessionID:    id,
			Title:        TruncateRunes(title, TitleMaxChars),
			CreatedAt:    c,
			LastActiveAt: l,
			SourcePath:   fmt.Sprintf("sqlite:%s:%s", dbPath, id),
		})
	}
	return out
}

func loadHermesSQLiteMessages(source string) ([]SessionMessage, error) {
	dbPath, sessionID, ok := parseSQLiteSource(source)
	if !ok {
		return nil, fmt.Errorf("invalid Hermes SQLite source: %s", source)
	}
	db, err := openSQLiteReadOnly(dbPath)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.Query("SELECT role, COALESCE(content,''), COALESCE(timestamp,0) FROM messages WHERE session_id = ? ORDER BY id ASC", sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SessionMessage
	for rows.Next() {
		var role, content string
		var rawTS any
		if rows.Scan(&role, &content, &rawTS) != nil {
			continue
		}
		if rest, ok := strings.CutPrefix(content, "\x00json:"); ok {
			var parsed any
			if json.Unmarshal([]byte(rest), &parsed) == nil {
				content = ExtractText(parsed)
			}
		}
		if strings.TrimSpace(content) == "" {
			continue
		}
		m := NewMessageFromBlocks(role, ParseTimestampMS(rawTS), []SessionBlock{{Type: BlockText, Text: content}})
		if role == "system" {
			m.Injected = true
		}
		out = append(out, m)
	}
	AssignTurnIDs(out)
	return out, nil
}

func deleteHermesSQLiteSession(source, sessionID string) error {
	dbPath, srcID, ok := parseSQLiteSource(source)
	if !ok || srcID != sessionID {
		return fmt.Errorf("invalid Hermes SQLite delete target")
	}
	db, err := openSQLiteReadWrite(dbPath)
	if err != nil {
		return err
	}
	defer db.Close()
	_, _ = db.Exec("DELETE FROM messages WHERE session_id = ?", sessionID)
	_, err = db.Exec("DELETE FROM sessions WHERE id = ?", sessionID)
	return err
}

// ── MCode SQLite ─────────────────────────────────────────────────────────────

func mcodeDBPath() string {
	return filepath.Join(HomeDir(), ".minimax", "v2", "sqlite", "runtime-state.sqlite")
}

func scanMCodeSessions() []SessionMeta {
	db, err := openSQLiteReadOnly(mcodeDBPath())
	if err != nil {
		return nil
	}
	defer db.Close()
	if !sqliteTableExists(db, "local_runtime_sessions") {
		return nil
	}
	rows, err := db.Query("SELECT session_id, COALESCE(title,''), COALESCE(workspace_dir,''), COALESCE(created_at_ms,0), COALESCE(updated_at_ms,0) FROM local_runtime_sessions WHERE visibility <> 'hidden' AND archived = 0 AND parent_session_id IS NULL ORDER BY updated_at_ms DESC")
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []SessionMeta
	for rows.Next() {
		var id, title, dir string
		var created, updated int64
		if rows.Scan(&id, &title, &dir, &created, &updated) == nil && id != "" {
			out = append(out, SessionMeta{
				ProviderID:    "mcode",
				SessionID:     id,
				Title:         TruncateRunes(title, TitleMaxChars),
				ProjectDir:    dir,
				CreatedAt:     created,
				LastActiveAt:  updated,
				SourcePath:    "mcode:" + id,
				ResumeCommand: fmt.Sprintf("mcode --session %s", id),
			})
		}
	}
	return out
}

func loadMCodeMessages(source string) ([]SessionMessage, error) {
	id, ok := strings.CutPrefix(source, "mcode:")
	if !ok || id == "" {
		return nil, fmt.Errorf("invalid MCode source: %s", source)
	}
	db, err := openSQLiteReadOnly(mcodeDBPath())
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.Query("SELECT role, COALESCE(content,''), COALESCE(created_at_ms,0) FROM local_runtime_messages WHERE session_id = ? ORDER BY rowid ASC", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SessionMessage
	for rows.Next() {
		var role, raw string
		var ts int64
		if rows.Scan(&role, &raw, &ts) != nil {
			continue
		}
		txt := raw
		if strings.HasPrefix(strings.TrimSpace(raw), "[") || strings.HasPrefix(strings.TrimSpace(raw), "{") {
			var parsed any
			if json.Unmarshal([]byte(raw), &parsed) == nil {
				if extracted := ExtractText(parsed); extracted != "" {
					txt = extracted
				}
			}
		}
		if strings.TrimSpace(txt) == "" {
			continue
		}
		out = append(out, NewMessageFromBlocks(role, ts, []SessionBlock{{Type: BlockText, Text: txt}}))
	}
	AssignTurnIDs(out)
	return out, nil
}

// ── ZCode SQLite ─────────────────────────────────────────────────────────────

func zcodeDBPath() string {
	return filepath.Join(HomeDir(), ".zcode", "cli", "db", "db.sqlite")
}

func scanZCodeSessions() []SessionMeta {
	db, err := openSQLiteReadOnly(zcodeDBPath())
	if err != nil {
		return nil
	}
	defer db.Close()
	if !sqliteTableExists(db, "session") {
		return nil
	}
	rows, err := db.Query("SELECT id, COALESCE(title,''), COALESCE(directory,''), COALESCE(time_created,0), COALESCE(time_updated,0) FROM session WHERE time_deleted IS NULL AND ((parent_id IS NULL AND task_type = 'interactive') OR task_type IN ('fork', 'workflow_parent')) ORDER BY time_updated DESC")
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []SessionMeta
	for rows.Next() {
		var id, title, dir string
		var created, updated int64
		if rows.Scan(&id, &title, &dir, &created, &updated) == nil && id != "" {
			out = append(out, SessionMeta{
				ProviderID:   "zcode",
				SessionID:    id,
				Title:        TruncateRunes(title, TitleMaxChars),
				ProjectDir:   dir,
				CreatedAt:    normalizeEpochMS(float64(created)),
				LastActiveAt: normalizeEpochMS(float64(updated)),
				SourcePath:   "zcode:" + id,
			})
		}
	}
	return out
}

func loadZCodeMessages(source string) ([]SessionMessage, error) {
	id, ok := strings.CutPrefix(source, "zcode:")
	if !ok || id == "" {
		return nil, fmt.Errorf("invalid ZCode source: %s", source)
	}
	db, err := openSQLiteReadOnly(zcodeDBPath())
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return loadOpenCodeV1Messages(db, id)
}
