package session

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/klauspost/compress/zstd"
)

const (
	TitleMaxChars        = 120
	SummaryMaxChars      = 180
	InputPreviewChars    = 1200
	ThinkingPreviewChars = 1200
	ResultPreviewChars   = 1200
	ResultPreviewLines   = 12
	MaxSessionFileBytes  = 128 * 1024 * 1024
)

// HomeDir returns the user's home directory, respecting CC_SWITCH_TEST_HOME in tests.
func HomeDir() string {
	if testHome := strings.TrimSpace(os.Getenv("CC_SWITCH_TEST_HOME")); testHome != "" {
		return testHome
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return h
}

// ExpandHome replaces a leading ~ with HomeDir().
func ExpandHome(p string) string {
	if p == "~" {
		return HomeDir()
	}
	if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, "~\\") {
		return filepath.Join(HomeDir(), p[2:])
	}
	return p
}

// ShortenHomePath replaces the user's home directory prefix with ~ for display.
func ShortenHomePath(p string) string {
	if p == "" {
		return ""
	}
	home := HomeDir()
	if home != "" {
		if strings.EqualFold(p, home) {
			return "~"
		}
		if len(p) > len(home) && strings.EqualFold(p[:len(home)], home) && (p[len(home)] == '/' || p[len(home)] == '\\') {
			return "~" + p[len(home):]
		}
	}
	return p
}

// PathBaseName returns the last path segment handling both / and \ separators.
func PathBaseName(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	p = strings.TrimRight(p, "/\\")
	if p == "" {
		return ""
	}
	idx := strings.LastIndexAny(p, "/\\")
	if idx < 0 {
		return p
	}
	return p[idx+1:]
}

// TruncateRunes collapses whitespace and truncates text to at most maxRunes characters.
func TruncateRunes(s string, maxRunes int) string {
	collapsed := strings.Join(strings.Fields(s), " ")
	if maxRunes <= 0 || utf8.RuneCountInString(collapsed) <= maxRunes {
		return collapsed
	}
	runes := []rune(collapsed)
	if maxRunes == 1 {
		return "…"
	}
	return string(runes[:maxRunes-1]) + "…"
}

// PreviewText trims text to maxLines and maxChars and returns preview, total chars, total lines, truncated.
func PreviewText(s string, maxLines, maxChars int) (preview string, totalLen int, lineCount int, truncated bool) {
	if s == "" {
		return "", 0, 0, false
	}
	totalLen = utf8.RuneCountInString(s)
	lines := strings.Split(s, "\n")
	lineCount = len(lines)
	out := s
	if maxLines > 0 && len(lines) > maxLines {
		out = strings.Join(lines[:maxLines], "\n")
		truncated = true
	}
	if maxChars > 0 && utf8.RuneCountInString(out) > maxChars {
		runes := []rune(out)
		out = string(runes[:maxChars])
		truncated = true
	}
	return out, totalLen, lineCount, truncated
}

// PreviewChars trims text to maxChars runes.
func PreviewChars(s string, maxChars int) (preview string, totalLen int, truncated bool) {
	totalLen = utf8.RuneCountInString(s)
	if maxChars <= 0 || totalLen <= maxChars {
		return s, totalLen, false
	}
	runes := []rune(s)
	return string(runes[:maxChars]), totalLen, true
}

// ParseTimestampMS parses RFC3339 strings or numeric epoch (seconds or milliseconds) into epoch ms.
func ParseTimestampMS(v any) int64 {
	switch x := v.(type) {
	case nil:
		return 0
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return 0
		}
		if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
			return t.UnixMilli()
		}
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			return t.UnixMilli()
		}
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return normalizeEpochMS(f)
		}
	case float64:
		return normalizeEpochMS(x)
	case int64:
		return normalizeEpochMS(float64(x))
	case int:
		return normalizeEpochMS(float64(x))
	case json.Number:
		if f, err := x.Float64(); err == nil {
			return normalizeEpochMS(f)
		}
	}
	return 0
}

func normalizeEpochMS(f float64) int64 {
	if math.IsNaN(f) || math.IsInf(f, 0) || f <= 0 {
		return 0
	}
	// Values < 1e12 are seconds; >= 1e12 are milliseconds.
	if f < 1e12 {
		return int64(f * 1000)
	}
	if f > 1e15 {
		// microseconds
		return int64(f / 1000)
	}
	return int64(f)
}

// ExtractText pulls plain text from a string, array of content parts, or object with text/content fields.
func ExtractText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []any:
		var parts []string
		for _, item := range x {
			if t := strings.TrimSpace(ExtractText(item)); t != "" {
				parts = append(parts, t)
			}
		}
		return strings.Join(parts, "\n")
	case map[string]any:
		if typ, _ := x["type"].(string); typ == "tool_use" || typ == "tool_result" || typ == "thinking" || typ == "redacted_thinking" || typ == "image" || typ == "image_url" {
			return ""
		}
		if t, ok := x["text"].(string); ok {
			return t
		}
		if t, ok := x["input_text"].(string); ok {
			return t
		}
		if t, ok := x["output_text"].(string); ok {
			return t
		}
		if c, ok := x["content"]; ok {
			return ExtractText(c)
		}
	}
	return ""
}

// ReadHeadTailLines reads up to headN lines from the start and tailN lines from the end of a file.
// Supports .zst/.zstd compressed files transparently.
func ReadHeadTailLines(path string, headN, tailN int) (head []string, tail []string, err error) {
	if isZstdPath(path) {
		raw, err := ReadPossiblyZstd(path)
		if err != nil {
			return nil, nil, err
		}
		return splitHeadTailBytes(raw, headN, tailN), splitTailBytes(raw, tailN), nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}

	// Read head lines
	sc := newLineScanner(f)
	for len(head) < headN && sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line != "" {
			head = append(head, line)
		}
	}

	// Read tail from last 256 KiB (or whole file if smaller)
	size := info.Size()
	const tailWindow = 256 * 1024
	start := int64(0)
	if size > tailWindow {
		start = size - tailWindow
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return head, nil, nil
	}
	buf, err := io.ReadAll(io.LimitReader(f, tailWindow+1))
	if err != nil {
		return head, nil, nil
	}
	lines := bytes.Split(buf, []byte("\n"))
	if start > 0 && len(lines) > 0 {
		lines = lines[1:] // drop partial first line
	}
	for _, rawLine := range lines {
		line := strings.TrimSpace(string(rawLine))
		if line != "" {
			tail = append(tail, line)
		}
	}
	if len(tail) > tailN {
		tail = tail[len(tail)-tailN:]
	}
	return head, tail, nil
}

func splitHeadTailBytes(data []byte, headN, _ int) []string {
	var head []string
	for _, rawLine := range bytes.Split(data, []byte("\n")) {
		line := strings.TrimSpace(string(rawLine))
		if line == "" {
			continue
		}
		head = append(head, line)
		if len(head) >= headN {
			break
		}
	}
	return head
}

func splitTailBytes(data []byte, tailN int) []string {
	rawLines := bytes.Split(data, []byte("\n"))
	var tail []string
	for i := len(rawLines) - 1; i >= 0 && len(tail) < tailN; i-- {
		line := strings.TrimSpace(string(rawLines[i]))
		if line != "" {
			tail = append(tail, line)
		}
	}
	// reverse so chronological order matches ReadHeadTailLines
	for i, j := 0, len(tail)-1; i < j; i, j = i+1, j-1 {
		tail[i], tail[j] = tail[j], tail[i]
	}
	return tail
}

func newLineScanner(r io.Reader) *bufio.Scanner {
	sc := bufio.NewScanner(r)
	// Support lines up to 16MB (e.g. inline screenshots / huge tool outputs)
	buf := make([]byte, 64*1024)
	sc.Buffer(buf, 16*1024*1024)
	return sc
}

func isZstdPath(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".zst" || ext == ".zstd"
}

// ReadPossiblyZstd reads a plain or zstd-compressed file up to MaxSessionFileBytes.
func ReadPossiblyZstd(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Size() > MaxSessionFileBytes {
		return nil, fmt.Errorf("session file too large (%d bytes)", info.Size())
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if !isZstdPath(path) {
		return raw, nil
	}
	dec, err := zstd.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	defer dec.Close()
	out, err := io.ReadAll(io.LimitReader(dec, MaxSessionFileBytes+1))
	if err != nil && len(out) == 0 {
		return nil, err
	}
	if int64(len(out)) > MaxSessionFileBytes {
		return nil, errors.New("decompressed session file exceeds size limit")
	}
	return out, nil
}

// ForEachJSONL streams JSON objects line by line from a plain or zstd JSONL file.
func ForEachJSONL(path string, fn func(obj map[string]any)) error {
	var r io.Reader
	if isZstdPath(path) {
		data, err := ReadPossiblyZstd(path)
		if err != nil {
			return err
		}
		r = bytes.NewReader(data)
	} else {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		r = bufio.NewReaderSize(f, 256*1024)
	}

	br := bufio.NewReaderSize(r, 256*1024)
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			trimmed := bytes.TrimSpace(line)
			if len(trimmed) > 0 && trimmed[0] == '{' {
				var obj map[string]any
				if json.Unmarshal(trimmed, &obj) == nil && obj != nil {
					fn(obj)
				}
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return err
		}
	}
	return nil
}

// AssignTurnIDs assigns synthetic turn IDs ("t1", "t2", ...) for messages lacking one.
func AssignTurnIDs(messages []SessionMessage) {
	turn := 0
	for i := range messages {
		if messages[i].TurnID != "" {
			continue
		}
		if messages[i].Role == "user" && !messages[i].Injected && !messages[i].IsEmpty() {
			turn++
		}
		messages[i].TurnID = fmt.Sprintf("t%d", turn)
	}
}

// NormalizeToolKind maps raw tool names across providers to a canonical ToolKind.
func NormalizeToolKind(rawName string) (ToolKind, string) {
	lower := strings.ToLower(strings.TrimSpace(rawName))
	if strings.HasPrefix(rawName, "mcp__") {
		parts := strings.SplitN(strings.TrimPrefix(rawName, "mcp__"), "__", 2)
		if len(parts) == 2 {
			return ToolMCP, parts[0]
		}
		return ToolMCP, ""
	}
	switch {
	case lower == "bash" || lower == "shell" || lower == "exec_command" || lower == "run_command" || lower == "local_shell_call" || lower == "command_execution" || strings.Contains(lower, "terminal"):
		return ToolShell, ""
	case lower == "read" || lower == "read_file" || lower == "readfile" || lower == "view_file" || lower == "view_file_outline" || lower == "view_code_item":
		return ToolRead, ""
	case lower == "grep" || lower == "glob" || lower == "search" || lower == "grep_search" || lower == "find_by_name" || lower == "list_dir" || lower == "ripgrep":
		return ToolSearch, ""
	case lower == "edit" || lower == "edit_file" || lower == "multiedit" || lower == "apply_patch" || lower == "replace_file_content" || lower == "multi_replace_file_content" || lower == "file_change":
		return ToolEdit, ""
	case lower == "write" || lower == "write_file" || lower == "write_to_file" || lower == "create_file":
		return ToolWrite, ""
	case lower == "webfetch" || lower == "websearch" || lower == "web_search" || lower == "search_web" || lower == "read_url_content" || lower == "fetch":
		return ToolWeb, ""
	case lower == "task" || lower == "agent" || lower == "invoke_subagent" || lower == "subagent":
		return ToolAgent, ""
	case lower == "askuserquestion" || lower == "ask_question" || lower == "ask":
		return ToolAsk, ""
	case lower == "todowrite" || lower == "todo" || lower == "update_plan" || lower == "update_steps":
		return ToolTodo, ""
	default:
		return ToolOther, ""
	}
}

// ExtractToolTitle derives a concise 1-line title from tool name and JSON arguments.
func ExtractToolTitle(kind ToolKind, rawName string, input map[string]any) (title, detail string) {
	str := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := input[k].(string); ok && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
		return ""
	}
	switch kind {
	case ToolShell:
		title = str("command", "cmd", "CommandLine", "script")
		detail = str("description", "workdir", "cwd", "Cwd")
	case ToolRead, ToolEdit, ToolWrite:
		title = str("file_path", "path", "Path", "TargetFile", "AbsolutePath", "filename")
		detail = str("description", "explanation")
	case ToolSearch:
		title = str("pattern", "query", "Query", "Pattern", "path", "SearchPath")
		detail = str("path", "SearchPath", "glob")
	case ToolWeb:
		title = str("url", "Url", "query", "Query")
	case ToolAgent:
		title = str("description", "Role", "prompt", "Prompt")
	case ToolAsk:
		title = str("question", "Question")
	case ToolMCP:
		if strings.HasPrefix(rawName, "mcp__") {
			parts := strings.SplitN(strings.TrimPrefix(rawName, "mcp__"), "__", 2)
			if len(parts) == 2 {
				title = parts[0] + "." + parts[1]
			}
		}
		if s := str("title", "query", "url", "path"); s != "" {
			if title == "" {
				title = s
			} else {
				detail = s
			}
		}
	}
	if title == "" {
		title = str("title", "name", "command", "path", "query", "url")
	}
	if title == "" {
		title = rawName
	}
	return TruncateRunes(title, 200), TruncateRunes(detail, 120)
}

// FormatJSONPreview pretty-prints or compacts JSON arguments and returns preview, full, and total length.
func FormatJSONPreview(v any) (preview, full string, totalLen int) {
	if v == nil {
		return "", "", 0
	}
	switch s := v.(type) {
	case string:
		full = s
	default:
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			full = fmt.Sprint(v)
		} else {
			full = string(b)
		}
	}
	preview, totalLen, _ = PreviewChars(full, InputPreviewChars)
	return preview, full, totalLen
}

// ShellEscapePOSIX safely single-quotes a string for POSIX shells.
func ShellEscapePOSIX(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// ShellEscapePowerShell safely single-quotes a string for PowerShell.
func ShellEscapePowerShell(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// BuildCdResumeCommand prefixes a resume command with changing into projectDir.
func BuildCdResumeCommand(projectDir, command string) string {
	if strings.TrimSpace(projectDir) == "" {
		return command
	}
	if runtime.GOOS == "windows" {
		return fmt.Sprintf("Set-Location %s; %s", ShellEscapePowerShell(projectDir), command)
	}
	return fmt.Sprintf("cd %s && %s", ShellEscapePOSIX(projectDir), command)
}

// ResolveUnderRoots verifies that source exists and resolves inside one of roots (preventing path traversal).
func ResolveUnderRoots(source string, roots []string) (resolvedRoot, resolvedSource string, err error) {
	absSrc, err := filepath.Abs(source)
	if err != nil {
		return "", "", fmt.Errorf("invalid session path: %w", err)
	}
	realSrc, err := filepath.EvalSymlinks(absSrc)
	if err != nil {
		return "", "", fmt.Errorf("session source not found: %s", source)
	}
	sawRoot := false
	for _, root := range roots {
		if root == "" {
			continue
		}
		if _, err := os.Stat(root); err != nil {
			continue
		}
		sawRoot = true
		realRoot, err := filepath.EvalSymlinks(root)
		if err != nil {
			continue
		}
		if isPathUnder(realSrc, realRoot) {
			return realRoot, realSrc, nil
		}
	}
	if !sawRoot {
		return "", "", errors.New("session root directory not found")
	}
	return "", "", fmt.Errorf("session source path is outside provider roots: %s", source)
}

func isPathUnder(target, root string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func countLinesChanged(oldText, newText string) (added, removed int) {
	oldLines := splitNonEmptyLines(oldText)
	newLines := splitNonEmptyLines(newText)
	// Fast line-multiset delta approximation for summary badges.
	counts := make(map[string]int, len(oldLines))
	for _, l := range oldLines {
		counts[l]++
	}
	for _, l := range newLines {
		if counts[l] > 0 {
			counts[l]--
		} else {
			added++
		}
	}
	for _, rem := range counts {
		removed += rem
	}
	return added, removed
}

func splitNonEmptyLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

func asString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func asBool(v any) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return false
}

func asUint64(v any) uint64 {
	switch x := v.(type) {
	case float64:
		if x > 0 {
			return uint64(x)
		}
	case int64:
		if x > 0 {
			return uint64(x)
		}
	case int:
		if x > 0 {
			return uint64(x)
		}
	}
	return 0
}

func asFloat64(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int64:
		return float64(x)
	case int:
		return float64(x)
	}
	return 0
}
