package session

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"

	_ "modernc.org/sqlite"
)

const (
	indexSchemaVersion   = 1
	rowShift             = 24
	maxRowChars          = 20_000
	maxSnippetsPerResult = 3
	snippetBeforeChars   = 30
	snippetAfterChars    = 90
	defaultSearchLimit   = 200
)

// ContentHighlight is a rune-index half-open highlight range inside a snippet.
type ContentHighlight struct {
	Start int
	End   int
}

// ContentSnippet is one matched excerpt from a session message.
type ContentSnippet struct {
	MessageIndex int
	Text         string
	Highlights   []ContentHighlight
}

// ContentHit aggregates content search matches for a single session.
type ContentHit struct {
	ProviderID string
	SourcePath string
	Snippets   []ContentSnippet
	MatchCount int
}

// IndexStatus reports background full-text indexing progress.
type IndexStatus struct {
	Running   bool
	Processed int
	Total     int
}

// SearchMetadata performs fast case-insensitive multi-term substring matching across session metadata.
func SearchMetadata(sessions []SessionMeta, providerFilter string, query string) []SessionMeta {
	terms := strings.Fields(strings.ToLower(strings.TrimSpace(query)))
	var out []SessionMeta
	for _, s := range sessions {
		if providerFilter != "" && providerFilter != "all" && s.ProviderID != providerFilter {
			continue
		}
		if len(terms) == 0 {
			out = append(out, s)
			continue
		}
		hay := strings.ToLower(strings.Join([]string{
			s.SessionID,
			s.Title,
			s.Summary,
			s.ProjectDir,
			s.SourcePath,
		}, "\n"))
		ok := true
		for _, term := range terms {
			if !strings.Contains(hay, term) {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, s)
		}
	}
	return out
}

// SearchIndex manages a standalone SQLite FTS5 full-text index over session message bodies.
type SearchIndex struct {
	path   string
	mu     sync.Mutex
	db     *sql.DB
	status IndexStatus
}

// NewSearchIndex creates a SearchIndex backed by the SQLite file at path.
func NewSearchIndex(path string) *SearchIndex {
	return &SearchIndex{path: path}
}

func (idx *SearchIndex) ensureOpenLocked() (*sql.DB, error) {
	if idx.db != nil {
		return idx.db, nil
	}
	if idx.path == "" {
		return nil, fmt.Errorf("search index path is empty")
	}
	if err := os.MkdirAll(filepath.Dir(idx.path), 0o755); err != nil {
		return nil, err
	}
	db, err := openSQLiteReadWrite(idx.path)
	if err != nil {
		return nil, err
	}
	if err := initSearchSchema(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	idx.db = db
	return db, nil
}

func initSearchSchema(db *sql.DB) error {
	var ver int
	_ = db.QueryRow("PRAGMA user_version").Scan(&ver)
	if ver != indexSchemaVersion {
		_, _ = db.Exec("DROP TABLE IF EXISTS message_text; DROP TABLE IF EXISTS indexed_sources;")
	}
	_, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS indexed_sources (
			id INTEGER PRIMARY KEY,
			provider_id TEXT NOT NULL,
			source_path TEXT NOT NULL,
			modified_ns INTEGER NOT NULL,
			len INTEGER NOT NULL,
			UNIQUE (provider_id, source_path)
		);
		CREATE VIRTUAL TABLE IF NOT EXISTS message_text
			USING fts5(text UNINDEXED, normalized, tokenize = 'trigram case_sensitive 1');
		PRAGMA user_version = 1;
	`)
	return err
}

// Status returns a snapshot of the current indexing progress.
func (idx *SearchIndex) Status() IndexStatus {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	return idx.status
}

// Close closes the underlying SQLite connection.
func (idx *SearchIndex) Close() {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if idx.db != nil {
		_ = idx.db.Close()
		idx.db = nil
	}
}

// Clear closes and deletes the SQLite index file (and WAL/SHM siblings).
func (idx *SearchIndex) Clear() error {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if idx.db != nil {
		_ = idx.db.Close()
		idx.db = nil
	}
	idx.status = IndexStatus{}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if idx.path != "" {
			_ = os.Remove(idx.path + suffix)
		}
	}
	return nil
}

// ForgetSource removes one session from the full-text index.
func (idx *SearchIndex) ForgetSource(providerID, sourcePath string) {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if idx.db == nil {
		if _, err := os.Stat(idx.path); err != nil {
			return
		}
	}
	db, err := idx.ensureOpenLocked()
	if err != nil {
		return
	}
	_ = removeIndexedSource(db, providerID, sourcePath)
}

func removeIndexedSource(db *sql.DB, providerID, sourcePath string) error {
	var id int64
	err := db.QueryRow("SELECT id FROM indexed_sources WHERE provider_id = ? AND source_path = ?", providerID, sourcePath).Scan(&id)
	if err != nil {
		return nil
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	_, _ = tx.Exec("DELETE FROM message_text WHERE rowid >= ? AND rowid < ?", id<<rowShift, (id+1)<<rowShift)
	_, _ = tx.Exec("DELETE FROM indexed_sources WHERE id = ?", id)
	return tx.Commit()
}

// Sync incrementally updates the FTS5 index for all sessions whose fingerprint changed.
func (idx *SearchIndex) Sync(ctx context.Context, sessions []SessionMeta, onProgress func(IndexStatus)) error {
	idx.mu.Lock()
	if idx.status.Running {
		idx.mu.Unlock()
		return nil
	}
	idx.status = IndexStatus{Running: true, Processed: 0, Total: len(sessions)}
	st := idx.status
	idx.mu.Unlock()
	if onProgress != nil {
		onProgress(st)
	}
	defer func() {
		idx.mu.Lock()
		idx.status.Running = false
		final := idx.status
		idx.mu.Unlock()
		if onProgress != nil {
			onProgress(final)
		}
	}()

	keep := make(map[string]bool, len(sessions))
	for i, s := range sessions {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if s.SourcePath != "" {
			keep[s.ContentKey()] = true
			fp := computeFingerprint(s.ProviderID, s.SourcePath)
			idx.syncOne(s, fp)
		}
		if (i+1)%15 == 0 || i == len(sessions)-1 {
			idx.mu.Lock()
			idx.status.Processed = i + 1
			cur := idx.status
			idx.mu.Unlock()
			if onProgress != nil {
				onProgress(cur)
			}
		}
	}

	// Prune deleted sessions
	idx.mu.Lock()
	db, err := idx.ensureOpenLocked()
	if err == nil {
		rows, qerr := db.Query("SELECT provider_id, source_path FROM indexed_sources")
		if qerr == nil {
			var stale [][2]string
			for rows.Next() {
				var p, sp string
				if rows.Scan(&p, &sp) == nil && !keep[p+":"+sp] {
					stale = append(stale, [2]string{p, sp})
				}
			}
			_ = rows.Close()
			for _, pair := range stale {
				_ = removeIndexedSource(db, pair[0], pair[1])
			}
		}
	}
	idx.mu.Unlock()
	return nil
}

func (idx *SearchIndex) syncOne(s SessionMeta, fp Fingerprint) {
	idx.mu.Lock()
	db, err := idx.ensureOpenLocked()
	if err != nil {
		idx.mu.Unlock()
		return
	}
	var modNS, sz int64
	err = db.QueryRow("SELECT modified_ns, len FROM indexed_sources WHERE provider_id = ? AND source_path = ?", s.ProviderID, s.SourcePath).Scan(&modNS, &sz)
	idx.mu.Unlock()

	if err == nil && modNS == fp.ModTimeUnixNano && sz == fp.Size && fp != (Fingerprint{}) {
		return // unchanged
	}

	msgs, err := LoadMessagesDirect(s.ProviderID, s.SourcePath)
	if err != nil {
		return
	}
	rows := extractIndexableRows(msgs)

	idx.mu.Lock()
	defer idx.mu.Unlock()
	db, err = idx.ensureOpenLocked()
	if err != nil {
		return
	}
	tx, err := db.Begin()
	if err != nil {
		return
	}
	var id int64
	err = tx.QueryRow("SELECT id FROM indexed_sources WHERE provider_id = ? AND source_path = ?", s.ProviderID, s.SourcePath).Scan(&id)
	if err == nil {
		_, _ = tx.Exec("DELETE FROM message_text WHERE rowid >= ? AND rowid < ?", id<<rowShift, (id+1)<<rowShift)
		_, _ = tx.Exec("UPDATE indexed_sources SET modified_ns = ?, len = ? WHERE id = ?", fp.ModTimeUnixNano, fp.Size, id)
	} else {
		res, ierr := tx.Exec("INSERT INTO indexed_sources (provider_id, source_path, modified_ns, len) VALUES (?, ?, ?, ?)",
			s.ProviderID, s.SourcePath, fp.ModTimeUnixNano, fp.Size)
		if ierr != nil {
			_ = tx.Rollback()
			return
		}
		id, _ = res.LastInsertId()
	}
	stmt, err := tx.Prepare("INSERT INTO message_text (rowid, text, normalized) VALUES (?, ?, ?)")
	if err == nil {
		for _, r := range rows {
			rowid := (id << rowShift) + int64(r.index)
			_, _ = stmt.Exec(rowid, r.text, strings.ToLower(r.text))
		}
		_ = stmt.Close()
	}
	_ = tx.Commit()
}

type indexRow struct {
	index int
	text  string
}

func extractIndexableRows(messages []SessionMessage) []indexRow {
	var rows []indexRow
	for i, m := range messages {
		if m.Injected || (m.Role != "user" && m.Role != "assistant") {
			continue
		}
		txt := strings.TrimSpace(m.PlainText())
		if txt == "" {
			continue
		}
		if utf8.RuneCountInString(txt) > maxRowChars {
			runes := []rune(txt)
			txt = string(runes[:maxRowChars])
		}
		rows = append(rows, indexRow{index: i, text: txt})
	}
	return rows
}

// Search queries the FTS5 index (with LIKE fallback for 1–2 char queries) and aggregates hits per session.
func (idx *SearchIndex) Search(ctx context.Context, query string, providerFilter string, limit int) ([]ContentHit, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = defaultSearchLimit
	}

	idx.mu.Lock()
	db, err := idx.ensureOpenLocked()
	idx.mu.Unlock()
	if err != nil {
		return nil, err
	}

	norm := strings.ToLower(query)
	shortQuery := utf8.RuneCountInString(norm) < 3

	var sqlStr string
	var args []any
	if shortQuery {
		likePattern := "%" + escapeLike(norm) + "%"
		sqlStr = `SELECT m.rowid, m.text, s.provider_id, s.source_path
			FROM message_text m
			JOIN indexed_sources s ON s.id = (m.rowid >> 24)
			WHERE m.normalized LIKE ? ESCAPE '\'`
		args = append(args, likePattern)
	} else {
		ftsExpr := `"` + strings.ReplaceAll(norm, `"`, `""`) + `"`
		sqlStr = `SELECT m.rowid, m.text, s.provider_id, s.source_path
			FROM message_text m
			JOIN indexed_sources s ON s.id = (m.rowid >> 24)
			WHERE message_text MATCH ?`
		args = append(args, ftsExpr)
	}
	if providerFilter != "" && providerFilter != "all" {
		sqlStr += " AND s.provider_id = ?"
		args = append(args, providerFilter)
	}
	if shortQuery {
		sqlStr += " ORDER BY m.rowid DESC LIMIT 2000"
	} else {
		sqlStr += " ORDER BY m.rank LIMIT 5000"
	}

	rows, err := db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var order []string
	byKey := make(map[string]*ContentHit)
	for rows.Next() {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var rowid int64
		var rawText, providerID, sourcePath string
		if rows.Scan(&rowid, &rawText, &providerID, &sourcePath) != nil {
			continue
		}
		key := providerID + ":" + sourcePath
		hit, ok := byKey[key]
		if !ok {
			if len(order) >= limit {
				continue
			}
			hit = &ContentHit{ProviderID: providerID, SourcePath: sourcePath}
			byKey[key] = hit
			order = append(order, key)
		}
		hit.MatchCount++
		if len(hit.Snippets) < maxSnippetsPerResult {
			msgIdx := int(rowid & ((1 << rowShift) - 1))
			snipText, highlights := MakeHighlightedSnippet(rawText, query)
			hit.Snippets = append(hit.Snippets, ContentSnippet{
				MessageIndex: msgIdx,
				Text:         snipText,
				Highlights:   highlights,
			})
		}
	}

	hits := make([]ContentHit, 0, len(order))
	for _, k := range order {
		hits = append(hits, *byKey[k])
	}
	return hits, nil
}

func escapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

// MakeHighlightedSnippet extracts a whitespace-collapsed excerpt around the first match with rune highlight ranges.
func MakeHighlightedSnippet(text, query string) (string, []ContentHighlight) {
	collapsed := strings.Join(strings.Fields(text), " ")
	runes := []rune(collapsed)
	lowerRunes := []rune(strings.ToLower(collapsed))
	needle := []rune(strings.ToLower(strings.TrimSpace(query)))
	if len(needle) == 0 || len(runes) == 0 {
		return TruncateRunes(collapsed, snippetBeforeChars+snippetAfterChars), nil
	}

	// Find all match positions (rune indices)
	first := -1
	if len(lowerRunes) == len(runes) {
		for i := 0; i+len(needle) <= len(lowerRunes); i++ {
			match := true
			for j := range needle {
				if lowerRunes[i+j] != needle[j] {
					match = false
					break
				}
			}
			if match {
				first = i
				break
			}
		}
	}

	start := 0
	end := min(len(runes), snippetBeforeChars+snippetAfterChars)
	if first >= 0 {
		start = max(0, first-snippetBeforeChars)
		end = min(len(runes), first+len(needle)+snippetAfterChars)
	}

	var b strings.Builder
	prefixOffset := 0
	if start > 0 {
		b.WriteRune('…')
		prefixOffset = 1
	}
	slice := runes[start:end]
	b.WriteString(string(slice))
	if end < len(runes) {
		b.WriteRune('…')
	}

	var highlights []ContentHighlight
	lowerSlice := []rune(strings.ToLower(string(slice)))
	if len(lowerSlice) == len(slice) {
		for i := 0; i+len(needle) <= len(lowerSlice); {
			match := true
			for j := range needle {
				if lowerSlice[i+j] != needle[j] {
					match = false
					break
				}
			}
			if match {
				highlights = append(highlights, ContentHighlight{
					Start: prefixOffset + i,
					End:   prefixOffset + i + len(needle),
				})
				i += len(needle)
			} else {
				i++
			}
		}
	}
	return b.String(), highlights
}
