package appui

import (
	"embed"
	"sync"

	"github.com/egoist/mygo/ui"
)

//go:embed assets/*.svg assets/*.png
var appIconFS embed.FS

func svg(raw string) *ui.SVG {
	return ui.MustParseSVG([]byte(raw))
}

// Crisp 24x24 Lucide-style stroke SVG icons parsed once at startup.
var (
	iconAllApps   = svg(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/></svg>`)
	iconFolder    = svg(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/></svg>`)
	iconCopy      = svg(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg>`)
	iconRefresh   = svg(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M21 12a9 9 0 1 1-2.64-6.36"/><polyline points="21 3 21 9 15 9"/></svg>`)
	iconMore      = svg(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor"><circle cx="5" cy="12" r="1.8"/><circle cx="12" cy="12" r="1.8"/><circle cx="19" cy="12" r="1.8"/></svg>`)
	iconSearch    = svg(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="11" cy="11" r="7"/><line x1="21" y1="21" x2="16.65" y2="16.65"/></svg>`)
	iconOutline   = svg(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><line x1="8" y1="6" x2="21" y2="6"/><line x1="4" y1="12" x2="21" y2="12"/><line x1="10" y1="18" x2="21" y2="18"/></svg>`)
	iconChevR     = svg(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polyline points="9 18 15 12 9 6"/></svg>`)
	iconChevD     = svg(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polyline points="6 9 12 15 18 9"/></svg>`)
	iconChevL     = svg(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polyline points="15 18 9 12 15 6"/></svg>`)
	iconSettings  = svg(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09a1.65 1.65 0 0 0-1-1.51 1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09a1.65 1.65 0 0 0 1.51-1 1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33h.01a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82v.01a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"/></svg>`)
	iconCheckBox  = svg(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><polyline points="9 11 12 14 22 4"/><path d="M21 12v7a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h11"/></svg>`)
	iconArrowDown = svg(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><line x1="12" y1="5" x2="12" y2="19"/><polyline points="19 12 12 19 5 12"/></svg>`)
	iconChat      = svg(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z"/></svg>`)
	iconInfo      = svg(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="10"/><line x1="12" y1="16" x2="12" y2="12"/><line x1="12" y1="8" x2="12.01" y2="8"/></svg>`)
	iconBookmark  = svg(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M19 21l-7-5-7 5V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2z"/></svg>`)

	// Windows-style crisp 12x12 caption control icons
	iconWinMin     = svg(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round"><line x1="2" y1="6" x2="10" y2="6"/></svg>`)
	iconWinMax     = svg(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.2"><rect x="2" y="2" width="8" height="8" rx="1"/></svg>`)
	iconWinRestore = svg(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.15"><rect x="2" y="3.5" width="6.5" height="6.5" rx="0.8"/><path d="M4 3.5V2.3c0-.4.3-.8.8-.8h4.9c.4 0 .8.3.8.8v4.9c0 .4-.3.8-.8.8H8.5"/></svg>`)
	iconWinClose   = svg(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round"><line x1="2.5" y1="2.5" x2="9.5" y2="9.5"/><line x1="9.5" y1="2.5" x2="2.5" y2="9.5"/></svg>`)
)

var (
	iconLoadOnce   sync.Once
	providerSVGs   map[string]*ui.SVG
	providerImages map[string]*ui.Bitmap
	appIconPNGData []byte
	appIconBitmap  *ui.Bitmap
)

func loadProviderIcons() {
	iconLoadOnce.Do(func() {
		providerSVGs = make(map[string]*ui.SVG)
		providerImages = make(map[string]*ui.Bitmap)

		if data, err := appIconFS.ReadFile("assets/app_icon.png"); err == nil && len(data) > 0 {
			appIconPNGData = data
			if bmp, derr := ui.DecodeBitmap(data); derr == nil && bmp != nil {
				appIconBitmap = bmp
			}
		}

		svgFiles := []string{
			"claude", "codex", "gemini", "grokbuild", "opencode", "openclaw",
			"pi", "mcode", "kimi", "dsh", "omp", "copilot", "workbuddy", "codebuddy",
		}
		for _, id := range svgFiles {
			if data, err := appIconFS.ReadFile("assets/" + id + ".svg"); err == nil {
				if parsed, perr := ui.ParseSVG(data); perr == nil && parsed != nil {
					providerSVGs[id] = parsed
				}
			}
		}

		pngFiles := []string{"agy", "hermes", "zcode"}
		for _, id := range pngFiles {
			if data, err := appIconFS.ReadFile("assets/" + id + ".png"); err == nil {
				if bmp, derr := ui.DecodeBitmap(data); derr == nil && bmp != nil {
					providerImages[id] = bmp
				}
			}
		}
	})
}

// AppIconPNG returns the raw PNG bytes for the application icon (used by Window.SetIcon).
func AppIconPNG() []byte {
	loadProviderIcons()
	return appIconPNGData
}

// RenderAppIcon renders the application icon in its original colors (e.g. inside the title bar).
func RenderAppIcon(c *ui.Context, size float32) {
	loadProviderIcons()
	if appIconBitmap != nil {
		ui.Image(c, appIconBitmap).Size(size, size).Fit(ui.Contain).Radius(size * 0.2)
		return
	}
	ui.Icon(c, iconChat).Size(size, size).TextColor(c.Theme().Accent)
}

// monochromeBrandSVGs lists brand marks that use fill="currentColor" and should
// follow theme ink (black in light mode, white in dark mode) rather than accent tint.
var monochromeBrandSVGs = map[string]bool{
	"codex":     true,
	"grokbuild": true,
	"copilot":   true,
	"codebuddy": true,
}

// RenderProviderIcon renders the authentic brand icon in its original colors
// (PNG bitmap via ui.Image, colored SVG via ui.Image, or monochrome SVG in theme text ink).
func RenderProviderIcon(c *ui.Context, providerID string, size float32) {
	loadProviderIcons()
	if bmp, ok := providerImages[providerID]; ok && bmp != nil {
		ui.Image(c, bmp).Size(size, size).Fit(ui.Contain).Radius(size * 0.2)
		return
	}
	if s, ok := providerSVGs[providerID]; ok && s != nil {
		if monochromeBrandSVGs[providerID] {
			ui.Icon(c, s).Size(size, size).TextColor(c.Theme().Text)
		} else {
			ui.Image(c, s).Size(size, size).Fit(ui.Contain).TextColor(c.Theme().Text)
		}
		return
	}
	ui.Icon(c, iconChat).Size(size, size).TextColor(c.Theme().TextMuted)
}

// squareIconButton renders a compact 28x28 square icon-only button (avoiding default wide button padding).
func squareIconButton(c *ui.Context, icon *ui.SVG, iconSize float32, label, tooltip string) ui.Element {
	btn := ui.Button(c, "").Size(28, 28).Padding(0).Center().Label(label)
	if tooltip != "" {
		btn.Tooltip(tooltip)
	}
	return btn.Children(func() {
		ui.Icon(c, icon).Size(iconSize, iconSize)
	})
}

// squareIconToggle renders a compact 28x28 square icon-only toggle button.
func squareIconToggle(c *ui.Context, on *bool, icon *ui.SVG, iconSize float32, label, tooltip string) ui.Element {
	tog := ui.Toggle(c, on, "").Size(28, 28).Padding(0).Center().Label(label)
	if tooltip != "" {
		tog.Tooltip(tooltip)
	}
	return tog.Children(func() {
		ui.Icon(c, icon).Size(iconSize, iconSize)
	})
}
