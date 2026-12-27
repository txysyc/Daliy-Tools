package codexui

import (
	"fmt"

	"dailytools/internal/codexws"
	"dailytools/internal/kit"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) View() {
	c := ui.Current()
	c.SetTheme(kit.Theme)
	if !a.initialized {
		a.initialized = true
		c.After(0, a.startScan)
	}
	size := c.Size()

	compact := func() bool {
		sz := size.Get()
		return sz.Width < 660 || sz.Height < 620
	}
	inlineFilters := func() bool { return size.Get().Width >= 680 }
	sideBySide := func() bool { return size.Get().Width >= 660 }

	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(kit.Bg),
		s.Dynamic(func() s.Attr {
			if compact() {
				return s.Of(s.Padding(kit.CompactPadY, kit.CompactPadX), s.Gap(kit.CompactGap))
			}
			return s.Of(s.Padding(kit.PagePadY, kit.PagePadX), s.Gap(kit.SectionGap))
		}),
	).Children(func() {
		a.header()
		a.coverageBar()
		a.stats()
		ui.Show(func() bool { return a.scanErr.Get() != "" }, func() {
			ui.Row().Style(s.Width(s.Fill), s.Padding(9, 12), s.Radius(9), s.Background(redBg), s.Gap(8), s.Align(s.Center)).Children(func() {
				kit.Icon(alert, 16, kit.Danger)
				kit.Text(a.scanErr, 13, kit.Danger).Style(s.Grow(1), s.MinWidth(0))
			})
		})
		a.filters(inlineFilters)
		a.workspace(sideBySide)
	})
}

func (a *App) header() {
	ui.Column().Style(s.Width(s.Fill), s.Gap(10), s.NoShrink(true)).Children(func() {
		kit.PageHeader("Codex 协议分析", func() {
			kit.StatusPill("只读分析", shield, kit.Green, greenBg)
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			dirText := func() string {
				if d := a.dir.Get(); d != "" {
					return d
				}
				return "未设置目录"
			}
			metaText := func() string {
				if !a.hasReport.Get() || a.scanning.Get() {
					return ""
				}
				rep := a.report.Get()
				meta := fmt.Sprintf("%s · %dms", rep.LogFile, rep.Duration.Milliseconds())
				if rep.ImmutableFallback {
					meta += " · 快照"
				}
				return meta
			}
			ui.Row().Style(
				s.Grow(1), s.MinWidth(0), s.Height(36), s.Padding(0, 12),
				s.Radius(9), s.Background(kit.Paper), s.BorderWidth(1), s.BorderColor(kit.Line),
				s.Gap(8), s.Align(s.Center),
			).Children(func() {
				kit.Icon(folder, 16, kit.Muted)
				kit.Text(dirText, 13, kit.Ink).Tooltip(dirText).Style(s.NoWrap(true), s.Grow(1), s.MinWidth(0))
				ui.Show(func() bool { return metaText() != "" }, func() {
					kit.Text(metaText, 12, kit.Muted).Style(s.NoWrap(true))
				})
			})
			if a.picker != nil {
				kit.ActionDyn("选择目录", folder, kit.Ink, kit.Paper, func() bool { return !a.scanning.Get() }, a.chooseDir)
			}
			scanLabel := func() string {
				if a.scanning.Get() {
					return "扫描中…"
				}
				return "重新扫描"
			}
			kit.ActionDyn(scanLabel, refresh, kit.Paper, kit.Accent, func() bool { return !a.scanning.Get() }, a.startScan)
		})
	})
}

func (a *App) coverageBar() {
	ui.Show(a.hasReport, func() {
		infoText := func() string {
			rep := a.report.Get()
			showInt := a.showInternal.Get()
			var info string
			if !rep.LogMinAt.IsZero() && !rep.LogMaxAt.IsZero() {
				info = fmt.Sprintf("日志范围 %s → %s", fmtTime(rep.LogMinAt), fmtTime(rep.LogMaxAt))
			} else {
				info = "日志时间范围未知"
			}
			_, _, _, _, unknown, expired, noProto := a.poolStats(rep, showInt)
			if unknown > 0 {
				info += fmt.Sprintf(" · 过期 %d / 无日志 %d", expired, noProto)
			}
			return info
		}
		intCount := func() int { return a.internalCount(a.report.Get()) }
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Gap(5), s.Grow(1), s.MinWidth(0), s.Align(s.Center)).Children(func() {
				kit.Icon(clockIc, 14, kit.Muted)
				kit.Text(infoText, 12, kit.Muted).Tooltip(infoText).Style(s.NoWrap(true), s.Grow(1), s.MinWidth(0))
			})
			ui.Show(func() bool { return intCount() > 0 }, func() {
				label := func() string { return fmt.Sprintf("含内部线程 (%d)", intCount()) }
				fg := func() s.Color {
					if a.showInternal.Get() {
						return kit.Accent
					}
					return kit.Muted
				}
				ui.ButtonBase().Label(label).Style(
					s.Height(26),
					s.Padding(0, 9),
					s.Radius(7),
					s.Gap(5),
					s.BorderWidth(1),
					s.BorderColor(kit.Line),
					s.Align(s.Center),
					s.Background(kit.Paper),
					s.When(a.showInternal, s.Background(kit.Pale)),
					s.NoShrink(true),
				).OnClick(func() {
					a.showInternal.Set(!a.showInternal.Peek())
					a.ensureSelection()
				}).Children(func() {
					ui.Icon(users).Style(s.FontSize(13), s.TextColor(fg))
					ui.Text(label).Style(s.FontSize(12), s.TextColor(fg), s.FontWeight(s.Semibold), s.NoWrap(true))
				})
			})
		})
	})
}

func (a *App) stats() {
	wsVal := func() string {
		if !a.hasReport.Get() {
			return "—"
		}
		ws, _, _, _, _, _, _ := a.poolStats(a.report.Get(), a.showInternal.Get())
		return fmt.Sprint(ws)
	}
	wsPct := func() string {
		if !a.hasReport.Get() {
			return "—"
		}
		ws, http, mixed, failed, _, _, _ := a.poolStats(a.report.Get(), a.showInternal.Get())
		detected := ws + http + mixed + failed
		if detected == 0 {
			return "—"
		}
		return fmt.Sprintf("占比 %d%%", ws*100/detected)
	}
	httpVal := func() string {
		if !a.hasReport.Get() {
			return "—"
		}
		_, http, _, _, _, _, _ := a.poolStats(a.report.Get(), a.showInternal.Get())
		return fmt.Sprint(http)
	}
	mixedVal := func() string {
		if !a.hasReport.Get() {
			return "—"
		}
		_, _, mixed, _, _, _, _ := a.poolStats(a.report.Get(), a.showInternal.Get())
		return fmt.Sprint(mixed)
	}
	globalVal := func() string {
		if !a.hasReport.Get() {
			return "—"
		}
		rep := a.report.Get()
		return fmt.Sprintf("%d / %d", rep.GlobalWSConnectOK, rep.GlobalWSConnectFail)
	}
	subOrWait := func(text string) func() string {
		return func() string {
			if !a.hasReport.Get() {
				return "等待扫描"
			}
			return text
		}
	}

	ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		metricCard("WebSocket", wsVal, wsPct, kit.Green, bolt)
		metricCard("HTTP/SSE", httpVal, subOrWait("responses_http"), kit.Accent, globe)
		metricCard("混合 / 回退", mixedVal, subOrWait("WS + HTTP"), amber, alert)
		metricCard("WS 握手", globalVal, subOrWait("成功 / 失败"), kit.Ink, shield)
	})
}

func metricCard(label string, value, sub func() string, fg s.Color, sym *ui.SVG) {
	ui.Column().Style(
		s.Grow(1), s.MinWidth(0), s.Padding(12, 14),
		s.Radius(11), s.Background(kit.Paper),
		s.BorderWidth(1), s.BorderColor(kit.Line), s.Gap(3),
	).Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
			kit.Icon(sym, 14, fg)
			kit.Text(label, 12, kit.Muted).Style(s.NoWrap(true), s.Grow(1), s.MinWidth(0))
		})
		kit.Text(value, 22, fg).Style(s.FontWeight(s.Bold), s.NoWrap(true))
		kit.Text(sub, 11, kit.Muted).Style(s.NoWrap(true))
	})
}

func (a *App) filters(inline func() bool) {
	tabs := []struct {
		kind  filterKind
		label string
	}{
		{filterDetected, "已判定"},
		{filterWS, "WS"},
		{filterHTTP, "HTTP"},
		{filterMixed, "混合"},
		{filterFailed, "异常"},
		{filterUnknown, "无记录"},
	}
	tabsRow := func() {
		ui.Row().Style(
			s.Gap(2), s.Padding(3), s.Radius(9),
			s.Background(kit.Paper), s.BorderWidth(1), s.BorderColor(kit.Line),
			s.Align(s.Center), s.NoShrink(true),
		).Children(func() {
			for _, tab := range tabs {
				t := tab
				active := func() bool { return a.filter.Get() == t.kind }
				fg := func() s.Color {
					if active() {
						return kit.Accent
					}
					return kit.Muted
				}
				ui.ButtonBase().Label(t.label).Style(
					s.Height(26), s.Padding(0, 9), s.Radius(6), s.Gap(4), s.Align(s.Center),
					s.Hover(s.Background(kit.Bg)),
					s.When(active, s.Background(kit.Pale)),
					s.NoShrink(true),
				).OnClick(func() {
					a.filter.Set(t.kind)
					a.ensureSelection()
				}).Children(func() {
					ui.Text(t.label).Style(s.FontSize(12.5), s.TextColor(fg), s.FontWeight(s.Semibold), s.NoWrap(true))
					ui.Show(a.hasReport, func() {
						ui.Text(func() string {
							return fmt.Sprint(a.countFor(a.report.Get(), a.showInternal.Get(), t.kind))
						}).Style(s.FontSize(11.5), s.TextColor(fg), s.NoWrap(true))
					})
				})
			}
		})
	}

	ui.Dynamic(func() {
		if inline() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				tabsRow()
				ui.Spacer()
				ui.SearchField(a.query).
					Label("搜索对话").
					Placeholder("搜索标题 / 模型 / ID").
					OnChange(a.ensureSelection).
					Style(s.Width(200), s.Height(34))
			})
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			tabsRow()
			ui.SearchField(a.query).
				Label("搜索对话").
				Placeholder("搜索标题 / 模型 / ID").
				OnChange(a.ensureSelection).
				Style(s.Width(s.Fill), s.Height(34))
		})
	})
}

func (a *App) workspace(sideBySide func() bool) {
	filtered := ui.NewMemoFunc(func() []codexws.ThreadReport {
		if !a.hasReport.Get() {
			return nil
		}
		return a.filteredWith(a.report.Get(), a.filter.Get(), a.showInternal.Get(), a.query.Get())
	}, nil)

	ui.Show(func() bool { return !a.hasReport.Get() }, func() {
		msg := func() string {
			if a.scanning.Get() {
				return "正在读取本地 Codex 日志…"
			}
			return "尚未加载日志，点击「重新扫描」开始分析"
		}
		ui.Column().Style(
			s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center),
			s.Radius(12), s.Background(kit.Paper), s.BorderWidth(1), s.BorderColor(kit.Line), s.Gap(8),
		).Children(func() {
			kit.Icon(Icon, 30, kit.Muted)
			kit.Text(msg, 14, kit.Ink).Style(s.FontWeight(s.Semibold))
			kit.Text("仅只读解析 logs_2.sqlite 与 state_5.sqlite 的协议字段，不会读取认证密钥或对话正文。", 12, kit.Muted)
		})
	}, func() {
		ui.Show(func() bool { return len(filtered.Get()) == 0 }, func() {
			ui.Column().Style(
				s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center),
				s.Radius(12), s.Background(kit.Paper), s.BorderWidth(1), s.BorderColor(kit.Line), s.Gap(8),
			).Children(func() {
				kit.Icon(Icon, 28, kit.Muted)
				kit.Text("当前筛选下没有匹配的对话", 14, kit.Ink).Style(s.FontWeight(s.Semibold))
				kit.Text("可切换上方协议标签或清空搜索条件。", 12, kit.Muted)
			})
		}, func() {
			selected := func() (codexws.ThreadReport, bool) {
				list := filtered.Get()
				curID := a.selectedID.Get()
				for _, t := range list {
					if t.ID == curID {
						return t, true
					}
				}
				if len(list) > 0 {
					return list[0], true
				}
				return codexws.ThreadReport{}, false
			}
			ui.Dynamic(func() {
				if sideBySide() {
					ui.Row().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Gap(12), s.Align(s.Stretch)).Children(func() {
						a.threadList(filtered, 288, true)
						a.detail(selected)
					})
					return
				}
				ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Gap(10)).Children(func() {
					a.threadList(filtered, 0, false)
					a.detail(selected)
				})
			})
		})
	})
}

func (a *App) threadList(filtered *ui.Memo[[]codexws.ThreadReport], width float32, grow bool) {
	attrs := []s.Attr{
		s.Radius(12), s.Background(kit.Paper), s.BorderWidth(1), s.BorderColor(kit.Line), s.MinHeight(0), s.Overflow(s.Clip),
	}
	if width > 0 {
		attrs = append(attrs, s.Width(width), s.Height(s.Fill), s.NoShrink(true))
	} else {
		attrs = append(attrs, s.Height(150), s.Width(s.Fill), s.NoShrink(true))
	}
	_ = grow

	ui.Column().Style(attrs...).Children(func() {
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.Padding(8), s.Gap(4)).Children(func() {
			ui.For(filtered, func(t codexws.ThreadReport) string { return t.ID }, func(item codexws.ThreadReport) {
				fg, bg := protoColors(item.Protocol)
				active := func() bool { return a.selectedID.Get() == item.ID }
				rep := a.report.Peek()
				meta := valueOrDash(item.Model)
				if isInternalWith(rep, item) {
					meta = threadRoleLabel(rep, item) + " · " + meta
				}
				if item.WSTurns > 0 || item.HTTPTurns > 0 {
					meta += fmt.Sprintf(" · WS %d / HTTP %d 轮", item.WSTurns, item.HTTPTurns)
				}
				ui.ButtonBase().Label(item.DisplayTitle()).Style(
					s.Width(s.Fill), s.Padding(9, 10), s.Radius(9),
					s.Hover(s.Background(kit.Bg)),
					s.When(active, s.Background(kit.Pale)),
				).OnClick(func() {
					a.selectedID.Set(item.ID)
				}).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
							kit.Text(item.ShortStatusLabel(), 11, fg).Style(
								s.FontWeight(s.Bold), s.Background(bg), s.Padding(2, 6), s.Radius(5), s.NoWrap(true), s.NoShrink(true),
							)
							kit.Text(item.DisplayTitle(), 13, kit.Ink).Tooltip(item.DisplayTitle()).Style(
								s.FontWeight(s.Semibold), s.NoWrap(true), s.Grow(1), s.MinWidth(0),
							)
						})
						ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
							kit.Text(meta, 11, kit.Muted).Style(s.NoWrap(true), s.Grow(1), s.MinWidth(0))
							kit.Text(fmtTime(item.LastTime()), 11, kit.Muted).Style(s.NoWrap(true), s.NoShrink(true))
						})
					})
				})
			})
		})
	})
}

func (a *App) detail(selected func() (codexws.ThreadReport, bool)) {
	c := ui.Current()
	ui.Column().Style(
		s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Height(s.Fill),
		s.Radius(12), s.Background(kit.Paper), s.BorderWidth(1), s.BorderColor(kit.Line), s.Overflow(s.Clip),
	).Children(func() {
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.Padding(16, 18), s.Gap(12)).Children(func() {
			ui.Dynamic(func() {
				t, ok := selected()
				if !ok {
					return
				}
				rep := a.report.Peek()
				fg, bg := protoColors(t.Protocol)

				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
						kit.Text(t.StatusLabel(), 12, fg).Style(s.FontWeight(s.Bold), s.Background(bg), s.Padding(3, 9), s.Radius(6), s.NoWrap(true))
						if isInternalWith(rep, t) {
							kit.Text(threadRoleLabel(rep, t), 11, kit.Muted).Style(s.Background(grayBg), s.Padding(2, 7), s.Radius(5), s.NoWrap(true))
						}
						if t.Archived {
							kit.Text("已归档", 11, kit.Muted).Style(s.Background(grayBg), s.Padding(2, 7), s.Radius(5), s.NoWrap(true))
						}
						ui.Spacer()
						copyLabel := func() string {
							if a.copiedKey.Get() == "summary" {
								return "已复制"
							}
							return "复制诊断摘要"
						}
						copyIconFn := func() *ui.SVG {
							if a.copiedKey.Get() == "summary" {
								return check
							}
							return copyIc
						}
						ui.ButtonBase().Label(copyLabel).Disabled(a.clip == nil).Style(
							s.Radius(9), s.Padding(0, 14), s.Height(36), s.Align(s.Center), s.Justify(s.Center),
							s.Gap(7), s.Background(kit.Pale), s.Hover(s.Background(kit.PaleHover)), s.NoShrink(true),
						).OnClick(func() {
							a.copyText(c, "summary", a.summaryText(rep, t))
						}).Children(func() {
							ui.Icon(copyIconFn).Style(s.FontSize(16), s.TextColor(kit.Accent))
							kit.Text(copyLabel, 13.5, kit.Accent).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
						})
					})
					kit.Text(t.DisplayTitle(), 17, kit.Ink).Style(s.FontWeight(s.Bold))
					meta := fmt.Sprintf("模型：%s    ·    提供商：%s    ·    目录：%s", valueOrDash(t.Model), valueOrDash(t.Provider), shortCWD(t.CWD))
					kit.Text(meta, 12, kit.Muted).Tooltip(t.CWD)
				})

				ui.Row().Style(s.Width(s.Fill), s.Padding(8, 10), s.Radius(8), s.Background(kit.Bg), s.Gap(8), s.Align(s.Center)).Children(func() {
					kit.Text("ID", 12, kit.Muted).Style(s.FontWeight(s.Semibold))
					kit.Text(t.ID, 12, kit.Ink).Tooltip(t.ID).Style(s.Font("Consolas"), s.NoWrap(true), s.Grow(1), s.MinWidth(0))
					idLabel := func() string {
						if a.copiedKey.Get() == "id" {
							return "已复制"
						}
						return "复制 ID"
					}
					idIconFn := func() *ui.SVG {
						if a.copiedKey.Get() == "id" {
							return check
						}
						return copyIc
					}
					ui.ButtonBase().Label(idLabel).Tooltip(idLabel).Style(
						s.Width(32), s.Height(32), s.Align(s.Center), s.Justify(s.Center),
						s.Radius(7), s.Hover(s.Background(kit.Pale)), s.NoShrink(true),
					).OnClick(func() {
						a.copyText(c, "id", t.ID)
					}).Children(func() {
						ui.Icon(idIconFn).Style(s.FontSize(17), s.TextColor(kit.Accent))
					})
				})

				ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					detailCell("WS 轮次", fmt.Sprint(t.WSTurns), kit.Green)
					detailCell("HTTP 轮次", fmt.Sprint(t.HTTPTurns), kit.Accent)
					detailCell("WS 握手 101", fmt.Sprint(t.WSConnectOK), kit.Ink)
					failTotal := t.WSConnectFail + t.WSPrewarmFail
					failColor := kit.Muted
					if failTotal > 0 {
						failColor = kit.Danger
					}
					detailCell("WS 异常", fmt.Sprint(failTotal), failColor)
				})

				timeLine := fmt.Sprintf("协议日志时间：%s  →  %s", fmtFullTime(t.FirstLogAt), fmtFullTime(t.LastLogAt))
				if !t.FirstLogAt.IsZero() && !t.LastLogAt.IsZero() {
					timeLine = fmt.Sprintf("协议日志：%s  →  %s", t.FirstLogAt.Format("01-02 15:04:05"), t.LastLogAt.Format("01-02 15:04:05"))
				}
				kit.Text(timeLine, 12, kit.Muted).Style(s.NoWrap(true))

				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						kit.Text("协议证据", 14, kit.Ink).Style(s.FontWeight(s.Bold))
						kit.Text(fmt.Sprintf("最近 %d 条（已脱敏）", len(t.Evidence)), 12, kit.Muted)
					})
					if len(t.Evidence) == 0 {
						emptyMsg := "该对话在当前日志库中未记录 responses_websocket 或 responses_http 请求。"
						if t.Protocol == codexws.ProtoUnknown && t.LogExpired {
							if !rep.LogMinAt.IsZero() {
								emptyMsg = fmt.Sprintf("该对话最后更新早于当前 %s 最早时间（%s），相关协议日志已被滚动清理，无法回溯当时的传输协议。", rep.LogFile, fmtTime(rep.LogMinAt))
							} else {
								emptyMsg = "该对话最后更新早于当前日志保留窗口，相关协议日志已过期。"
							}
						}
						kit.Text(emptyMsg, 13, kit.Muted).Style(s.Width(s.Fill), s.Padding(10), s.Background(kit.Bg), s.Radius(8))
					} else {
						for _, ev := range t.Evidence {
							evColor := kit.Muted
							switch ev.Kind {
							case "ws_ok", "ws_req":
								evColor = kit.Green
							case "http_req", "sse_resp":
								evColor = kit.Accent
							case "ws_fail", "ws_prewarm_fail":
								evColor = kit.Danger
							}
							ui.Row().Style(s.Width(s.Fill), s.Padding(8, 10), s.Radius(8), s.Background(kit.Bg), s.Gap(10), s.Align(s.Center)).Children(func() {
								kit.Text(fmtTime(ev.Time), 11, kit.Muted).Style(s.Font("Consolas"), s.NoWrap(true), s.NoShrink(true))
								ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
									kit.Text(ev.Summary, 13, evColor).Style(s.FontWeight(s.Semibold))
									sub := ev.Level
									if ev.Model != "" {
										sub += " · " + ev.Model
									}
									if ev.TurnID != "" {
										short := ev.TurnID
										if len(short) > 12 {
											short = short[:12] + "…"
										}
										sub += " · turn " + short
									}
									kit.Text(sub, 11, kit.Muted).Style(s.NoWrap(true))
								})
							})
						}
					}
				})
			})
		})
	})
}

func detailCell(label, val string, fg s.Color) {
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Padding(9, 10), s.Radius(8), s.Background(kit.Bg), s.Gap(2)).Children(func() {
		kit.Text(label, 11, kit.Muted).Style(s.NoWrap(true))
		kit.Text(val, 18, fg).Style(s.FontWeight(s.Bold), s.NoWrap(true))
	})
}
