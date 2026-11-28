package appui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"

	"my-app/internal/session"
)

func (a *App) viewReaderPane(c *ui.Context) {
	t := c.Theme()

	if a.ActiveSession == nil {
		ui.Column(c).Fill().Center().Padding(t.Space(8)).Gap(t.Space(3)).Background(t.Background).Children(func() {
			ui.Icon(c, iconChat).Size(44, 44).TextColor(t.TextMuted)
			ui.Text(c, "选择一个会话开始阅读").FontSize(t.Rem(1.1)).FontWeight(600)
			ui.Text(c, "左侧按应用和项目目录聚合本机所有 AI 编程会话，支持一键终端恢复、全文检索与 Markdown 导出。").
				FontSize(t.Rem(0.9)).TextColor(t.TextMuted).TextAlign(ui.Center).MaxWidth(420)
		})
		return
	}

	s := *a.ActiveSession
	info := session.GetProviderInfo(s.ProviderID)
	style := session.GetReaderStyle(s.ProviderID)
	accent := ui.Hex(info.AccentHex)

	title := s.DisplayTitle()
	if strings.TrimSpace(s.Title) == "" && len(a.Turns) > 0 {
		title = a.Turns[0].QuestionPreview()
	}

	orderIdx := a.activeOrderIndex()
	hasPrev := orderIdx > 0
	hasNext := orderIdx >= 0 && orderIdx < len(a.orderedSessions)-1

	ui.Column(c).Fill().Background(t.Background).Children(func() {
		// ── Reader Header ───────────────────────────────────────────────
		ui.Column(c).Padding(t.Space(2.5), t.Space(4)).Gap(t.Space(1.5)).Background(t.Surface).Children(func() {
			ui.Row(c).FillWidth().Gap(t.Space(2)).AlignItems(ui.Center).Children(func() {
				// App badge + title
				ui.Box(c).Size(10, 10).Radius(5).Background(accent)
				ui.Text(c, title).FontSize(t.Rem(1.05)).FontWeight(600).Grow(1).Lines(1, 1).Ellipsis("…").Selectable()

				// Prev / Next session navigation
				if ui.Button(c, "").Label("上一个会话").Tooltip("上一个会话").Disabled(!hasPrev).
					Children(func() { ui.Icon(c, iconChevL).Size(14, 14) }).Clicked() && hasPrev {
					a.OpenSession(a.orderedSessions[orderIdx-1], -1)
				}
				if ui.Button(c, "").Label("下一个会话").Tooltip("下一个会话").Disabled(!hasNext).
					Children(func() { ui.Icon(c, iconChevR).Size(14, 14) }).Clicked() && hasNext {
					a.OpenSession(a.orderedSessions[orderIdx+1], -1)
				}

				// Primary SplitButton: Resume in Terminal + Copy commands + Terminal Settings
				termLabel := session.TerminalLabel(a.Prefs.PreferredTerminal)
				if s.ResumeCommand != "" {
					resumeBtn := ui.PrimarySplitButton(c, "在 "+termLabel+" 中恢复")
					resumeBtn.Arrow.Label("更多恢复方式").PopoverMenuButton(func(m *ui.Menu) {
						if m.Item("在 " + termLabel + " 中恢复").Chosen() {
							a.LaunchSession(c, s)
						}
						if m.Item("复制恢复命令").Subtitle(s.ResumeCommand).Chosen() {
							a.CopyText(c, s.ResumeCommand, "已复制恢复命令")
						}
						if s.ProjectDir != "" {
							if m.Item("复制「进入目录并恢复」命令").Chosen() {
								a.CopyText(c, session.BuildCdResumeCommand(s.ProjectDir, s.ResumeCommand), "已复制「进入目录并恢复」命令")
							}
						}
						m.Separator()
						if m.Item("更换首选终端…").Chosen() {
							a.PrefsModalOpen = true
						}
					}, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd})
					if resumeBtn.Button.Clicked() {
						a.LaunchSession(c, s)
					}
				} else {
					ui.Button(c, "无法恢复").Disabled(true)
				}

				// More actions PopoverMenuButton
				ui.Button(c, "").Label("更多会话操作").Tooltip("更多操作").
					Children(func() { ui.Icon(c, iconMore).Size(15, 15) }).
					PopoverMenuButton(func(m *ui.Menu) {
						canExport := len(a.Turns) > 0
						if m.Item("复制整段为 Markdown").Disabled(!canExport).Chosen() {
							md := session.TranscriptToMarkdown(title, a.Turns, session.ExportOptions{
								Style:           style,
								AppName:         info.DisplayName,
								YouLabel:        "你",
								ProjectDir:      s.ProjectDir,
								IncludeThinking: a.Prefs.IncludeThinking,
							})
							a.CopyText(c, md, "已复制整段对话（Markdown）")
						}
						if m.Item("导出为 Markdown 文件…").Disabled(!canExport).Chosen() {
							a.ExportActiveMarkdown()
						}
						if m.Item("复制/导出包含思考过程").Checked(a.Prefs.IncludeThinking).Chosen() {
							a.Prefs.IncludeThinking = !a.Prefs.IncludeThinking
							a.savePrefs()
						}
						m.Separator()
						if m.Item("复制会话 ID").Subtitle(s.SessionID).Chosen() {
							a.CopyText(c, s.SessionID, "已复制会话 ID")
						}
						if s.SourcePath != "" {
							if m.Item("复制源文件路径").Chosen() {
								a.CopyText(c, s.SourcePath, "已复制源文件路径")
							}
							if !strings.HasPrefix(s.SourcePath, "sqlite:") && !strings.HasPrefix(s.SourcePath, "mcode:") && !strings.HasPrefix(s.SourcePath, "zcode:") {
								if m.Item("在文件夹中显示源文件").Chosen() {
									if err := a.Platform.ShowInFolder(s.SourcePath); err != nil {
										c.AddToast(ui.Toast{Title: "无法打开目录", Description: err.Error(), Type: "error"})
									}
								}
							}
						}
						if m.Item("重新读取会话").Chosen() {
							if a.Manager != nil {
								a.Manager.InvalidateCache(s.ProviderID, s.SourcePath)
							}
							a.ActiveSession = nil
							a.OpenSession(s, -1)
							c.Toast("正在重新读取会话…")
						}
						m.Separator()
						delItem := m.Item("删除会话…").Danger().Disabled(!session.CanDeleteSession(s))
						if hint := session.NativeDeleteHint(s); hint != "" {
							delItem.Subtitle(hint)
						}
						if delItem.Chosen() {
							a.RequestDelete([]session.SessionMeta{s})
						}
					}, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd})
			})

			// Metadata bar (Provider, Project dir button, Model, Timestamps, Turn count)
			ui.Row(c).FillWidth().Gap(t.Space(2)).AlignItems(ui.Center).Wrap().Children(func() {
				ui.Badge(c, info.DisplayName)
				if s.ProjectDir != "" {
					dirBtn := ui.Button(c, "").Label("打开项目目录").Tooltip("点击在文件管理器中显示：" + s.ProjectDir).
						Gap(t.Space(1)).Padding(t.Space(0.5), t.Space(1.5)).
						Children(func() {
							ui.Icon(c, iconFolder).Size(12, 12).TextColor(t.TextMuted)
							ui.Text(c, session.ShortenHomePath(s.ProjectDir)).FontSize(t.Rem(0.78)).TextColor(t.TextMuted)
						})
					if dirBtn.Clicked() {
						if err := a.Platform.ShowInFolder(s.ProjectDir); err != nil {
							a.CopyText(c, s.ProjectDir, "已复制项目目录路径")
						}
					}
				}
				if model := a.latestModel(); model != "" {
					ui.Text(c, model).FontSize(t.Rem(0.78)).TextColor(t.TextMuted)
				}
				if ts := session.FormatShortDateTime(s.SortTime()); ts != "" {
					ui.Text(c, ts).FontSize(t.Rem(0.78)).TextColor(t.TextMuted)
				}
				if len(a.Turns) > 0 {
					ui.Textf(c, "%d 轮对话", len(a.Turns)).FontSize(t.Rem(0.78)).TextColor(t.TextMuted)
				}
				if reason := session.NoResumeReason(s); reason != "" {
					ui.Text(c, reason).FontSize(t.Rem(0.76)).TextColor(t.Warning)
				}
			})
		})

		ui.Divider(c)

		// ── Reader Toolbar ──────────────────────────────────────────────
		ui.Row(c).FillWidth().Padding(t.Space(1.5), t.Space(4)).Gap(t.Space(2)).AlignItems(ui.Center).Background(t.Surface).Children(func() {
			if ui.Segmented(c, &a.FilterIdx, "全部", "仅对话", "仅改动").Label("阅读过滤").Changed() {
				a.rebuildReaderRows()
			}
			expandAll := a.Prefs.ExpandAllTimelines
			if ui.Toggle(c, &expandAll, "展开过程").Tooltip("展开所有轮次的工具调用与思考过程").Changed() {
				a.Prefs.ExpandAllTimelines = expandAll
				a.TurnOverrides = make(map[string]bool)
				a.savePrefs()
				a.rebuildReaderRows()
			}
			if ui.Toggle(c, &a.ShowInjected, "系统注入").Tooltip("显示 AGENTS.md / system-reminder 等注入上下文").Changed() {
				a.rebuildReaderRows()
			}
			ui.Spacer(c)
			if ui.Toggle(c, &a.FindOpen, "").Label("会话内查找").Tooltip("会话内查找 (Ctrl/Cmd+F)").
				Children(func() { ui.Icon(c, iconSearch).Size(14, 14) }).Changed() {
				a.rebuildReaderRows()
			}
			outlineOn := a.Prefs.OutlineOpen
			if ui.Toggle(c, &outlineOn, "").Label("对话目录").Tooltip("显示/隐藏右侧对话目录").
				Children(func() { ui.Icon(c, iconOutline).Size(14, 14) }).Changed() {
				a.Prefs.OutlineOpen = outlineOn
				a.savePrefs()
			}
		})

		// ── In-session FindBar ──────────────────────────────────────────
		if a.FindOpen {
			prevQ := a.FindQuery
			prevIdx := a.FindMatchIdx
			fb := ui.FindBar(c, &a.FindOpen, &a.FindQuery, len(a.FindHits), &a.FindMatchIdx)
			if a.FindQuery != prevQ || !a.FindOpen {
				a.rebuildReaderRows()
			}
			if a.FindOpen && len(a.FindHits) > 0 && (fb.Changed() || a.FindMatchIdx != prevIdx || a.FindQuery != a.lastFindQuery) {
				a.lastFindQuery = a.FindQuery
				a.lastFindMatch = a.FindMatchIdx
				if a.FindMatchIdx >= 0 && a.FindMatchIdx < len(a.FindHits) {
					a.scrollToRowKey(a.FindHits[a.FindMatchIdx].RowKey)
				}
			}
		}

		ui.Divider(c)

		// ── Reader Content + Optional Outline Split ─────────────────────
		if a.Prefs.OutlineOpen && len(a.Turns) > 0 && !a.ReaderLoading && a.ReaderError == "" {
			ui.Split(c, &a.Prefs.OutlineWidth,
				func() { a.viewReaderBody(c, s, info, style, accent) },
				func() { a.viewOutlinePane(c) },
			).Grow(1).FillWidth()
		} else {
			a.viewReaderBody(c, s, info, style, accent)
		}
	})
}

func (a *App) viewReaderBody(c *ui.Context, s session.SessionMeta, info session.ProviderInfo, style session.AgentReaderStyle, accent ui.Color) {
	t := c.Theme()

	if a.ReaderLoading {
		ui.Column(c).Fill().Center().Gap(t.Space(2)).Children(func() {
			ui.Spinner(c).Label("正在加载会话内容")
			ui.Text(c, "正在解析会话记录…").FontSize(t.Rem(0.9)).TextColor(t.TextMuted)
		})
		return
	}

	if a.ReaderError != "" {
		ui.Column(c).Fill().Center().Padding(t.Space(6)).Gap(t.Space(3)).Children(func() {
			ui.Text(c, "无法读取会话内容").FontSize(t.Rem(1.0)).FontWeight(600).TextColor(t.Danger)
			ui.Text(c, a.ReaderError).FontSize(t.Rem(0.86)).TextColor(t.TextMuted).MaxWidth(480)
			ui.Row(c).Gap(t.Space(2)).Children(func() {
				if ui.PrimaryButton(c, "重试").Clicked() {
					if a.Manager != nil {
						a.Manager.InvalidateCache(s.ProviderID, s.SourcePath)
					}
					a.ActiveSession = nil
					a.OpenSession(s, -1)
				}
				if s.SourcePath != "" {
					if ui.Button(c, "复制源文件路径").Clicked() {
						a.CopyText(c, s.SourcePath, "已复制源文件路径")
					}
				}
			})
		})
		return
	}

	if len(a.ReaderRows) == 0 {
		ui.Column(c).Fill().Center().Padding(t.Space(6)).Gap(t.Space(2)).Children(func() {
			if a.FilterIdx == 2 {
				ui.Text(c, "该会话没有文件改动记录").FontSize(t.Rem(0.95)).TextColor(t.TextMuted)
				if ui.Button(c, "查看全部内容").Clicked() {
					a.FilterIdx = 0
					a.rebuildReaderRows()
				}
			} else {
				ui.Text(c, "该会话没有可展示的消息").FontSize(t.Rem(0.95)).TextColor(t.TextMuted)
			}
		})
		return
	}

	// Highlighted row key for active FindBar hit
	activeHitKey := ""
	if a.FindOpen && a.FindMatchIdx >= 0 && a.FindMatchIdx < len(a.FindHits) {
		activeHitKey = a.FindHits[a.FindMatchIdx].RowKey
	}

	var toggleTurnKey string
	var toggleTurnNext bool
	var toggleStepID string
	var copyTurnIdx = -1

	a.ReaderListState.Key = func(i int) any {
		if i >= 0 && i < len(a.ReaderRows) {
			return a.ReaderRows[i].Key
		}
		return i
	}

	ui.Box(c).Fill().Children(func() {
		ui.List(c, &a.ReaderListState, len(a.ReaderRows), func(i int) {
			row := a.ReaderRows[i]
			turn := a.Turns[row.TurnIndex]
			isActiveHit := activeHitKey != "" && row.Key == activeHitKey

			switch row.Kind {
			case session.RowTurnDivider:
				ui.Box(c).Padding(t.Space(2), t.Space(5)).FillWidth().Children(func() {
					ui.Divider(c)
				})

			case session.RowEvent:
				if row.Event != nil {
					ui.Row(c).FillWidth().Padding(t.Space(1), t.Space(5)).Justify(ui.Center).Children(func() {
						ui.Box(c).Padding(t.Space(1), t.Space(2.5)).Radius(t.Radius).
							Background(t.Surface).Border(1, t.Border).Children(func() {
							ui.Text(c, session.DescribeEvent(*row.Event)).
								FontSize(t.Rem(0.8)).TextColor(t.TextMuted).Selectable()
						})
					})
				}

			case session.RowInjected:
				if row.MessageIndex >= 0 && row.MessageIndex < len(a.Messages) {
					msg := a.Messages[row.MessageIndex]
					ui.Box(c).FillWidth().Padding(t.Space(1), t.Space(5)).Children(func() {
						ui.Column(c).FillWidth().Padding(t.Space(2), t.Space(3)).Radius(t.Radius).
							Background(t.Surface).Border(1, t.Border).Gap(t.Space(1)).Children(func() {
							ui.Textf(c, "系统注入 (%s)", msg.Role).FontSize(t.Rem(0.76)).FontWeight(600).TextColor(t.TextMuted)
							ui.Text(c, session.TruncateRunes(msg.PlainText(), 600)).
								FontSize(t.Rem(0.8)).Font("monospace").TextColor(t.TextMuted).Selectable()
						})
					})
				}

			case session.RowQuestion:
				if turn.Question != nil {
					cardBg := t.Surface
					borderColor := accent
					if isActiveHit {
						cardBg = t.Warning.Alpha(0.14)
						borderColor = t.Warning
					}
					ui.Box(c).FillWidth().Padding(t.Space(2), t.Space(5)).Children(func() {
						ui.Column(c).FillWidth().Padding(t.Space(2.5), t.Space(3.5)).Radius(t.Radius).
							Background(cardBg).Border(1, t.Border).BorderStartWidth(3).BorderColor(borderColor).
							Gap(t.Space(1.5)).Children(func() {
							ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
								ui.Text(c, "你").FontSize(t.Rem(0.84)).FontWeight(600).TextColor(accent)
								if ts := session.FormatShortDateTime(turn.Question.TS); ts != "" {
									ui.Text(c, ts).FontSize(t.Rem(0.76)).TextColor(t.TextMuted)
								}
								ui.Spacer(c)
								if ui.Button(c, "").Label("复制本轮").Tooltip("复制这一轮为 Markdown").
									Children(func() { ui.Icon(c, iconCopy).Size(13, 13) }).Clicked() {
									copyTurnIdx = row.TurnIndex
								}
							})
							ui.Text(c, turn.Question.Text).FontSize(t.Rem(0.95)).LineHeight(1.5).Selectable()
						})
					})
				}

			case session.RowTimeline:
				summary := session.SummarizeTurnTimeline(turn)
				ui.Box(c).FillWidth().Padding(t.Space(1), t.Space(5)).Children(func() {
					btn := ui.Button(c, "").FillWidth().Justify(ui.Start).Gap(t.Space(1.5)).
						Padding(t.Space(1.5), t.Space(2.5)).
						Children(func() {
							if row.Expanded {
								ui.Icon(c, iconChevD).Size(13, 13).TextColor(t.TextMuted)
							} else {
								ui.Icon(c, iconChevR).Size(13, 13).TextColor(t.TextMuted)
							}
							ui.Text(c, summary).FontSize(t.Rem(0.83)).FontWeight(500).TextColor(t.TextMuted)
						})
					if btn.Clicked() {
						toggleTurnKey = turn.Key
						toggleTurnNext = !row.Expanded
					}
				})

			case session.RowStep:
				if row.Step != nil {
					a.viewStepRow(c, *row.Step, s, style, isActiveHit, &toggleStepID)
				}

			case session.RowFinal:
				if turn.Final != nil {
					bg := t.Background
					if isActiveHit {
						bg = t.Warning.Alpha(0.12)
					}
					ui.Box(c).FillWidth().Padding(t.Space(2), t.Space(5)).Background(bg).Children(func() {
						ui.Column(c).FillWidth().Gap(t.Space(1.5)).Children(func() {
							ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
								ui.Box(c).Size(8, 8).Radius(4).Background(accent)
								ui.Text(c, info.DisplayName).FontSize(t.Rem(0.86)).FontWeight(600)
								if turn.Final.Model != "" {
									ui.Text(c, turn.Final.Model).FontSize(t.Rem(0.76)).TextColor(t.TextMuted)
								}
								if ts := session.FormatShortDateTime(turn.Final.TS); ts != "" {
									ui.Text(c, ts).FontSize(t.Rem(0.76)).TextColor(t.TextMuted)
								}
								if turn.Final.Tokens > 0 {
									ui.Textf(c, "%d tokens", turn.Final.Tokens).FontSize(t.Rem(0.76)).TextColor(t.TextMuted)
								}
								ui.Spacer(c)
								if ui.Button(c, "").Label("复制回复").Tooltip("复制最终回复").
									Children(func() { ui.Icon(c, iconCopy).Size(13, 13) }).Clicked() {
									a.CopyText(c, turn.Final.Text, "已复制回复内容")
								}
							})
							markdown.View(c.Key(row.Key), turn.Final.Text, &a.MDOptions)
						})
					})
				}
			}
		}).Fill().Padding(t.Space(2), 0, t.Space(8), 0).Label("对话内容")

		// Floating jump-to-bottom button when scrolled away from end
		if len(a.ReaderRows) >= 6 && !a.ReaderListState.AtEnd() {
			ui.Row(c).FillWidth().Justify(ui.End).Padding(t.Space(3)).AlignSelf(ui.End).Children(func() {
				if ui.PrimaryButton(c, "").Label("跳到底部").Tooltip("跳到最新内容").Gap(t.Space(1)).
					Children(func() {
						ui.Icon(c, iconArrowDown).Size(13, 13)
						ui.Text(c, "底部").FontSize(t.Rem(0.82))
					}).Clicked() {
					a.ReaderListState.ScrollToEnd()
				}
			})
		}
	})

	// Deferred mutations after list pass
	if toggleTurnKey != "" {
		a.ReaderListState.HoldPlace()
		a.TurnOverrides[toggleTurnKey] = toggleTurnNext
		a.rebuildReaderRows()
	}
	if toggleStepID != "" {
		a.ReaderListState.HoldPlace()
		a.StepExpanded[toggleStepID] = !a.StepExpanded[toggleStepID]
	}
	if copyTurnIdx >= 0 && copyTurnIdx < len(a.Turns) {
		md := session.TurnToMarkdown(a.Turns[copyTurnIdx], session.ExportOptions{
			Style:           style,
			AppName:         info.DisplayName,
			YouLabel:        "你",
			ProjectDir:      s.ProjectDir,
			IncludeThinking: a.Prefs.IncludeThinking,
		})
		a.CopyText(c, md, "已复制本轮对话（Markdown）")
	}
}

func (a *App) viewStepRow(c *ui.Context, step session.TimelineStep, s session.SessionMeta, style session.AgentReaderStyle, isActiveHit bool, toggleStepID *string) {
	t := c.Theme()
	expanded := a.StepExpanded[step.ID] || isActiveHit
	title := session.FormatStepTitle(step, style, s.ProjectDir)

	statusColor := t.TextMuted
	switch step.Status {
	case session.ToolError:
		statusColor = t.Danger
	case session.ToolInterrupted:
		statusColor = t.Warning
	case session.ToolSuccess:
		statusColor = t.Success
	}

	cardBg := t.Surface
	if isActiveHit {
		cardBg = t.Warning.Alpha(0.14)
	}

	ui.Box(c).FillWidth().Padding(t.Space(0.75), t.Space(5), t.Space(0.75), t.Space(7)).Children(func() {
		ui.Column(c).FillWidth().Background(cardBg).Radius(t.Radius).Border(1, t.Border).
			Padding(t.Space(1.5), t.Space(2.5)).Gap(t.Space(1.5)).Children(func() {
			// Step header row
			hdr := ui.Row(c).FillWidth().Gap(t.Space(1.5)).AlignItems(ui.Center)
			hdr.Children(func() {
				if expanded {
					ui.Icon(c, iconChevD).Size(12, 12).TextColor(t.TextMuted)
				} else {
					ui.Icon(c, iconChevR).Size(12, 12).TextColor(t.TextMuted)
				}
				glyph := style.StepSuccess
				if step.Kind == session.StepThinking {
					glyph = style.ThinkingGlyph
				} else if step.Status == session.ToolError {
					glyph = style.StepError
				}
				if glyph != "" {
					ui.Text(c, glyph).FontSize(t.Rem(0.84)).TextColor(statusColor)
				}
				titleEl := ui.Text(c, title).FontSize(t.Rem(0.84)).Grow(1).Lines(1, 1).Ellipsis("…")
				if style.MonoTitles && step.Kind == session.StepTool {
					titleEl.Font("monospace")
				}
				if step.Call != nil && step.Call.Diff != nil {
					ui.Textf(c, "+%d −%d", step.Call.Diff.Added, step.Call.Diff.Removed).
						FontSize(t.Rem(0.76)).TextColor(t.Success)
				}
				if step.Result != nil && step.Result.ExitCode != nil && *step.Result.ExitCode != 0 {
					ui.Textf(c, "exit %d", *step.Result.ExitCode).
						FontSize(t.Rem(0.76)).TextColor(t.Danger)
				}
			})
			if hdr.Clicked() {
				*toggleStepID = step.ID
			}

			// Expanded details
			if expanded {
				switch step.Kind {
				case session.StepThinking:
					if step.Thinking != nil {
						body := step.Thinking.FullText
						if body == "" {
							body = step.Thinking.Text
						}
						if body == "" {
							body = step.Thinking.Summary
						}
						if body != "" {
							ui.Text(c, body).FontSize(t.Rem(0.84)).TextColor(t.TextMuted).LineHeight(1.45).Selectable()
						}
					}
				case session.StepNote:
					markdown.View(c.Key(step.ID+":note"), step.NoteText, &a.MDOptions)
				case session.StepEvent:
					if step.Event != nil && step.Event.Text != "" {
						ui.Text(c, step.Event.Text).FontSize(t.Rem(0.84)).TextColor(t.TextMuted).Selectable()
					}
				case session.StepMerged:
					for _, ch := range step.Children {
						ui.Row(c).FillWidth().Gap(t.Space(1.5)).AlignItems(ui.Center).Children(func() {
							ui.Text(c, "•").FontSize(t.Rem(0.8)).TextColor(t.TextMuted)
							ui.Text(c, session.FormatStepTitle(ch, style, s.ProjectDir)).
								FontSize(t.Rem(0.8)).Font("monospace").TextColor(t.TextMuted).Selectable()
						})
					}
				case session.StepTool:
					// File diff using MyGo's native editor.DiffView when OldText/NewText available
					if step.Call != nil && step.Call.Diff != nil {
						diff := step.Call.Diff
						if diff.OldText != "" || diff.NewText != "" {
							ds := a.getOrCreateDiffState(step.ID, diff)
							editor.DiffView(c.Key(step.ID+":diff"), ds).FillWidth().Height(240)
						} else if diff.Patch != "" {
							ui.Box(c).FillWidth().Padding(t.Space(2)).Radius(t.Radius).
								Background(t.Background).Border(1, t.Border).Children(func() {
								ui.Text(c, diff.Patch).FontSize(t.Rem(0.8)).Font("monospace").Selectable()
							})
						}
					}
					if step.Call != nil && step.Call.InputPreview != "" {
						ui.Text(c, "参数").FontSize(t.Rem(0.76)).FontWeight(600).TextColor(t.TextMuted)
						ui.Box(c).FillWidth().Padding(t.Space(2)).Radius(t.Radius).
							Background(t.Background).Border(1, t.Border).Children(func() {
							ui.Text(c, step.Call.InputPreview).FontSize(t.Rem(0.8)).Font("monospace").Selectable()
						})
					}
					if step.Result != nil && step.Result.Preview != "" {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
							ui.Textf(c, "输出（%d 行）", step.Result.LineCount).
								FontSize(t.Rem(0.76)).FontWeight(600).TextColor(t.TextMuted).Grow(1)
							if step.Result.FullText != "" {
								if ui.Button(c, "复制输出").Clicked() {
									a.CopyText(c, step.Result.FullText, "已复制工具输出")
								}
							}
						})
						ui.Box(c).FillWidth().Padding(t.Space(2)).Radius(t.Radius).
							Background(t.Background).Border(1, t.Border).Children(func() {
							ui.Text(c, step.Result.Preview).FontSize(t.Rem(0.8)).Font("monospace").Selectable()
						})
					}
				}
			}
		})
	})
}

func (a *App) getOrCreateDiffState(stepID string, diff *session.DiffSummary) *editor.DiffState {
	if ds, ok := a.DiffStates[stepID]; ok {
		return ds
	}
	oldBuf := editor.NewBuffer(diff.OldText)
	newBuf := editor.NewBuffer(diff.NewText)
	if len(diff.Files) > 0 && diff.Files[0].Path != "" {
		lang := editor.LanguageFor(diff.Files[0].Path)
		oldBuf.SetLanguage(lang)
		newBuf.SetLanguage(lang)
	}
	ds := &editor.DiffState{
		Old:    oldBuf,
		New:    newBuf,
		Layout: editor.DiffUnified,
		Wrap:   true,
	}
	a.DiffStates[stepID] = ds
	return ds
}

func (a *App) viewOutlinePane(c *ui.Context) {
	t := c.Theme()
	var jumpTurnIdx = -1

	ui.Column(c).Fill().Background(t.Surface).Children(func() {
		ui.Row(c).FillWidth().Padding(t.Space(2), t.Space(3)).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "对话目录").FontSize(t.Rem(0.86)).FontWeight(600).Grow(1)
			ui.Badge(c, fmt.Sprint(len(a.Turns)))
		})
		ui.Divider(c)

		a.OutlineListState.Key = func(i int) any {
			if i >= 0 && i < len(a.Turns) {
				return a.Turns[i].Key
			}
			return i
		}
		ui.List(c, &a.OutlineListState, len(a.Turns)).Grow(1).FillWidth().Label("对话目录").Rows(func(row ui.ListRow) {
			rc := row.Context
			turn := a.Turns[row.Index]
			bg := ui.Transparent
			if row.Hovered() {
				bg = t.SurfaceHover
			}
			box := ui.Column(rc).FillWidth().Background(bg).Padding(t.Space(1.75), t.Space(2.5)).Gap(t.Space(0.5)).
				BorderWidth(0, 0, 1, 0).BorderColor(t.Border)
			box.Children(func() {
				ui.Row(rc).FillWidth().Gap(t.Space(1)).AlignItems(ui.Center).Children(func() {
					ui.Textf(rc, "#%d", row.Index+1).FontSize(t.Rem(0.75)).TextColor(t.TextMuted)
					ui.Text(rc, turn.QuestionPreview()).FontSize(t.Rem(0.82)).FontWeight(500).
						Grow(1).Lines(1, 1).Ellipsis("…")
				})
				ui.Row(rc).FillWidth().Gap(t.Space(1.5)).Children(func() {
					if len(turn.Steps) > 0 {
						ui.Textf(rc, "%d 步", len(turn.Steps)).FontSize(t.Rem(0.74)).TextColor(t.TextMuted)
					}
					if turn.ErrorCount > 0 {
						ui.Textf(rc, "%d 错", turn.ErrorCount).FontSize(t.Rem(0.74)).TextColor(t.Danger)
					}
					if turn.DiffFiles > 0 {
						ui.Textf(rc, "+%d −%d", turn.DiffAdded, turn.DiffRemoved).FontSize(t.Rem(0.74)).TextColor(t.Success)
					}
				})
			})
			if box.RowClicked() {
				jumpTurnIdx = row.Index
			}
		})
	})

	if jumpTurnIdx >= 0 {
		for i, r := range a.ReaderRows {
			if r.TurnIndex == jumpTurnIdx && r.Kind != session.RowTurnDivider {
				a.ReaderListState.ScrollTo(i, ui.Start)
				break
			}
		}
	}
}

func (a *App) latestModel() string {
	for i := len(a.Messages) - 1; i >= 0; i-- {
		if a.Messages[i].Meta != nil && a.Messages[i].Meta.Model != "" {
			return a.Messages[i].Meta.Model
		}
	}
	return ""
}
