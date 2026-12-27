package donutui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"dailytools/internal/donut"
	"dailytools/internal/kit"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) filteredNodes() []donut.Node {
	all := a.nodes.Get()
	q := strings.ToLower(strings.TrimSpace(a.query.Get()))
	mode := a.filterMode.Get()
	if mode == filterOK || mode == filterNonHost || mode == filterHigh || q != "" {
		_ = a.ipRev.Get()
	}
	if len(all) == 0 {
		return nil
	}
	out := make([]donut.Node, 0, len(all))
	for _, n := range all {
		res, hasIP := a.ipResults[n.ID]
		switch mode {
		case filterLink:
			if !n.LinkImport {
				continue
			}
		case filterSS:
			if n.Protocol != "ss" {
				continue
			}
		case filterOK:
			if !hasIP || !res.OK {
				continue
			}
		case filterNonHost:
			if !hasIP || !res.IsNonHosting() {
				continue
			}
		case filterHigh:
			if !hasIP || !res.IsHighScore() {
				continue
			}
		case filterUnsup:
			if n.DonutReady && n.Note == "" {
				continue
			}
		}
		if q != "" {
			hay := n.Name + " " + n.Protocol + " " + n.Host + " " + n.Note
			if hasIP {
				hay += " " + res.IP + " " + res.Country + " " + res.Code + " " + res.City + " " + res.ISP + " " + res.ASN + " " + res.TypeTag()
			}
			if !strings.Contains(strings.ToLower(hay), q) {
				continue
			}
		}
		out = append(out, n)
	}
	return out
}

func (a *App) applyParsed(nodes []donut.Node, format string) {
	a.errorMsg.Set("")
	a.formatLabel.Set(format)
	a.selected = make(map[string]bool, len(nodes))
	a.ipResults = make(map[string]donut.IPCheckResult)
	a.ipRev.Update(func(v int) int { return v + 1 })
	a.inspectID.Set("")
	readyCount, linkCount, ssCount, unsupCount := 0, 0, 0, 0
	for _, n := range nodes {
		if n.DonutReady {
			a.selected[n.ID] = true
			readyCount++
		}
		if n.LinkImport {
			linkCount++
		}
		if n.Protocol == "ss" {
			ssCount++
		}
		if !n.DonutReady {
			unsupCount++
		}
	}
	a.nodes.Set(nodes)
	if len(nodes) > 0 {
		a.inputExpanded.Set(false)
	}
	a.selRev.Update(func(v int) int { return v + 1 })
	msg := fmt.Sprintf("识别为「%s」：共 %d 个节点（可复制链接 %d，Shadowsocks %d", format, len(nodes), linkCount, ssCount)
	if unsupCount > 0 {
		msg += fmt.Sprintf("，不支持 %d", unsupCount)
	}
	msg += "）"
	if readyCount > 0 && linkCount == 0 && ssCount > 0 {
		msg += "，请点击「导出 Donut JSON」"
	}
	a.statusMsg.Set(msg)
}

func (a *App) parseRaw() {
	nodes, format, err := donut.ParseInput(a.rawInput.Peek())
	if err != nil {
		a.errorMsg.Set(err.Error())
		return
	}
	a.applyParsed(nodes, format)
}

func (a *App) fetchAndParse() {
	if a.loading.Peek() {
		return
	}
	rawURL := strings.TrimSpace(a.subURL.Peek())
	proxyURL := strings.TrimSpace(a.proxyURL.Peek())
	asClash := a.asClash.Peek()
	if rawURL == "" {
		a.errorMsg.Set("请输入订阅链接")
		return
	}
	a.errorMsg.Set("")
	a.loading.Set(true)
	a.statusMsg.Set("正在本地拉取订阅...")

	go func() {
		content, err := donut.FetchSubscription(rawURL, proxyURL, asClash)
		if err != nil {
			a.post(func() {
				a.loading.Set(false)
				a.errorMsg.Set(err.Error())
				a.statusMsg.Set("拉取订阅失败")
			})
			return
		}
		nodes, format, parseErr := donut.ParseInput(content)
		a.post(func() {
			a.loading.Set(false)
			if parseErr != nil {
				a.rawInput.Set(content)
				a.inputExpanded.Set(true)
				a.errorMsg.Set(parseErr.Error())
				a.statusMsg.Set("已将返回内容填入「粘贴 / 文件」以便检查")
				return
			}
			a.applyParsed(nodes, format)
		})
	}()
}

func (a *App) openLocalFile() {
	if a.dialogs.OpenFile == nil {
		return
	}
	a.dialogs.OpenFile("选择订阅文件或 Clash 配置", []string{"yaml", "yml", "txt", "conf", "sub"}, func(path string) {
		path = strings.TrimSpace(path)
		if path == "" {
			return
		}
		go func() {
			data, err := os.ReadFile(path)
			a.post(func() {
				if err != nil {
					a.errorMsg.Set("读取文件失败：" + err.Error())
					return
				}
				a.rawInput.Set(string(data))
				a.inputTab.Set(0)
				a.parseRaw()
			})
		}()
	})
}

func (a *App) selectedNodes() []donut.Node {
	var out []donut.Node
	for _, n := range a.nodes.Peek() {
		if a.selected[n.ID] {
			out = append(out, n)
		}
	}
	return out
}

func (a *App) copySelectedLinks(c *ui.Context) {
	sel := a.selectedNodes()
	text, count := donut.ExportShareLinks(sel)
	if count == 0 {
		a.errorMsg.Set("选中的节点中没有可直接粘贴到 Donut 的分享链接（Shadowsocks 请用「导出 Donut JSON」）")
		return
	}
	a.errorMsg.Set("")
	a.copyText(c, "copy-links", text)
	skipped := len(sel) - count
	msg := fmt.Sprintf("已复制 %d 条分享链接，去 Donut「网络 → 代理 → 导入」直接粘贴即可", count)
	if skipped > 0 {
		msg += fmt.Sprintf("（跳过 %d 个不可直接粘贴的节点）", skipped)
	}
	a.statusMsg.Set(msg)
}

func (a *App) exportTXT() {
	if a.dialogs.SaveFile == nil {
		return
	}
	sel := a.selectedNodes()
	text, count := donut.ExportShareLinks(sel)
	if count == 0 {
		a.errorMsg.Set("选中的节点中没有可导出的分享链接")
		return
	}
	a.dialogs.SaveFile("导出 Donut 分享链接 TXT", "donut-proxies.txt", "txt", func(path string) {
		if path == "" {
			return
		}
		a.writeFileAsync(path, []byte(text+"\n"), func(e string) {
			a.errorMsg.Set("导出 TXT 失败：" + e)
		}, func() {
			a.errorMsg.Set("")
			a.statusMsg.Set(fmt.Sprintf("已导出 %d 条分享链接到 %s", count, path))
		})
	})
}

func (a *App) exportDonutJSON() {
	if a.dialogs.SaveFile == nil {
		return
	}
	sel := a.selectedNodes()
	data, count, err := donut.ExportDonutJSON(sel)
	if err != nil {
		a.errorMsg.Set(err.Error())
		return
	}
	a.dialogs.SaveFile("导出 Donut JSON（保留节点名称并支持 Shadowsocks）", "donut-proxies.json", "json", func(path string) {
		if path == "" {
			return
		}
		a.writeFileAsync(path, data, func(e string) {
			a.errorMsg.Set("导出 JSON 失败：" + e)
		}, func() {
			a.errorMsg.Set("")
			a.statusMsg.Set(fmt.Sprintf("已导出 %d 个节点到 %s", count, path))
		})
	})
}

func (a *App) pinSelectedCerts() {
	if a.pinning.Peek() {
		return
	}
	sel := a.selectedNodes()
	if len(sel) == 0 {
		a.errorMsg.Set("请先勾选需要探测证书指纹的节点")
		return
	}
	targetIDs := make(map[string]bool, len(sel))
	for _, n := range sel {
		targetIDs[n.ID] = true
	}
	all := a.nodes.Peek()
	snapshot := make([]donut.Node, len(all))
	copy(snapshot, all)

	a.errorMsg.Set("")
	a.pinning.Set(true)
	a.pinProgress.Set("探测中...")
	a.statusMsg.Set(fmt.Sprintf("正在探测选中 %d 个节点的 TLS 证书指纹...", len(targetIDs)))

	go func() {
		updated, sum := donut.PinSelectedCerts(context.Background(), snapshot, targetIDs, func(done, total int) {
			a.post(func() {
				a.pinProgress.Set(fmt.Sprintf("探测中 %d/%d", done, total))
			})
		})
		a.post(func() {
			a.pinning.Set(false)
			a.pinProgress.Set("")
			a.nodes.Set(updated)
			a.statusMsg.Set(fmt.Sprintf("证书探测完成：补全自签指纹 %d 个，有效证书 %d 个，已有指纹 %d 个，跳过 %d 个，失败 %d 个",
				sum.Pinned, sum.Valid, sum.Already, sum.Skipped, sum.Failed))
		})
	}()
}

func (a *App) checkSelectedIPs() {
	if a.checkingIP.Peek() {
		if a.checkCancel != nil {
			a.checkCancel()
		}
		a.statusMsg.Set("正在停止检测...")
		return
	}
	if a.pinning.Peek() {
		return
	}
	sel := a.selectedNodes()
	if len(sel) == 0 {
		a.errorMsg.Set("请先勾选需要检测 IP 的节点")
		return
	}
	xrayPath := a.xrayPath.Peek()
	needXray := false
	for _, n := range sel {
		if n.DonutReady && n.NeedsXray() {
			needXray = true
			break
		}
	}
	if needXray && (xrayPath == "" || !donut.FileExists(xrayPath)) {
		a.errorMsg.Set("未检测到 xray.exe，可点击右上角「下载 Xray」自动安装，或点击「选择 xray.exe」手动指定")
		return
	}
	probeOpenAI := a.probeOpenAI.Peek()
	deepVerify := a.autoDeepVerify.Peek()
	ctx, cancel := context.WithCancel(context.Background())
	a.checkCancel = cancel
	a.errorMsg.Set("")
	a.checkingIP.Set(true)
	a.checkProgress.Set(fmt.Sprintf("停止检测 0/%d", len(sel)))
	if deepVerify {
		a.statusMsg.Set(fmt.Sprintf("正在检测 %d 个节点出口 IP 并执行深度核验...", len(sel)))
	} else {
		a.statusMsg.Set(fmt.Sprintf("正在通过 Cloudflare Trace + 本地 GeoIP 检测 %d 个节点...", len(sel)))
	}

	snapshot := make([]donut.Node, len(sel))
	copy(snapshot, sel)

	go func() {
		okCount, failCount, nonHostingCount := donut.CheckNodesIP(
			ctx, xrayPath, snapshot, probeOpenAI, deepVerify,
			func(done, total int) {
				a.post(func() { a.checkProgress.Set(fmt.Sprintf("停止检测 %d/%d", done, total)) })
			},
			func(id string, res donut.IPCheckResult) {
				a.post(func() {
					a.ipResults[id] = res
					a.ipRev.Update(func(v int) int { return v + 1 })
				})
			},
		)
		canceled := ctx.Err() != nil
		cancel()
		a.post(func() {
			a.checkCancel = nil
			a.checkingIP.Set(false)
			a.checkProgress.Set("")
			if canceled {
				a.statusMsg.Set(fmt.Sprintf("检测已取消（已通 %d 个，非机房 %d 个，失败 %d 个）", okCount, nonHostingCount, failCount))
				return
			}
			a.statusMsg.Set(fmt.Sprintf("IP 检测完成：已通 %d 个（非机房 %d 个），失败 %d 个 · 点击任意节点查看详情", okCount, nonHostingCount, failCount))
		})
	}()
}

func (a *App) deepVerifyNode(id string) {
	if a.deepVerifying.Peek() || id == "" {
		return
	}
	prev, ok := a.ipResults[id]
	if !ok || !prev.OK {
		return
	}
	nodeName := ""
	for _, n := range a.nodes.Peek() {
		if n.ID == id {
			nodeName = n.Name
			break
		}
	}
	a.deepVerifying.Set(true)
	a.statusMsg.Set(fmt.Sprintf("正在直连核验 %s 的 RDAP 与 PeeringDB...", prev.IP))

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		updated, err := donut.DeepVerifyIP(ctx, prev, nodeName)
		a.post(func() {
			a.deepVerifying.Set(false)
			if err != nil {
				a.errorMsg.Set("深度核验失败：" + err.Error())
				return
			}
			a.ipResults[id] = updated
			a.ipRev.Update(func(v int) int { return v + 1 })
			a.statusMsg.Set(fmt.Sprintf("深度核验完成：%s → %s(%d) · %s · 置信度:%s", updated.IP, updated.Grade, updated.Score, updated.NativeStatus, updated.Confidence))
		})
	}()
}

func (a *App) exportIPReport() {
	if a.dialogs.SaveFile == nil || len(a.ipResults) == 0 {
		return
	}
	type reportItem struct {
		Name     string              `json:"name"`
		Protocol string              `json:"protocol"`
		Address  string              `json:"address"`
		Result   donut.IPCheckResult `json:"result"`
	}
	var items []reportItem
	for _, n := range a.nodes.Peek() {
		if res, ok := a.ipResults[n.ID]; ok {
			items = append(items, reportItem{Name: n.Name, Protocol: n.Protocol, Address: n.Address(), Result: res})
		}
	}
	payload := struct {
		GeneratedAt string       `json:"generated_at"`
		Count       int          `json:"count"`
		Results     []reportItem `json:"results"`
	}{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Count:       len(items),
		Results:     items,
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		a.errorMsg.Set("生成报告失败：" + err.Error())
		return
	}
	a.dialogs.SaveFile("导出多源 IP 分析报告", "ip-analysis-report.json", "json", func(path string) {
		if path == "" {
			return
		}
		a.writeFileAsync(path, data, func(e string) {
			a.errorMsg.Set("导出报告失败：" + e)
		}, func() {
			a.statusMsg.Set(fmt.Sprintf("已导出 %d 条 IP 分析报告到 %s", len(items), path))
		})
	})
}

// SubView renders the Donut subscription converter page.
func (a *App) SubView() {
	c := ui.Current()
	c.SetTheme(kit.Theme)
	size := c.Size()
	compact := func() bool {
		sz := size.Get()
		return sz.Width < 660 || sz.Height < 620
	}
	wide := func() bool { return size.Get().Width >= 820 }
	hasNodes := func() bool { return len(a.nodes.Get()) > 0 }
	filtered := ui.NewMemoFunc(a.filteredNodes, nil)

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
			s.Width(s.Fill), s.MaxWidth(1240), s.Grow(1), s.MinHeight(0),
			s.Dynamic(func() s.Attr {
				if compact() {
					return s.Gap(kit.CompactGap)
				}
				return s.Gap(14)
			}),
		).Children(func() {
			kit.PageHeader("订阅转换", func() { a.envBar(false, true) })
			a.geoipMissingBanner()
			a.xrayStatusBanner()

			a.subInputCard()
			errorBanner(a.errorMsg)

			ui.Show(hasNodes, func() {
				a.subFilterBar(filtered, wide)
				a.subNodeList(c, filtered)
				ui.Show(func() bool {
					id := a.inspectID.Get()
					_ = a.ipRev.Get()
					if id == "" {
						return false
					}
					_, ok := a.ipResults[id]
					return ok
				}, func() {
					a.subInspectPanel()
				})
				a.subActionBar(c, filtered, wide)
			}, func() {
				a.subEmptyGuide()
			})
		})
	})
}

func (a *App) clearSubNodes() {
	a.rawInput.Set("")
	a.nodes.Set(nil)
	a.selected = make(map[string]bool)
	a.selRev.Update(func(v int) int { return v + 1 })
	a.ipResults = make(map[string]donut.IPCheckResult)
	a.ipRev.Update(func(v int) int { return v + 1 })
	a.inspectID.Set("")
	a.formatLabel.Set("")
	a.errorMsg.Set("")
	a.inputExpanded.Set(true)
	a.statusMsg.Set("已清空")
}

func (a *App) subEmptyGuide() {
	step := func(num, title, desc string) {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			stepBadge(num, kit.Accent, kit.Pale)
			ui.Column().Style(s.Gap(1)).Children(func() {
				kit.Text(title, 12.5, kit.Ink).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
				kit.Text(desc, 11.5, kit.Muted).Style(s.NoWrap(true))
			})
		})
	}
	ui.Column().Style(
		s.Grow(1), s.Width(s.Fill), s.MinHeight(180),
		s.Radius(kit.CardRadius), s.Background(kit.Paper), s.BorderWidth(1), s.BorderColor(kit.Line),
		s.Align(s.Center), s.Justify(s.Center), s.Gap(16), s.Padding(28),
	).Children(func() {
		ui.Box().Style(s.Width(48), s.Height(48), s.Radius(999), s.Background(kit.Pale), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			kit.Icon(SubIcon, 22, kit.Accent)
		})
		ui.Column().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
			kit.Text("暂无节点", 15, kit.Ink).Style(s.FontWeight(s.Semibold))
			kit.Text("在上方粘贴 Base64、Clash YAML 或节点链接，解析后即可筛选、测速并导出到 Donut。", 12.5, kit.Muted)
		})
		ui.Row().Style(s.Gap(24), s.Align(s.Center), s.Wrap(true), s.Justify(s.Center), s.Padding(12, 18), s.Radius(10), s.Background(kit.Bg)).Children(func() {
			step("1", "导入订阅", "粘贴文本 / 本地文件 / 链接")
			step("2", "筛选与质检", "协议筛选、检测出口 IP")
			step("3", "导出使用", "复制分享链接或 Donut JSON")
		})
	})
}

func (a *App) subInputCard() {
	hasNodes := func() bool { return len(a.nodes.Get()) > 0 }
	expanded := func() bool { return a.inputExpanded.Get() || !hasNodes() }

	summaryText := func() string {
		_ = a.selRev.Get()
		all := a.nodes.Get()
		selCount, linkCount := 0, 0
		for _, n := range all {
			if a.selected[n.ID] {
				selCount++
				if n.LinkImport {
					linkCount++
				}
			}
		}
		return fmt.Sprintf("共 %d 个节点 · 已选 %d · 可复制 %d", len(all), selCount, linkCount)
	}

	ui.Show(expanded, func() {
		ui.Column().Style(s.Of(cardStyle, s.Padding(16, 18), s.Gap(12), s.NoShrink(true))).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				segmentedTray(func() {
					filterTab("粘贴 / 文件", func() bool { return a.inputTab.Get() == 0 }, func() { a.inputTab.Set(0) })
					filterTab("订阅链接", func() bool { return a.inputTab.Get() == 1 }, func() { a.inputTab.Set(1) })
				})
				ui.Spacer()
				ui.Show(func() bool { return a.inputTab.Get() == 0 }, func() {
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						if a.dialogs.OpenFile != nil {
							ghostBtn("打开文件", kit.Ink, nil, a.openLocalFile)
						}
						ghostBtn("清空", kit.Muted, func() bool {
							return a.rawInput.Get() != "" || len(a.nodes.Get()) > 0
						}, a.clearSubNodes)
						ui.Show(hasNodes, func() {
							ghostBtn("收起", kit.Muted, nil, func() { a.inputExpanded.Set(false) })
						})
						compactAction("解析节点", checkIc, kit.Paper, kit.Accent, nil, a.parseRaw).Style(s.Height(34), s.Padding(0, 14))
					})
				}, func() {
					ui.Show(hasNodes, func() {
						ghostBtn("收起", kit.Muted, nil, func() { a.inputExpanded.Set(false) })
					})
				})
			})
			ui.Show(func() bool { return a.inputTab.Get() == 0 }, func() {
				ui.TextArea(a.rawInput).
					Placeholder("粘贴机场 Base64 订阅、Clash YAML（含 proxies:）或一行一条节点链接...").
					Label("订阅内容").
					Style(s.Width(s.Fill), s.Dynamic(func() s.Attr {
						if hasNodes() {
							return s.Height(76)
						}
						return s.Height(104)
					}))
			}, func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.TextInput(a.subURL).
						Placeholder("https://example.com/api/v1/client/subscribe?token=...").
						OnSubmit(a.fetchAndParse).
						Label("订阅链接").
						Style(s.Grow(1), s.MinWidth(0), s.Height(36))
					compactAction(func() string {
						if a.loading.Get() {
							return "拉取中..."
						}
						return "拉取并解析"
					}, downloadIc, kit.Paper, kit.Accent, func() bool { return !a.loading.Get() }, a.fetchAndParse).Style(s.Height(36), s.Padding(0, 14))
				})
				ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
					kit.Text("本地代理", 12, kit.Muted).Style(s.NoWrap(true))
					ui.TextInput(a.proxyURL).
						Placeholder("http://127.0.0.1:7900（留空直连）").
						Label("本地代理").
						Style(s.Width(220), s.Height(32))
					ui.Checkbox(a.asClash, "按 Clash 格式请求")
				})
			})
		})
	}, func() {
		// Compact summary bar shown once nodes have been parsed.
		ui.Row().Style(
			s.Width(s.Fill), s.Padding(10, 16), s.Radius(kit.CardRadius),
			s.Background(kit.Paper), s.BorderWidth(1), s.BorderColor(kit.Line),
			s.Gap(10), s.Align(s.Center), s.NoShrink(true),
		).Children(func() {
			ui.Show(func() bool { return a.formatLabel.Get() != "" }, func() {
				kit.Text(a.formatLabel, 11.5, kit.Accent).Style(
					s.FontWeight(s.Semibold), s.Background(kit.Pale), s.Padding(3, 9), s.Radius(6), s.NoWrap(true), s.NoShrink(true),
				)
			})
			kit.Text(summaryText, 12.5, kit.Ink).Tooltip(a.statusMsg).Style(s.FontWeight(s.Semibold), s.NoWrap(true), s.NoShrink(true))
			ui.Spacer()
			ghostBtn("重新导入", kit.Accent, nil, func() { a.inputExpanded.Set(true) })
			ghostBtn("清空", kit.Muted, nil, a.clearSubNodes)
		})
	})
}

func (a *App) subFilterBar(filtered *ui.Memo[[]donut.Node], wide func() bool) {
	tabs := []struct {
		mode  int
		label string
	}{
		{filterAll, "全部"},
		{filterLink, "可复制"},
		{filterSS, "SS"},
		{filterOK, "已通"},
		{filterNonHost, "非机房"},
		{filterHigh, "高分"},
		{filterUnsup, "跳过"},
	}
	chips := func() {
		segmentedTray(func() {
			for _, t := range tabs {
				mode := t.mode
				filterTab(t.label, func() bool { return a.filterMode.Get() == mode }, func() { a.filterMode.Set(mode) })
			}
		})
	}
	actions := func() {
		hasFiltered := func() bool { return len(filtered.Get()) > 0 }
		ui.Row().Style(s.Gap(2), s.Align(s.Center)).Children(func() {
			ghostBtn("全选", kit.Ink, hasFiltered, func() {
				for _, n := range filtered.Peek() {
					if n.DonutReady {
						a.selected[n.ID] = true
					}
				}
				a.selRev.Update(func(v int) int { return v + 1 })
			})
			ghostBtn("取消全选", kit.Muted, hasFiltered, func() {
				for _, n := range filtered.Peek() {
					delete(a.selected, n.ID)
				}
				a.selRev.Update(func(v int) int { return v + 1 })
			})
		})
	}

	ui.Dynamic(func() {
		if wide() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.SearchField(a.query).
					Placeholder("搜索节点 / 协议 / IP").
					Label("搜索节点").
					Style(s.Grow(1), s.MinWidth(130), s.Height(32))
				chips()
				actions()
			})
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.SearchField(a.query).
					Placeholder("搜索节点 / 协议 / IP").
					Label("搜索节点").
					Style(s.Grow(1), s.MinWidth(0), s.Height(32))
				actions()
			})
			chips()
		})
	})
}

func (a *App) subNodeList(c *ui.Context, filtered *ui.Memo[[]donut.Node]) {
	ui.Column().Style(
		s.Grow(1), s.Width(s.Fill), s.MinHeight(100),
		s.Radius(kit.CardRadius), s.Background(kit.Paper), s.BorderWidth(1), s.BorderColor(kit.Line), s.Overflow(s.Clip),
	).Children(func() {
		ui.Show(func() bool { return len(filtered.Get()) > 0 }, func() {
			ui.List(filtered, func(n donut.Node) string { return n.ID }, func(n donut.Node, r ui.ListRow) {
				fg, bg := protoColors(n)
				ui.Row().Style(
					s.Width(s.Fill), s.Height(62), s.Padding(0, 14), s.Gap(12), s.Align(s.Center),
					s.BorderWidth(0, 0, 1, 0), s.BorderColor(kit.Line.Alpha(0.45)),
					s.When(func() bool { return a.inspectID.Get() == n.ID }, s.Background(kit.Pale)),
				).Children(func() {
					toggleCheck("选择 "+n.Name, func() bool {
						_ = a.selRev.Get()
						return a.selected[n.ID]
					}, func() {
						if a.selected[n.ID] {
							delete(a.selected, n.ID)
						} else {
							a.selected[n.ID] = true
						}
						a.selRev.Update(func(v int) int { return v + 1 })
					})

					ui.Box().Style(s.Width(68), s.Height(22), s.Radius(5), s.Background(bg), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
						kit.Text(strings.ToUpper(n.Protocol), 10, fg).Style(s.FontWeight(s.Bold), s.NoWrap(true))
					})

					ui.ButtonBase().Label(n.Name).Style(s.Grow(1), s.MinWidth(0)).OnClick(func() {
						if _, has := a.ipResults[n.ID]; !has {
							return
						}
						if a.inspectID.Peek() == n.ID {
							a.inspectID.Set("")
						} else {
							a.inspectID.Set(n.ID)
						}
					}).Children(func() {
						ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
								kit.Text(n.Name, 13, kit.Ink).Tooltip(n.Name).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
								ui.Show(func() bool {
									_ = a.ipRev.Get()
									_, ok := a.ipResults[n.ID]
									return ok
								}, func() {
									sfg := func() s.Color {
										_ = a.ipRev.Get()
										c1, _ := scoreColors(a.ipResults[n.ID])
										return c1
									}
									sbg := func() s.Color {
										_ = a.ipRev.Get()
										_, c2 := scoreColors(a.ipResults[n.ID])
										return c2
									}
									badge := func() string {
										_ = a.ipRev.Get()
										return a.ipResults[n.ID].ShortBadge()
									}
									ui.Box().Style(s.Padding(1, 6), s.Radius(4), s.Background(sbg), s.NoShrink(true)).Children(func() {
										ui.Text(badge).Style(s.FontSize(10.5), s.TextColor(sfg), s.FontWeight(s.Semibold), s.NoWrap(true))
									})
								})
							})
							sub := func() string {
								_ = a.ipRev.Get()
								if res, ok := a.ipResults[n.ID]; ok {
									return res.DetailText()
								}
								addr := n.Address()
								if n.Note != "" {
									if addr != "" {
										addr += " · " + n.Note
									} else {
										addr = n.Note
									}
								}
								return addr
							}
							kit.Text(sub, 11.5, kit.Muted).Tooltip(sub).Style(s.NoWrap(true))
						})
					})

					if n.LinkImport && n.ShareLink != "" {
						softBtn(func() string {
							if a.copiedKey.Get() == "node-"+n.ID {
								return "已复制"
							}
							return "复制"
						}, kit.Accent, kit.Pale, func() bool { return a.clip != nil }, func() {
							a.copyText(c, "node-"+n.ID, n.ShareLink)
						})
					} else if n.Protocol == "ss" {
						softBtn("参数", sky, skyBg, func() bool { return a.clip != nil }, func() {
							a.copyText(c, "node-"+n.ID, fmt.Sprintf("%s:%d  cipher=%s  password=%s", n.Host, n.Port, n.Username, n.Password))
						})
					}
				})
			}).RowHeight(62).RowLabel(func(n donut.Node) string { return n.Name }).Label("节点列表").Style(s.Grow(1), s.Width(s.Fill))
		}, func() {
			title := func() string {
				if len(a.nodes.Get()) > 0 {
					return "没有匹配的筛选结果"
				}
				return "暂无节点"
			}
			hint := func() string {
				if len(a.nodes.Get()) > 0 {
					return "尝试清空搜索词或切换上方筛选标签"
				}
				return "在上方粘贴订阅内容、打开本地文件，或拉取订阅链接"
			}
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(6)).Children(func() {
				kit.Icon(SubIcon, 26, kit.Muted)
				kit.Text(title, 14, kit.Muted).Style(s.FontWeight(s.Semibold))
				kit.Text(hint, 12, kit.Muted)
			})
		})
	})
}

func (a *App) subInspectPanel() {
	ui.Column().Style(
		s.Width(s.Fill), s.MaxHeight(165),
		s.Radius(11), s.Background(kit.Paper), s.BorderWidth(1), s.BorderColor(kit.Line), s.Overflow(s.Scroll),
	).Children(func() {
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.Padding(10, 12), s.Gap(5)).Children(func() {
			ui.Dynamic(func() {
				id := a.inspectID.Get()
				_ = a.ipRev.Get()
				res, ok := a.ipResults[id]
				if !ok {
					return
				}
				nodeName := id
				for _, n := range a.nodes.Peek() {
					if n.ID == id {
						nodeName = n.Name
						break
					}
				}
				fg, bg := scoreColors(res)
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					kit.Text(fmt.Sprintf("%s · %d 分（基准 %d）", res.Grade, res.Score, res.BaseScore), 12, fg).Style(
						s.FontWeight(s.Bold), s.Background(bg), s.Padding(2, 8), s.Radius(6), s.NoWrap(true),
					)
					kit.Text(fmt.Sprintf("%s（%s）", nodeName, res.IP), 12.5, kit.Ink).Style(s.FontWeight(s.Semibold), s.NoWrap(true), s.Grow(1), s.MinWidth(0))
					if res.OK {
						miniBtn(func() string {
							if a.deepVerifying.Get() {
								return "核验中..."
							}
							return "深度核验"
						}, kit.Accent, kit.Pale, func() bool { return !a.deepVerifying.Get() }, func() { a.deepVerifyNode(id) })
					}
					if a.dialogs.SaveFile != nil {
						miniBtn("导出报告", kit.Ink, kit.Paper, nil, a.exportIPReport)
					}
					miniBtn("收起", kit.Muted, kit.Paper, nil, func() { a.inspectID.Set("") })
				})
				if !res.OK {
					kit.Text("失败原因："+res.Error, 12, kit.Danger)
					return
				}
				oai := res.OpenAIStatus
				if oai == "" {
					oai = "未探测"
				}
				kit.Text(fmt.Sprintf("类型: %s · 原生: %s · 置信度: %s(%d源) · OpenAI API: %s · 时区: %s",
					res.TypeTag(), res.NativeStatus, res.Confidence, res.SourceCount, oai, res.Timezone), 11.5, kit.Muted)
				kit.Text(fmt.Sprintf("场景建议 — ChatGPT: %s | 日常浏览: %s | 高风控: %s",
					res.Advice.ChatGPT, res.Advice.Browsing, res.Advice.HighRisk), 12, kit.Ink)
				if res.SourcesBrief != "" {
					kit.Text("交叉核验："+res.SourcesBrief, 11.5, kit.Muted)
				}
				renderScoreReasons(res)
			})
		})
	})
}

func (a *App) subActionBar(c *ui.Context, filtered *ui.Memo[[]donut.Node], wide func() bool) {
	summary := func() string {
		_ = a.selRev.Get()
		all := a.nodes.Get()
		vis := filtered.Get()
		selCount, linkCount := 0, 0
		for _, n := range all {
			if a.selected[n.ID] {
				selCount++
				if n.LinkImport {
					linkCount++
				}
			}
		}
		return fmt.Sprintf("已选 %d（可复制 %d）/ 显示 %d", selCount, linkCount, len(vis))
	}
	hasSel := func() bool {
		_ = a.selRev.Get()
		for _, n := range a.nodes.Get() {
			if a.selected[n.ID] {
				return true
			}
		}
		return false
	}

	probeGroup := func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			checkLabel := func() string {
				if a.checkingIP.Get() {
					return a.checkProgress.Get()
				}
				return "检测 IP"
			}
			compactAction(checkLabel, IPIcon, kit.Ink, kit.Bg, func() bool {
				return a.checkingIP.Get() || (!a.pinning.Get() && hasSel())
			}, a.checkSelectedIPs)
			pinLabel := func() string {
				if a.pinning.Get() {
					return a.pinProgress.Get()
				}
				return "补全指纹"
			}
			compactAction(pinLabel, shieldIc, kit.Ink, kit.Bg, func() bool {
				return !a.pinning.Get() && !a.checkingIP.Get() && hasSel()
			}, a.pinSelectedCerts)
		})
	}

	exportGroup := func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			if a.dialogs.SaveFile != nil {
				ghostBtn("导出 TXT", kit.Ink, hasSel, a.exportTXT)
				softBtn("Donut JSON", kit.Accent, kit.Pale, hasSel, a.exportDonutJSON)
			}
			copyLabel := func() string {
				if a.copiedKey.Get() == "copy-links" {
					return "已复制"
				}
				return "复制链接"
			}
			compactAction(copyLabel, copyIc, kit.Paper, kit.Accent, func() bool {
				return hasSel() && a.clip != nil
			}, func() { a.copySelectedLinks(c) }).Style(s.Height(34), s.Padding(0, 14))
		})
	}

	ui.Column().Style(s.Of(cardStyle, s.Padding(12, 16), s.Gap(10), s.NoShrink(true))).Children(func() {
		ui.Dynamic(func() {
			if wide() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
					kit.Text(summary, 12, kit.Ink).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
					ui.Spacer()
					ui.Checkbox(a.probeOpenAI, "探测 OpenAI API")
					ui.Checkbox(a.autoDeepVerify, "深度核验")
				})
				ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
					probeGroup()
					ui.Spacer()
					exportGroup()
				})
				return
			}
			ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
				kit.Text(summary, 12, kit.Ink).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
				ui.Spacer()
				ui.Checkbox(a.probeOpenAI, "OpenAI API")
				ui.Checkbox(a.autoDeepVerify, "深度核验")
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				probeGroup()
				ui.Spacer()
				exportGroup()
			})
		})
	})
}
