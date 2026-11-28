package session

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Fingerprint detects changes to a file, directory, or SQLite database (+WAL).
type Fingerprint struct {
	ModTimeUnixNano int64
	Size            int64
}

func computeFingerprint(providerID, sourcePath string) Fingerprint {
	if sourcePath == "" {
		return Fingerprint{}
	}
	// SQLite sources
	if strings.HasPrefix(sourcePath, "sqlite:") {
		if dbPath, _, ok := parseSQLiteSource(sourcePath); ok {
			return sqliteFingerprint(dbPath)
		}
		return Fingerprint{}
	}
	if strings.HasPrefix(sourcePath, "mcode:") {
		return sqliteFingerprint(mcodeDBPath())
	}
	if strings.HasPrefix(sourcePath, "zcode:") {
		return sqliteFingerprint(zcodeDBPath())
	}
	info, err := os.Stat(sourcePath)
	if err != nil {
		return Fingerprint{}
	}
	fp := Fingerprint{ModTimeUnixNano: info.ModTime().UnixNano(), Size: info.Size()}
	if info.IsDir() {
		if entries, err := os.ReadDir(sourcePath); err == nil {
			for _, e := range entries {
				if fi, err := e.Info(); err == nil {
					fp.merge(Fingerprint{ModTimeUnixNano: fi.ModTime().UnixNano(), Size: fi.Size() + 1})
				}
			}
		}
	}
	if providerID == "grokbuild" {
		hist := filepath.Join(filepath.Dir(sourcePath), "chat_history.jsonl")
		if fi, err := os.Stat(hist); err == nil {
			fp.merge(Fingerprint{ModTimeUnixNano: fi.ModTime().UnixNano(), Size: fi.Size()})
		}
	}
	return fp
}

func sqliteFingerprint(dbPath string) Fingerprint {
	var fp Fingerprint
	if fi, err := os.Stat(dbPath); err == nil {
		fp = Fingerprint{ModTimeUnixNano: fi.ModTime().UnixNano(), Size: fi.Size()}
	}
	if wal, err := os.Stat(dbPath + "-wal"); err == nil {
		fp.merge(Fingerprint{ModTimeUnixNano: wal.ModTime().UnixNano(), Size: wal.Size()})
	}
	return fp
}

func (f *Fingerprint) merge(other Fingerprint) {
	if other.ModTimeUnixNano > f.ModTimeUnixNano {
		f.ModTimeUnixNano = other.ModTimeUnixNano
	}
	f.Size += other.Size
}

// TranscriptCache is a bounded LRU cache of parsed session transcripts.
type TranscriptCache struct {
	mu         sync.Mutex
	maxEntries int
	entries    []cachedTranscript
}

type cachedTranscript struct {
	key         string
	fingerprint Fingerprint
	messages    []SessionMessage
}

// NewTranscriptCache creates an LRU cache holding up to maxEntries parsed transcripts.
func NewTranscriptCache(maxEntries int) *TranscriptCache {
	if maxEntries <= 0 {
		maxEntries = 8
	}
	return &TranscriptCache{maxEntries: maxEntries}
}

func (c *TranscriptCache) Get(key string, fp Fingerprint) ([]SessionMessage, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, e := range c.entries {
		if e.key == key {
			if e.fingerprint != fp || fp == (Fingerprint{}) {
				c.entries = append(c.entries[:i], c.entries[i+1:]...)
				return nil, false
			}
			// Move to tail (most recently used)
			c.entries = append(append(c.entries[:i], c.entries[i+1:]...), e)
			return e.messages, true
		}
	}
	return nil, false
}

func (c *TranscriptCache) Put(key string, fp Fingerprint, messages []SessionMessage) {
	if fp == (Fingerprint{}) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, e := range c.entries {
		if e.key == key {
			c.entries = append(c.entries[:i], c.entries[i+1:]...)
			break
		}
	}
	c.entries = append(c.entries, cachedTranscript{key: key, fingerprint: fp, messages: messages})
	for len(c.entries) > c.maxEntries {
		c.entries = c.entries[1:]
	}
}

func (c *TranscriptCache) Remove(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, e := range c.entries {
		if e.key == key {
			c.entries = append(c.entries[:i], c.entries[i+1:]...)
			return
		}
	}
}

// Manager coordinates scanning, transcript loading, caching, deletion, and content indexing.
type Manager struct {
	cache *TranscriptCache
	index *SearchIndex
}

// NewManager creates a Manager with transcript caching and optional FTS5 content index at indexPath.
func NewManager(indexPath string) *Manager {
	return &Manager{
		cache: NewTranscriptCache(12),
		index: NewSearchIndex(indexPath),
	}
}

// SearchIndex returns the underlying FTS5 content search index.
func (m *Manager) SearchIndex() *SearchIndex {
	return m.index
}

// ScanSessions concurrently scans all 17 providers and returns sessions sorted newest-first.
func (m *Manager) ScanSessions() []SessionMeta {
	scanners := []func() []SessionMeta{
		scanCodexSessions,
		scanClaudeSessions,
		scanOpenCodeSessions,
		scanOpenClawSessions,
		scanGeminiSessions,
		scanHermesSessions,
		scanGrokSessions,
		func() []SessionMeta { return scanPiFamilySessions("pi", piSessionRoot()) },
		func() []SessionMeta { return scanPiFamilySessions("omp", ompSessionRoot()) },
		scanMCodeSessions,
		scanCopilotSessions,
		scanKimiSessions,
		scanDshSessions,
		scanAgySessions,
		func() []SessionMeta { return scanBuddySessions("workbuddy", filepath.Join(HomeDir(), ".workbuddy", "projects"), false) },
		func() []SessionMeta { return scanBuddySessions("codebuddy", filepath.Join(HomeDir(), ".codebuddy", "projects"), true) },
		scanZCodeSessions,
	}

	results := make([][]SessionMeta, len(scanners))
	var wg sync.WaitGroup
	wg.Add(len(scanners))
	for i, fn := range scanners {
		go func(idx int, scan func() []SessionMeta) {
			defer wg.Done()
			results[idx] = scan()
		}(i, fn)
	}
	wg.Wait()

	var all []SessionMeta
	for _, r := range results {
		all = append(all, r...)
	}
	SortSessionsByTime(all)
	return all
}

// LoadMessages loads a session transcript, using the LRU cache when unchanged.
func (m *Manager) LoadMessages(providerID, sourcePath string) (messages []SessionMessage, cached bool, err error) {
	if sourcePath == "" {
		return nil, false, fmt.Errorf("session has no readable source path")
	}
	key := providerID + ":" + sourcePath
	fp := computeFingerprint(providerID, sourcePath)
	if msgs, ok := m.cache.Get(key, fp); ok {
		return msgs, true, nil
	}
	msgs, err := LoadMessagesDirect(providerID, sourcePath)
	if err != nil {
		return nil, false, err
	}
	m.cache.Put(key, fp, msgs)
	return msgs, false, nil
}

// InvalidateCache removes one session from the parsed transcript cache.
func (m *Manager) InvalidateCache(providerID, sourcePath string) {
	m.cache.Remove(providerID + ":" + sourcePath)
}

// LoadMessagesDirect parses messages from disk/SQLite without caching.
func LoadMessagesDirect(providerID, sourcePath string) ([]SessionMessage, error) {
	switch providerID {
	case "claude":
		return loadClaudeMessages(sourcePath)
	case "codex":
		return loadCodexMessages(sourcePath)
	case "agy":
		return loadAgyMessages(sourcePath)
	case "gemini":
		return loadGeminiMessages(sourcePath)
	case "pi", "omp", "openclaw":
		return loadPiLikeMessages(sourcePath)
	case "grokbuild":
		return loadGrokMessages(sourcePath)
	case "kimi":
		return loadKimiMessages(sourcePath)
	case "copilot":
		return loadCopilotMessages(sourcePath)
	case "codebuddy", "workbuddy":
		return loadBuddyMessages(sourcePath)
	case "dsh":
		return loadDshMessages(sourcePath)
	case "opencode":
		if strings.HasPrefix(sourcePath, "sqlite:") {
			return loadOpenCodeSQLiteMessages(sourcePath)
		}
		return loadOpenCodeJSONMessages(sourcePath)
	case "hermes":
		if strings.HasPrefix(sourcePath, "sqlite:") {
			return loadHermesSQLiteMessages(sourcePath)
		}
		return loadHermesJSONLMessages(sourcePath)
	case "mcode":
		return loadMCodeMessages(sourcePath)
	case "zcode":
		return loadZCodeMessages(sourcePath)
	default:
		return nil, fmt.Errorf("unsupported provider: %s", providerID)
	}
}

func providerRoots(providerID string) ([]string, error) {
	switch providerID {
	case "codex":
		return codexRoots(), nil
	case "claude":
		return claudeRoots(), nil
	case "opencode":
		return openCodeRoots(), nil
	case "openclaw":
		return []string{openclawAgentsRoot()}, nil
	case "gemini":
		return geminiRoots(), nil
	case "grokbuild":
		return grokRoots(), nil
	case "hermes":
		return hermesRoots(), nil
	case "pi":
		return []string{piSessionRoot()}, nil
	case "omp":
		return []string{ompSessionRoot()}, nil
	case "kimi":
		return kimiRoots(), nil
	case "agy":
		return agyRoots(), nil
	case "copilot":
		return copilotRoots(), nil
	case "codebuddy":
		return codebuddyRoots(), nil
	case "workbuddy":
		return workbuddyRoots(), nil
	case "dsh":
		return dshRoots(), nil
	default:
		return nil, fmt.Errorf("unsupported provider: %s", providerID)
	}
}

// DeleteSession validates path boundaries, deletes the session, and purges caches/indexes.
func (m *Manager) DeleteSession(req DeleteSessionRequest) error {
	if hint := NativeDeleteHint(SessionMeta{ProviderID: req.ProviderID, SessionID: req.SessionID, SourcePath: req.SourcePath}); hint != "" {
		return fmt.Errorf("%s", hint)
	}
	var err error
	if req.ProviderID == "opencode" && strings.HasPrefix(req.SourcePath, "sqlite:") {
		err = deleteOpenCodeSQLiteSession(req.SourcePath, req.SessionID)
	} else if req.ProviderID == "hermes" && strings.HasPrefix(req.SourcePath, "sqlite:") {
		err = deleteHermesSQLiteSession(req.SourcePath, req.SessionID)
	} else {
		roots, rerr := providerRoots(req.ProviderID)
		if rerr != nil {
			return rerr
		}
		_, validated, verr := ResolveUnderRoots(req.SourcePath, roots)
		if verr != nil {
			return verr
		}
		switch req.ProviderID {
		case "claude":
			err = deleteClaudeSession(validated, req.SessionID)
		case "codex":
			err = deleteCodexSession(validated, req.SessionID)
		case "gemini":
			err = deleteGeminiSession(validated, req.SessionID)
		case "pi", "omp", "openclaw", "hermes":
			err = deleteSimpleFile(validated)
		case "grokbuild":
			err = deleteGrokSession(validated)
		case "kimi":
			err = deleteKimiSession(validated)
		case "agy":
			err = deleteAgySession(validated, req.SessionID)
		case "opencode":
			err = os.RemoveAll(validated)
		default:
			err = fmt.Errorf("unsupported provider for deletion: %s", req.ProviderID)
		}
	}
	if err != nil {
		return err
	}
	m.InvalidateCache(req.ProviderID, req.SourcePath)
	if m.index != nil {
		m.index.ForgetSource(req.ProviderID, req.SourcePath)
	}
	return nil
}

// DeleteSessions deletes a batch of sessions and returns per-item outcomes in order.
func (m *Manager) DeleteSessions(reqs []DeleteSessionRequest) []DeleteSessionOutcome {
	outcomes := make([]DeleteSessionOutcome, len(reqs))
	for i, req := range reqs {
		err := m.DeleteSession(req)
		outcomes[i] = DeleteSessionOutcome{
			ProviderID: req.ProviderID,
			SessionID:  req.SessionID,
			SourcePath: req.SourcePath,
			Success:    err == nil,
		}
		if err != nil {
			outcomes[i].Error = err.Error()
		}
	}
	return outcomes
}

// ── Sorting & Grouping ───────────────────────────────────────────────────────

// SortSessionsByTime sorts sessions descending by most recent activity.
func SortSessionsByTime(sessions []SessionMeta) {
	sort.SliceStable(sessions, func(i, j int) bool {
		return sessions[i].SortTime() > sessions[j].SortTime()
	})
}

// ProjectGroup groups sessions sharing the same project directory.
type ProjectGroup struct {
	Key        string
	ProjectDir string
	Label      string
	Sessions   []SessionMeta
	Latest     int64
}

// TimeBucket classifies a session's recency.
type TimeBucket string

const (
	BucketToday     TimeBucket = "today"
	BucketYesterday TimeBucket = "yesterday"
	BucketThisWeek  TimeBucket = "thisWeek"
	BucketEarlier   TimeBucket = "earlier"
)

// TimeBucketLabel returns the Chinese UI heading for a time bucket.
func TimeBucketLabel(b TimeBucket) string {
	switch b {
	case BucketToday:
		return "今天"
	case BucketYesterday:
		return "昨天"
	case BucketThisWeek:
		return "本周"
	default:
		return "更早"
	}
}

// TimeGroup groups sessions into a recency bucket.
type TimeGroup struct {
	Bucket   TimeBucket
	Sessions []SessionMeta
}

const UnknownProjectDirKey = "__unknown_project_dir__"

var codexChatDirRe = regexp.MustCompile(`(?i)^(.*[\\/]Documents[\\/]Codex)[\\/]\d{4}-\d{2}-\d{2}[\\/][^\\/]+[\\/]*$`)

func normalizeProjectDirKey(dir string) string {
	isWin := (len(dir) >= 3 && ((dir[0] >= 'A' && dir[0] <= 'Z') || (dir[0] >= 'a' && dir[0] <= 'z')) && dir[1] == ':' && (dir[2] == '\\' || dir[2] == '/')) || strings.HasPrefix(dir, `\\`)
	if !isWin {
		trimmed := strings.TrimRight(dir, "/")
		if trimmed == "" {
			return "/"
		}
		return trimmed
	}
	s := strings.ReplaceAll(dir, "/", `\`)
	s = strings.TrimRight(s, `\`)
	return strings.ToLower(s)
}

// GroupSessionsByProject groups sessions by normalized project directory, sorted by latest activity.
func GroupSessionsByProject(sessions []SessionMeta, unknownLabel, codexChatsLabel string) []ProjectGroup {
	byKey := make(map[string]*ProjectGroup)
	for _, s := range sessions {
		rawDir := strings.TrimSpace(s.ProjectDir)
		var codexRoot string
		if m := codexChatDirRe.FindStringSubmatch(rawDir); len(m) > 1 {
			codexRoot = m[1]
		}
		projDir := rawDir
		if codexRoot != "" {
			projDir = codexRoot
		}
		var key, label string
		switch {
		case codexRoot != "":
			key = "__codex_chats__:" + normalizeProjectDirKey(codexRoot)
			label = codexChatsLabel
		case projDir != "":
			key = normalizeProjectDirKey(projDir)
			label = PathBaseName(projDir)
			if label == "" {
				label = projDir
			}
		default:
			key = UnknownProjectDirKey
			label = unknownLabel
		}
		grp, ok := byKey[key]
		if !ok {
			grp = &ProjectGroup{Key: key, ProjectDir: projDir, Label: label}
			byKey[key] = grp
		}
		grp.Sessions = append(grp.Sessions, s)
		if ts := s.SortTime(); ts > grp.Latest {
			grp.Latest = ts
		}
	}
	out := make([]ProjectGroup, 0, len(byKey))
	for _, g := range byKey {
		out = append(out, *g)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].ProjectDir == "" && out[j].ProjectDir != "" {
			return false
		}
		if out[i].ProjectDir != "" && out[j].ProjectDir == "" {
			return true
		}
		return out[i].Latest > out[j].Latest
	})
	return out
}

// GroupSessionsByTime buckets sessions into Today / Yesterday / This Week / Earlier.
func GroupSessionsByTime(sessions []SessionMeta, now time.Time) []TimeGroup {
	buckets := map[TimeBucket][]SessionMeta{}
	today := startOfDay(now)
	yesterday := today.AddDate(0, 0, -1)
	weekday := (int(today.Weekday()) + 6) % 7 // Monday = 0
	weekStart := today.AddDate(0, 0, -weekday)

	for _, s := range sessions {
		ts := s.SortTime()
		var b TimeBucket
		if ts <= 0 {
			b = BucketEarlier
		} else {
			d := startOfDay(time.UnixMilli(ts))
			switch {
			case !d.Before(today):
				b = BucketToday
			case !d.Before(yesterday):
				b = BucketYesterday
			case !d.Before(weekStart):
				b = BucketThisWeek
			default:
				b = BucketEarlier
			}
		}
		buckets[b] = append(buckets[b], s)
	}
	order := []TimeBucket{BucketToday, BucketYesterday, BucketThisWeek, BucketEarlier}
	var out []TimeGroup
	for _, b := range order {
		if len(buckets[b]) > 0 {
			out = append(out, TimeGroup{Bucket: b, Sessions: buckets[b]})
		}
	}
	return out
}

func startOfDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// FormatRelativeTime formats a millisecond epoch timestamp as concise Chinese relative time.
func FormatRelativeTime(ms int64, now time.Time) string {
	if ms <= 0 {
		return ""
	}
	t := time.UnixMilli(ms)
	diff := now.Sub(t)
	if diff < time.Minute {
		return "刚刚"
	}
	if diff < time.Hour {
		return fmt.Sprintf("%d 分钟前", int(diff.Minutes()))
	}
	if diff < 24*time.Hour {
		return fmt.Sprintf("%d 小时前", int(diff.Hours()))
	}
	if diff < 7*24*time.Hour {
		return fmt.Sprintf("%d 天前", int(diff.Hours()/24))
	}
	if t.Year() == now.Year() {
		return t.Format("01-02")
	}
	return t.Format("2006-01-02")
}

// FormatShortDateTime formats a millisecond epoch timestamp as "01-02 15:04" (with year if different).
func FormatShortDateTime(ms int64) string {
	if ms <= 0 {
		return ""
	}
	t := time.UnixMilli(ms)
	if t.Year() != time.Now().Year() {
		return t.Format("2006-01-02 15:04")
	}
	return t.Format("01-02 15:04")
}
