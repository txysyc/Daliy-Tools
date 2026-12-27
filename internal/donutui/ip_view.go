package donutui

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"dailytools/internal/donut"
	"dailytools/internal/kit"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) upsertSystemProxyNode(rawProxy string) (donut.Node, bool) {
	node, ok := donut.SystemProxyNode(rawProxy)
	if !ok {
		return donut.Node{}, false
	}
	cur := a.nodes.Peek()
	next := make([]donut.Node, 0, len(cur)+1)
	next = append(next, node)
	for _, n := range cur {
		if n.ID == donut.SystemProxyNodeID {
			continue
		}
		next = append(next, n)
	}
	a.nodes.Set(next)
	a.selected[donut.SystemProxyNodeID] = true
	a.selRev.Update(func(v int) int { return v + 1 })
	return node, true
}

func (a *App) refreshSystemProxy() {
	raw := donut.DetectSystemProxy()
	a.sysProxyAddr.Set(raw)
	a.proxyURL.Set(raw)
	if raw == "" {
		a.ipToolStatus.Set("未检测到已开启的系统代理（请先在代理软件中开启系统代理）")
		return
	}
	a.ipToolError.Set("")
	a.ipToolStatus.Set("已刷新系统代理：" + raw)
}

func (a *App) runSysProxyCheck() {
	if a.ipToolBusy.Peek() {
		return
	}
	raw := donut.DetectSystemProxy()
	a.sysProxyAddr.Set(raw)
	if raw == "" {
		a.ipToolError.Set("未检测到已开启的系统代理（请先在代理软件中开启系统代理）")
		return
	}
	node, ok := donut.SystemProxyNode(raw)
	if !ok {
		a.ipToolError.Set("系统代理地址格式无法识别：" + raw)
		return
	}
	a.proxyURL.Set(raw)
	a.ipToolError.Set("")
	a.ipToolBusy.Set(true)
	probeOpenAI := a.probeOpenAI.Peek()
	deepVerify := a.autoDeepVerify.Peek()
	if deepVerify {
		a.ipToolStatus.Set(fmt.Sprintf("正在通过系统代理 %s 检测出口 IP 并执行深度核验...", node.Address()))
	} else {
		a.ipToolStatus.Set(fmt.Sprintf("正在通过系统代理 %s 检测出口 IP（Cloudflare Trace + 本地 GeoIP）...", node.Address()))
	}
	timeout := 12 * time.Second
	if deepVerify {
		timeout = 20 * time.Second
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		res := donut.CheckNodeIP(ctx, "", node, probeOpenAI, deepVerify)
		a.post(func() {
			a.ipToolBusy.Set(false)
			if !res.OK {
				a.ipToolError.Set("系统代理检测失败：" + res.Error)
				a.ipToolStatus.Set("系统代理检测失败")
				return
			}
			resCopy := res
			a.ipToolLabel.Set("系统代理 · " + node.Address())
			a.ipToolResult.Set(&resCopy)
			a.pushIPHistory("系统代理", resCopy)
			a.ipToolStatus.Set(fmt.Sprintf("系统代理出口检测完成：%s · %s", node.Address(), res.ShortBadge()))
		})
	}()
}

func (a *App) runManualIPCheck() {
	if a.ipToolBusy.Peek() {
		return
	}
	raw := strings.TrimSpace(a.manualIPInput.Peek())
	if _, err := donut.ParsePublicIP(raw); err != nil {
		a.ipToolError.Set(err.Error())
		return
	}
	deep := a.autoDeepVerify.Peek()
	a.ipToolError.Set("")
	a.ipToolBusy.Set(true)
	if deep {
		a.ipToolStatus.Set(fmt.Sprintf("正在分析 %s（本地 GeoIP + PTR + 直连 RDAP/PeeringDB）...", raw))
	} else {
		a.ipToolStatus.Set(fmt.Sprintf("正在分析 %s（本地 GeoIP + 原生 DNS PTR）...", raw))
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 14*time.Second)
		defer cancel()
		res, err := donut.AnalyzeIPAddress(ctx, raw, deep)
		a.post(func() {
			a.ipToolBusy.Set(false)
			if err != nil {
				a.ipToolError.Set("查询失败：" + err.Error())
				a.ipToolStatus.Set("IP 查询失败")
				return
			}
			resCopy := res
			a.ipToolLabel.Set("手动查询")
			a.ipToolResult.Set(&resCopy)
			a.pushIPHistory("手动查询", resCopy)
			a.ipToolStatus.Set(fmt.Sprintf("查询完成：%s → %s(%d) · %s · 置信度:%s", res.IP, res.Grade, res.Score, res.TypeTag(), res.Confidence))
		})
	}()
}

func (a *App) deepVerifyCurrentIP() {
	if a.deepVerifying.Peek() || a.ipToolBusy.Peek() {
		return
	}
	cur := a.ipToolResult.Peek()
	if cur == nil || !cur.OK {
		return
	}
	prev := *cur
	label := a.ipToolLabel.Peek()
	a.deepVerifying.Set(true)
	a.ipToolError.Set("")
	a.ipToolStatus.Set(fmt.Sprintf("正在直连核验 %s 的 RDAP 与 PeeringDB...", prev.IP))

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		updated, err := donut.DeepVerifyIP(ctx, prev, "")
		a.post(func() {
			a.deepVerifying.Set(false)
			if err != nil {
				a.ipToolError.Set("深度核验失败：" + err.Error())
				return
			}
			updCopy := updated
			a.ipToolResult.Set(&updCopy)
			a.pushIPHistory(label, updCopy)
			a.ipToolStatus.Set(fmt.Sprintf("深度核验完成：%s → %s(%d) · %s · 置信度:%s", updated.IP, updated.Grade, updated.Score, updated.NativeStatus, updated.Confidence))
		})
	}()
}

func (a *App) exportSingleIPReport() {
	if a.dialogs.SaveFile == nil {
		return
	}
	curPtr := a.ipToolResult.Peek()
	if curPtr == nil || !curPtr.OK {
		return
	}
	cur := *curPtr
	payload := struct {
		GeneratedAt string              `json:"generated_at"`
		Label       string              `json:"label"`
		Result      donut.IPCheckResult `json:"result"`
	}{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Label:       a.ipToolLabel.Peek(),
		Result:      cur,
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		a.ipToolError.Set("生成报告失败：" + err.Error())
		return
	}
	defName := fmt.Sprintf("ip-report-%s.json", strings.ReplaceAll(cur.IP, ":", "_"))
	a.dialogs.SaveFile("导出单条 IP 检测报告", defName, "json", func(path string) {
		if path == "" {
			return
		}
		a.writeFileAsync(path, data, func(e string) {
			a.ipToolError.Set("导出报告失败：" + e)
		}, func() {
			a.ipToolStatus.Set("已导出 IP 报告到 " + path)
		})
	})
}

func (a *App) copySystemProxyForDonut(c *ui.Context) {
	raw := a.sysProxyAddr.Peek()
	if raw == "" {
		raw = donut.DetectSystemProxy()
		a.sysProxyAddr.Set(raw)
	}
	n, ok := donut.SystemProxyNode(raw)
	if !ok {
		a.ipToolError.Set("当前无可用的系统代理可复制")
		return
	}
	text := n.ShareLink
	if text == "" {
		text = n.Address()
	}
	a.copyText(c, "sys-proxy", text)
	a.ipToolError.Set("")
	a.ipToolStatus.Set("已复制系统代理链接：" + text)
}

func (a *App) addSystemProxyToList() {
	raw := a.sysProxyAddr.Peek()
	if raw == "" {
		raw = donut.DetectSystemProxy()
		a.sysProxyAddr.Set(raw)
	}
	node, ok := a.upsertSystemProxyNode(raw)
	if !ok {
		a.ipToolError.Set("当前无可用的系统代理可加入列表")
		return
	}
	if cur := a.ipToolResult.Peek(); cur != nil && cur.OK && strings.HasPrefix(a.ipToolLabel.Peek(), "系统代理") {
		a.ipResults[node.ID] = *cur
		a.ipRev.Update(func(v int) int { return v + 1 })
	}
	a.ipToolError.Set("")
	a.ipToolStatus.Set("已加入「订阅转换」列表：" + node.Name)
	a.statusMsg.Set("已添加系统代理节点：" + node.Name)
}

// IPView renders the system proxy exit & manual IP purity analyzer page.
func (a *App) IPView() {
	c := ui.Current()
	c.SetTheme(kit.Theme)
	size := c.Size()
	compact := func() bool {
		sz := size.Get()
		return sz.Width < 660 || sz.Height < 620
	}
	wideProxy := func() bool { return size.Get().Width >= 680 }

	ui.Column().Style(
		s.Width(s.Fill), s.Height(s.Fill), s.Background(kit.Bg),
		s.Dynamic(func() s.Attr {
			if compact() {
				return s.Padding(kit.CompactPadY, kit.CompactPadX)
			}
			return s.Padding(kit.PagePadY, kit.PagePadX)
		}),
	).Children(func() {
		ui.Column().Style(
			s.Width(s.Fill), s.MaxWidth(1040), s.Grow(1), s.MinHeight(0),
			s.Dynamic(func() s.Attr {
				if compact() {
					return s.Gap(kit.CompactGap)
				}
				return s.Gap(kit.SectionGap)
			}),
		).Children(func() {
			kit.PageHeader("IP 检测", func() { a.envBar(false, false) })
			a.geoipMissingBanner()

			// Unified workbench card: manual lookup, system proxy check, options & status.
			ui.Column().Style(s.Of(cardStyle, s.Padding(18, 20), s.Gap(14), s.NoShrink(true))).Children(func() {
				// 1. Manual IP lookup
				ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.TextInput(a.manualIPInput).
						Placeholder("输入公网 IPv4 / IPv6，如 38.92.26.69").
						OnSubmit(a.runManualIPCheck).
						Label("IP 地址").
						Style(s.Grow(1), s.MinWidth(0), s.Height(38))
					kit.ActionDyn(func() string {
						if a.ipToolBusy.Get() {
							return "检测中..."
						}
						return "查询"
					}, IPIcon, kit.Paper, kit.Accent, func() bool {
						return !a.ipToolBusy.Get() && !a.deepVerifying.Get()
					}, a.runManualIPCheck)
				})

				hairline()

				// 2. System proxy quick check
				proxyMeta := func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
						kit.Text("系统代理", 12.5, kit.Muted).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
						ui.Box().Style(s.Padding(3, 9), s.Radius(6), s.Background(kit.Bg), s.NoShrink(true)).Children(func() {
							kit.Text(func() string {
								if addr := a.sysProxyAddr.Get(); addr != "" {
									return addr
								}
								return "未检测到"
							}, 11.5, kit.Ink).Style(s.Font("Consolas"), s.NoWrap(true))
						})
						ghostBtn("刷新", kit.Muted, nil, a.refreshSystemProxy)
						ui.Show(func() bool { return a.sysProxyAddr.Get() != "" }, func() {
							ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
								if a.clip != nil {
									ghostBtn(func() string {
										if a.copiedKey.Get() == "sys-proxy" {
											return "已复制"
										}
										return "复制"
									}, kit.Muted, nil, func() { a.copySystemProxyForDonut(c) })
								}
								softBtn("+ 订阅列表", kit.Accent, kit.Pale, nil, a.addSystemProxyToList)
							})
						})
					})
				}
				detectBtn := func() {
					compactAction(func() string {
						if a.ipToolBusy.Get() {
							return "检测中..."
						}
						return "检测系统代理"
					}, IPIcon, kit.Paper, kit.Accent, func() bool {
						return !a.ipToolBusy.Get() && !a.deepVerifying.Get()
					}, a.runSysProxyCheck).Style(s.Height(34), s.Padding(0, 14))
				}

				ui.Dynamic(func() {
					if wideProxy() {
						ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
							proxyMeta()
							ui.Spacer()
							detectBtn()
						})
						return
					}
					ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
						proxyMeta()
						ui.Row().Style(s.Width(s.Fill)).Children(func() { detectBtn() })
					})
				})

				hairline()

				// 3. Probe options & status text
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(18), s.Align(s.Center), s.Wrap(true)).Children(func() {
						ui.Checkbox(a.autoDeepVerify, "深度核验（RDAP/PeeringDB）")
						ui.Checkbox(a.probeOpenAI, "OpenAI API 地区")
					})
					ui.Show(func() bool { return strings.TrimSpace(a.ipToolStatus.Get()) != "" }, func() {
						kit.Text(a.ipToolStatus, 12, kit.Muted).Style(s.Width(s.Fill))
					})
				})
			})

			errorBanner(a.ipToolError)

			ui.Show(func() bool { return len(a.ipHistory.Get()) > 0 }, func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.Overflow(s.ScrollX), s.NoShrink(true)).Children(func() {
					kit.Text("最近记录", 12, kit.Muted).Style(s.NoWrap(true))
					ui.Dynamic(func() {
						for _, item := range a.ipHistory.Get() {
							it := item
							label := fmt.Sprintf("%s · %d分", it.Result.IP, it.Result.Score)
							softBtn(label, kit.Ink, kit.Paper, nil, func() {
								resCopy := it.Result
								a.ipToolLabel.Set(it.Label)
								a.ipToolResult.Set(&resCopy)
								a.ipToolError.Set("")
							})
						}
					})
				})
			})

			// Report panel
			ui.Column().Style(
				s.Grow(1), s.Width(s.Fill), s.MinHeight(180),
				s.Radius(kit.CardRadius), s.Background(kit.Paper), s.BorderWidth(1), s.BorderColor(kit.Line), s.Overflow(s.Clip),
			).Children(func() {
				ui.Show(func() bool { return a.ipToolResult.Get() == nil }, func() {
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(10), s.Padding(24)).Children(func() {
						ui.Box().Style(s.Width(48), s.Height(48), s.Radius(999), s.Background(kit.Pale), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
							kit.Icon(IPIcon, 22, kit.Accent)
						})
						kit.Text("尚无检测报告", 15, kit.Ink).Style(s.FontWeight(s.Semibold))
						kit.Text("输入公网 IP 查询，或检测当前系统代理出口，查看多源评分与风险明细（满分 100，未知基准 52）。", 12.5, kit.Muted)
					})
				}, func() {
					ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.Padding(20, 24), s.Gap(16)).Children(func() {
						ui.Dynamic(func() {
							curPtr := a.ipToolResult.Get()
							if curPtr == nil {
								return
							}
							res := *curPtr
							fg, bg := scoreColors(res)
							label := a.ipToolLabel.Get()

							// Title bar inside report card
							ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
								kit.Text(fmt.Sprintf("%s · %d / 100", res.Grade, res.Score), 14, fg).Style(
									s.FontWeight(s.Bold), s.Background(bg), s.Padding(6, 12), s.Radius(8), s.NoWrap(true), s.NoShrink(true),
								)
								ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
									kit.Text(res.IP, 18, kit.Ink).Style(s.Font("Consolas"), s.FontWeight(s.Bold), s.NoWrap(true))
									meta := fmt.Sprintf("基准 %d · 类型:%s · 原生:%s · 置信度:%s(%d源)", res.BaseScore, res.TypeTag(), res.NativeStatus, res.Confidence, res.SourceCount)
									if label != "" {
										meta = label + " · " + meta
									}
									kit.Text(meta, 12, kit.Muted).Tooltip(meta).Style(s.NoWrap(true))
								})
								ghostBtn(func() string {
									if a.copiedKey.Get() == "ip-val" {
										return "已复制"
									}
									return "复制 IP"
								}, kit.Ink, func() bool { return a.clip != nil }, func() {
									a.copyText(c, "ip-val", res.IP)
								})
								softBtn(func() string {
									if a.deepVerifying.Get() {
										return "核验中..."
									}
									return "深度核验"
								}, kit.Accent, kit.Pale, func() bool {
									return !a.deepVerifying.Get() && !a.ipToolBusy.Get()
								}, a.deepVerifyCurrentIP)
								if a.dialogs.SaveFile != nil {
									ghostBtn("导出 JSON", kit.Muted, nil, a.exportSingleIPReport)
								}
							})

							// Structured 3-column fact grid
							location := strings.TrimSpace(res.Country + " " + res.City)
							if location == "" {
								location = "未知"
							}
							if res.Code != "" {
								location += " (" + res.Code + ")"
							}
							asnText := strings.TrimSpace(res.ASN + " " + res.ISP)
							if asnText == "" {
								asnText = "未知"
							}
							tzText := res.Timezone
							if tzText == "" {
								tzText = "—"
							}
							if res.LatencyMs > 0 {
								tzText += fmt.Sprintf(" · %dms", res.LatencyMs)
							}
							ui.Row().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
								factTile("地区", location)
								factTile("ASN / 运营商", asnText)
								factTile("时区 / 延迟", tzText)
							})

							// Scenario suitability row
							oai := res.OpenAIStatus
							if oai == "" {
								oai = "未探测"
							}
							ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
								adviceTile("ChatGPT", res.Advice.ChatGPT)
								adviceTile("日常浏览", res.Advice.Browsing)
								adviceTile("高风控场景", res.Advice.HighRisk)
								adviceTile("OpenAI API", oai)
							})

							if res.SourcesBrief != "" {
								kit.Text("交叉核验："+res.SourcesBrief, 12, kit.Muted)
							}

							ui.Column().Style(s.Width(s.Fill), s.Padding(14, 16), s.Radius(10), s.Background(kit.Bg), s.Gap(8)).Children(func() {
								kit.Text("评分明细", 13.5, kit.Ink).Style(s.FontWeight(s.Bold))
								renderScoreReasons(res)
							})
						})
					})
				})
			})
		})
	})
}

func factTile(label, value string) {
	ui.Column().Style(
		s.Grow(1), s.MinWidth(0), s.Padding(12, 14),
		s.Radius(9), s.Background(kit.Bg), s.Gap(4),
	).Children(func() {
		kit.Text(label, 11.5, kit.Muted).Style(s.NoWrap(true))
		kit.Text(value, 13.5, kit.Ink).Tooltip(value).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
	})
}

func adviceTile(label, value string) {
	if value == "" {
		value = "—"
	}
	fg := kit.Ink
	switch {
	case strings.Contains(value, "推荐") && !strings.Contains(value, "不推荐"):
		fg = kit.Green
	case strings.Contains(value, "不推荐"):
		fg = kit.Danger
	case strings.Contains(value, "可试"):
		fg = amber
	}
	ui.Column().Style(
		s.Grow(1), s.MinWidth(0), s.Padding(10, 12),
		s.Radius(9), s.Background(kit.Bg), s.Gap(3),
	).Children(func() {
		kit.Text(label, 11.5, kit.Muted).Style(s.NoWrap(true))
		kit.Text(value, 12.5, fg).Tooltip(value).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
	})
}
