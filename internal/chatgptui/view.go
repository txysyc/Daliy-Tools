package chatgptui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"dailytools/internal/chatgpt"
	"dailytools/internal/kit"
	"dailytools/internal/totp"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) View() {
	c := ui.Current()
	c.SetTheme(kit.Theme)
	size := c.Size()

	// Tick once per second ONLY while the user explicitly expanded one account's 2FA panel.
	// Zero background timers or HMAC calculations run when all 2FA panels are collapsed.
	ui.Effect(func() {
		id := a.open2FAID.Get()
		if id == "" {
			return
		}
		list := a.accounts.Get()
		idx := findByID(list, id)
		if idx < 0 {
			return
		}
		if _, ok := list[idx].ParseTOTP(); !ok {
			return
		}
		now := a.tick.Get()
		wait := time.Second - time.Duration(now.Nanosecond())
		cancel := c.After(wait, func() {
			a.tick.Set(a.clock())
		})
		ui.OnCleanup(cancel)
	})

	compact := func() bool {
		sz := size.Get()
		return sz.Width < 660 || sz.Height < 620
	}

	ui.ScrollView().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(kit.Bg),
		s.Dynamic(func() s.Attr {
			if compact() {
				return s.Padding(kit.CompactPadY, kit.CompactPadX)
			}
			return s.Padding(kit.PagePadY, kit.PagePadX)
		}),
	).Children(func() {
		ui.Column().Style(
			s.Width(s.Fill),
			s.MaxWidth(920),
			s.Dynamic(func() s.Attr {
				if compact() {
					return s.Gap(kit.CompactGap)
				}
				return s.Gap(14)
			}),
		).Children(func() {
			kit.PageHeader("ChatGPT 账号", func() {
				kit.StatusPill("离线加密", lockIc, kit.Green, greenBg)
			})
			a.toolbar()
			a.banners()
			a.filterBar()
			a.accountList(c)
		})
	})

	a.editorDialog()
	a.importDialog()
	a.deleteDialog()
}

func (a *App) toolbar() {
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
		ui.SearchField(a.query).
			Placeholder("搜索账号、备注或分组").
			Label("搜索 ChatGPT 账号").
			Style(s.Grow(1), s.MinWidth(200), s.Height(38))
		kit.ActionDyn("批量导入", uploadIc, kit.Ink, kit.Paper, func() bool {
			return a.store != nil
		}, a.openImport).Style(s.BorderWidth(1), s.BorderColor(kit.Line))
		kit.ActionDyn("新增账号", plusIc, kit.Paper, kit.Accent, func() bool {
			return a.store != nil
		}, a.openAdd)
	})
}

func (a *App) banners() {
	ui.Show(func() bool { return a.problem.Get() != "" }, func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(9, 12), s.Radius(9), s.Background(redBg), s.Gap(8), s.Align(s.Center)).Children(func() {
			kit.Icon(alertIc, 15, kit.Danger)
			kit.Text(a.problem, 12.5, kit.Danger).Style(s.Grow(1), s.MinWidth(0))
		})
	})
	ui.Show(func() bool { return a.notice.Get() != "" }, func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(8, 12), s.Radius(9), s.Background(noticeBg), s.Gap(8), s.Align(s.Center)).Children(func() {
			kit.Icon(checkIc, 15, kit.Green)
			kit.Text(a.notice, 12.5, kit.Green).Style(s.Grow(1), s.MinWidth(0))
		})
	})
}

func (a *App) filterBar() {
	ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(10, 12),
		s.Gap(8),
		s.Radius(kit.CardRadius),
		s.Background(kit.Paper),
		s.BorderWidth(1),
		s.BorderColor(kit.Line),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			kit.Text("分组筛选", 12, kit.Muted).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
			ui.Dynamic(func() {
				if hasActiveFilter(a.filterGroups.Get()) || strings.TrimSpace(a.query.Get()) != "" {
					ghostBtn("清空筛选", kit.Accent, func() {
						a.filterGroups.Set(map[string]bool{})
						a.query.Set("")
						a.focusID.Set("")
					})
				}
			})
			ui.Spacer()
			ui.Row().Style(s.Gap(2), s.Padding(2), s.Radius(8), s.Background(trayBg), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				modeTab("分组", folderIc, a.groupedView.Get, func() { a.groupedView.Set(true) })
				modeTab("列表", listIc, func() bool { return !a.groupedView.Get() }, func() { a.groupedView.Set(false) })
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Dynamic(func() {
				counts := a.groupCounts(a.accounts.Get())
				filters := a.filterGroups.Get()
				keys := append([]string{}, chatgpt.Groups...)
				if counts[chatgpt.UngroupedKey] > 0 || filters[chatgpt.UngroupedKey] {
					keys = append(keys, chatgpt.UngroupedKey)
				}
				for _, k := range keys {
					g := k
					count := counts[g]
					checked := func() bool { return a.filterGroups.Get()[g] }
					groupCheckbox(groupDisplayName(g), fmt.Sprintf("(%d)", count), "筛选 "+groupDisplayName(g), g, checked, func() {
						a.toggleMapKey(a.filterGroups, g)
					})
				}
			})
		})
	})
}

func (a *App) accountList(c *ui.Context) {
	ui.Dynamic(func() {
		all := a.accounts.Get()
		if len(all) == 0 {
			a.emptyState(true)
			return
		}
		filters := a.filterGroups.Get()
		query := a.query.Get()
		filtered := a.filteredAccounts(all, query, filters)
		if len(filtered) == 0 {
			a.emptyState(false)
			return
		}

		if !a.groupedView.Get() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
				for _, item := range filtered {
					a.accountCard(c, item, false)
				}
			})
			return
		}

		// Grouped view: iterate canonical groups + UngroupedKey.
		order := append([]string{}, chatgpt.Groups...)
		order = append(order, chatgpt.UngroupedKey)
		filterOn := hasActiveFilter(filters)
		ui.Column().Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
			for _, g := range order {
				if filterOn && !filters[g] {
					continue
				}
				var bucket []chatgpt.Account
				for _, item := range filtered {
					if item.HasGroup(g) {
						bucket = append(bucket, item)
					}
				}
				if len(bucket) == 0 {
					if filterOn && filters[g] {
						a.groupSectionHeader(g, 0)
						kit.Text("该分组暂无匹配账号", 12.5, kit.Muted).Style(s.Padding(2, 6))
					}
					continue
				}
				ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					a.groupSectionHeader(g, len(bucket))
					for _, item := range bucket {
						a.accountCard(c, item, true)
					}
				})
			}
		})
	})
}

func (a *App) groupSectionHeader(group string, count int) {
	fg, bg := groupColors(group)
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Padding(2, 2, 0, 2)).Children(func() {
		kit.StatusPill(groupDisplayName(group), nil, fg, bg)
		kit.Text(fmt.Sprintf("%d 个账号", count), 12, kit.Muted).Style(s.NoWrap(true))
		ui.Box().Style(s.Grow(1), s.Height(1), s.Background(kit.Line.Alpha(0.75)))
	})
}

func (a *App) emptyState(noAccountsAtAll bool) {
	ui.Column().Style(
		s.Width(s.Fill),
		s.MinHeight(230),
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
			kit.Icon(Icon, 22, kit.Accent)
		})
		if noAccountsAtAll {
			kit.Text("暂无已存储的 ChatGPT 账号", 15, kit.Ink).Style(s.FontWeight(s.Bold))
			kit.Text("支持格式：账号-密码-2FABase32字符串。仅使用 Windows DPAPI 离线加密存储，不做实际账号检验。", 12.5, kit.Muted)
			ui.Row().Style(s.Gap(10), s.Padding(4, 0, 0, 0)).Children(func() {
				kit.ActionDyn("批量导入", uploadIc, kit.Ink, kit.Bg, func() bool { return a.store != nil }, a.openImport)
				kit.ActionDyn("新增账号", plusIc, kit.Paper, kit.Accent, func() bool { return a.store != nil }, a.openAdd)
			})
		} else {
			kit.Text("没有匹配的账号", 15, kit.Ink).Style(s.FontWeight(s.Bold))
			kit.Text("请调整搜索关键词或勾选的分组筛选。", 12.5, kit.Muted)
			ghostBtn("清空筛选", kit.Accent, func() {
				a.filterGroups.Set(map[string]bool{})
				a.query.Set("")
				a.focusID.Set("")
			})
		}
	})
}

func (a *App) accountCard(c *ui.Context, item chatgpt.Account, inGroupSection bool) {
	id := item.ID
	focused := func() bool { return a.focusID.Get() == id }
	totpAcc, hasValidTOTP := item.ParseTOTP()
	groups := chatgpt.NormalizeGroups(item.Groups)

	ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(14, 16),
		s.Gap(10),
		s.Radius(kit.CardRadius),
		s.Background(kit.Paper),
		s.BorderWidth(1),
		s.BorderColor(kit.Line),
		s.When(focused, s.BorderColor(kit.Accent), s.BorderWidth(1.5)),
	).Children(func() {
		// Header row: username, badges, actions.
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Grow(1), s.MinWidth(180)).Children(func() {
				kit.Icon(Icon, 16, kit.Accent)
				kit.Text(item.Username, 14.5, kit.Ink).Tooltip(item.Username).Style(s.FontWeight(s.Bold), s.NoWrap(true), s.MinWidth(0))
				if len(groups) == 0 && !inGroupSection {
					fg, bg := groupColors(chatgpt.UngroupedKey)
					kit.StatusPill("未分组", nil, fg, bg)
				}
				for _, g := range groups {
					fg, bg := groupColors(g)
					kit.StatusPill(g, nil, fg, bg)
				}
			})
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				if mail := strings.TrimSpace(item.MailURL); mail != "" {
					if chatgpt.IsSafeMailURL(mail) && a.openURL != nil {
						ui.ButtonBase().Label("打开邮箱").Tooltip(mail + "（仅点击跳转浏览器，不主动访问）").Style(
							s.Height(28), s.Padding(0, 9), s.Radius(7), s.Gap(4),
							s.Align(s.Center), s.Justify(s.Center),
							s.Background(greenBg), s.NoShrink(true),
							s.Hover(s.Background(s.Hex("#D1EFE7"))),
						).OnClick(func() {
							a.openURL(mail)
						}).Children(func() {
							kit.Icon(mailIc, 13, kit.Green)
							kit.Text("打开邮箱", 12, kit.Green).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
							kit.Icon(extLinkIc, 11.5, kit.Green)
						})
					} else {
						ui.Box().Tooltip(mail).Style(
							s.Height(28), s.Padding(0, 9), s.Radius(7),
							s.Background(grayBg), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
						).Children(func() {
							kit.Text("邮箱链接（仅存储）", 11.5, kit.Muted).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
						})
					}
				}
				kit.Small("复制整行", copyIc, kit.Muted, func() {
					a.copyValue(c, id+":line", item.FormatLine(), "整行记录")
				})
				kit.Small("编辑", editIc, kit.Muted, func() {
					a.openEdit(id)
				})
				kit.Small("删除", trashIc, kit.Danger, func() {
					a.deleteID.Set(id)
					a.deleting.Set(true)
				})
			})
		})

		// Credentials strip (username, masked password, masked 2FA secret, on-demand 2FA toggle).
		ui.Row().Style(
			s.Width(s.Fill),
			s.Padding(10, 12),
			s.Radius(9),
			s.Background(kit.Bg),
			s.Gap(16),
			s.Align(s.Center),
			s.Wrap(true),
		).Children(func() {
			// Username quick copy
			a.fieldChip("账号", func() string { return item.Username }, false, nil, nil,
				"复制账号", func() bool { return a.copiedTag.Get() == id+":user" },
				func() { a.copyValue(c, id+":user", item.Username, "账号") })

			// Password masked by default
			pwdShown := func() bool { return a.revealedPwd.Get()[id] }
			pwdText := func() string {
				if item.Password == "" {
					return "空"
				}
				if pwdShown() {
					return item.Password
				}
				return "••••••••"
			}
			a.fieldChip("密码", pwdText, true, pwdShown,
				func() { a.toggleMapKey(a.revealedPwd, id) },
				"复制密码", func() bool { return a.copiedTag.Get() == id+":pwd" },
				func() { a.copyValue(c, id+":pwd", item.Password, "密码") })

			// 2FA Base32 secret
			if strings.TrimSpace(item.Secret) == "" {
				ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					kit.Text("2FA", 11.5, kit.Muted).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
					kit.Text("未设置", 12.5, kit.Muted).Style(s.NoWrap(true))
				})
			} else {
				secShown := func() bool { return a.revealedSec.Get()[id] }
				secText := func() string {
					if secShown() {
						return item.Secret
					}
					return "••••••••"
				}
				a.fieldChip("2FA", secText, true, secShown,
					func() { a.toggleMapKey(a.revealedSec, id) },
					"复制 2FA", func() bool { return a.copiedTag.Get() == id+":sec" },
					func() { a.copyValue(c, id+":sec", item.Secret, "2FA 密钥") })
				if hasValidTOTP {
					isOpen := func() bool { return a.open2FAID.Get() == id }
					toggleLbl := func() string {
						if isOpen() {
							return "收起动态码"
						}
						return "查看动态码"
					}
					softBtn(toggleLbl, keyIc, kit.Accent, kit.Pale, func() {
						a.toggle2FA(id)
					})
				} else {
					kit.StatusPill("非标准 Base32 · 仅存储", alertIc, amber, amberBg)
				}
			}
		})

		// Built-in 2FA live panel rendered strictly on demand (no idle calculation).
		if hasValidTOTP {
			ui.Show(func() bool { return a.open2FAID.Get() == id }, func() {
				a.inline2FAPanel(c, id, totpAcc)
			})
		}

		if item.Note != "" {
			kit.Text("备注："+item.Note, 12, kit.Muted)
		}
	})
}

func miniDial(p *ui.Painter, r ui.Rect, fraction float64, urgent bool) {
	x, y := r.X+r.W/2, r.Y+r.H/2
	radius := float32(16)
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

func (a *App) inline2FAPanel(c *ui.Context, id string, totpAcc totp.Account) {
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
	copiedOTP := func() bool { return a.copiedTag.Get() == id+":otp" }
	verifying := func() bool { return a.verifyOpen.Get() }

	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Row().Style(
			s.Width(s.Fill),
			s.Padding(10, 14),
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
			// Mini circular countdown dial.
			ui.Column().Ref(&dialEl).Style(
				s.Width(38), s.Height(38), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
			).Draw(func(p *ui.Painter, r ui.Rect) {
				_, left := totpAcc.Current(a.tick.Peek())
				period := totpAcc.Period
				if period <= 0 {
					period = 30
				}
				miniDial(p, r, float64(left)/float64(period), left <= 5)
			}).Children(func() {
				kit.Text(leftNum, 12, kit.Paper).Style(s.FontWeight(s.Bold), s.NoWrap(true))
			})

			// Label + live code + params.
			ui.Row().Style(s.Grow(1), s.MinWidth(170), s.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.Column().Style(s.Gap(1)).Children(func() {
					ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
						kit.Icon(shieldIc, 13, s.RGBA(255, 255, 255, 0.9))
						kit.Text("动态验证码", 11.5, s.RGBA(255, 255, 255, 0.9)).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
					})
					kit.Text(fmt.Sprintf("%s · %d 位 · %ds", totpAcc.Algorithm, totpAcc.Digits, totpAcc.Period), 10.5, s.RGBA(255, 255, 255, 0.72)).Style(s.NoWrap(true))
				})
				kit.Text(codeText, 24, kit.Paper).Style(s.Font("Consolas"), s.FontWeight(s.Bold), s.LetterSpacing(1.5), s.NoWrap(true))
			})

			// Inline actions: verify toggle + copy dynamic code.
			ui.Row().Style(s.Gap(7), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				verifyLbl := func() string {
					if verifying() {
						return "收起核对"
					}
					return "核对验证码"
				}
				ui.ButtonBase().Label(verifyLbl).Style(
					s.Height(30), s.Padding(0, 10), s.Radius(7),
					s.Align(s.Center), s.Justify(s.Center), s.Gap(4),
					s.Background(s.RGBA(255, 255, 255, 0.16)),
					s.Hover(s.Background(s.RGBA(255, 255, 255, 0.26))),
					s.NoShrink(true),
				).OnClick(a.toggleVerifier).Children(func() {
					kit.Icon(checkIc, 13, kit.Paper)
					kit.Text(verifyLbl, 12, kit.Paper).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
				})

				ui.ButtonBase().Label("复制动态码").Tooltip("复制动态码").Style(
					s.Height(30), s.Padding(0, 12), s.Radius(7),
					s.Align(s.Center), s.Justify(s.Center), s.Gap(5),
					s.Background(kit.Paper), s.NoShrink(true),
					s.Hover(s.Background(kit.PaleHover)),
				).OnClick(func() {
					fresh, _ := totpAcc.Current(a.clock())
					if fresh != "" {
						a.copyValue(c, id+":otp", fresh, "动态验证码")
					}
				}).Children(func() {
					ic := func() *ui.SVG {
						if copiedOTP() {
							return checkIc
						}
						return copyIc
					}
					txt := func() string {
						if copiedOTP() {
							return "已复制"
						}
						return "复制动态码"
					}
					ui.Icon(ic).Style(s.FontSize(13), s.TextColor(kit.AccentDark))
					kit.Text(txt, 12, kit.AccentDark).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
				})
			})
		})

		// Expandable inline code verifier right inside the card.
		ui.Show(verifying, func() {
			doCheck := func() {
				if strings.TrimSpace(a.verifyInput.Peek()) == "" {
					return
				}
				now := a.clock()
				a.tick.Set(now)
				a.verifyChecked.Set(now)
			}
			statusMsg := func() string {
				checked := a.verifyChecked.Get()
				now := a.tick.Get()
				if checked.IsZero() {
					return fmt.Sprintf("仅核对当前 %d 秒时间段的 %d 位动态码，不发起任何网络请求。", totpAcc.Period, totpAcc.Digits)
				}
				if checked.Unix()/int64(totpAcc.Period) != now.Unix()/int64(totpAcc.Period) {
					return "验证码已刷新，请重新核对。"
				}
				if totpAcc.Matches(a.verifyInput.Get(), now) {
					return "验证通过，与当前动态码一致。"
				}
				return "验证码不匹配，请检查密钥、验证码和系统时间。"
			}
			statusColor := func() s.Color {
				checked := a.verifyChecked.Get()
				now := a.tick.Get()
				if checked.IsZero() || checked.Unix()/int64(totpAcc.Period) != now.Unix()/int64(totpAcc.Period) {
					return kit.Muted
				}
				if totpAcc.Matches(a.verifyInput.Get(), now) {
					return kit.Green
				}
				return kit.Danger
			}
			ready := func() bool {
				return strings.TrimSpace(a.verifyInput.Get()) != ""
			}
			ui.Column().Style(
				s.Width(s.Fill),
				s.Padding(10, 12),
				s.Radius(9),
				s.Background(kit.Bg),
				s.BorderWidth(1),
				s.BorderColor(kit.Line),
				s.Gap(7),
			).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Dynamic(func() {
						_ = a.verifyGen.Get()
						ui.TextInput(a.verifyInput).
							Placeholder(fmt.Sprintf("输入需要核对的 %d 位验证码", totpAcc.Digits)).
							OnChange(func() { a.verifyChecked.Set(time.Time{}) }).
							OnSubmit(doCheck).
							AutoFocus().
							Label("待核对验证码").
							Style(s.Grow(1), s.MinWidth(0), s.Height(34), s.Padding(0, 10))
					})
					kit.ActionDyn("核对", checkIc, kit.Paper, kit.Accent, ready, doCheck).Style(s.Height(34), s.Padding(0, 12))
				})
				ui.Text(statusMsg).Style(s.FontSize(12), s.TextColor(statusColor))
			})
		})
	})
}

func (a *App) fieldChip(
	label string,
	value func() string,
	hasToggle bool,
	revealed func() bool,
	onToggle func(),
	copyLabel string,
	copied func() bool,
	onCopy func(),
) {
	ui.Row().Style(s.Gap(5), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		kit.Text(label, 11.5, kit.Muted).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
		kit.Text(value, 12.5, kit.Ink).Tooltip(func() string {
			if hasToggle && !revealed() {
				return "已隐藏"
			}
			return value()
		}).Style(s.Font("Consolas"), s.NoWrap(true), s.MaxWidth(210))
		if hasToggle {
			capFn := func() string {
				if revealed() {
					return "隐藏" + label
				}
				return "显示" + label
			}
			icFn := func() *ui.SVG {
				if revealed() {
					return hideIc
				}
				return eyeIc
			}
			ui.ButtonBase().Label(capFn).Tooltip(capFn).Style(
				s.Width(24), s.Height(24), s.Radius(6),
				s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
				s.Hover(s.Background(kit.Pale)),
			).OnClick(onToggle).Children(func() {
				ui.Icon(icFn).Style(s.FontSize(14), s.TextColor(kit.Muted))
			})
		}
		icFn := func() *ui.SVG {
			if copied() {
				return checkIc
			}
			return copyIc
		}
		fgFn := func() s.Color {
			if copied() {
				return kit.Green
			}
			return kit.Muted
		}
		ui.ButtonBase().Label(copyLabel).Tooltip(copyLabel).Style(
			s.Width(24), s.Height(24), s.Radius(6),
			s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
			s.Hover(s.Background(kit.Pale)),
		).OnClick(onCopy).Children(func() {
			ui.Icon(icFn).Style(s.FontSize(13.5), s.TextColor(fgFn))
		})
	})
}

func (a *App) editorDialog() {
	size := ui.Current().Size()
	ui.Dialog(a.editing, func(panel ui.Element) {
		ui.Column().Style(s.Width(500), s.Padding(6), s.Gap(10)).Children(func() {
			title := func() string {
				if a.editID.Get() != "" {
					return "编辑 ChatGPT 账号"
				}
				return "新增 ChatGPT 账号"
			}
			kit.Text(title, 18, kit.Ink).Style(s.FontWeight(s.Bold))
			kit.Text("支持快速粘贴 账号-密码-2FA-邮箱链接（兼容 ---- / --- / -- / - / | / Tab）；不做校验，仅加密存储。", 12, kit.Muted)

			ui.ScrollView().Style(
				s.Width(s.Fill),
				s.Gap(9),
				s.Dynamic(func() s.Attr {
					maxH := size.Get().Height - 180
					if maxH < 240 {
						maxH = 240
					}
					if maxH > 550 {
						maxH = 550
					}
					return s.MaxHeight(maxH)
				}),
			).Children(func() {
				// Quick parse row.
				ui.Column().Style(s.Width(s.Fill), s.Gap(5), s.Padding(9, 11), s.Radius(9), s.Background(kit.Bg)).Children(func() {
					kit.Text("快速识别（可选）", 12, kit.Ink).Style(s.FontWeight(s.Semibold))
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Dynamic(func() {
							_ = a.formGen.Get()
							ui.TextInput(a.quickLine).
								Placeholder("账号---密码---BASE32---https://mail.example.invalid").
								OnSubmit(a.applyQuickLine).
								Label("快速粘贴").
								Style(s.Grow(1), s.MinWidth(0), s.Height(34), s.Padding(0, 10))
						})
						softBtn("解析填入", nil, kit.Accent, kit.Pale, a.applyQuickLine).Style(s.Height(34), s.Padding(0, 12))
					})
					ui.Show(func() bool { return a.quickErr.Get() != "" }, func() {
						kit.Text(a.quickErr, 12, kit.Danger)
					})
				})

				// Separate editable fields.
				ui.Dynamic(func() {
					_ = a.formGen.Get()
					ui.Column().Style(s.Width(s.Fill), s.Gap(7)).Children(func() {
						formField("账号", func() {
							ui.TextInput(a.username).
								Placeholder("例如 demo@example.invalid").
								Label("账号").
								Style(s.Width(s.Fill), s.Height(34), s.Padding(0, 10))
						})
						formField("密码", func() {
							maskedInputRow(a.password, "输入密码", "密码", a.showFormPw, "显示表单密码", "隐藏表单密码")
						})
						formField("2FA Base32 密钥（可选）", func() {
							maskedInputRow(a.secret, "输入 Base32 密钥或 otpauth:// 链接", "2FA 密钥", a.showForm2F, "显示表单 2FA", "隐藏表单 2FA")
						})
						// Non-blocking 2FA format check preview (only evaluated on input change, never ticks).
						ui.Dynamic(func() {
							raw := strings.TrimSpace(a.secret.Get())
							if raw == "" {
								return
							}
							acc := chatgpt.Account{Secret: raw}
							if parsed, ok := acc.ParseTOTP(); ok {
								code, left := parsed.Current(a.clock())
								mid := len(code) / 2
								kit.StatusPill(fmt.Sprintf("已识别 2FA 动态码：%s %s（当前剩余 %ds）", code[:mid], code[mid:], left), keyIc, kit.Green, greenBg)
							} else {
								kit.StatusPill("非标准 Base32，将原样存储（暂不生成动态码）", alertIc, amber, amberBg)
							}
						})
						formField("邮箱链接（可选，不主动访问，仅点击跳转）", func() {
							ui.TextInput(a.mailURL).
								Placeholder("https://mail.example.invalid/inbox").
								Label("邮箱链接").
								Style(s.Width(s.Fill), s.Height(34), s.Padding(0, 10))
						})
						formField("备注（可选）", func() {
							ui.TextInput(a.note).
								Placeholder("可选备注").
								OnSubmit(a.saveEditor).
								Label("备注").
								Style(s.Width(s.Fill), s.Height(34), s.Padding(0, 10))
						})
					})
				})

				// Group checkboxes (multi-select).
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					kit.Text("账号类型分组（可勾选）", 12.5, kit.Ink).Style(s.FontWeight(s.Semibold))
					ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true)).Children(func() {
						for _, g := range chatgpt.Groups {
							grp := g
							checked := func() bool { return a.formGroups.Get()[grp] }
							groupCheckbox(grp, "", grp, grp, checked, func() {
								a.toggleMapKey(a.formGroups, grp)
							})
						}
					})
				})
			})

			ui.Show(func() bool { return a.formError.Get() != "" }, func() {
				kit.Text(a.formError, 12.5, kit.Danger)
			})

			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8), s.Padding(2, 0, 0, 0)).Children(func() {
				kit.Action("取消", nil, kit.Ink, kit.Bg, a.closeEditor)
				kit.Action("保存", nil, kit.Paper, kit.Accent, a.saveEditor)
			})
		})
	})
}

func (a *App) importDialog() {
	ui.Dialog(a.importing, func(panel ui.Element) {
		ui.Column().Style(s.Width(500), s.Padding(8), s.Gap(12)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				kit.Text("批量导入 ChatGPT 账号", 19, kit.Ink).Style(s.FontWeight(s.Bold), s.Grow(1), s.MinWidth(0))
				if a.openFile != nil {
					kit.ActionDyn(func() string {
						if a.importLoading.Get() {
							return "读取中..."
						}
						return "选择文件"
					}, folderIc, kit.Ink, kit.Paper, func() bool {
						return !a.importLoading.Get()
					}, a.chooseImportFile).Style(s.Height(32), s.Padding(0, 10), s.BorderWidth(1), s.BorderColor(kit.Line))
				}
			})
			kit.Text("支持粘贴或选择 UTF-8 文本文件（≤5MB）。兼容 ----、---、--、-、|、Tab 分隔，可选第 4 项邮箱链接（不做访问，仅点击跳转）。", 12, kit.Muted)

			ui.Show(func() bool { return a.importFileLabel.Get() != "" }, func() {
				ui.Row().Style(s.Padding(4, 10), s.Radius(999), s.Background(kit.Pale), s.Gap(5), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					kit.Icon(folderIc, 13, kit.Accent)
					kit.Text(func() string {
						return "已载入文件：" + a.importFileLabel.Get()
					}, 12, kit.Accent).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
				})
			})

			ui.Dynamic(func() {
				_ = a.importGen.Get()
				ui.TextArea(a.importRaw).
					Placeholder("demo1@example.invalid---FakePass1---GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ---https://mail.example.invalid\ndemo2@example.invalid--FakePass2--BASE32KEY\ndemo3@example.invalid-FakePass3-BASE32KEY").
					Label("批量导入内容").
					Style(s.Width(s.Fill), s.Height(150))
			})

			ui.Dynamic(func() {
				raw := a.importRaw.Get()
				if strings.TrimSpace(raw) == "" {
					return
				}
				parsed, errs := chatgpt.ParseBatch(raw, nil)
				withMail := 0
				for _, acc := range parsed {
					if strings.TrimSpace(acc.MailURL) != "" {
						withMail++
					}
				}
				ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
					summary := fmt.Sprintf("已识别 %d 条可导入账号", len(parsed))
					if withMail > 0 {
						summary += fmt.Sprintf("（含邮箱链接 %d 条）", withMail)
					}
					fg, bg := kit.Green, greenBg
					if len(errs) > 0 {
						summary += fmt.Sprintf(" · 忽略 %d 行格式错误", len(errs))
						if len(parsed) == 0 {
							fg, bg = kit.Danger, redBg
						} else {
							fg, bg = amber, amberBg
						}
					}
					kit.StatusPill(summary, checkIc, fg, bg)
					limit := min(3, len(errs))
					for i := 0; i < limit; i++ {
						kit.Text(errs[i], 12, kit.Danger)
					}
				})
			})

			ui.Column().Style(s.Width(s.Fill), s.Gap(7)).Children(func() {
				kit.Text("导入到分组（可勾选）", 12.5, kit.Ink).Style(s.FontWeight(s.Semibold))
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Wrap(true)).Children(func() {
					for _, g := range chatgpt.Groups {
						grp := g
						checked := func() bool { return a.importGroups.Get()[grp] }
						groupCheckbox(grp, "", grp, grp, checked, func() {
							a.toggleMapKey(a.importGroups, grp)
						})
					}
				})
			})

			ui.Show(func() bool { return a.importError.Get() != "" }, func() {
				kit.Text(a.importError, 12.5, kit.Danger)
			})

			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8), s.Padding(4, 0, 0, 0)).Children(func() {
				kit.Action("取消", nil, kit.Ink, kit.Bg, a.closeImporter)
				kit.ActionDyn("导入并保存", uploadIc, kit.Paper, kit.Accent, func() bool {
					parsed, _ := chatgpt.ParseBatch(a.importRaw.Get(), nil)
					return len(parsed) > 0 && a.store != nil
				}, a.commitImport)
			})
		})
	})
}

func (a *App) deleteDialog() {
	ui.AlertDialog(
		a.deleting,
		"删除账号？",
		func() string {
			id := a.deleteID.Get()
			list := a.accounts.Get()
			if idx := findByID(list, id); idx >= 0 {
				return "将移除「" + list[idx].Username + "」的本地加密记录。"
			}
			return "将移除该账号的本地加密记录。"
		},
		ui.AlertButton{Label: "删除", Destructive: true, OnClick: a.confirmDelete},
		ui.AlertButton{Label: "取消"},
	)
}

func formField(label string, child func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		kit.Text(label, 12, kit.Ink).Style(s.FontWeight(s.Semibold))
		child()
	})
}

func maskedInputRow(sig *ui.Signal[string], placeholder, label string, reveal *ui.Signal[bool], showLbl, hideLbl string) {
	ui.Row().Style(
		s.Width(s.Fill),
		s.Radius(kit.ControlRad),
		s.Background(kit.Paper),
		s.BorderWidth(1),
		s.BorderColor(kit.Line),
		s.Padding(2, 5, 2, 10),
		s.Height(38),
		s.Align(s.Center),
	).Children(func() {
		ui.TextInputBase(sig).
			Placeholder(placeholder).
			Password(func() bool { return !reveal.Get() }).
			Label(label).
			Style(s.Grow(1), s.MinWidth(0), s.Height(32))
		capFn := func() string {
			if reveal.Get() {
				return hideLbl
			}
			return showLbl
		}
		icFn := func() *ui.SVG {
			if reveal.Get() {
				return hideIc
			}
			return eyeIc
		}
		ui.ButtonBase().Label(capFn).Tooltip(capFn).Style(
			s.Width(28), s.Height(28), s.Radius(6),
			s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
			s.Hover(s.Background(kit.Pale)),
		).OnClick(func() {
			reveal.Set(!reveal.Peek())
		}).Children(func() {
			ui.Icon(icFn).Style(s.FontSize(16), s.TextColor(kit.Muted))
		})
	})
}

func groupCheckbox(display, suffix, label, group string, checked func() bool, onClick func()) {
	fg, bg := groupColors(group)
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
				kit.Icon(checkIc, 10, kit.Paper)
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

func modeTab(label string, ic *ui.SVG, active func() bool, onClick func()) {
	fg := func() s.Color {
		if active() {
			return kit.Accent
		}
		return kit.Muted
	}
	ui.ButtonBase().Label(label).Style(
		s.Height(26), s.Padding(0, 9), s.Radius(6), s.Gap(4),
		s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.Hover(s.Background(kit.Paper.Alpha(0.7))),
		s.When(active, s.Background(kit.Paper), s.BorderWidth(1), s.BorderColor(kit.Line.Alpha(0.8))),
	).OnClick(onClick).Children(func() {
		ui.Icon(ic).Style(s.FontSize(13), s.TextColor(fg), s.NoShrink(true))
		ui.Text(label).Style(s.FontSize(12), s.TextColor(fg), s.FontWeight(s.Semibold), s.NoWrap(true))
	})
}

func softBtn[T ui.StringValue](label T, ic *ui.SVG, fg, back s.Color, onClick func()) ui.Element {
	b := ui.ButtonBase().Label(label).Style(
		s.Height(28), s.Padding(0, 10), s.Radius(7), s.Gap(5),
		s.Align(s.Center), s.Justify(s.Center),
		s.Background(back), s.NoShrink(true),
		s.Hover(s.Background(kit.PaleHover)),
	)
	b.Children(func() {
		if ic != nil {
			kit.Icon(ic, 14, fg)
		}
		kit.Text(label, 12, fg).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
	})
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

func ghostBtn[T ui.StringValue](label T, fg s.Color, onClick func()) ui.Element {
	b := ui.ButtonBase().Label(label).Style(
		s.Height(28), s.Padding(0, 8), s.Radius(7),
		s.Align(s.Center), s.Justify(s.Center),
		s.Background(s.Transparent), s.NoShrink(true),
		s.Hover(s.Background(kit.Bg)),
	)
	b.Children(func() {
		kit.Text(label, 12, fg).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
	})
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}
