// Package shell owns navigation. Tool-specific state stays inside each tool.
package shell

import (
	"strings"

	"dailytools/internal/kit"
	"github.com/egoist/mygo/ui"
)

type Tool struct {
	ID, Name, Group, Keywords string
	Icon                      *ui.SVG
	View                      func(*ui.Context)
	Leave                     func()
}

type App struct {
	name, version, guide, notices string
	tools                         []Tool
	active                        int
	query                         string
	search                        ui.Handle
}

const (
	help  = -1
	about = -2
)

var (
	logo = kit.SVG("M3 5a2 2 0 0 1 2-2h5v7H3z M14 3h5a2 2 0 0 1 2 2v5h-7z M3 14h7v7H5a2 2 0 0 1-2-2z M14 17.5h7 M17.5 14v7")
	book = kit.SVG("M12 6Q8 3 2 5v15q6-2 10 1 4-3 10-1V5q-6-2-10 1v15")
	info = kit.SVG("M22 12a10 10 0 1 1-20 0a10 10 0 1 1 20 0M12 11v6M12 7v.1")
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
	return &App{name: name, version: version, guide: guide, notices: notices, tools: tools}
}

func (a *App) open(c *ui.Context, next int) {
	if next != a.active {
		if a.active >= 0 && a.tools[a.active].Leave != nil {
			a.tools[a.active].Leave()
		}
		a.active = next
	}
	a.query = ""
	c.Invalidate()
}

func (a *App) View(c *ui.Context) {
	c.SetTheme(kit.Theme)
	ui.Row(c).Fill().AlignItems(ui.Stretch).Background(kit.Bg).Children(func() {
		a.sidebar(c)
		ui.Column(c.Key(a.active)).Grow(1).MinWidth(0).Children(func() {
			if a.active >= 0 {
				a.tools[a.active].View(c)
			} else {
				a.document(c)
			}
		})
	})
}

func (a *App) nav(c *ui.Context, i int, label string, symbol *ui.SVG) {
	b := ui.ButtonBase(c.Key(i)).Height(44).Gap(11).PaddingX(13).Radius(10).Label(label)
	color := kit.Muted
	if i >= 0 {
		color = kit.Ink
	}
	if a.active == i {
		color = kit.Accent
		b.Background(kit.Pale)
	} else if b.Hovered() {
		b.Background(kit.Bg)
	}
	b.Children(func() {
		kit.Icon(c, symbol, 19, color)
		kit.Text(c, label, 14, color).FontWeight(600).SingleLine().MinWidth(0).Grow(1)
		if i == about {
			kit.Text(c, "v"+a.version, 12, kit.Muted)
		}
	})
	if b.Clicked() {
		a.open(c, i)
	}
}

func (a *App) sidebar(c *ui.Context) {
	ui.Column(c).Width(224).Background(kit.Paper).Border(1, kit.Line).BorderWidth(0, 1, 0, 0).Padding(25, 15, 15, 15).Gap(16).Children(func() {
		ui.Row(c).Gap(11).PaddingX(7).Children(func() {
			ui.Box(c).Size(37, 37).Radius(11).Gradient(kit.Accent, ui.Hex("#6497FF"), 145).Center().Children(func() { kit.Icon(c, logo, 25, kit.Paper) })
			kit.Text(c, a.name, 20, kit.Ink).Bold()
		})
		if c.Shortcut(ui.Cmd, ui.KeyK) {
			a.search.SelectAll(c)
		}
		field := ui.SearchField(c.Key("tools"), &a.query).Label("搜索工具").Placeholder("搜索工具   Ctrl+K").Height(38).Bind(&a.search)
		q := strings.ToLower(strings.TrimSpace(a.query))
		ui.Scroll(c).Grow(1).Gap(5).Children(func() {
			first := -1
			groups := []string{}
			grouped := map[string][]int{}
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
			}
			for _, g := range groups {
				kit.Text(c, g, 13, kit.Muted).Padding(10, 13, 5, 13).FontWeight(600)
				for _, i := range grouped[g] {
					t := a.tools[i]
					a.nav(c, i, t.Name, t.Icon)
				}
			}
			if first < 0 {
				kit.Text(c, "未找到工具", 14, kit.Muted).Padding(12)
			} else if field.Submitted() {
				a.open(c, first)
			}
		})
		ui.Box(c).Height(1).Background(kit.Line)
		ui.Column(c).Gap(2).Children(func() {
			a.nav(c, help, "使用指南", book)
			a.nav(c, about, "关于", info)
		})
	})
}

func (a *App) document(c *ui.Context) {
	ui.Scroll(c).Grow(1).Padding(29, 34).Gap(16).Children(func() {
		if a.active == about {
			kit.Text(c, a.name, 26, kit.Ink).Bold()
			kit.Text(c, "版本 "+a.version+"    ·    Windows x64    ·    MyGo 原生界面", 14, kit.Muted)
			kit.Text(c, "第三方许可", 18, kit.Ink).Bold()
			for _, block := range strings.Split(strings.ReplaceAll(a.notices, "\r\n", "\n"), "\n\n") {
				if s := strings.TrimSpace(block); s != "" {
					kit.Text(c, s, 13, kit.Muted)
				}
			}
			return
		}
		for _, s := range strings.Split(a.guide, "\n") {
			s = strings.TrimSpace(s)
			switch {
			case strings.HasPrefix(s, "# "):
				kit.Text(c, s[2:], 26, kit.Ink).Bold()
			case strings.HasPrefix(s, "## "):
				kit.Text(c, s[3:], 17, kit.Accent).Bold().Margin(6, 0, 0, 0)
			case s != "":
				kit.Text(c, strings.ReplaceAll(s, "`", ""), 14, kit.Ink)
			}
		}
	})
}
