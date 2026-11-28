package session

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Preferences stores user-configurable UI and behavior settings on disk.
type Preferences struct {
	PreferredTerminal    string   `json:"preferredTerminal,omitempty"`
	GroupMode            string   `json:"groupMode,omitempty"` // "project" | "time"
	ContentSearchEnabled bool     `json:"contentSearchEnabled,omitempty"`
	ExpandAllTimelines   bool     `json:"expandAllTimelines,omitempty"`
	OutlineOpen          bool     `json:"outlineOpen"`
	IncludeThinking      bool     `json:"includeThinking,omitempty"`
	ThemeMode            string   `json:"themeMode,omitempty"` // "system" | "light" | "dark"
	ExpandedProjects     []string `json:"expandedProjects,omitempty"`
	SidebarWidth         float32  `json:"sidebarWidth,omitempty"`
	ListWidth            float32  `json:"listWidth,omitempty"`
	OutlineWidth         float32  `json:"outlineWidth,omitempty"`
}

// DefaultPreferences returns sensible initial settings.
func DefaultPreferences() Preferences {
	return Preferences{
		PreferredTerminal: DefaultTerminalID(),
		GroupMode:         "project",
		OutlineOpen:       true,
		ThemeMode:         "system",
		SidebarWidth:      210,
		ListWidth:         340,
		OutlineWidth:      230,
	}
}

// LoadPreferences reads settings from path, falling back to defaults if absent.
func LoadPreferences(path string) Preferences {
	prefs := DefaultPreferences()
	if path == "" {
		return prefs
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return prefs
	}
	_ = json.Unmarshal(b, &prefs)
	if prefs.GroupMode != "time" && prefs.GroupMode != "project" {
		prefs.GroupMode = "project"
	}
	if prefs.PreferredTerminal == "" {
		prefs.PreferredTerminal = DefaultTerminalID()
	}
	if prefs.ThemeMode == "" {
		prefs.ThemeMode = "system"
	}
	if prefs.SidebarWidth < 140 {
		prefs.SidebarWidth = 210
	}
	if prefs.ListWidth < 220 {
		prefs.ListWidth = 340
	}
	if prefs.OutlineWidth < 160 {
		prefs.OutlineWidth = 230
	}
	return prefs
}

// SavePreferences persists settings atomically to path.
func SavePreferences(path string, prefs Preferences) error {
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(prefs, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}
