package appui

import (
	"fmt"
	"sort"

	"github.com/egoist/mygo/ui"

	"my-app/internal/session"
)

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

	ui.Column(c).Fill().Background(t.Surface).Children(func() {
		// App header
		ui.Row(c).Padding(t.Space(3), t.Space(3)).AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
			ui.Icon(c, iconChat).Size(18, 18).TextColor(t.Accent)
			ui.Text(c, "会话管理").FontSize(t.Rem(1.05)).FontWeight(600).Grow(1)
			if a.Scanning {
				ui.Spinner(c).Label("正在扫描会话")
			} else {
				if ui.Button(c, "").Label("刷新会话列表").Tooltip("刷新会话列表 (Ctrl/Cmd+R)").
					Children(func() { ui.Icon(c, iconRefresh).Size(14, 14) }).Clicked() {
					a.RefreshSessions(true)
				}
			}
		})

		ui.Divider(c)

		// Source list using official ui.Sidebar
		prevFilter := a.AppFilter
		sb := ui.Sidebar(c, &a.AppFilter, func() {
			ui.SidebarItem(c, "all", iconAllApps, "全部应用").Children(func() {
				ui.Badge(c, fmt.Sprint(len(a.Sessions)))
			})

			if len(activeProviders) > 0 {
				ui.SidebarSection(c, "已发现会话", &a.ShowActiveApps, func() {
					for _, p := range activeProviders {
						cnt := a.ProviderCounts[p.ID]
						ui.SidebarItem(c, p.ID, iconAppDot, p.DisplayName).Children(func() {
							ui.Badge(c, fmt.Sprint(cnt))
						})
					}
				})
			}

			if len(emptyProviders) > 0 {
				ui.SidebarSection(c, fmt.Sprintf("其他来源 (%d)", len(emptyProviders)), &a.ShowEmptyApps, func() {
					for _, p := range emptyProviders {
						ui.SidebarItem(c, p.ID, iconAppDot, p.DisplayName)
					}
				})
			}
		}).Grow(1).FillWidth()

		if sb.Changed() && a.AppFilter != prevFilter {
			a.rebuildListRows()
			if a.Prefs.ContentSearchEnabled && a.Query != "" {
				a.runContentSearch(a.Query)
			}
		}

		ui.Divider(c)

		// Bottom utility actions
		ui.Column(c).Padding(t.Space(2)).Gap(t.Space(1)).Children(func() {
			if ui.Button(c, "").Label("会话记录位置").FillWidth().Justify(ui.Start).Gap(t.Space(2)).
				Children(func() {
					ui.Icon(c, iconInfo).Size(14, 14).TextColor(t.TextMuted)
					ui.Text(c, "会话记录在哪里…").FontSize(t.Rem(0.88))
				}).Clicked() {
				a.SourcesModalOpen = true
			}
			if ui.Button(c, "").Label("偏好设置").FillWidth().Justify(ui.Start).Gap(t.Space(2)).
				Children(func() {
					ui.Icon(c, iconSettings).Size(14, 14).TextColor(t.TextMuted)
					ui.Text(c, "终端与偏好设置…").FontSize(t.Rem(0.88))
				}).Clicked() {
				a.PrefsModalOpen = true
			}
		})
	})
}
