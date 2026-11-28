package appui

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"my-app/internal/session"
)

func (a *App) viewListPane(c *ui.Context) {
	t := c.Theme()

	ui.Column(c).Fill().Background(t.Background).Children(func() {
		// Search & filter controls
		ui.Column(c).Padding(t.Space(2.5), t.Space(3)).Gap(t.Space(2)).Background(t.Surface).Children(func() {
			// Search input
			ui.Row(c).Gap(t.Space(1.5)).AlignItems(ui.Center).Role(ui.RoleSearch).Children(func() {
				sf := ui.SearchField(c, &a.Query).Placeholder("搜索标题、目录、摘要…").Label("搜索会话").Grow(1)
				if sf.Changed() {
					a.rebuildListRows()
				}
				if a.ContentSearching {
					ui.Spinner(c).Label("正在搜索正文")
				}
			})

			// Group mode + Content search toggle + Selection mode
			ui.Row(c).Gap(t.Space(2)).AlignItems(ui.Center).Children(func() {
				if ui.Segmented(c, &a.GroupModeIdx, "按项目", "按时间").Label("分组方式").Changed() {
					a.savePrefs()
					a.rebuildListRows()
				}
				ui.Spacer(c)
				contentOn := a.Prefs.ContentSearchEnabled
				if ui.Toggle(c, &contentOn, "正文").Tooltip("启用 SQLite FTS5 全文检索（搜索消息正文）").Changed() {
					a.ToggleContentSearch(contentOn)
				}
				if ui.Toggle(c, &a.SelectionMode, "").Label("批量选择").Tooltip("批量选择会话进行删除").
					Children(func() { ui.Icon(c, iconCheckBox).Size(14, 14) }).Changed() {
					if !a.SelectionMode {
						clear(a.CheckedKeys)
					}
				}
			})

			// Content index status bar (when building or error)
			if a.Prefs.ContentSearchEnabled && (a.IndexStatus.Running || a.ContentSearchError != "") {
				ui.Row(c).Gap(t.Space(2)).AlignItems(ui.Center).Children(func() {
					if a.IndexStatus.Running {
						var ratio float64 = -1
						if a.IndexStatus.Total > 0 {
							ratio = float64(a.IndexStatus.Processed) / float64(a.IndexStatus.Total)
						}
						ui.Progress(c, ratio).Label("正文索引进度").Grow(1)
						ui.Textf(c, "索引中 %d/%d", a.IndexStatus.Processed, a.IndexStatus.Total).
							FontSize(t.Rem(0.78)).TextColor(t.TextMuted)
					} else if a.ContentSearchError != "" {
						ui.Text(c, "正文检索失败："+a.ContentSearchError).
							FontSize(t.Rem(0.78)).TextColor(t.Danger).Grow(1).Lines(1, 1).Ellipsis("…")
						if ui.Button(c, "重试").Clicked() {
							a.SyncContentIndex()
							a.runContentSearch(a.Query)
						}
					}
				})
			}

			// Selection mode action bar
			if a.SelectionMode {
				selected := a.checkedSessions()
				ui.Row(c).Gap(t.Space(2)).AlignItems(ui.Center).Padding(t.Space(1), 0).Children(func() {
					ui.Textf(c, "已选 %d 项", len(selected)).FontSize(t.Rem(0.85)).FontWeight(500)
					ui.Spacer(c)
					if ui.Button(c, "取消").Clicked() {
						a.SelectionMode = false
						clear(a.CheckedKeys)
					}
					delBtn := ui.Button(c, fmt.Sprintf("删除 (%d)", len(selected))).Disabled(len(selected) == 0)
					if len(selected) > 0 {
						delBtn.TextColor(t.Danger)
					}
					if delBtn.Clicked() {
						a.RequestDelete(selected)
					}
				})
			}
		})

		ui.Divider(c)

		// Virtualized session list
		now := time.Now()
		var openTarget *session.SessionMeta
		openJump := -1
		var toggleGroupKey string
		var deleteSingle *session.SessionMeta
		var launchSingle *session.SessionMeta

		a.ListState.Key = func(i int) any {
			if i >= 0 && i < len(a.listRows) {
				return a.listRows[i].key
			}
			return i
		}
		a.ListState.Header = func(i int) bool {
			return i >= 0 && i < len(a.listRows) && a.listRows[i].kind != listRowSession
		}
		a.ListState.Label = func(i int) string {
			if i < 0 || i >= len(a.listRows) {
				return ""
			}
			r := a.listRows[i]
			if r.kind == listRowSession {
				return r.session.DisplayTitle()
			}
			return r.label
		}
		a.ListState.Selected = &a.SelectedListIdx

		ui.List(c, &a.ListState, len(a.listRows)).Grow(1).FillWidth().Label("会话列表").Rows(func(row ui.ListRow) {
			rc := row.Context
			item := a.listRows[row.Index]

			switch item.kind {
			case listRowProjectHeader:
				bg := t.Surface
				if row.Hovered() {
					bg = t.SurfaceHover
				}
				hdr := ui.Row(rc).FillWidth().Background(bg).Padding(t.Space(1.75), t.Space(3)).
					Gap(t.Space(1.5)).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(t.Border)
				hdr.Children(func() {
					if item.expanded {
						ui.Icon(rc, iconChevD).Size(13, 13).TextColor(t.TextMuted)
					} else {
						ui.Icon(rc, iconChevR).Size(13, 13).TextColor(t.TextMuted)
					}
					ui.Icon(rc, iconFolder).Size(14, 14).TextColor(t.TextMuted)
					ui.Text(rc, item.label).FontSize(t.Rem(0.86)).FontWeight(600).Lines(1, 1).Ellipsis("…")
					if item.subLabel != "" && item.subLabel != item.label {
						ui.Text(rc, item.subLabel).FontSize(t.Rem(0.76)).TextColor(t.TextMuted).
							Grow(1).Lines(1, 1).Ellipsis("…")
					} else {
						ui.Spacer(rc)
					}
					ui.Badge(rc, fmt.Sprint(item.count))
				})
				if hdr.RowClicked() {
					toggleGroupKey = item.groupKey
				}

			case listRowTimeHeader:
				ui.Row(rc).FillWidth().Background(t.Surface).Padding(t.Space(1.25), t.Space(3)).
					Gap(t.Space(2)).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).
					Children(func() {
						ui.Text(rc, item.label).FontSize(t.Rem(0.82)).FontWeight(600).TextColor(t.TextMuted)
						ui.Spacer(rc)
						ui.Badge(rc, fmt.Sprint(item.count))
					})

			case listRowSession:
				s := item.session
				isActive := a.ActiveSession != nil && a.ActiveSession.Key() == s.Key()
				bg := t.Background
				if isActive {
					bg = t.SurfaceHover
				} else if row.Hovered() {
					bg = t.Surface
				}
				accent := ui.Hex(session.GetProviderInfo(s.ProviderID).AccentHex)

				box := ui.Column(rc).FillWidth().Background(bg).
					Padding(t.Space(2), t.Space(3)).Gap(t.Space(1)).
					BorderWidth(0, 0, 1, 0).BorderColor(t.Border)
				if isActive {
					box.BorderStartWidth(3).BorderColor(accent)
				}

				// Context menu on right-click
				box.PopoverMenu(func(m *ui.Menu) {
					if s.ResumeCommand != "" {
						if m.Item("在终端中恢复").Chosen() {
							launchSingle = &s
						}
						if m.Item("复制恢复命令").Chosen() {
							a.CopyText(rc, s.ResumeCommand, "已复制恢复命令")
						}
						if s.ProjectDir != "" {
							if m.Item("复制「进入目录并恢复」命令").Chosen() {
								a.CopyText(rc, session.BuildCdResumeCommand(s.ProjectDir, s.ResumeCommand), "已复制「进入目录并恢复」命令")
							}
						}
						m.Separator()
					}
					if m.Item("复制会话 ID").Chosen() {
						a.CopyText(rc, s.SessionID, "已复制会话 ID")
					}
					if s.SourcePath != "" {
						if m.Item("复制源文件路径").Chosen() {
							a.CopyText(rc, s.SourcePath, "已复制源文件路径")
						}
						if !strings.HasPrefix(s.SourcePath, "sqlite:") && !strings.HasPrefix(s.SourcePath, "mcode:") && !strings.HasPrefix(s.SourcePath, "zcode:") {
							if m.Item("在文件夹中显示").Chosen() {
								_ = a.Platform.ShowInFolder(s.SourcePath)
							}
						}
					}
					m.Separator()
					delItem := m.Item("删除会话…").Danger().Disabled(!session.CanDeleteSession(s))
					if hint := session.NativeDeleteHint(s); hint != "" {
						delItem.Subtitle(hint)
					}
					if delItem.Chosen() {
						sc := s
						deleteSingle = &sc
					}
				})

				box.Children(func() {
					// Top line: optional checkbox + provider badge (in All view) + title + relative time
					ui.Row(rc).FillWidth().Gap(t.Space(1.5)).AlignItems(ui.Center).Children(func() {
						if a.SelectionMode {
							checked := a.CheckedKeys[s.Key()]
							canDel := session.CanDeleteSession(s)
							if ui.Checkbox(rc, &checked, "").Label("选择 " + s.DisplayTitle()).Disabled(!canDel).Changed() {
								if checked {
									a.CheckedKeys[s.Key()] = true
								} else {
									delete(a.CheckedKeys, s.Key())
								}
							}
						}
						if a.AppFilter == "all" {
							ui.Box(rc).Size(8, 8).Radius(4).Background(accent)
						}
						titleText := s.DisplayTitle()
						ui.Text(rc, titleText).FontSize(t.Rem(0.92)).FontWeight(500).
							Grow(1).Lines(1, 1).Ellipsis("…")
						if ts := session.FormatRelativeTime(s.SortTime(), now); ts != "" {
							ui.Text(rc, ts).FontSize(t.Rem(0.76)).TextColor(t.TextMuted)
						}
					})

					// Second line: directory (in time mode) + content hit snippet OR last summary + archived badge
					ui.Row(rc).FillWidth().Gap(t.Space(1.5)).AlignItems(ui.Center).Children(func() {
						if a.GroupModeIdx == 1 {
							dirName := session.PathBaseName(s.ProjectDir)
							if dirName == "" {
								dirName = "未知目录"
							}
							ui.Text(rc, dirName).FontSize(t.Rem(0.78)).TextColor(t.TextMuted)
							ui.Text(rc, "·").FontSize(t.Rem(0.78)).TextColor(t.TextMuted)
						}
						if item.contentHit != nil && len(item.contentHit.Snippets) > 0 {
							snip := item.contentHit.Snippets[0]
							a.renderHighlightedText(rc, "正文："+snip.Text, a.Query, t.Rem(0.8), t.TextMuted)
						} else if last := s.LastText(); last != "" {
							ui.Text(rc, last).FontSize(t.Rem(0.8)).TextColor(t.TextMuted).
								Grow(1).Lines(1, 1).Ellipsis("…")
						} else if a.AppFilter == "all" {
							ui.Text(rc, session.GetProviderInfo(s.ProviderID).DisplayName).
								FontSize(t.Rem(0.78)).TextColor(t.TextMuted).Grow(1)
						}
						if s.IsArchived() {
							ui.Badge(rc, "已归档")
						}
					})

					// Additional content search snippets (click to jump directly to message)
					if !a.SelectionMode && item.contentHit != nil && len(item.contentHit.Snippets) > 1 {
						for _, extra := range item.contentHit.Snippets[1:] {
							ex := extra
							btn := ui.Button(rc, "").FillWidth().Justify(ui.Start).Padding(t.Space(0.5), t.Space(1.5)).
								Children(func() {
									a.renderHighlightedText(rc, ex.Text, a.Query, t.Rem(0.76), t.TextMuted)
								})
							if btn.Clicked() {
								sc := s
								openTarget = &sc
								openJump = ex.MessageIndex
							}
						}
					}
				})

				if box.RowClicked() {
					if a.SelectionMode {
						if session.CanDeleteSession(s) {
							if a.CheckedKeys[s.Key()] {
								delete(a.CheckedKeys, s.Key())
							} else {
								a.CheckedKeys[s.Key()] = true
							}
						}
					} else {
						sc := s
						openTarget = &sc
						if item.contentHit != nil && len(item.contentHit.Snippets) > 0 {
							openJump = item.contentHit.Snippets[0].MessageIndex
						}
					}
				}
			}
		}).Children(func() {
			if len(a.listRows) == 0 {
				ui.Column(c).Fill().Center().Padding(t.Space(6)).Gap(t.Space(3)).Children(func() {
					ui.Icon(c, iconSearch).Size(32, 32).TextColor(t.TextMuted)
					if a.Scanning {
						ui.Text(c, "正在扫描本地会话…").FontSize(t.Rem(0.95)).TextColor(t.TextMuted)
					} else if strings.TrimSpace(a.Query) != "" {
						ui.Text(c, "没有找到匹配的会话").FontSize(t.Rem(0.95)).FontWeight(500)
						ui.Text(c, "试试更换关键词，或开启「正文」全文搜索。").FontSize(t.Rem(0.85)).TextColor(t.TextMuted)
						if ui.Button(c, "清除搜索词").Clicked() {
							a.Query = ""
							a.rebuildListRows()
						}
					} else {
						ui.Text(c, "当前筛选下暂无会话记录").FontSize(t.Rem(0.95)).FontWeight(500)
						ui.Text(c, "支持扫描 Claude Code、Codex、Antigravity、Gemini CLI 等 17 个工具的本地会话。").
							FontSize(t.Rem(0.85)).TextColor(t.TextMuted).TextAlign(ui.Center)
						ui.Row(c).Gap(t.Space(2)).Children(func() {
							if ui.Button(c, "查看来源位置").Clicked() {
								a.SourcesModalOpen = true
							}
							if ui.PrimaryButton(c, "重新扫描").Clicked() {
								a.RefreshSessions(true)
							}
						})
					}
				})
			}
		})

		// Deferred mutations after list loop (per mygo-usage rules)
		if toggleGroupKey != "" {
			if a.ExpandedProjects[toggleGroupKey] {
				delete(a.ExpandedProjects, toggleGroupKey)
			} else {
				a.ExpandedProjects[toggleGroupKey] = true
			}
			a.savePrefs()
			a.rebuildListRows()
		}
		if openTarget != nil {
			a.OpenSession(*openTarget, openJump)
		}
		if launchSingle != nil {
			a.LaunchSession(c, *launchSingle)
		}
		if deleteSingle != nil {
			a.RequestDelete([]session.SessionMeta{*deleteSingle})
		}
	})
}

func (a *App) checkedSessions() []session.SessionMeta {
	var out []session.SessionMeta
	for _, s := range a.Sessions {
		if a.CheckedKeys[s.Key()] && session.CanDeleteSession(s) {
			out = append(out, s)
		}
	}
	return out
}

// renderHighlightedText renders text with case-insensitive query matches highlighted via ui.RichText.
func (a *App) renderHighlightedText(c *ui.Context, text, query string, fontSize float32, color ui.Color) {
	t := c.Theme()
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		ui.Text(c, text).FontSize(fontSize).TextColor(color).Grow(1).Lines(1, 1).Ellipsis("…")
		return
	}
	lower := strings.ToLower(text)
	if len(lower) != len(text) || !strings.Contains(lower, needle) {
		ui.Text(c, text).FontSize(fontSize).TextColor(color).Grow(1).Lines(1, 1).Ellipsis("…")
		return
	}
	var spans []ui.Span
	pos := 0
	for {
		idx := strings.Index(lower[pos:], needle)
		if idx < 0 {
			if pos < len(text) {
				spans = append(spans, ui.Span{Text: text[pos:]})
			}
			break
		}
		if idx > 0 {
			spans = append(spans, ui.Span{Text: text[pos : pos+idx]})
		}
		spans = append(spans, ui.Span{
			Text:       text[pos+idx : pos+idx+len(needle)],
			Weight:     600,
			Color:      t.Text,
			Background: t.Warning.Alpha(0.28),
			Radius:     3,
		})
		pos += idx + len(needle)
	}
	ui.RichText(c, spans...).FontSize(fontSize).TextColor(color).Grow(1).Lines(1, 1).Ellipsis("…")
}
