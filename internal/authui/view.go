package authui

import (
	"fmt"
	"strings"
	"time"

	"dailytools/internal/kit"
	"dailytools/internal/totp"
	"github.com/egoist/mygo/ui"
)

func (a *App) View(c *ui.Context) {
	c.SetTheme(kit.Theme)
	pad, gap := float32(26), float32(16)
	if _, height := c.Size(); height < 620 {
		pad, gap = 16, 12
	}
	ui.Scroll(c).Fill().Padding(pad, 34).AlignItems(ui.Center).Background(kit.Bg).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(800).Gap(gap).Children(func() {
			now := a.clock()
			ui.Row(c).Gap(12).Children(func() {
				kit.Text(c, "2FA 验证器", 25, kit.Ink).Bold()
				ui.Spacer(c)
				kit.Icon(c, lock, 15, kit.Green)
				kit.Text(c, "离线运行", 13, kit.Green)
			})
			a.switcher(c)
			if a.problem != "" {
				kit.Text(c, a.problem, 13, kit.Danger)
			}
			if a.selected < 0 {
				a.input(c)
			} else {
				a.accountHeader(c)
			}
			item, err := a.current()
			if err != nil {
				kit.Text(c, err.Error(), 13, kit.Danger)
			}
			a.card(c, item, now)
			a.verify(c, item, now)
		})
	})
	a.picker(c)
	a.dialogs(c)
}

func (a *App) switcher(c *ui.Context) {
	ui.Row(c).Gap(8).Children(func() {
		tab := func(label string, sym *ui.SVG, active bool) bool {
			b := ui.ButtonBase(c.Key(label)).Label(label).Height(36).Radius(9).Gap(7).PaddingX(12)
			color := kit.Muted
			if active {
				b.Background(kit.Pale)
				color = kit.Accent
			} else if b.Hovered() {
				b.Background(kit.Paper)
			}
			b.Children(func() {
				kit.Icon(c, sym, 16, color)
				kit.Text(c, label, 14, color).FontWeight(600)
				if sym == inbox {
					kit.Text(c, fmt.Sprint(len(a.accounts)), 12, color)
				}
			})
			return b.Clicked()
		}
		if tab("临时验证", bolt, a.selected < 0) && a.selected >= 0 {
			a.selectAccount(-1)
			c.Invalidate()
		}
		if tab("我的账户", inbox, a.selected >= 0) {
			a.query = ""
			a.picking = true
			c.Invalidate()
		}
		ui.Spacer(c)
		if a.selected < 0 {
			item, _ := a.current()
			if kit.Action(c, "保存账户", plus, kit.Paper, kit.Accent, item.Valid() && a.store != nil) {
				a.name = item.Name
				a.formError = ""
				a.editing = true
			}
		}
	})
}

func (a *App) picker(c *ui.Context) {
	ui.Modal(c, &a.picking, func() {
		ui.Column(c).Width(395).Padding(8).Gap(14).Children(func() {
			kit.Text(c, "选择账户", 20, kit.Ink).Bold()
			if len(a.accounts) == 0 {
				ui.Column(c).Height(130).Center().Gap(12).Children(func() {
					kit.Icon(c, inbox, 32, kit.Muted)
					kit.Text(c, "暂无已保存账户", 15, kit.Ink).Bold()
					kit.Text(c, "在临时验证中输入密钥，点击「保存账户」。", 13, kit.Muted)
				})
			} else {
				field := ui.SearchField(c.Key("search"), &a.query).AutoFocus().Label("搜索账户").Placeholder("搜索账户").Height(38)
				first := -1
				ui.Scroll(c).Height(float32(min(5, len(a.accounts)) * 46)).Gap(4).Children(func() {
					for i, item := range a.accounts {
						if !strings.Contains(strings.ToLower(item.Name), strings.ToLower(strings.TrimSpace(a.query))) {
							continue
						}
						if first < 0 {
							first = i
						}
						b := ui.ButtonBase(c.Key(item.Name)).Label(item.Name).Height(42).Gap(10).Radius(8).PaddingX(10)
						if i == a.selected {
							b.Background(kit.Pale)
						} else if b.Hovered() {
							b.Background(kit.Paper)
						}
						b.Children(func() {
							kit.Icon(c, key, 17, kit.Accent)
							kit.Text(c, item.Name, 14, kit.Ink).SingleLine().Grow(1).MinWidth(0).Tooltip(item.Name)
							if i == a.selected {
								kit.Icon(c, check, 16, kit.Accent)
							}
						})
						if b.Clicked() {
							a.selectAccount(i)
							a.picking = false
							c.Invalidate()
						}
					}
					if first < 0 {
						kit.Text(c, "没有匹配的账户", 13, kit.Muted).Padding(10)
					}
				})
				if first >= 0 && field.Submitted() {
					a.selectAccount(first)
					a.picking = false
					c.Invalidate()
				}
			}
			ui.Row(c).Justify(ui.End).Children(func() {
				if kit.Action(c, "关闭", nil, kit.Ink, kit.Paper, true) {
					a.picking = false
				}
			})
		})
	})
}

func (a *App) accountHeader(c *ui.Context) {
	item := a.accounts[a.selected]
	ui.Row(c).Gap(8).Height(75).PaddingX(15).Background(kit.Paper).Border(1, kit.Line).Radius(12).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
			kit.Text(c, item.Name, 17, kit.Ink).Bold().SingleLine().Tooltip(item.Name)
			kit.Text(c, fmt.Sprintf("已加密保存    ·    %s    ·    %d 位    ·    %d 秒", item.Algorithm, item.Digits, item.Period), 13, kit.Muted)
		})
		if kit.Small(c, "重命名", edit, kit.Muted) {
			a.name = item.Name
			a.formError = ""
			a.editing = true
		}
		if kit.Small(c, "删除账户", trash, kit.Danger) {
			a.deleting = true
		}
	})
}

func (a *App) input(c *ui.Context) {
	ui.Column(c).Gap(9).Children(func() {
		ui.Row(c).Height(32).Gap(7).Children(func() {
			kit.Icon(c, key, 17, kit.Muted)
			kit.Text(c, "验证密钥", 14, kit.Ink).FontWeight(600)
			ui.Spacer(c)
			if a.secret == "" {
				kit.Text(c, "临时使用，不自动保存", 12, kit.Muted)
			}
			if a.secret != "" && kit.Small(c, "清空密钥", trash, kit.Muted) {
				a.selectAccount(-1)
				c.Invalidate()
			}
		})
		ui.Row(c).Gap(9).Children(func() {
			ui.Row(c).Grow(1).MinWidth(0).Radius(10).Background(kit.Paper).Border(1, kit.Line).Padding(4, 6, 4, 14).Height(46).Children(func() {
				field := ui.TextInputBase(c.Key(a.generation), &a.secret).Grow(1).MinWidth(0).Height(34).Label("输入密钥").Placeholder("输入 Base32 密钥或 otpauth:// 链接")
				if !a.reveal {
					field.Password()
				}
				if field.Changed() {
					a.resetCheck()
					c.Invalidate()
				}
				caption, ic := "显示密钥", eye
				if a.reveal {
					caption = "隐藏密钥"
					ic = hide
				}
				if kit.Small(c, caption, ic, kit.Muted) {
					a.reveal = !a.reveal
					c.Invalidate()
				}
			})
			if kit.Action(c, "粘贴", paste, kit.Accent, kit.Pale, true) {
				s := strings.TrimSpace(a.clip.ReadText())
				if s != "" {
					a.selectAccount(-1)
					a.secret = s
					c.Invalidate()
				}
			}
		})
	})
}

func (a *App) verify(c *ui.Context, item totp.Account, now time.Time) {
	ui.Column(c).Radius(15).Background(kit.Paper).Border(1, kit.Line).Padding(20, 22).Gap(12).Children(func() {
		ui.Row(c).Gap(10).Children(func() {
			kit.Text(c, "核对验证码", 16, kit.Ink).Bold()
			kit.Text(c, "可选", 12, kit.Muted).Background(kit.Bg).Padding(3, 7).Radius(6)
		})
		ui.Row(c).Gap(12).Children(func() {
			n := item.Digits
			if n == 0 {
				n = 6
			}
			field := ui.TextInput(c.Key(a.generation), &a.candidate).Label("待核对验证码").Grow(1).MinWidth(0).Height(40).PaddingX(12).Placeholder(fmt.Sprintf("输入需要核对的 %d 位验证码", n))
			if field.Changed() {
				a.checked = time.Time{}
			}
			ready := item.Valid() && strings.TrimSpace(a.candidate) != ""
			if kit.Action(c, "核对", check, kit.Paper, kit.Accent, ready) || (ready && field.Submitted()) {
				a.checked = now
				c.Invalidate()
			}
		})
		msg, color := "仅核对当前时间段的验证码，请确保电脑时间准确。", kit.Muted
		if !a.checked.IsZero() && item.Valid() {
			if a.checked.Unix()/int64(item.Period) != now.Unix()/int64(item.Period) {
				msg = "验证码已刷新，请重新核对。"
			} else if item.Matches(a.candidate, now) {
				msg = "验证通过，与当前动态码一致。"
				color = kit.Green
			} else {
				msg = "验证码不匹配，请检查密钥、验证码和系统时间。"
				color = kit.Danger
			}
		}
		kit.Text(c, msg, 13, color)
	})
}

func (a *App) dialogs(c *ui.Context) {
	ui.Modal(c, &a.editing, func() {
		ui.Column(c).Width(355).Gap(15).Padding(8).Children(func() {
			title := "保存账户"
			if a.selected >= 0 {
				title = "重命名账户"
			}
			kit.Text(c, title, 20, kit.Ink).Bold()
			kit.Text(c, "名称和密钥将使用当前 Windows 用户加密保存。", 13, kit.Muted)
			input := ui.TextInput(c.Key("account-name"), &a.name).AutoFocus().Label("账户名称").Height(41).PaddingX(11).Placeholder("账户名称，例如 工作邮箱")
			if a.formError != "" {
				kit.Text(c, a.formError, 13, kit.Danger)
			}
			ui.Row(c).Justify(ui.End).Gap(10).Children(func() {
				if kit.Action(c, "取消", nil, kit.Ink, kit.Bg, true) {
					a.editing = false
				}
				if kit.Action(c, "保存", nil, kit.Paper, kit.Accent, true) || input.Submitted() {
					a.save()
					c.Invalidate()
				}
			})
		})
	})
	if a.selected >= 0 {
		if ui.AlertDialog(c, &a.deleting, "删除账户？", "将移除「"+a.accounts[a.selected].Name+"」的本地密钥。请确认已有备份或其他登录方式。", "删除", "取消") == 0 {
			a.remove()
			c.Invalidate()
		}
	}
}
