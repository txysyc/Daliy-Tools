// Package shell owns navigation. Tool-specific state stays inside each tool.
package shell

import (
	"math"
	"strings"

	"dailytools/internal/kit"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type Tool struct {
	ID, Name, Group, Keywords string
	Icon                      *ui.SVG
	GroupIcon                 *ui.SVG
	View                      func()
	Leave                     func()
}

type App struct {
	name, version, guide, notices string
	tools                         []Tool
	settingsView                  func()
	active                        *ui.Signal[int]
	query                         *ui.Signal[string]
	collapsed                     *ui.Signal[map[string]bool]
	searchEl                      *ui.TextInputElement
}

const (
	help     = -1
	about    = -2
	settings = -3
)

var (
	logo        = kit.SVG("M3 5a2 2 0 0 1 2-2h5v7H3z M14 3h5a2 2 0 0 1 2 2v5h-7z M3 14h7v7H5a2 2 0 0 1-2-2z M14 17.5h7 M17.5 14v7")
	book        = kit.SVG("M12 6Q8 3 2 5v15q6-2 10 1 4-3 10-1V5q-6-2-10 1v15")
	info        = kit.SVG("M22 12a10 10 0 1 1-20 0a10 10 0 1 1 20 0M12 11v6M12 7v.1")
	gearIcon    = kit.SVG("M12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6z M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09a1.65 1.65 0 0 0-1-1.51 1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09a1.65 1.65 0 0 0 1.51-1 1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33h.01a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82v.01a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z")
	chevronUp   = kit.SVG("M6 15l6-6 6 6")
	chevronDown = kit.SVG("M6 9l6 6 6-6")
	folderIcon  = kit.SVG("M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z")

	rootStyle = s.Of(
		s.Width(s.Fill), s.Height(s.Fill),
		s.Align(s.Stretch),
		s.Background(kit.Bg),
	)
	sidebarStyle = s.Of(
		s.Width(228),
		s.Height(s.Fill),
		s.Background(kit.Paper),
		s.BorderColor(kit.Line),
		s.BorderWidth(0, 1, 0, 0),
		s.Padding(24, 12, 14, 12),
		s.Gap(14),
		s.NoShrink(true),
	)
	logoBoxStyle = s.Of(
		s.Width(36), s.Height(36),
		s.Radius(11),
		s.Align(s.Center), s.Justify(s.Center),
		s.NoShrink(true),
		ui.GradientFill(ui.LinearGradient{
			From:  kit.Accent,
			To:    s.Hex("#6497FF"),
			Angle: 145,
		}),
	)
	childrenBoxStyle = s.Of(
		s.Margin(0, 0, 4, 19),
		s.Padding(0, 0, 0, 6),
		s.BorderColor(kit.Line),
		s.BorderWidth(0, 0, 0, 1),
		s.Gap(2),
	)
)

func New(name, version, guide, notices string, tools ...Tool) *App {
	if len(tools) == 0 {
		panic("shell requires a tool")
	}
	ids := map[string]bool{}
	for _, t := range tools {
		if ids[t.ID] || t.ID == "" || t.Name == "" || t.Group == "" || t.Icon == nil || t.View == nil {
			panic("invalid or duplicate tool: " + t.ID)
		}
		ids[t.ID] = true
	}
	return &App{
		name:      name,
		version:   version,
		guide:     guide,
		notices:   notices,
		tools:     tools,
		active:    ui.NewSignal(0),
		query:     ui.NewSignal(""),
		collapsed: ui.NewSignalFunc(map[string]bool{}, nil),
	}
}

func (a *App) open(next int) {
	cur := a.active.Peek()
	if next != cur {
		if cur >= 0 && a.tools[cur].Leave != nil {
			a.tools[cur].Leave()
		}
		a.active.Set(next)
	}
	if next >= 0 {
		g := a.tools[next].Group
		prev := a.collapsed.Peek()
		if prev[g] {
			nextMap := make(map[string]bool, len(prev))
			for k, v := range prev {
				if k != g {
					nextMap[k] = v
				}
			}
			a.collapsed.Set(nextMap)
		}
	}
	a.query.Set("")
}

// SetSettingsView registers the Data & Settings page shown in the sidebar footer.
func (a *App) SetSettingsView(view func()) {
	a.settingsView = view
}

// OpenID switches to the tool with the given ID and expands its sidebar group.
func (a *App) OpenID(id string) bool {
	for i, t := range a.tools {
		if t.ID == id {
			a.open(i)
			return true
		}
	}
	return false
}

func (a *App) toggleGroup(g string) {
	prev := a.collapsed.Peek()
	next := make(map[string]bool, len(prev)+1)
	for k, v := range prev {
		next[k] = v
	}
	if next[g] {
		delete(next, g)
	} else {
		next[g] = true
	}
	a.collapsed.Set(next)
}

func (a *App) View() {
	ui.Current().SetTheme(kit.Theme)
	ui.Row().Style(rootStyle).Children(func() {
		a.sidebar()
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill)).Children(func() {
			ui.Dynamic(func() {
				idx := a.active.Get()
				switch {
				case idx >= 0:
					a.tools[idx].View()
				case idx == settings && a.settingsView != nil:
					a.settingsView()
				default:
					a.document(idx)
				}
			})
		})
	})
}

func (a *App) nav(i int, label string, symbol *ui.SVG, child bool) {
	height := float32(42)
	padLeft := float32(12)
	iconSize := float32(18)
	fontSize := float32(14)
	if child {
		height = 36
		padLeft = 14
		iconSize = 16
		fontSize = 13.5
	}
	baseColor := kit.Muted
	if i >= 0 {
		baseColor = kit.Ink
	}
	isActive := func() bool { return a.active.Get() == i }
	fg := func() s.Color {
		if isActive() {
			return kit.Accent
		}
		return baseColor
	}

	b := ui.ButtonBase().Label(label).Style(
		s.Width(s.Fill),
		s.Height(height),
		s.Gap(10),
		s.Padding(0, 12, 0, padLeft),
		s.Radius(9),
		s.Align(s.Center),
		s.Hover(s.Background(kit.Bg)),
		s.When(isActive, s.Background(kit.Pale)),
	).OnClick(func() { a.open(i) })

	b.Children(func() {
		ui.Icon(symbol).Style(s.FontSize(iconSize), s.TextColor(fg), s.NoShrink(true))
		ui.Text(label).Style(
			s.FontSize(fontSize),
			s.TextColor(fg),
			s.FontWeight(s.Medium),
			s.NoWrap(true),
			s.MinWidth(0),
			s.Grow(1),
		)
		if i == about {
			kit.Text("v"+a.version, 12, kit.Muted)
		}
	})
}

func (a *App) groupHeader(group string, icon *ui.SVG, expanded, hasActive func() bool) {
	highlight := func() bool { return !expanded() && hasActive() }
	fg := func() s.Color {
		if highlight() {
			return kit.Accent
		}
		return kit.Ink
	}
	arrowFg := func() s.Color {
		if highlight() {
			return kit.Accent
		}
		return kit.Muted
	}
	arrowIcon := func() *ui.SVG {
		if expanded() {
			return chevronUp
		}
		return chevronDown
	}
	ui.ButtonBase().Label(group).Style(
		s.Width(s.Fill),
		s.Height(38),
		s.Gap(10),
		s.Padding(0, 11),
		s.Radius(9),
		s.Align(s.Center),
		s.Hover(s.Background(kit.Bg)),
		s.When(highlight, s.Background(kit.Pale)),
	).OnClick(func() {
		if strings.TrimSpace(a.query.Peek()) == "" {
			a.toggleGroup(group)
		}
	}).Children(func() {
		ui.Icon(icon).Style(s.FontSize(17), s.TextColor(fg), s.NoShrink(true))
		ui.Text(group).Style(
			s.FontSize(14),
			s.TextColor(fg),
			s.FontWeight(s.Semibold),
			s.NoWrap(true),
			s.MinWidth(0),
			s.Grow(1),
		)
		ui.Icon(arrowIcon).Style(s.FontSize(15), s.TextColor(arrowFg), s.NoShrink(true))
	})
}

func (a *App) firstMatch() int {
	q := strings.ToLower(strings.TrimSpace(a.query.Peek()))
	for i, t := range a.tools {
		if strings.Contains(strings.ToLower(t.Name+" "+t.Group+" "+t.Keywords), q) {
			return i
		}
	}
	return -1
}

func (a *App) sidebar() {
	ui.Column().Style(sidebarStyle).Children(func() {
		ui.Row().Style(s.Gap(11), s.Padding(0, 6), s.Align(s.Center)).Children(func() {
			ui.Box().Style(logoBoxStyle).Children(func() {
				kit.Icon(logo, 24, kit.Paper)
			})
			kit.Text(a.name, 19, kit.Ink).Style(s.FontWeight(s.Bold), s.NoWrap(true))
		})

		ui.Shortcut(ui.Cmd, ui.KeyK, func() {
			if a.searchEl != nil && a.searchEl.Valid() {
				a.searchEl.Focus()
				a.searchEl.SetTextSelection(0, math.MaxInt)
			}
		})
		searchInput := ui.SearchField(a.query).
			Placeholder("搜索工具   Ctrl+K").
			OnSubmit(func() {
				if first := a.firstMatch(); first >= 0 {
					a.open(first)
				}
			})
		a.searchEl = searchInput
		searchInput.Label("搜索工具").Style(s.Height(38), s.Width(s.Fill))

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.Gap(4)).Children(func() {
			ui.Dynamic(func() {
				q := strings.ToLower(strings.TrimSpace(a.query.Get()))
				first := -1
				groups := []string{}
				grouped := map[string][]int{}
				groupIcons := map[string]*ui.SVG{}
				for i, t := range a.tools {
					if !strings.Contains(strings.ToLower(t.Name+" "+t.Group+" "+t.Keywords), q) {
						continue
					}
					if first < 0 {
						first = i
					}
					if len(grouped[t.Group]) == 0 {
						groups = append(groups, t.Group)
					}
					grouped[t.Group] = append(grouped[t.Group], i)
					if groupIcons[t.Group] == nil && t.GroupIcon != nil {
						groupIcons[t.Group] = t.GroupIcon
					}
				}
				if first < 0 {
					kit.Text("未找到工具", 14, kit.Muted).Style(s.Padding(12))
					return
				}
				for _, g := range groups {
					group := g
					icon := groupIcons[group]
					if icon == nil {
						icon = folderIcon
					}
					items := grouped[group]
					expanded := func() bool {
						return q != "" || !a.collapsed.Get()[group]
					}
					hasActive := func() bool {
						cur := a.active.Get()
						for _, i := range items {
							if cur == i {
								return true
							}
						}
						return false
					}
					ui.Column().Style(s.Gap(2), s.Width(s.Fill)).Children(func() {
						a.groupHeader(group, icon, expanded, hasActive)
						ui.Show(expanded, func() {
							ui.Column().Style(childrenBoxStyle).Children(func() {
								for _, i := range items {
									t := a.tools[i]
									a.nav(i, t.Name, t.Icon, true)
								}
							})
						})
					})
				}
			})
		})

		ui.Box().Style(s.Height(1), s.Width(s.Fill), s.Background(kit.Line))
		ui.Column().Style(s.Gap(2), s.Width(s.Fill)).Children(func() {
			if a.settingsView != nil {
				a.nav(settings, "数据与设置", gearIcon, false)
			}
			a.nav(help, "使用指南", book, false)
			a.nav(about, "关于", info, false)
		})
	})
}

func (a *App) document(idx int) {
	ui.ScrollView().Style(
		s.Grow(1),
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(kit.Bg),
		s.Padding(kit.PagePadY, kit.PagePadX),
		s.Gap(14),
	).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(780), s.Gap(14)).Children(func() {
			if idx == about {
				kit.PageHeader("关于", func() {
					kit.StatusPill("v"+a.version, nil, kit.Accent, kit.Pale)
				})
				ui.Row().Style(
					s.Width(s.Fill), s.Padding(18, 20), s.Gap(16),
					s.Radius(kit.CardRadius), s.Background(kit.Paper),
					s.BorderWidth(1), s.BorderColor(kit.Line), s.Align(s.Center),
				).Children(func() {
					ui.Box().Style(s.Width(48), s.Height(48), s.Radius(14),
						s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
						ui.GradientFill(ui.LinearGradient{From: kit.Accent, To: s.Hex("#6497FF"), Angle: 145}),
					).Children(func() {
						kit.Icon(logo, 30, kit.Paper)
					})
					ui.Column().Style(s.Gap(4), s.Grow(1), s.MinWidth(0)).Children(func() {
						kit.Text(a.name, 20, kit.Ink).Style(s.FontWeight(s.Bold))
						kit.Text("离线桌面工具箱  ·  Windows x64  ·  MyGo 原生界面", 13, kit.Muted)
					})
				})
				ui.Column().Style(
					s.Width(s.Fill), s.Padding(16, 18), s.Gap(12),
					s.Radius(kit.CardRadius), s.Background(kit.Paper),
					s.BorderWidth(1), s.BorderColor(kit.Line),
				).Children(func() {
					kit.Text("第三方许可", 15, kit.Ink).Style(s.FontWeight(s.Bold))
					for _, block := range strings.Split(strings.ReplaceAll(a.notices, "\r\n", "\n"), "\n\n") {
						if text := strings.TrimSpace(block); text != "" {
							kit.Text(text, 12.5, kit.Muted).Style(s.Font("Consolas"))
						}
					}
				})
				return
			}

			// Group guide markdown into clean per-section cards.
			type section struct {
				heading string
				lines   []string
			}
			var sections []section
			var cur *section
			pageTitle := "使用指南"
			for _, line := range strings.Split(a.guide, "\n") {
				line = strings.TrimSpace(line)
				switch {
				case strings.HasPrefix(line, "# "):
					pageTitle = line[2:]
				case strings.HasPrefix(line, "## "):
					sections = append(sections, section{heading: line[3:]})
					cur = &sections[len(sections)-1]
				case line != "":
					clean := strings.ReplaceAll(line, "`", "")
					if cur == nil {
						sections = append(sections, section{})
						cur = &sections[len(sections)-1]
					}
					cur.lines = append(cur.lines, clean)
				}
			}
			kit.PageHeader(pageTitle, nil)
			for _, sec := range sections {
				ui.Column().Style(
					s.Width(s.Fill), s.Padding(15, 18), s.Gap(8),
					s.Radius(kit.CardRadius), s.Background(kit.Paper),
					s.BorderWidth(1), s.BorderColor(kit.Line),
				).Children(func() {
					if sec.heading != "" {
						kit.Text(sec.heading, 15, kit.Accent).Style(s.FontWeight(s.Bold))
					}
					for _, l := range sec.lines {
						kit.Text(l, 13.5, kit.Ink)
					}
				})
			}
		})
	})
}
