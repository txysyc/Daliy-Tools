package authui

import (
	"fmt"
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
			s.MaxWidth(820),
			s.Gap(gap),
		).Children(func() {
			kit.PageHeader("2FA 验证器", func() {
				kit.StatusPill("离线运行", lock, kit.Green, s.Hex("#E6F6F2"))
			})
			a.switcher()
			ui.Show(func() bool { return a.problem.Get() != "" }, func() {
				kit.Text(a.problem, 13, kit.Danger)
			})
			ui.Show(func() bool { return a.selected.Get() < 0 }, func() {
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

	a.picker()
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
					ui.Text(func() string { return fmt.Sprint(len(a.accounts.Get())) }).Style(s.FontSize(12), s.TextColor(fg), s.NoWrap(true))
				}
			})
		}

		tab("临时验证", bolt, func() bool { return a.selected.Get() < 0 }, false, func() {
			if a.selected.Peek() >= 0 {
				a.selectAccount(-1)
			}
		})
		tab("我的账户", inbox, func() bool { return a.selected.Get() >= 0 }, true, func() {
			a.query.Set("")
			a.picking.Set(true)
		})
		ui.Spacer()
		ui.Show(func() bool { return a.selected.Get() < 0 }, func() {
			kit.ActionDyn("保存账户", plus, kit.Paper, kit.Accent, func() bool {
				item, err := a.current()
				return err == nil && item.Valid() && a.store != nil
			}, func() {
				item, _ := a.currentPeek()
				a.name.Set(item.Name)
				a.formError.Set("")
				a.editing.Set(true)
			})
		})
	})
}

func (a *App) picker() {
	ui.Dialog(a.picking, func(panel ui.Element) {
		ui.Column().Style(s.Width(395), s.Padding(8), s.Gap(14)).Children(func() {
			kit.Text("选择账户", 20, kit.Ink).Style(s.FontWeight(s.Bold))
			ui.Show(func() bool { return len(a.accounts.Get()) == 0 }, func() {
				ui.Column().Style(s.Height(130), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(12)).Children(func() {
					kit.Icon(inbox, 32, kit.Muted)
					kit.Text("暂无已保存账户", 15, kit.Ink).Style(s.FontWeight(s.Bold))
					kit.Text("在临时验证中输入密钥，点击「保存账户」。", 13, kit.Muted)
				})
			}, func() {
				firstMatch := func() int {
					q := strings.ToLower(strings.TrimSpace(a.query.Peek()))
					for i, item := range a.accounts.Peek() {
						if strings.Contains(strings.ToLower(item.Name), q) {
							return i
						}
					}
					return -1
				}
				ui.SearchField(a.query).
					Placeholder("搜索账户").
					OnSubmit(func() {
						if first := firstMatch(); first >= 0 {
							a.selectAccount(first)
							a.picking.Set(false)
						}
					}).
					AutoFocus().
					Label("搜索账户").
					Style(s.Height(38), s.Width(s.Fill))

				scrollH := func() s.Length {
					return s.Px(float32(min(5, len(a.accounts.Get())) * 46))
				}
				ui.ScrollView().Style(s.Height(scrollH), s.Width(s.Fill), s.Gap(4)).Children(func() {
					ui.Dynamic(func() {
						q := strings.ToLower(strings.TrimSpace(a.query.Get()))
						list := a.accounts.Get()
						found := false
						for i, item := range list {
							if !strings.Contains(strings.ToLower(item.Name), q) {
								continue
							}
							found = true
							idx := i
							name := item.Name
							isSel := func() bool { return a.selected.Get() == idx }
							ui.ButtonBase().Label(name).Style(
								s.Width(s.Fill),
								s.Height(42),
								s.Gap(10),
								s.Radius(8),
								s.Padding(0, 10),
								s.Align(s.Center),
								s.Hover(s.Background(kit.Paper)),
								s.When(isSel, s.Background(kit.Pale)),
							).OnClick(func() {
								a.selectAccount(idx)
								a.picking.Set(false)
							}).Children(func() {
								kit.Icon(key, 17, kit.Accent)
								kit.Text(name, 14, kit.Ink).Tooltip(name).Style(s.NoWrap(true), s.Grow(1), s.MinWidth(0))
								ui.Show(isSel, func() {
									kit.Icon(check, 16, kit.Accent)
								})
							})
						}
						if !found {
							kit.Text("没有匹配的账户", 13, kit.Muted).Style(s.Padding(10))
						}
					})
				})
			})
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
				kit.Action("关闭", nil, kit.Ink, kit.Paper, func() {
					a.picking.Set(false)
				})
			})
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
		if it, ok := selectedItem(); ok {
			return it.Name
		}
		return ""
	}
	meta := func() string {
		if it, ok := selectedItem(); ok {
			return fmt.Sprintf("已加密保存    ·    %s    ·    %d 位    ·    %d 秒", it.Algorithm, it.Digits, it.Period)
		}
		return ""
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
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(5)).Children(func() {
			kit.Text(title, 17, kit.Ink).Tooltip(title).Style(s.FontWeight(s.Bold), s.NoWrap(true))
			kit.Text(meta, 13, kit.Muted).Style(s.NoWrap(true))
		})
		kit.Small("重命名", edit, kit.Muted, func() {
			idx := a.selected.Peek()
			list := a.accounts.Peek()
			if idx >= 0 && idx < len(list) {
				a.name.Set(list[idx].Name)
				a.formError.Set("")
				a.editing.Set(true)
			}
		})
		kit.Small("删除账户", trash, kit.Danger, func() {
			a.deleting.Set(true)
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
		ui.Column().Style(s.Width(355), s.Gap(15), s.Padding(8)).Children(func() {
			title := func() string {
				if a.selected.Get() >= 0 {
					return "重命名账户"
				}
				return "保存账户"
			}
			kit.Text(title, 20, kit.Ink).Style(s.FontWeight(s.Bold))
			kit.Text("名称和密钥将使用当前 Windows 用户加密保存。", 13, kit.Muted)
			ui.TextInput(a.name).
				Placeholder("账户名称，例如 工作邮箱").
				OnSubmit(a.save).
				AutoFocus().
				Label("账户名称").
				Style(s.Height(41), s.Width(s.Fill), s.Padding(0, 11))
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
			idx := a.selected.Get()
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
