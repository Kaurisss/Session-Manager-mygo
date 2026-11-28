package appui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"my-app/internal/session"
)

func (a *App) viewDialogs(c *ui.Context) {
	t := c.Theme()

	// ── Delete Confirmation AlertDialog ─────────────────────────────────
	if a.DeleteDialogOpen && len(a.DeleteTargets) > 0 {
		var title string
		if len(a.DeleteTargets) == 1 {
			title = fmt.Sprintf("删除会话「%s」？", a.DeleteTargets[0].DisplayTitle())
		} else {
			title = fmt.Sprintf("删除 %d 个会话？", len(a.DeleteTargets))
		}
		perApp := make(map[string]int)
		var appOrder []string
		for _, s := range a.DeleteTargets {
			if perApp[s.ProviderID] == 0 {
				appOrder = append(appOrder, s.ProviderID)
			}
			perApp[s.ProviderID]++
		}
		var details []string
		details = append(details, "将从磁盘上永久删除，不经过回收站/废纸篓，无法撤销。")
		for _, pid := range appOrder {
			info := session.GetProviderInfo(pid)
			if len(a.DeleteTargets) == 1 {
				details = append(details, fmt.Sprintf("• %s：%s", info.DisplayName, info.DeleteConsequence))
			} else {
				details = append(details, fmt.Sprintf("• %s（%d 个）：%s", info.DisplayName, perApp[pid], info.DeleteConsequence))
			}
		}
		confirmLabel := "永久删除"
		if len(a.DeleteTargets) > 1 {
			confirmLabel = fmt.Sprintf("永久删除 %d 个会话", len(a.DeleteTargets))
		}
		switch ui.AlertDialog(c, &a.DeleteDialogOpen, title, strings.Join(details, "\n"), "取消", confirmLabel) {
		case 1:
			a.ConfirmDelete()
		case 0, ui.AlertDismissed:
			a.DeleteTargets = nil
		}
	}

	// ── Session Sources Modal ("会话记录在哪里") ────────────────────────
	ui.Modal(c, &a.SourcesModalOpen, func() {
		ui.Column(c).Width(560).MaxHeight(520).Gap(t.Space(3)).Children(func() {
			ui.Column(c).Gap(t.Space(1)).Children(func() {
				ui.Text(c, "会话记录在哪里").FontSize(t.Rem(1.1)).FontWeight(600)
				ui.Text(c, "Session Manager 只读扫描以下本地目录与数据库，不上传任何内容。").
					FontSize(t.Rem(0.86)).TextColor(t.TextMuted)
			})
			ui.Divider(c)
			ui.Scroll(c).Grow(1).FillWidth().Children(func() {
				ui.Column(c).FillWidth().Gap(t.Space(2)).Padding(0, t.Space(1)).Children(func() {
					for _, p := range session.AllProviders {
						prov := p
						ui.Row(c).FillWidth().Gap(t.Space(2)).AlignItems(ui.Start).Children(func() {
							ui.Box(c).Padding(t.Space(0.5), 0, 0, 0).Children(func() {
								RenderProviderIcon(c, prov.ID, 16)
							})
							ui.Text(c, prov.DisplayName).FontSize(t.Rem(0.88)).FontWeight(500).Width(130)
							ui.Column(c).Grow(1).Gap(t.Space(0.5)).Children(func() {
								for _, dp := range prov.DefaultPaths {
									ui.Text(c, dp).FontSize(t.Rem(0.8)).Font("monospace").TextColor(t.TextMuted).Selectable()
								}
							})
							if cnt := a.ProviderCounts[prov.ID]; cnt > 0 {
								ui.Badge(c, fmt.Sprint(cnt))
							}
						})
					}
				})
			})
			ui.Divider(c)
			ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
				if ui.PrimaryButton(c, "关闭").AutoFocus().Clicked() {
					a.SourcesModalOpen = false
				}
			})
		})
	})

	// ── Preferences Modal (Terminal & Theme & Index) ────────────────────
	ui.Modal(c, &a.PrefsModalOpen, func() {
		ui.Column(c).Width(460).Gap(t.Space(3.5)).Children(func() {
			ui.Text(c, "终端与偏好设置").FontSize(t.Rem(1.1)).FontWeight(600)
			ui.Divider(c)

			// Preferred terminal
			termOpts := session.AvailableTerminals()
			labels := make([]string, len(termOpts))
			selectedLabel := session.TerminalLabel(a.Prefs.PreferredTerminal)
			for i, o := range termOpts {
				labels[i] = o.Label
			}
			ui.Column(c).FillWidth().Gap(t.Space(1.5)).Children(func() {
				ui.Text(c, "首选恢复终端").FontSize(t.Rem(0.9)).FontWeight(500)
				ui.Text(c, "点击「在终端中恢复」时自动打开此终端并进入项目目录执行恢复命令。").
					FontSize(t.Rem(0.8)).TextColor(t.TextMuted)
				if ui.Select(c, &selectedLabel, labels).Label("首选恢复终端").FillWidth().Changed() {
					for _, o := range termOpts {
						if o.Label == selectedLabel {
							a.Prefs.PreferredTerminal = o.ID
							a.savePrefs()
							break
						}
					}
				}
			})

			// Theme appearance
			themeIdx := 0
			switch a.Prefs.ThemeMode {
			case "light":
				themeIdx = 1
			case "dark":
				themeIdx = 2
			}
			ui.Column(c).FillWidth().Gap(t.Space(1.5)).Children(func() {
				ui.Text(c, "外观主题").FontSize(t.Rem(0.9)).FontWeight(500)
				if ui.Segmented(c, &themeIdx, "跟随系统", "浅色", "深色").FillEqually().Label("外观主题").Changed() {
					modes := []string{"system", "light", "dark"}
					a.Prefs.ThemeMode = modes[themeIdx]
					a.Platform.SetThemeMode(a.Prefs.ThemeMode)
					a.savePrefs()
				}
			})

			// Full-text index toggle
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
				ui.Column(c).Grow(1).Gap(t.Space(0.5)).Children(func() {
					ui.Text(c, "正文全文索引（SQLite FTS5）").FontSize(t.Rem(0.9)).FontWeight(500)
					ui.Text(c, "在本地缓存目录建立独立索引以搜索消息正文；关闭时自动清理索引文件。").
						FontSize(t.Rem(0.8)).TextColor(t.TextMuted)
				})
				on := a.Prefs.ContentSearchEnabled
				if ui.Switch(c, &on).Label("启用正文全文索引").Changed() {
					a.ToggleContentSearch(on)
				}
			})

			ui.Divider(c)
			ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
				if ui.PrimaryButton(c, "完成").AutoFocus().Clicked() {
					a.PrefsModalOpen = false
				}
			})
		})
	})
}
