package donutui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"dailytools/internal/donut"
	"dailytools/internal/kit"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) ensureChainInit() {
	if a.clashInited {
		return
	}
	a.clashInited = true
	a.reloadClashVerge()
}

func (a *App) ensureDefaultChainRule() {
	rules := a.chainRules.Peek()
	if len(rules) == 0 {
		def := donut.ChainRule{
			ID:        "rule-1",
			Enabled:   true,
			Name:      "静态IP-1",
			Port:      17900,
			RelayMode: "fallback",
			Relays:    []donut.ClashProxyItem{},
			Exits:     []donut.ClashProxyItem{},
		}
		a.chainRules.Set([]donut.ChainRule{def})
		a.activeRuleID.Set(def.ID)
		a.syncInputsFromActiveRule()
	} else if a.activeRuleID.Peek() == "" {
		a.activeRuleID.Set(rules[0].ID)
		a.syncInputsFromActiveRule()
	}
}

func (a *App) activeRuleIndexPeek() int {
	id := a.activeRuleID.Peek()
	rules := a.chainRules.Peek()
	for i := range rules {
		if rules[i].ID == id {
			return i
		}
	}
	if len(rules) > 0 {
		return 0
	}
	return -1
}

func (a *App) activeRuleIndex() int {
	id := a.activeRuleID.Get()
	rules := a.chainRules.Get()
	for i := range rules {
		if rules[i].ID == id {
			return i
		}
	}
	if len(rules) > 0 {
		return 0
	}
	return -1
}

func (a *App) syncInputsFromActiveRule() {
	idx := a.activeRuleIndexPeek()
	rules := a.chainRules.Peek()
	if idx < 0 || idx >= len(rules) {
		a.ruleNameInput.Set("")
		a.rulePortInput.Set("")
		a.ruleRelayMode.Set("fallback")
		return
	}
	r := rules[idx]
	a.ruleNameInput.Set(r.Name)
	if r.Port > 0 {
		a.rulePortInput.Set(strconv.Itoa(r.Port))
	} else {
		a.rulePortInput.Set("")
	}
	a.ruleRelayMode.Set(donut.NormalizeRelayMode(r.RelayMode))
}

func (a *App) commitRuleMetaFromInputs() {
	idx := a.activeRuleIndexPeek()
	rules := a.chainRules.Peek()
	if idx < 0 || idx >= len(rules) {
		return
	}
	name := strings.TrimSpace(a.ruleNameInput.Peek())
	portStr := strings.TrimSpace(a.rulePortInput.Peek())
	mode := donut.NormalizeRelayMode(a.ruleRelayMode.Peek())
	next := make([]donut.ChainRule, len(rules))
	copy(next, rules)
	changed := false
	if name != next[idx].Name {
		next[idx].Name = name
		changed = true
	}
	if port, err := strconv.Atoi(portStr); err == nil && port != next[idx].Port {
		next[idx].Port = port
		changed = true
	}
	if mode != donut.NormalizeRelayMode(next[idx].RelayMode) {
		next[idx].RelayMode = mode
		changed = true
	}
	if changed {
		a.chainRules.Set(next)
	}
}

func (a *App) reloadClashVerge() {
	dir := strings.TrimSpace(a.clashDir.Peek())
	if dir == "" {
		dir = donut.DetectClashVergeDir()
		a.clashDir.Set(dir)
	}
	if dir == "" {
		a.clashSources.Set(nil)
		a.selectedSourceID.Set("")
		a.ensureDefaultChainRule()
		a.chainStatus.Set("未自动检测到 Clash Verge 目录，可点击「选择目录」或直接粘贴节点链接")
		return
	}

	sources, mixedPort, srcErr := donut.LoadClashVergeSources(dir)
	a.clashMixedPort.Set(mixedPort)
	if srcErr == nil {
		a.clashSources.Set(sources)
		curSel := a.selectedSourceID.Peek()
		foundSel := false
		for _, src := range sources {
			if src.ID == curSel {
				foundSel = true
				break
			}
		}
		if !foundSel && len(sources) > 0 {
			a.selectedSourceID.Set(sources[0].ID)
		}
	} else {
		a.clashSources.Set(nil)
		a.selectedSourceID.Set("")
	}

	cfg, found, cfgErr := donut.LoadChainConfig(dir)
	if cfgErr != nil {
		a.chainError.Set(cfgErr.Error())
	} else if found && len(cfg.Rules) > 0 {
		a.chainRules.Set(cfg.Rules)
		a.activeRuleID.Set(cfg.Rules[0].ID)
		a.syncInputsFromActiveRule()
		a.chainError.Set("")
	}
	a.ensureDefaultChainRule()

	if srcErr != nil {
		a.chainStatus.Set("未能读取 Clash Verge 订阅：" + srcErr.Error())
		return
	}
	totalProxies := 0
	for _, src := range sources {
		totalProxies += len(src.Proxies)
	}
	msg := fmt.Sprintf("已加载 %d 个 Clash Verge 配置（共 %d 条节点，主端口 %d）", len(sources), totalProxies, mixedPort)
	if found && len(cfg.Rules) > 0 {
		msg += fmt.Sprintf(" · 已载入 %d 条规则", len(cfg.Rules))
	}
	a.chainStatus.Set(msg)
	a.chainError.Set("")
}

func (a *App) chooseClashVergeDir() {
	if a.dialogs.OpenDir == nil {
		return
	}
	a.dialogs.OpenDir("选择 Clash Verge 配置目录（含 profiles.yaml 或 clash-verge.yaml）", a.clashDir.Peek(), func(path string) {
		path = strings.TrimSpace(path)
		if path == "" {
			return
		}
		a.post(func() {
			a.clashDir.Set(path)
			a.reloadClashVerge()
		})
	})
}

func (a *App) filteredClashProxies() []donut.ClashProxyItem {
	sources := a.clashSources.Get()
	selID := a.selectedSourceID.Get()
	q := strings.ToLower(strings.TrimSpace(a.sourceQuery.Get()))
	var pool []donut.ClashProxyItem
	for _, src := range sources {
		if src.ID == selID {
			pool = src.Proxies
			break
		}
	}
	if q == "" {
		return pool
	}
	out := make([]donut.ClashProxyItem, 0, len(pool))
	for _, p := range pool {
		hay := strings.ToLower(p.Name + " " + p.Type + " " + p.Server + ":" + strconv.Itoa(p.Port))
		if strings.Contains(hay, q) {
			out = append(out, p)
		}
	}
	return out
}

func (a *App) addNewChainRule() {
	a.commitRuleMetaFromInputs()
	rules := a.chainRules.Peek()
	usedPorts := map[int]bool{}
	usedIDs := map[string]bool{}
	for _, r := range rules {
		usedPorts[r.Port] = true
		usedIDs[r.ID] = true
	}
	nextPort := 17900
	for usedPorts[nextPort] || nextPort == a.clashMixedPort.Peek() {
		nextPort++
	}
	n := len(rules) + 1
	id := fmt.Sprintf("rule-%d", n)
	for usedIDs[id] {
		n++
		id = fmt.Sprintf("rule-%d", n)
	}
	newRule := donut.ChainRule{
		ID:        id,
		Enabled:   true,
		Name:      fmt.Sprintf("静态IP-%d", n),
		Port:      nextPort,
		RelayMode: "fallback",
		Relays:    []donut.ClashProxyItem{},
		Exits:     []donut.ClashProxyItem{},
	}
	next := make([]donut.ChainRule, len(rules)+1)
	copy(next, rules)
	next[len(rules)] = newRule
	a.chainRules.Set(next)
	a.activeRuleID.Set(newRule.ID)
	a.syncInputsFromActiveRule()
	a.chainError.Set("")
	a.chainStatus.Set(fmt.Sprintf("已新增固定端口规则「%s」（127.0.0.1:%d）", newRule.Name, newRule.Port))
}

func (a *App) deleteActiveChainRule() {
	rules := a.chainRules.Peek()
	if len(rules) <= 1 {
		a.chainError.Set("至少保留一条规则（可取消勾选「启用」来停用）")
		return
	}
	idx := a.activeRuleIndexPeek()
	if idx < 0 {
		return
	}
	removed := rules[idx].Name
	next := make([]donut.ChainRule, 0, len(rules)-1)
	next = append(next, rules[:idx]...)
	next = append(next, rules[idx+1:]...)
	a.chainRules.Set(next)
	a.activeRuleID.Set(next[0].ID)
	a.syncInputsFromActiveRule()
	a.chainError.Set("")
	a.chainStatus.Set("已删除规则：" + removed)
}

func (a *App) toggleProxyInActiveRule(item donut.ClashProxyItem, asExit bool) {
	a.commitRuleMetaFromInputs()
	idx := a.activeRuleIndexPeek()
	rules := a.chainRules.Peek()
	if idx < 0 {
		return
	}
	key := donut.ProxyMatchKey(item)
	next := make([]donut.ChainRule, len(rules))
	copy(next, rules)
	rule := next[idx]
	list := &rule.Relays
	label := "入口"
	if asExit {
		list = &rule.Exits
		label = "出口"
	}
	for i, cur := range *list {
		if donut.ProxyMatchKey(cur) == key {
			updated := make([]donut.ClashProxyItem, 0, len(*list)-1)
			updated = append(updated, (*list)[:i]...)
			updated = append(updated, (*list)[i+1:]...)
			*list = updated
			next[idx] = rule
			a.chainRules.Set(next)
			a.chainError.Set("")
			a.chainStatus.Set("已从" + label + "移除：" + item.Name)
			return
		}
	}
	a.addProxyToActiveRule(item, asExit, false)
}

func (a *App) addProxyToActiveRule(item donut.ClashProxyItem, asExit, replace bool) {
	a.commitRuleMetaFromInputs()
	idx := a.activeRuleIndexPeek()
	rules := a.chainRules.Peek()
	if idx < 0 {
		return
	}
	cloned := item
	cloned.Raw = donut.CloneProxyMap(item.Raw)
	delete(cloned.Raw, "dialer-proxy")
	next := make([]donut.ChainRule, len(rules))
	copy(next, rules)
	rule := next[idx]
	if asExit {
		if replace {
			rule.Exits = []donut.ClashProxyItem{cloned}
			a.chainStatus.Set("已替换出口为：" + cloned.Name)
		} else {
			key := donut.ProxyMatchKey(cloned)
			for _, cur := range rule.Exits {
				if donut.ProxyMatchKey(cur) == key {
					return
				}
			}
			exits := make([]donut.ClashProxyItem, len(rule.Exits)+1)
			copy(exits, rule.Exits)
			exits[len(rule.Exits)] = cloned
			rule.Exits = exits
			a.chainStatus.Set("已加入出口：" + cloned.Name)
		}
	} else {
		key := donut.ProxyMatchKey(cloned)
		for _, cur := range rule.Relays {
			if donut.ProxyMatchKey(cur) == key {
				return
			}
		}
		relays := make([]donut.ClashProxyItem, len(rule.Relays)+1)
		copy(relays, rule.Relays)
		relays[len(rule.Relays)] = cloned
		rule.Relays = relays
		a.chainStatus.Set("已加入入口中转：" + cloned.Name)
	}
	next[idx] = rule
	a.chainRules.Set(next)
	a.chainError.Set("")
}

func (a *App) moveChainItem(asExit bool, pos, delta int) {
	a.commitRuleMetaFromInputs()
	idx := a.activeRuleIndexPeek()
	rules := a.chainRules.Peek()
	if idx < 0 {
		return
	}
	next := make([]donut.ChainRule, len(rules))
	copy(next, rules)
	rule := next[idx]
	src := rule.Relays
	if asExit {
		src = rule.Exits
	}
	target := pos + delta
	if pos < 0 || pos >= len(src) || target < 0 || target >= len(src) {
		return
	}
	list := make([]donut.ClashProxyItem, len(src))
	copy(list, src)
	list[pos], list[target] = list[target], list[pos]
	if asExit {
		rule.Exits = list
	} else {
		rule.Relays = list
	}
	next[idx] = rule
	a.chainRules.Set(next)
}

func (a *App) removeChainItem(asExit bool, pos int) {
	a.commitRuleMetaFromInputs()
	idx := a.activeRuleIndexPeek()
	rules := a.chainRules.Peek()
	if idx < 0 {
		return
	}
	next := make([]donut.ChainRule, len(rules))
	copy(next, rules)
	rule := next[idx]
	src := rule.Relays
	if asExit {
		src = rule.Exits
	}
	if pos < 0 || pos >= len(src) {
		return
	}
	list := make([]donut.ClashProxyItem, 0, len(src)-1)
	list = append(list, src[:pos]...)
	list = append(list, src[pos+1:]...)
	if asExit {
		rule.Exits = list
	} else {
		rule.Relays = list
	}
	next[idx] = rule
	a.chainRules.Set(next)
}

func (a *App) clearChainItems(asExit bool) {
	a.commitRuleMetaFromInputs()
	idx := a.activeRuleIndexPeek()
	rules := a.chainRules.Peek()
	if idx < 0 {
		return
	}
	next := make([]donut.ChainRule, len(rules))
	copy(next, rules)
	if asExit {
		next[idx].Exits = []donut.ClashProxyItem{}
	} else {
		next[idx].Relays = []donut.ClashProxyItem{}
	}
	a.chainRules.Set(next)
}

func (a *App) importQuickNodeToRule(asExit, replace bool) {
	a.commitRuleMetaFromInputs()
	items, err := donut.ParseClashProxyInput(a.quickNodeInput.Peek())
	if err != nil {
		a.chainError.Set(err.Error())
		return
	}
	idx := a.activeRuleIndexPeek()
	rules := a.chainRules.Peek()
	if idx < 0 {
		return
	}
	for i := range items {
		items[i].Raw = donut.CloneProxyMap(items[i].Raw)
		delete(items[i].Raw, "dialer-proxy")
	}
	next := make([]donut.ChainRule, len(rules))
	copy(next, rules)
	rule := next[idx]
	if asExit {
		if replace {
			rule.Exits = items
			a.chainStatus.Set(fmt.Sprintf("已替换全部出口为 %d 个节点（%s）", len(items), items[0].Name))
		} else {
			rule.Exits = append(append([]donut.ClashProxyItem(nil), rule.Exits...), items...)
			a.chainStatus.Set(fmt.Sprintf("已加入出口 %d 个节点（%s）", len(items), items[0].Name))
		}
	} else {
		rule.Relays = append(append([]donut.ClashProxyItem(nil), rule.Relays...), items...)
		a.chainStatus.Set(fmt.Sprintf("已加入入口 %d 个节点（%s）", len(items), items[0].Name))
	}
	next[idx] = rule
	a.chainRules.Set(next)
	a.quickNodeInput.Set("")
	a.quickImportOpen.Set(false)
	a.chainError.Set("")
}

func (a *App) saveChainScript() {
	a.commitRuleMetaFromInputs()
	cfg := donut.ChainConfig{Version: 1, Rules: a.chainRules.Peek()}
	path, backedUp, cleanedLegacy, err := donut.SaveClashVergeScript(a.clashDir.Peek(), cfg, a.clashMixedPort.Peek())
	if err != nil {
		a.chainError.Set(err.Error())
		return
	}
	a.chainError.Set("")
	msg := "已写入全局脚本：" + path + " · 请在 Clash Verge Rev 刷新订阅或重启内核后生效"
	if backedUp {
		msg += "（原脚本已备份为 Script.js.bak）"
	}
	if cleanedLegacy {
		msg += "（已自动清理旧版 Merge.yaml）"
	}
	a.chainStatus.Set(msg)
}

func (a *App) copyActiveChainProxy(c *ui.Context) {
	a.commitRuleMetaFromInputs()
	idx := a.activeRuleIndexPeek()
	rules := a.chainRules.Peek()
	if idx < 0 || rules[idx].Port <= 0 {
		a.chainError.Set("当前规则没有有效端口")
		return
	}
	addr := fmt.Sprintf("http://127.0.0.1:%d", rules[idx].Port)
	a.copyText(c, "chain-proxy", addr)
	a.chainError.Set("")
	a.chainStatus.Set("已复制固定代理地址：" + addr)
}

func (a *App) testActiveChainPort() {
	if a.chainTesting.Peek() {
		return
	}
	a.commitRuleMetaFromInputs()
	idx := a.activeRuleIndexPeek()
	rules := a.chainRules.Peek()
	if idx < 0 || rules[idx].Port <= 0 {
		a.chainError.Set("当前规则没有有效端口")
		return
	}
	port := rules[idx].Port
	addr := fmt.Sprintf("http://127.0.0.1:%d", port)
	node, ok := donut.SystemProxyNode(addr)
	if !ok {
		a.chainError.Set("端口地址无效：" + addr)
		return
	}
	node.Name = rules[idx].Name
	probeOpenAI := a.probeOpenAI.Peek()
	deepVerify := a.autoDeepVerify.Peek()
	timeout := 12 * time.Second
	if deepVerify {
		timeout = 20 * time.Second
	}
	a.chainError.Set("")
	a.chainTesting.Set(true)
	a.chainStatus.Set(fmt.Sprintf("正在检测固定端口 127.0.0.1:%d 出口 IP...", port))

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		res := donut.CheckNodeIP(ctx, "", node, probeOpenAI, deepVerify)
		a.post(func() {
			a.chainTesting.Set(false)
			if !res.OK {
				a.chainError.Set(fmt.Sprintf("端口 %d 测试失败：%s（请确认已在 Clash Verge 重载配置并开启内核）", port, res.Error))
				a.chainStatus.Set("固定端口测试失败")
				return
			}
			resCopy := res
			a.chainTestResult.Set(&resCopy)
			a.pushIPHistory(node.Name, resCopy)
			a.chainStatus.Set(fmt.Sprintf("端口 %d 测试成功：%s", port, res.ShortBadge()))
		})
	}()
}

// ChainView renders the Clash Verge fixed chained-exit script manager page.
func (a *App) ChainView() {
	c := ui.Current()
	c.SetTheme(kit.Theme)
	if !a.clashInited {
		a.clashInited = true
		c.After(0, a.reloadClashVerge)
	}
	size := c.Size()
	compact := func() bool {
		sz := size.Get()
		return sz.Width < 660 || sz.Height < 620
	}
	sideBySide := func() bool { return size.Get().Width >= 700 }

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
			s.Width(s.Fill), s.MaxWidth(1380), s.Grow(1), s.MinHeight(0),
			s.Dynamic(func() s.Attr {
				if compact() {
					return s.Gap(kit.CompactGap)
				}
				return s.Gap(14)
			}),
		).Children(func() {
			// Header + concise status subtitle
			ui.Column().Style(s.Width(s.Fill), s.Gap(4), s.NoShrink(true)).Children(func() {
				kit.PageHeader("固定出口", func() {
					envBadge(func() string {
						if a.clashDir.Get() != "" {
							return "Clash Verge 已关联"
						}
						return "未找到 Clash Verge"
					}, func() bool { return a.clashDir.Get() != "" }, false, nil, "")
					if a.dialogs.OpenDir != nil {
						ghostBtn("选择目录", kit.Ink, nil, a.chooseClashVergeDir)
					}
					ghostBtn("重新读取", kit.Ink, nil, a.reloadClashVerge)
				})
				kit.Text(a.chainStatus, 12, kit.Muted).Tooltip(a.chainStatus).Style(s.NoWrap(true))
			})

			// Lightweight rule tabs & publish bar
			ui.Row().Style(
				s.Width(s.Fill), s.Padding(8, 12), s.Radius(11),
				s.Background(kit.Paper), s.BorderWidth(1), s.BorderColor(kit.Line),
				s.Gap(10), s.Align(s.Center), s.NoShrink(true),
			).Children(func() {
				ui.Row().Style(s.Gap(4), s.Grow(1), s.MinWidth(0), s.Overflow(s.ScrollX), s.Align(s.Center)).Children(func() {
					ui.Dynamic(func() {
						rules := a.chainRules.Get()
						activeID := a.activeRuleID.Get()
						for _, r := range rules {
							rule := r
							mark := "○"
							if rule.Enabled {
								mark = "✓"
							}
							label := fmt.Sprintf("%s %s :%d", mark, rule.Name, rule.Port)
							active := func() bool { return activeID == rule.ID }
							fg := func() s.Color {
								if active() {
									return kit.Accent
								}
								return kit.Muted
							}
							ui.ButtonBase().Label(label).Style(
								s.Height(28), s.Padding(0, 10), s.Radius(7),
								s.Align(s.Center), s.Justify(s.Center),
								s.Background(s.Transparent), s.NoShrink(true),
								s.Hover(s.Background(kit.Bg)),
								s.When(active, s.Background(kit.Pale)),
							).OnClick(func() {
								a.commitRuleMetaFromInputs()
								a.activeRuleID.Set(rule.ID)
								a.syncInputsFromActiveRule()
								a.chainError.Set("")
							}).Children(func() {
								ui.Text(label).Style(s.FontSize(12.5), s.TextColor(fg), s.FontWeight(s.Semibold), s.NoWrap(true))
							})
						}
						softBtn("+ 新增端口", kit.Accent, kit.Pale, nil, a.addNewChainRule)
						if len(rules) > 1 {
							ghostBtn("删除", kit.Danger, nil, a.deleteActiveChainRule)
						}
					})
				})
				ghostBtn(func() string {
					if a.copiedKey.Get() == "chain-proxy" {
						return "已复制"
					}
					return "复制代理"
				}, kit.Ink, nil, func() { a.copyActiveChainProxy(c) })
				softBtn(func() string {
					if a.chainTesting.Get() {
						return "测试中..."
					}
					return "测试端口"
				}, kit.Ink, kit.Bg, func() bool { return !a.chainTesting.Get() }, a.testActiveChainPort)
				compactAction("写入 Script.js", saveIc, kit.Paper, kit.Accent, nil, a.saveChainScript).Style(s.Height(34), s.Padding(0, 14))
			})

			errorBanner(a.chainError)

			ui.Dynamic(func() {
				if sideBySide() {
					ui.Row().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Gap(18), s.Align(s.Stretch)).Children(func() {
						a.chainEditor(true)
						a.chainLibrary(true)
					})
					return
				}
				ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.Gap(14)).Children(func() {
					a.chainEditor(false)
					a.chainLibrary(false)
				})
			})
		})
	})
}

func (a *App) chainEditor(scrollSelf bool) {
	modeOpts := donut.RelayModeOptions()
	buildContent := func() {
		// Port test result banner shown immediately at top when available
		ui.Show(func() bool { return a.chainTestResult.Get() != nil }, func() {
			ui.Dynamic(func() {
				cur := a.chainTestResult.Get()
				if cur == nil {
					return
				}
				res := *cur
				fg, bg := scoreColors(res)
				ui.Row().Style(
					s.Width(s.Fill), s.Padding(12, 16), s.Radius(kit.CardRadius),
					s.Background(kit.Paper), s.BorderWidth(1), s.BorderColor(kit.Line),
					s.Gap(10), s.Align(s.Center),
				).Children(func() {
					kit.Text(fmt.Sprintf("%s · %d分", res.Grade, res.Score), 12, fg).Style(
						s.FontWeight(s.Bold), s.Background(bg), s.Padding(3, 9), s.Radius(6), s.NoWrap(true),
					)
					kit.Text(res.IP, 13, kit.Ink).Style(s.FontWeight(s.Bold), s.NoWrap(true))
					kit.Text(fmt.Sprintf("%s %s · %s", res.Code, res.City, res.NativeStatus), 12, kit.Muted).Style(
						s.NoWrap(true), s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip),
					)
					softBtn("查看明细", kit.Accent, kit.Pale, nil, func() {
						resCopy := res
						a.ipToolLabel.Set("固定出口测试")
						a.ipToolResult.Set(&resCopy)
						if a.navigate != nil {
							a.navigate(ToolIPID)
						}
					})
					ghostBtn("关闭", kit.Muted, nil, func() {
						a.chainTestResult.Set(nil)
					})
				})
			})
		})

		// Card 1: Port & relay policy
		ui.Column().Style(s.Of(cardStyle, s.Gap(12))).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
				toggleCheck("启用此固定端口", func() bool {
					idx := a.activeRuleIndex()
					rules := a.chainRules.Get()
					return idx >= 0 && idx < len(rules) && rules[idx].Enabled
				}, func() {
					a.commitRuleMetaFromInputs()
					idx := a.activeRuleIndexPeek()
					rules := a.chainRules.Peek()
					if idx < 0 {
						return
					}
					next := make([]donut.ChainRule, len(rules))
					copy(next, rules)
					next[idx].Enabled = !next[idx].Enabled
					a.chainRules.Set(next)
				})
				kit.Text("启用此固定端口", 13.5, kit.Ink).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
				ui.Spacer()
				ui.SelectNamed(a.ruleRelayMode, modeOpts, donut.RelayModeLabel).
					Label("中转策略").
					Style(s.Width(196), s.Height(32))
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
				kit.Text("名称", 12, kit.Muted).Style(s.NoWrap(true))
				ui.TextInput(a.ruleNameInput).
					Placeholder("例如 静态IP-美国").
					OnSubmit(a.commitRuleMetaFromInputs).
					Label("规则名称").
					Style(s.Grow(1), s.MinWidth(0), s.Height(34))
				kit.Text("端口", 12, kit.Muted).Style(s.NoWrap(true))
				ui.TextInput(a.rulePortInput).
					Placeholder("17900").
					OnSubmit(a.commitRuleMetaFromInputs).
					Label("本地端口").
					Style(s.Width(84), s.Height(34))
			})
			ui.Box().Style(s.Width(s.Fill), s.Padding(8, 12), s.Radius(8), s.Background(kit.Bg)).Children(func() {
				kit.Text(func() string {
					idx := a.activeRuleIndex()
					rules := a.chainRules.Get()
					mode := donut.RelayModeShortLabel(a.ruleRelayMode.Get())
					if idx < 0 || idx >= len(rules) {
						return ""
					}
					r := rules[idx]
					if len(r.Relays) > 0 {
						return fmt.Sprintf("链路：127.0.0.1:%d → %s-中转(%d·%s) → %s-出口(%d)", r.Port, r.Name, len(r.Relays), mode, r.Name, len(r.Exits))
					}
					return fmt.Sprintf("链路：127.0.0.1:%d → 直连 %s-出口(%d)", r.Port, r.Name, len(r.Exits))
				}, 12, kit.Muted).Style(s.NoWrap(true))
			})
		})

		// Card 2: Combined chained-route hops
		ui.Column().Style(s.Of(cardStyle, s.Gap(14))).Children(func() {
			a.hopSection("第 1 跳 · 入口中转", false, "留空则直连落地；从右侧点击「+入口」添加")
			hairline()
			a.hopSection("第 2 跳 · 落地出口", true, "从右侧点击「+出口 / 换」，或展开下方粘贴静态 IP")
		})

		// Card 3: Collapsible quick import drawer
		ui.Column().Style(s.Of(cardStyle, s.Padding(0), s.Gap(0))).Children(func() {
			ui.ButtonBase().Label("手动粘贴节点链接").Style(
				s.Width(s.Fill), s.Padding(12, 16), s.Radius(kit.CardRadius),
				s.Align(s.Center), s.Gap(8),
				s.Hover(s.Background(kit.Bg.Alpha(0.7))),
			).OnClick(func() {
				a.quickImportOpen.Set(!a.quickImportOpen.Peek())
			}).Children(func() {
				kit.Icon(plusIc, 14, kit.Accent)
				kit.Text("手动粘贴节点链接 / 替换静态 IP", 13, kit.Ink).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
				ui.Spacer()
				ui.Icon(func() *ui.SVG {
					if a.quickImportOpen.Get() {
						return chevronDown
					}
					return chevronRight
				}).Style(s.FontSize(15), s.TextColor(kit.Muted), s.NoShrink(true))
			})
			ui.Show(a.quickImportOpen, func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(0, 16, 16, 16), s.Gap(10)).Children(func() {
					hairline()
					ui.TextInput(a.quickNodeInput).
						Placeholder("粘贴 socks5:// / trojan:// / vless:// 或 Clash YAML").
						OnSubmit(func() { a.importQuickNodeToRule(true, false) }).
						Label("新节点链接").
						Style(s.Width(s.Fill), s.Height(34))
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						softBtn("加为入口", kit.Ink, kit.Bg, nil, func() { a.importQuickNodeToRule(false, false) })
						softBtn("加为出口", kit.Ink, kit.Bg, nil, func() { a.importQuickNodeToRule(true, false) })
						softBtn("替换全部出口", kit.Paper, kit.Accent, nil, func() { a.importQuickNodeToRule(true, true) })
					})
				})
			})
		})
	}

	if scrollSelf {
		ui.ScrollView().Style(s.Grow(11), s.MinWidth(0), s.Height(s.Fill), s.Gap(14)).Children(buildContent)
		return
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(buildContent)
}

func (a *App) hopSection(title string, asExit bool, emptyHint string) {
	itemsFn := func() []donut.ClashProxyItem {
		idx := a.activeRuleIndex()
		rules := a.chainRules.Get()
		if idx < 0 || idx >= len(rules) {
			return nil
		}
		if asExit {
			return rules[idx].Exits
		}
		return rules[idx].Relays
	}

	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			if asExit {
				stepBadge("2", kit.Accent, kit.Pale)
			} else {
				stepBadge("1", kit.Green, greenBg)
			}
			kit.Text(func() string { return fmt.Sprintf("%s（%d）", title, len(itemsFn())) }, 13.5, kit.Ink).Style(s.FontWeight(s.Semibold))
			ui.Spacer()
			ui.Show(func() bool { return len(itemsFn()) > 0 }, func() {
				ghostBtn("清空", kit.Muted, nil, func() { a.clearChainItems(asExit) })
			})
		})
		ui.Show(func() bool { return len(itemsFn()) == 0 }, func() {
			kit.Text(emptyHint, 12, kit.Muted).Style(s.Padding(4, 0, 2, 28))
		}, func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				ui.Dynamic(func() {
					items := itemsFn()
					for i, it := range items {
						pos := i
						item := it
						sub := fmt.Sprintf("%s · %s:%d", strings.ToUpper(item.Type), item.Server, item.Port)
						if item.Source != "" {
							sub = item.Source + " · " + sub
						}
						border := s.BorderWidth(0, 0, 1, 0)
						if pos == len(items)-1 {
							border = s.BorderWidth(0)
						}
						ui.Row().Style(
							s.Width(s.Fill), s.Padding(7, 8), s.Radius(8), s.Gap(10), s.Align(s.Center),
							border, s.BorderColor(kit.Line.Alpha(0.4)),
							s.Hover(s.Background(kit.Bg)),
						).Children(func() {
							ui.Box().Style(s.Width(20), s.Height(20), s.Radius(6), s.Background(kit.Bg), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
								kit.Text(fmt.Sprint(pos+1), 11, kit.Muted).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
							})
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
								kit.Text(item.Name, 12.5, kit.Ink).Tooltip(item.Name).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
								kit.Text(sub, 11.5, kit.Muted).Style(s.NoWrap(true))
							})
							kit.Small("上移", upIc, kit.Muted, func() { a.moveChainItem(asExit, pos, -1) })
							kit.Small("下移", downIc, kit.Muted, func() { a.moveChainItem(asExit, pos, 1) })
							kit.Small("移除", iconX, kit.Muted, func() { a.removeChainItem(asExit, pos) })
						})
					}
				})
			})
		})
	})
}

func (a *App) chainLibrary(fill bool) {
	filteredSrc := ui.NewMemoFunc(a.filteredClashProxies, nil)
	sourceIDs := ui.NewMemoFunc(func() []string {
		srcs := a.clashSources.Get()
		ids := make([]string, len(srcs))
		for i, src := range srcs {
			ids[i] = src.ID
		}
		return ids
	}, nil)
	relayKeys := ui.NewMemoFunc(func() map[string]bool {
		idx := a.activeRuleIndex()
		rules := a.chainRules.Get()
		out := map[string]bool{}
		if idx >= 0 && idx < len(rules) {
			for _, it := range rules[idx].Relays {
				out[donut.ProxyMatchKey(it)] = true
			}
		}
		return out
	}, nil)
	exitKeys := ui.NewMemoFunc(func() map[string]bool {
		idx := a.activeRuleIndex()
		rules := a.chainRules.Get()
		out := map[string]bool{}
		if idx >= 0 && idx < len(rules) {
			for _, it := range rules[idx].Exits {
				out[donut.ProxyMatchKey(it)] = true
			}
		}
		return out
	}, nil)

	attrs := []s.Attr{
		s.Radius(kit.CardRadius), s.Background(kit.Paper), s.BorderWidth(1), s.BorderColor(kit.Line),
		s.Padding(16, 18), s.Gap(12), s.MinWidth(0), s.Overflow(s.Clip),
	}
	if fill {
		attrs = append(attrs, s.Grow(10), s.Height(s.Fill), s.MinHeight(0))
	} else {
		attrs = append(attrs, s.Width(s.Fill), s.Height(280), s.NoShrink(true))
	}

	ui.Column().Style(attrs...).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			kit.Text("订阅节点库", 13.5, kit.Ink).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
			ui.Spacer()
			ui.Show(func() bool { return len(a.clashSources.Get()) > 0 }, func() {
				ui.SelectNamed(a.selectedSourceID, sourceIDs, func(id string) string {
					for _, src := range a.clashSources.Peek() {
						if src.ID == id {
							return fmt.Sprintf("%s (%d)", src.Name, len(src.Proxies))
						}
					}
					return "选择订阅"
				}).Label("订阅来源").Style(s.Width(180), s.Height(32))
			})
		})
		ui.SearchField(a.sourceQuery).
			Placeholder("搜索节点名、协议、地址").
			Label("搜索订阅节点").
			Style(s.Width(s.Fill), s.Height(34))

		ui.Show(func() bool { return len(filteredSrc.Get()) > 0 }, func() {
			ui.List(filteredSrc, func(p donut.ClashProxyItem) string { return p.ID }, func(item donut.ClashProxyItem, r ui.ListRow) {
				key := donut.ProxyMatchKey(item)
				inRelay := func() bool { return relayKeys.Get()[key] }
				inExit := func() bool { return exitKeys.Get()[key] }
				sub := fmt.Sprintf("%s · %s:%d", strings.ToUpper(item.Type), item.Server, item.Port)
				if item.OrigDialer != "" {
					sub += " · 原链式"
				}
				ui.Row().Style(
					s.Width(s.Fill), s.Height(58), s.Padding(0, 12), s.Gap(10), s.Align(s.Center),
					s.BorderWidth(0, 0, 1, 0), s.BorderColor(kit.Line.Alpha(0.45)),
					s.When(inRelay, s.Background(greenBg.Alpha(0.45))),
					s.When(inExit, s.Background(kit.Pale.Alpha(0.55))),
				).Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2), s.Overflow(s.Clip)).Children(func() {
						kit.Text(item.Name, 12.5, kit.Ink).Tooltip(item.Name).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
						kit.Text(sub, 11.5, kit.Muted).Style(s.NoWrap(true))
					})
					rFg := func() s.Color {
						if inRelay() {
							return kit.Green
						}
						return kit.Muted
					}
					rLbl := func() string {
						if inRelay() {
							return "✓入口"
						}
						return "+入口"
					}
					ui.ButtonBase().Label(rLbl).Style(
						s.Radius(6), s.Padding(0, 9), s.Height(28), s.Align(s.Center), s.Justify(s.Center),
						s.Background(kit.Bg), s.NoShrink(true),
						s.Hover(s.Background(kit.Pale)),
						s.When(inRelay, s.Background(greenBg)),
					).OnClick(func() { a.toggleProxyInActiveRule(item, false) }).Children(func() {
						ui.Text(rLbl).Style(s.FontSize(11.5), s.TextColor(rFg), s.FontWeight(s.Semibold), s.NoWrap(true))
					})

					eFg := func() s.Color {
						if inExit() {
							return kit.Accent
						}
						return kit.Muted
					}
					eLbl := func() string {
						if inExit() {
							return "✓出口"
						}
						return "+出口"
					}
					ui.ButtonBase().Label(eLbl).Style(
						s.Radius(6), s.Padding(0, 9), s.Height(28), s.Align(s.Center), s.Justify(s.Center),
						s.Background(kit.Bg), s.NoShrink(true),
						s.Hover(s.Background(kit.Pale)),
						s.When(inExit, s.Background(kit.Pale)),
					).OnClick(func() { a.toggleProxyInActiveRule(item, true) }).Children(func() {
						ui.Text(eLbl).Style(s.FontSize(11.5), s.TextColor(eFg), s.FontWeight(s.Semibold), s.NoWrap(true))
					})

					softBtn("换", kit.Muted, kit.Bg, nil, func() { a.addProxyToActiveRule(item, true, true) })
				})
			}).RowHeight(58).RowLabel(func(p donut.ClashProxyItem) string { return p.Name }).Label("订阅节点列表").Style(s.Grow(1), s.Width(s.Fill))
		}, func() {
			msg := func() string {
				if len(a.clashSources.Get()) > 0 {
					return "没有匹配的节点"
				}
				return "未加载到 Clash Verge 节点"
			}
			ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(6)).Children(func() {
				kit.Text(msg, 13, kit.Muted).Style(s.FontWeight(s.Semibold))
				kit.Text("可点击上方「选择目录」或「重新读取」", 12, kit.Muted)
			})
		})
	})
}
