package authui

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"dailytools/internal/kit"
	"dailytools/internal/totp"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) View() {
	c := ui.Current()
	c.SetTheme(kit.Theme)
	size := c.Size()

	// On-demand timer for inline code expansion on the dedicated Accounts page.
	// Zero background work runs while browsing collapsed account cards.
	ui.Effect(func() {
		if a.page.Get() != modeList {
			return
		}
		key := a.open2FAKey.Get()
		if key == "" {
			return
		}
		_ = a.accounts.Get()
		if _, ok := a.lookupInlinePeek(key); !ok {
			return
		}
		now := a.tick.Get()
		wait := time.Second - time.Duration(now.Nanosecond())
		cancel := c.After(wait, func() {
			a.tick.Set(a.clock())
		})
		ui.OnCleanup(cancel)
	})

	padY := func() float32 {
		if size.Get().Height < 620 {
			return kit.CompactPadY
		}
		return kit.PagePadY
	}
	padX := func() float32 {
		if size.Get().Width < 660 {
			return kit.CompactPadX
		}
		return kit.PagePadX
	}
	gap := func() float32 {
		if size.Get().Height < 620 {
			return 11
		}
		return 15
	}

	ui.ScrollView().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(kit.Bg),
		s.Dynamic(func() s.Attr {
			return s.Padding(padY(), padX())
		}),
	).Children(func() {
		ui.Column().Style(
			s.Width(s.Fill),
			s.MaxWidth(900),
			s.Gap(gap),
		).Children(func() {
			kit.PageHeader("2FA 验证器", func() {
				kit.StatusPill("离线运行", lock, kit.Green, greenBg)
			})
			a.switcher()
			ui.Show(func() bool { return a.problem.Get() != "" }, func() {
				kit.Text(a.problem, 13, kit.Danger)
			})
			ui.Show(func() bool { return a.page.Get() == modeList }, func() {
				a.accountsPage(c)
			}, func() {
				ui.Show(func() bool { return a.page.Get() == modeTemp }, func() {
					a.input()
				}, func() {
					a.accountHeader()
				})
				ui.Show(func() bool {
					_, err := a.current()
					return err != nil
				}, func() {
					kit.Text(func() string {
						_, err := a.current()
						if err != nil {
							return err.Error()
						}
						return ""
					}, 13, kit.Danger)
				})
				a.card()
				a.verify()
			})
		})
	})

	a.dialogs()
}

func (a *App) switcher() {
	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
		tab := func(label string, sym *ui.SVG, active func() bool, showCount bool, onClick func()) {
			fg := func() s.Color {
				if active() {
					return kit.Accent
				}
				return kit.Muted
			}
			ui.ButtonBase().Label(label).Style(
				s.Height(36),
				s.Radius(9),
				s.Gap(7),
				s.Padding(0, 12),
				s.Align(s.Center),
				s.Hover(s.Background(kit.Paper)),
				s.When(active, s.Background(kit.Pale)),
			).OnClick(onClick).Children(func() {
				ui.Icon(sym).Style(s.FontSize(16), s.TextColor(fg), s.NoShrink(true))
				ui.Text(label).Style(s.FontSize(14), s.TextColor(fg), s.FontWeight(s.Semibold), s.NoWrap(true))
				if showCount {
					ui.Text(func() string {
						return fmt.Sprint(len(a.accounts.Get()) + len(a.linkedItems()))
					}).Style(s.FontSize(12), s.TextColor(fg), s.NoWrap(true))
				}
			})
		}

		tab("临时验证", bolt, func() bool { return a.page.Get() == modeTemp }, false, func() {
			if a.page.Peek() != modeTemp {
				a.selectAccount(-1)
			}
		})
		tab("我的账户", inbox, func() bool { return a.page.Get() != modeTemp }, true, a.openListPage)
		ui.Spacer()
		ui.Show(func() bool { return a.page.Get() == modeTemp }, func() {
			kit.ActionDyn("保存账户", plus, kit.Paper, kit.Accent, func() bool {
				item, err := a.current()
				return err == nil && item.Valid() && a.store != nil
			}, a.openSaveDialog)
		})
		ui.Show(func() bool { return a.page.Get() == modeList }, func() {
			kit.Action("添加账户", plus, kit.Paper, kit.Accent, func() {
				a.selectAccount(-1)
			})
		})
	})
}

func tagColors(tag string) (fg, bg s.Color) {
	norm := totp.NormalizeTag(tag)
	switch norm {
	case "ChatGPT":
		return kit.Green, greenBg
	case untaggedKey:
		return kit.Muted, grayBg
	default:
		return kit.Accent, kit.Pale
	}
}

func (a *App) accountsPage(c *ui.Context) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
		ui.SearchField(a.query).
			Placeholder("搜索账户名称或类型标注").
			Label("搜索账户").
			Style(s.Width(s.Fill), s.Height(38))

		// Tag filter bar.
		ui.Dynamic(func() {
			saved := a.accounts.Get()
			linked := a.linkedItems()
			if len(saved) == 0 && len(linked) == 0 {
				return
			}
			counts := map[string]int{}
			var order []string
			addTag := func(raw string) {
				t := totp.NormalizeTag(raw)
				if t == "" {
					counts[untaggedKey]++
					return
				}
				if counts[t] == 0 {
					order = append(order, t)
				}
				counts[t]++
			}
			for _, it := range saved {
				addTag(it.Tag)
			}
			for _, it := range linked {
				t := it.Badge
				if strings.TrimSpace(t) == "" {
					t = "ChatGPT"
				}
				addTag(t)
			}
			// Keep "ChatGPT" first when present, then custom tags alphabetically.
			slices.SortFunc(order, func(x, y string) int {
				if x == "ChatGPT" && y != "ChatGPT" {
					return -1
				}
				if y == "ChatGPT" && x != "ChatGPT" {
					return 1
				}
				return strings.Compare(strings.ToLower(x), strings.ToLower(y))
			})
			if counts[untaggedKey] > 0 {
				order = append(order, untaggedKey)
			}

			ui.Row().Style(
				s.Width(s.Fill),
				s.Padding(9, 12),
				s.Gap(6),
				s.Radius(kit.CardRadius),
				s.Background(kit.Paper),
				s.BorderWidth(1),
				s.BorderColor(kit.Line),
				s.Align(s.Center),
				s.Wrap(true),
			).Children(func() {
				kit.Text("类型筛选", 12, kit.Muted).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
				for _, t := range order {
					lbl := t
					display := t
					if t == untaggedKey {
						display = "未标注"
					}
					checked := func() bool { return a.filterTags.Get()[lbl] }
					tagCheckbox(display, fmt.Sprintf("(%d)", counts[lbl]), "筛选 "+display, lbl, checked, func() {
						a.toggleFilterTag(lbl)
					})
				}
				ui.Show(func() bool {
					return hasActiveTagFilter(a.filterTags.Get()) || strings.TrimSpace(a.query.Get()) != ""
				}, func() {
					ui.ButtonBase().Label("清空筛选").Style(
						s.Height(26), s.Padding(0, 8), s.Radius(7),
						s.Align(s.Center), s.Hover(s.Background(kit.Bg)),
					).OnClick(func() {
						a.filterTags.Set(map[string]bool{})
						a.query.Set("")
					}).Children(func() {
						kit.Text("清空筛选", 12, kit.Accent).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
					})
				})
			})
		})

		// Account cards list (standalone + ChatGPT vault referenced entries).
		ui.Dynamic(func() {
			saved := a.accounts.Get()
			linked := a.linkedItems()
			if len(saved) == 0 && len(linked) == 0 {
				ui.Column().Style(
					s.Width(s.Fill),
					s.MinHeight(220),
					s.Radius(kit.CardRadius),
					s.Background(kit.Paper),
					s.BorderWidth(1),
					s.BorderColor(kit.Line),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.Gap(12),
					s.Padding(28),
				).Children(func() {
					ui.Box().Style(s.Width(48), s.Height(48), s.Radius(999), s.Background(kit.Pale), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						kit.Icon(inbox, 22, kit.Accent)
					})
					kit.Text("暂无已保存账户", 15, kit.Ink).Style(s.FontWeight(s.Bold))
					kit.Text("在「临时验证」中输入密钥并保存，或在「Codex → ChatGPT 账号」中添加带 2FA 密钥的账号（将自动引用并标注 ChatGPT）。", 12.5, kit.Muted)
				})
				return
			}

			q := strings.ToLower(strings.TrimSpace(a.query.Get()))
			filters := a.filterTags.Get()
			type rowEntry struct {
				isLinked bool
				savedIdx int
				savedAcc totp.Account
				linkAcc  LinkedAccount
			}
			var matched []rowEntry
			for i, it := range saved {
				t := totp.NormalizeTag(it.Tag)
				if !matchesTagFilter(t, filters) {
					continue
				}
				if q != "" && !strings.Contains(strings.ToLower(it.Name+" "+t), q) {
					continue
				}
				matched = append(matched, rowEntry{savedIdx: i, savedAcc: it})
			}
			for _, it := range linked {
				t := totp.NormalizeTag(it.Badge)
				if t == "" {
					t = "ChatGPT"
				}
				if !matchesTagFilter(t, filters) {
					continue
				}
				if q != "" && !strings.Contains(strings.ToLower(it.Name+" "+t), q) {
					continue
				}
				matched = append(matched, rowEntry{isLinked: true, linkAcc: it})
			}

			if len(matched) == 0 {
				ui.Column().Style(
					s.Width(s.Fill),
					s.MinHeight(160),
					s.Radius(kit.CardRadius),
					s.Background(kit.Paper),
					s.BorderWidth(1),
					s.BorderColor(kit.Line),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.Gap(8),
					s.Padding(24),
				).Children(func() {
					kit.Text("没有匹配的账户", 15, kit.Ink).Style(s.FontWeight(s.Bold))
					kit.Text("请调整搜索关键词或类型筛选。", 12.5, kit.Muted)
				})
				return
			}

			ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
				for _, entry := range matched {
					if entry.isLinked {
						a.accountListCard(c, "linked:"+entry.linkAcc.ID, entry.linkAcc.Name, entry.linkAcc.Badge, entry.linkAcc.Account, true, -1, entry.linkAcc.ID)
					} else {
						a.accountListCard(c, "saved:"+entry.savedAcc.Name, entry.savedAcc.Name, entry.savedAcc.Tag, entry.savedAcc, false, entry.savedIdx, "")
					}
				}
			})
		})
	})
}

func (a *App) accountListCard(c *ui.Context, inlineKey, displayName, rawTag string, totpAcc totp.Account, isLinked bool, savedIdx int, linkedID string) {
	normTag := totp.NormalizeTag(rawTag)
	if isLinked && normTag == "" {
		normTag = "ChatGPT"
	}
	isExpanded := func() bool { return a.open2FAKey.Get() == inlineKey }

	ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(13, 16),
		s.Gap(10),
		s.Radius(kit.CardRadius),
		s.Background(kit.Paper),
		s.BorderWidth(1),
		s.BorderColor(kit.Line),
		s.When(isExpanded, s.BorderColor(kit.Accent.Alpha(0.6))),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			// Clickable account title opens the full detail view.
			ui.ButtonBase().Label(displayName).Style(
				s.Grow(1), s.MinWidth(180), s.Gap(8), s.Align(s.Center), s.Justify(s.Start),
				s.Padding(2, 4), s.Radius(7), s.Hover(s.Background(kit.Bg)),
			).OnClick(func() {
				if isLinked {
					a.UseLinked(linkedID)
				} else {
					a.selectAccount(savedIdx)
				}
			}).Children(func() {
				icColor := kit.Accent
				if isLinked {
					icColor = kit.Green
				}
				kit.Icon(key, 16, icColor)
				kit.Text(displayName, 14.5, kit.Ink).Tooltip(displayName).Style(s.FontWeight(s.Bold), s.NoWrap(true), s.MinWidth(0))
				if normTag != "" {
					fg, bg := tagColors(normTag)
					kit.StatusPill(normTag, nil, fg, bg)
				}
				if isLinked {
					kit.Text("引用", 11, kit.Muted).Tooltip("引自 ChatGPT 账号库，不重复存储").Style(
						s.Padding(2, 6), s.Radius(5), s.Background(grayBg), s.NoWrap(true),
					)
				}
			})

			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				toggleLbl := func() string {
					if isExpanded() {
						return "收起动态码"
					}
					return "查看动态码"
				}
				ui.ButtonBase().Label(toggleLbl).Style(
					s.Height(28), s.Padding(0, 10), s.Radius(7), s.Gap(4),
					s.Align(s.Center), s.Justify(s.Center),
					s.Background(kit.Pale), s.NoShrink(true),
					s.Hover(s.Background(kit.PaleHover)),
				).OnClick(func() {
					a.toggleInline2FA(inlineKey)
				}).Children(func() {
					kit.Icon(Icon, 13.5, kit.Accent)
					kit.Text(toggleLbl, 12, kit.Accent).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
				})
				if isLinked {
					if a.openLinkedOwner != nil {
						kit.Small("管理账号", edit, kit.Muted, func() {
							a.openLinkedOwner(linkedID)
						})
					}
				} else {
					kit.Small("编辑", edit, kit.Muted, func() {
						a.openEditDialog(savedIdx)
					})
					kit.Small("删除账户", trash, kit.Danger, func() {
						a.deleteTarget.Set(savedIdx)
						a.deleting.Set(true)
					})
				}
			})
		})

		ui.Show(isExpanded, func() {
			a.inlineCodeBar(c, inlineKey, totpAcc)
		})
	})
}

func miniDial(p *ui.Painter, r ui.Rect, fraction float64, urgent bool) {
	x, y := r.X+r.W/2, r.Y+r.H/2
	radius := float32(15)
	ring := func(f float64, color s.Color) {
		var path ui.Path
		n := int(math.Ceil(f * 64))
		if n < 1 {
			return
		}
		for i := 0; i <= n; i++ {
			angle := float64(i) * 2 * math.Pi / float64(n) * f
			px, py := x+radius*float32(math.Sin(angle)), y-radius*float32(math.Cos(angle))
			if i == 0 {
				path.MoveTo(px, py)
			} else {
				path.LineTo(px, py)
			}
		}
		p.StrokePath(&path, 3, color)
	}
	ring(1, s.RGBA(255, 255, 255, 0.24))
	if fraction > 0 {
		color := s.Hex("#8DF2DD")
		if urgent {
			color = s.Hex("#FFD08B")
		}
		ring(fraction, color)
	}
}

func (a *App) inlineCodeBar(c *ui.Context, inlineKey string, totpAcc totp.Account) {
	var dialEl ui.Element
	ui.Effect(func() {
		_ = a.tick.Get()
		if dialEl.Valid() {
			dialEl.Repaint()
		}
	})
	codeText := func() string {
		code, _ := totpAcc.Current(a.tick.Get())
		if len(code) >= 2 {
			mid := len(code) / 2
			return code[:mid] + " " + code[mid:]
		}
		return code
	}
	leftNum := func() string {
		_, left := totpAcc.Current(a.tick.Get())
		if left <= 0 {
			return "--"
		}
		return fmt.Sprint(left)
	}
	copied := func() bool { return a.copiedInline.Get() == inlineKey }

	ui.Row().Style(
		s.Width(s.Fill),
		s.Padding(9, 13),
		s.Radius(10),
		s.Gap(12),
		s.Align(s.Center),
		s.Wrap(true),
		ui.GradientFill(ui.LinearGradient{
			From:  s.Hex("#233EAB"),
			To:    s.Hex("#4678FA"),
			Angle: 112,
		}),
	).Children(func() {
		ui.Column().Ref(&dialEl).Style(
			s.Width(36), s.Height(36), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		).Draw(func(p *ui.Painter, r ui.Rect) {
			_, left := totpAcc.Current(a.tick.Peek())
			period := totpAcc.Period
			if period <= 0 {
				period = 30
			}
			miniDial(p, r, float64(left)/float64(period), left <= 5)
		}).Children(func() {
			kit.Text(leftNum, 11.5, kit.Paper).Style(s.FontWeight(s.Bold), s.NoWrap(true))
		})
		ui.Column().Style(s.Gap(1), s.NoShrink(true)).Children(func() {
			kit.Text("动态验证码", 11, s.RGBA(255, 255, 255, 0.88)).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
			kit.Text(fmt.Sprintf("%s · %d 位 · %ds", totpAcc.Algorithm, totpAcc.Digits, totpAcc.Period), 10.5, s.RGBA(255, 255, 255, 0.7)).Style(s.NoWrap(true))
		})
		kit.Text(codeText, 22, kit.Paper).Style(s.Font("Consolas"), s.FontWeight(s.Bold), s.LetterSpacing(1.5), s.NoWrap(true), s.Grow(1))
		ui.ButtonBase().Label("复制动态码").Style(
			s.Height(28), s.Padding(0, 11), s.Radius(7), s.Gap(4),
			s.Align(s.Center), s.Justify(s.Center),
			s.Background(kit.Paper), s.NoShrink(true),
			s.Hover(s.Background(kit.PaleHover)),
		).OnClick(func() {
			fresh, _ := totpAcc.Current(a.clock())
			if fresh != "" {
				a.clip.WriteText(fresh)
				a.copiedInline.Set(inlineKey)
				if a.inlineCancel != nil {
					a.inlineCancel()
				}
				a.inlineCancel = c.After(1500*time.Millisecond, func() {
					a.copiedInline.Set("")
					a.inlineCancel = nil
				})
			}
		}).Children(func() {
			ic := func() *ui.SVG {
				if copied() {
					return check
				}
				return copyIcon
			}
			lbl := func() string {
				if copied() {
					return "已复制"
				}
				return "复制动态码"
			}
			ui.Icon(ic).Style(s.FontSize(12.5), s.TextColor(kit.AccentDark))
			kit.Text(lbl, 12, kit.AccentDark).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
		})
	})
}

func (a *App) accountHeader() {
	selectedItem := func() (totp.Account, bool) {
		idx := a.selected.Get()
		list := a.accounts.Get()
		if idx >= 0 && idx < len(list) {
			return list[idx], true
		}
		return totp.Account{}, false
	}
	title := func() string {
		if it, ok := a.activeLinked(); ok {
			return it.Name
		}
		if it, ok := selectedItem(); ok {
			return it.Name
		}
		return ""
	}
	badgeText := func() string {
		if it, ok := a.activeLinked(); ok {
			if t := totp.NormalizeTag(it.Badge); t != "" {
				return t
			}
			return "ChatGPT"
		}
		if it, ok := selectedItem(); ok {
			return totp.NormalizeTag(it.Tag)
		}
		return ""
	}
	meta := func() string {
		if it, ok := a.activeLinked(); ok {
			return fmt.Sprintf("引自 ChatGPT 账号 · 不重复存储    ·    %s    ·    %d 位    ·    %d 秒", it.Account.Algorithm, it.Account.Digits, it.Account.Period)
		}
		if it, ok := selectedItem(); ok {
			return fmt.Sprintf("已加密保存    ·    %s    ·    %d 位    ·    %d 秒", it.Algorithm, it.Digits, it.Period)
		}
		return ""
	}
	isLinked := func() bool {
		_, ok := a.activeLinked()
		return ok
	}

	ui.Row().Style(
		s.Width(s.Fill),
		s.Gap(8),
		s.Height(75),
		s.Padding(0, 15),
		s.Background(kit.Paper),
		s.BorderWidth(1),
		s.BorderColor(kit.Line),
		s.Radius(12),
		s.Align(s.Center),
	).Children(func() {
		kit.Small("返回列表", backIc, kit.Muted, a.openListPage)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(5)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				kit.Text(title, 17, kit.Ink).Tooltip(title).Style(s.FontWeight(s.Bold), s.NoWrap(true), s.MinWidth(0))
				ui.Show(func() bool { return badgeText() != "" }, func() {
					ui.Dynamic(func() {
						if b := badgeText(); b != "" {
							fg, bg := tagColors(b)
							kit.StatusPill(b, nil, fg, bg)
						}
					})
				})
			})
			kit.Text(meta, 13, kit.Muted).Style(s.NoWrap(true))
		})
		ui.Show(isLinked, func() {
			if a.openLinkedOwner != nil {
				kit.Action("管理账号", nil, kit.Accent, kit.Pale, func() {
					if it, ok := a.activeLinkedPeek(); ok {
						a.openLinkedOwner(it.ID)
					}
				})
			}
		}, func() {
			kit.Small("编辑", edit, kit.Muted, func() {
				idx := a.selected.Peek()
				if idx >= 0 {
					a.openEditDialog(idx)
				}
			})
			kit.Small("删除账户", trash, kit.Danger, func() {
				a.deleteTarget.Set(a.selected.Peek())
				a.deleting.Set(true)
			})
		})
	})
}

func (a *App) input() {
	ui.Column().Style(s.Width(s.Fill), s.Gap(9)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(32), s.Gap(7), s.Align(s.Center)).Children(func() {
			kit.Icon(key, 17, kit.Muted)
			kit.Text("验证密钥", 14, kit.Ink).Style(s.FontWeight(s.Semibold))
			ui.Spacer()
			ui.Show(func() bool { return a.secret.Get() == "" }, func() {
				kit.Text("临时使用，不自动保存", 12, kit.Muted)
			}, func() {
				kit.Small("清空密钥", trash, kit.Muted, func() {
					a.selectAccount(-1)
				})
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(9), s.Align(s.Center)).Children(func() {
			ui.Row().Style(
				s.Grow(1),
				s.MinWidth(0),
				s.Radius(10),
				s.Background(kit.Paper),
				s.BorderWidth(1),
				s.BorderColor(kit.Line),
				s.Padding(4, 6, 4, 14),
				s.Height(46),
				s.Align(s.Center),
			).Children(func() {
				ui.Dynamic(func() {
					_ = a.generation.Get()
					ui.TextInputBase(a.secret).
						Placeholder("输入 Base32 密钥或 otpauth:// 链接").
						Password(func() bool { return !a.reveal.Get() }).
						OnChange(func() {
							a.resetCheck()
						}).
						Label("输入密钥").
						Style(s.Grow(1), s.MinWidth(0), s.Height(34))
				})
				caption := func() string {
					if a.reveal.Get() {
						return "隐藏密钥"
					}
					return "显示密钥"
				}
				ic := func() *ui.SVG {
					if a.reveal.Get() {
						return hide
					}
					return eye
				}
				ui.ButtonBase().Label(caption).Tooltip(caption).Style(
					s.Width(32),
					s.Height(32),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.Radius(7),
					s.NoShrink(true),
					s.Hover(s.Background(kit.Pale)),
				).OnClick(func() {
					a.reveal.Set(!a.reveal.Peek())
				}).Children(func() {
					ui.Icon(ic).Style(s.FontSize(18), s.TextColor(kit.Muted))
				})
			})
			kit.Action("粘贴", paste, kit.Accent, kit.Pale, func() {
				text := strings.TrimSpace(a.clip.ReadText())
				if text != "" {
					a.selectAccount(-1)
					a.secret.Set(text)
					a.tick.Set(a.clock())
				}
			})
		})
	})
}

func (a *App) verify() {
	placeholder := func() string {
		item, err := a.current()
		n := 6
		if err == nil && item.Digits != 0 {
			n = item.Digits
		}
		return fmt.Sprintf("输入需要核对的 %d 位验证码", n)
	}
	ready := func() bool {
		item, err := a.current()
		return err == nil && item.Valid() && strings.TrimSpace(a.candidate.Get()) != ""
	}
	doCheck := func() {
		item, err := a.currentPeek()
		if err != nil || !item.Valid() || strings.TrimSpace(a.candidate.Peek()) == "" {
			return
		}
		now := a.clock()
		a.tick.Set(now)
		a.checked.Set(now)
	}
	statusMsg := func() string {
		checked := a.checked.Get()
		item, err := a.current()
		now := a.tick.Get()
		if checked.IsZero() || err != nil || !item.Valid() {
			return "仅核对当前时间段的验证码，请确保电脑时间准确。"
		}
		if checked.Unix()/int64(item.Period) != now.Unix()/int64(item.Period) {
			return "验证码已刷新，请重新核对。"
		}
		if item.Matches(a.candidate.Get(), now) {
			return "验证通过，与当前动态码一致。"
		}
		return "验证码不匹配，请检查密钥、验证码和系统时间。"
	}
	statusColor := func() s.Color {
		checked := a.checked.Get()
		item, err := a.current()
		now := a.tick.Get()
		if checked.IsZero() || err != nil || !item.Valid() {
			return kit.Muted
		}
		if checked.Unix()/int64(item.Period) != now.Unix()/int64(item.Period) {
			return kit.Muted
		}
		if item.Matches(a.candidate.Get(), now) {
			return kit.Green
		}
		return kit.Danger
	}

	ui.Column().Style(
		s.Width(s.Fill),
		s.Radius(15),
		s.Background(kit.Paper),
		s.BorderWidth(1),
		s.BorderColor(kit.Line),
		s.Padding(20, 22),
		s.Gap(12),
	).Children(func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			kit.Text("核对验证码", 16, kit.Ink).Style(s.FontWeight(s.Bold))
			kit.Text("可选", 12, kit.Muted).Style(s.Background(kit.Bg), s.Padding(3, 7), s.Radius(6))
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Dynamic(func() {
				_ = a.generation.Get()
				ui.TextInput(a.candidate).
					Placeholder(placeholder).
					OnChange(func() {
						a.checked.Set(time.Time{})
					}).
					OnSubmit(doCheck).
					Label("待核对验证码").
					Style(s.Grow(1), s.MinWidth(0), s.Height(40), s.Padding(0, 12))
			})
			kit.ActionDyn("核对", check, kit.Paper, kit.Accent, ready, doCheck)
		})
		ui.Text(statusMsg).Style(s.FontSize(13), s.TextColor(statusColor))
	})
}

func (a *App) dialogs() {
	ui.Dialog(a.editing, func(panel ui.Element) {
		ui.Column().Style(s.Width(385), s.Gap(13), s.Padding(8)).Children(func() {
			title := func() string {
				if a.editTarget.Get() >= 0 {
					return "编辑账户"
				}
				return "保存账户"
			}
			kit.Text(title, 20, kit.Ink).Style(s.FontWeight(s.Bold))
			kit.Text("名称、标注和密钥将使用当前 Windows 用户加密保存。", 13, kit.Muted)

			ui.Column().Style(s.Gap(5), s.Width(s.Fill)).Children(func() {
				kit.Text("账户名称", 12, kit.Ink).Style(s.FontWeight(s.Semibold))
				ui.TextInput(a.name).
					Placeholder("账户名称，例如 工作邮箱").
					OnSubmit(a.save).
					AutoFocus().
					Label("账户名称").
					Style(s.Height(39), s.Width(s.Fill), s.Padding(0, 11))
			})

			ui.Column().Style(s.Gap(6), s.Width(s.Fill)).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					kit.Icon(tagIc, 13, kit.Muted)
					kit.Text("类型标注（可选）", 12, kit.Ink).Style(s.FontWeight(s.Semibold))
				})
				ui.TextInput(a.tag).
					Placeholder("例如 ChatGPT，或留空").
					OnSubmit(a.save).
					Label("类型标注").
					Style(s.Height(39), s.Width(s.Fill), s.Padding(0, 11))
				ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
					kit.Text("快捷标注：", 11.5, kit.Muted)
					for _, preset := range TagPresets {
						p := preset
						active := func() bool {
							return strings.EqualFold(strings.TrimSpace(a.tag.Get()), p)
						}
						ui.ButtonBase().Label("标注 " + p).Style(
							s.Height(24), s.Padding(0, 9), s.Radius(999),
							s.Align(s.Center), s.Justify(s.Center),
							s.BorderWidth(1), s.BorderColor(dotBorder),
							s.Background(kit.Paper),
							s.When(active, s.Background(greenBg), s.BorderColor(kit.Green.Alpha(0.55))),
						).OnClick(func() {
							if active() {
								a.tag.Set("")
							} else {
								a.tag.Set(p)
							}
						}).Children(func() {
							ui.Text(p).Style(s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(func() s.Color {
								if active() {
									return kit.Green
								}
								return kit.Ink
							}))
						})
					}
				})
			})

			ui.Show(func() bool { return a.formError.Get() != "" }, func() {
				kit.Text(a.formError, 13, kit.Danger)
			})
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(10)).Children(func() {
				kit.Action("取消", nil, kit.Ink, kit.Bg, func() {
					a.editing.Set(false)
				})
				kit.Action("保存", nil, kit.Paper, kit.Accent, a.save)
			})
		})
	})

	ui.AlertDialog(
		a.deleting,
		"删除账户？",
		func() string {
			idx := a.deleteTarget.Get()
			if idx < 0 {
				idx = a.selected.Get()
			}
			list := a.accounts.Get()
			if idx >= 0 && idx < len(list) {
				return "将移除「" + list[idx].Name + "」的本地密钥。请确认已有备份或其他登录方式。"
			}
			return "将移除本地密钥。请确认已有备份或其他登录方式。"
		},
		ui.AlertButton{Label: "删除", Destructive: true, OnClick: a.remove},
		ui.AlertButton{Label: "取消"},
	)
}

func tagCheckbox(display, suffix, label, tag string, checked func() bool, onClick func()) {
	fg, bg := tagColors(tag)
	ui.ButtonBase().Label(label).Role(ui.RoleCheckBox).Style(
		s.Height(28),
		s.Padding(0, 8, 0, 6),
		s.Gap(5),
		s.Radius(7),
		s.Align(s.Center),
		s.BorderWidth(1),
		s.BorderColor(dotBorder),
		s.Background(kit.Paper),
		s.NoShrink(true),
		s.Hover(s.Background(kit.Bg)),
		s.When(checked, s.Background(bg), s.BorderColor(fg.Alpha(0.55))),
	).OnClick(onClick).Children(func() {
		ui.Box().Style(
			s.Width(14), s.Height(14), s.Radius(4),
			s.Align(s.Center), s.Justify(s.Center),
			s.BorderWidth(1), s.BorderColor(dotBorder),
			s.Background(kit.Paper),
			s.NoShrink(true),
			s.When(checked, s.Background(fg), s.BorderColor(fg)),
		).Children(func() {
			ui.Show(checked, func() {
				kit.Icon(check, 10, kit.Paper)
			})
		})
		ui.Text(display).Style(
			s.FontSize(12),
			s.FontWeight(s.Semibold),
			s.NoWrap(true),
			s.TextColor(func() s.Color {
				if checked() {
					return fg
				}
				return kit.Ink
			}),
		)
		if suffix != "" {
			kit.Text(suffix, 11, kit.Muted).Style(s.NoWrap(true))
		}
	})
}
