package appui

import (
	"fmt"
	"sort"

	"github.com/egoist/mygo/ui"

	"my-app/internal/session"
)

// viewSidebar renders the provider source list.
//
// Note on widget choice (checked against MyGo v0.10.0 ui/sidebar.go):
// ui.SidebarItem renders its icon with coreIcon tinted to Theme.Accent/AccentText
// and places Text(label).Grow(1) ahead of Children, which prevents showing
// full-color brand icons (ui.Image over multi-color SVGs & PNG bitmaps) on the left.
// We therefore compose RoleTree / RoleTreeItem rows inside ui.Scroll with full-color
// RenderProviderIcon while preserving collapsible sections, hover/active states, and Badges.
func (a *App) viewSidebar(c *ui.Context) {
	t := c.Theme()

	// Partition providers into active (has sessions) and empty, sorted by count descending.
	var activeProviders, emptyProviders []session.ProviderInfo
	for _, p := range session.AllProviders {
		if a.ProviderCounts[p.ID] > 0 {
			activeProviders = append(activeProviders, p)
		} else {
			emptyProviders = append(emptyProviders, p)
		}
	}
	sort.SliceStable(activeProviders, func(i, j int) bool {
		return a.ProviderCounts[activeProviders[i].ID] > a.ProviderCounts[activeProviders[j].ID]
	})

	nextFilter := a.AppFilter

	ui.Column(c).Fill().Background(t.Surface).Children(func() {
		// Section bar with compact square refresh button
		ui.Row(c).Padding(t.Space(2), t.Space(3)).AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
			ui.Text(c, "会话来源").FontSize(t.Rem(0.84)).FontWeight(600).TextColor(t.TextMuted).Grow(1).SingleLine()
			if a.Scanning {
				ui.Spinner(c).Label("正在扫描会话")
			} else if squareIconButton(c, iconRefresh, 14, "刷新会话列表", "刷新会话列表 (Ctrl/Cmd+R)").Clicked() {
				a.RefreshSessions(true)
			}
		})

		ui.Divider(c)

		// Scrollable source tree with original-color brand icons
		ui.Scroll(c).Grow(1).FillWidth().Padding(t.Space(2)).Gap(t.Space(0.5)).Role(ui.RoleTree).Label("应用列表").Children(func() {
			a.sidebarSourceItem(c, "all", "全部应用", len(a.Sessions), true, &nextFilter)

			if len(activeProviders) > 0 {
				a.sidebarSectionHeader(c, "已发现会话", &a.ShowActiveApps)
				if a.ShowActiveApps {
					for _, p := range activeProviders {
						a.sidebarSourceItem(c, p.ID, p.DisplayName, a.ProviderCounts[p.ID], false, &nextFilter)
					}
				}
			}

			if len(emptyProviders) > 0 {
				a.sidebarSectionHeader(c, fmt.Sprintf("其他来源 (%d)", len(emptyProviders)), &a.ShowEmptyApps)
				if a.ShowEmptyApps {
					for _, p := range emptyProviders {
						a.sidebarSourceItem(c, p.ID, p.DisplayName, 0, false, &nextFilter)
					}
				}
			}
		})

		ui.Divider(c)

		// Bottom utility actions
		ui.Column(c).Padding(t.Space(2)).Gap(t.Space(1)).Children(func() {
			if ui.Button(c, "").Label("会话记录位置").FillWidth().Justify(ui.Start).Gap(t.Space(2)).
				Children(func() {
					ui.Icon(c, iconInfo).Size(14, 14).TextColor(t.TextMuted)
					ui.Text(c, "会话记录在哪里…").FontSize(t.Rem(0.86)).SingleLine()
				}).Clicked() {
				a.SourcesModalOpen = true
			}
			if ui.Button(c, "").Label("偏好设置").FillWidth().Justify(ui.Start).Gap(t.Space(2)).
				Children(func() {
					ui.Icon(c, iconSettings).Size(14, 14).TextColor(t.TextMuted)
					ui.Text(c, "终端与偏好设置…").FontSize(t.Rem(0.86)).SingleLine()
				}).Clicked() {
				a.PrefsModalOpen = true
			}
		})
	})

	if nextFilter != a.AppFilter {
		a.AppFilter = nextFilter
		a.rebuildListRows()
		if a.Prefs.ContentSearchEnabled && a.Query != "" {
			a.runContentSearch(a.Query)
		}
	}
}

func (a *App) sidebarSectionHeader(c *ui.Context, title string, open *bool) {
	t := c.Theme()
	hdr := ui.Row(c).FillWidth().Margin(t.Space(2.5), 0, t.Space(0.5), 0).
		Padding(t.Space(1), t.Space(2)).Radius(t.Radius).AlignItems(ui.Center).Gap(t.Space(1)).
		Role(ui.RoleTreeItem).Label(title)
	if hdr.Hovered() {
		hdr.Background(t.SurfaceHover)
	}
	hdr.Children(func() {
		ui.Text(c, title).FontSize(t.Rem(0.78)).FontWeight(600).TextColor(t.TextMuted).Grow(1).SingleLine()
		if *open {
			ui.Icon(c, iconChevD).Size(12, 12).TextColor(t.TextMuted)
		} else {
			ui.Icon(c, iconChevR).Size(12, 12).TextColor(t.TextMuted)
		}
	})
	if hdr.Clicked() {
		*open = !*open
	}
}

func (a *App) sidebarSourceItem(c *ui.Context, id, label string, count int, isAll bool, nextFilter *string) {
	t := c.Theme()
	chosen := a.AppFilter == id

	row := ui.Row(c.Key("sb-"+id)).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).
		Padding(t.Space(1.5), t.Space(2)).Radius(t.Radius).
		Role(ui.RoleTreeItem).Label(label)
	switch {
	case chosen:
		row.Background(t.SurfacePressed)
	case row.Hovered():
		row.Background(t.SurfaceHover)
	}
	row.TextColor(t.Text).Children(func() {
		if isAll {
			ui.Icon(c, iconAllApps).Size(16, 16).TextColor(t.Text)
		} else {
			RenderProviderIcon(c, id, 16)
		}
		txt := ui.Text(c, label).FontSize(t.Rem(0.9)).TextColor(t.Text).Grow(1).SingleLine()
		if chosen {
			txt.FontWeight(600)
		}
		if count > 0 {
			ui.Badge(c, fmt.Sprint(count))
		}
	})
	if row.Clicked() {
		*nextFilter = id
	}
}
