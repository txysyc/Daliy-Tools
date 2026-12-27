package donutui

import (
	"fmt"
	"strings"

	"dailytools/internal/donut"
	"dailytools/internal/kit"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	SubIcon   = kit.SVG("M4 7h12M13 4l3 3-3 3 M20 17H8M11 14l-3 3 3 3")
	IPIcon    = kit.SVG("M22 12a10 10 0 1 1-20 0a10 10 0 1 1 20 0 M2 12h20 M12 2a15 15 0 0 1 0 20 a15 15 0 0 1 0-20")
	ChainIcon = kit.SVG("M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71 M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71")

	refreshIc  = kit.SVG("M20 11a8 8 0 1 0 2 5.3 M20 4v7h-7")
	folderIc   = kit.SVG("M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z")
	copyIc     = kit.SVG("M10 8h9q2 0 2 2v9q0 2-2 2h-9q-2 0-2-2v-9q0-2 2-2z M15 5q0-2-2-2H5Q3 3 3 5v8q0 2 2 2")
	checkIc    = kit.SVG("M4 12l5 5 11-11")
	trashIc    = kit.SVG("M3 6h18M9 6V3h6v3M6 6l1 15h10l1-15M10 10v7m4-7v7")
	downloadIc = kit.SVG("M12 3v12m0 0-4-4m4 4 4-4 M4 17v3h16v-3")
	shieldIc   = kit.SVG("M12 2 4 5v6.5Q4 18 12 22q8-4 8-10.5V5z M9 12l2 2 4-4")
	alertIc    = kit.SVG("M12 3 2 20h20z M12 9v5 M12 17v.1")
	plusIc     = kit.SVG("M12 5v14M5 12h14")
	upIc         = kit.SVG("M12 19V5m0 0-5 5m5-5 5 5")
	downIc       = kit.SVG("M12 5v14m0 0-5-5m5 5 5-5")
	saveIc       = kit.SVG("M5 4h11l3 3v13H5z M8 4v5h8V4 M8 20v-6h8v6")
	iconX        = kit.SVG("M18 6L6 18M6 6l12 12")
	chevronRight = kit.SVG("M9 6l6 6-6 6")
	chevronDown  = kit.SVG("M6 9l6 6 6-6")

	greenBg  = s.Hex("#E6F6F2")
	amber    = s.Hex("#B45309")
	amberBg  = s.Hex("#FEF3C7")
	redBg    = s.Hex("#FDECEF")
	grayBg   = s.Hex("#EDF1F7")
	violet   = s.Hex("#6D28D9")
	violetBg = s.Hex("#F1ECFF")
	teal     = s.Hex("#0F766E")
	tealBg   = s.Hex("#E6F6F4")
	sky      = s.Hex("#0369A1")
	skyBg    = s.Hex("#E6F4FC")

	cardStyle = kit.CardStyle
)

func protoColors(n donut.Node) (fg, bg s.Color) {
	if !n.DonutReady {
		return kit.Danger, redBg
	}
	switch n.Protocol {
	case "trojan":
		return kit.Accent, kit.Pale
	case "vless":
		return violet, violetBg
	case "vmess":
		return teal, tealBg
	case "hysteria2":
		return amber, amberBg
	case "ss":
		return sky, skyBg
	default:
		return kit.Accent, kit.Pale
	}
}

func scoreColors(res donut.IPCheckResult) (fg, bg s.Color) {
	if res.OK && res.Score >= 70 && res.IsNonHosting() {
		return kit.Green, greenBg
	}
	if res.OK && res.Score >= 35 && res.Category != "代理/VPN" {
		return amber, amberBg
	}
	return kit.Danger, redBg
}

func btnHoverColor(back s.Color) s.Color {
	switch back {
	case kit.Accent:
		return kit.AccentDark
	case kit.Paper:
		return kit.Bg
	case redBg:
		return s.Hex("#FAD8DE")
	case kit.Bg:
		return kit.Pale
	case greenBg:
		return s.Hex("#D1EFE7")
	default:
		return kit.PaleHover
	}
}

func compactAction[T ui.StringValue](label T, ic *ui.SVG, fg, back s.Color, enabled func() bool, onClick func()) ui.Element {
	hover := btnHoverColor(back)
	attrs := []s.Attr{
		s.Radius(8), s.Padding(0, 10), s.Height(32),
		s.Align(s.Center), s.Justify(s.Center), s.Gap(5),
		s.Background(back), s.NoShrink(true),
		s.Hover(s.Background(hover)),
		s.Pressed(s.Background(hover)),
		s.Disabled(s.Opacity(0.5)),
	}
	if back == kit.Paper {
		attrs = append(attrs, s.BorderWidth(1), s.BorderColor(kit.Line))
	}
	b := ui.ButtonBase().Label(label).Style(attrs...)
	if enabled != nil {
		b.Disabled(func() bool { return !enabled() })
	}
	b.Children(func() {
		if ic != nil {
			kit.Icon(ic, 14, fg)
		}
		kit.Text(label, 12.5, fg).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
	})
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

func miniBtn[T ui.StringValue](label T, fg, back s.Color, enabled func() bool, onClick func()) ui.Element {
	hover := btnHoverColor(back)
	attrs := []s.Attr{
		s.Radius(6), s.Padding(0, 8), s.Height(26),
		s.Align(s.Center), s.Justify(s.Center),
		s.Background(back), s.NoShrink(true),
		s.Hover(s.Background(hover)),
		s.Pressed(s.Background(hover)),
		s.Disabled(s.Opacity(0.5)),
	}
	if back == kit.Paper {
		attrs = append(attrs, s.BorderWidth(1), s.BorderColor(kit.Line))
	}
	b := ui.ButtonBase().Label(label).Style(attrs...)
	if enabled != nil {
		b.Disabled(func() bool { return !enabled() })
	}
	b.Children(func() {
		kit.Text(label, 11.5, fg).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
	})
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// ghostBtn renders a borderless, transparent secondary button to avoid box-on-box clutter.
func ghostBtn[T ui.StringValue](label T, fg s.Color, enabled func() bool, onClick func()) ui.Element {
	b := ui.ButtonBase().Label(label).Style(
		s.Height(28), s.Padding(0, 10), s.Radius(7),
		s.Align(s.Center), s.Justify(s.Center),
		s.Background(s.Transparent), s.NoShrink(true),
		s.Hover(s.Background(kit.Bg)),
		s.Pressed(s.Background(kit.Pale)),
		s.Disabled(s.Opacity(0.45)),
	)
	if enabled != nil {
		b.Disabled(func() bool { return !enabled() })
	}
	b.Children(func() {
		kit.Text(label, 12, fg).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
	})
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// softBtn renders a borderless tinted button for calm secondary actions.
func softBtn[T ui.StringValue](label T, fg, back s.Color, enabled func() bool, onClick func()) ui.Element {
	hover := btnHoverColor(back)
	b := ui.ButtonBase().Label(label).Style(
		s.Height(28), s.Padding(0, 10), s.Radius(7),
		s.Align(s.Center), s.Justify(s.Center),
		s.Background(back), s.NoShrink(true),
		s.Hover(s.Background(hover)),
		s.Pressed(s.Background(hover)),
		s.Disabled(s.Opacity(0.45)),
	)
	if enabled != nil {
		b.Disabled(func() bool { return !enabled() })
	}
	b.Children(func() {
		kit.Text(label, 12, fg).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
	})
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

func hairline() {
	ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(kit.Line.Alpha(0.65)), s.NoShrink(true))
}

func errorBanner(msg *ui.Signal[string]) {
	ui.Show(func() bool { return strings.TrimSpace(msg.Get()) != "" }, func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(8, 12), s.Radius(9), s.Background(redBg), s.Gap(8), s.Align(s.Center)).Children(func() {
			kit.Icon(alertIc, 15, kit.Danger)
			kit.Text(msg, 12.5, kit.Danger).Style(s.Grow(1), s.MinWidth(0))
		})
	})
}

func envBadge(text func() string, ok func() bool, clickable bool, onClick func(), tooltip string) {
	fg := func() s.Color {
		if ok() {
			return kit.Green
		}
		return amber
	}
	bg := func() s.Color {
		if ok() {
			return greenBg
		}
		return amberBg
	}
	if !clickable {
		b := ui.Box().Style(s.Padding(4, 9), s.Radius(7), s.Background(bg), s.NoShrink(true))
		if tooltip != "" {
			b.Tooltip(tooltip)
		}
		b.Children(func() {
			ui.Text(text).Style(s.FontSize(11.5), s.TextColor(fg), s.FontWeight(s.Semibold), s.NoWrap(true))
		})
		return
	}
	b := ui.ButtonBase().Label(text).Style(
		s.Height(28), s.Padding(0, 9), s.Radius(7), s.Align(s.Center), s.Background(bg), s.NoShrink(true),
	)
	if tooltip != "" {
		b.Tooltip(tooltip)
	}
	b.OnClick(onClick).Children(func() {
		ui.Text(text).Style(s.FontSize(11.5), s.TextColor(fg), s.FontWeight(s.Semibold), s.NoWrap(true))
	})
}

func renderScoreReasons(res donut.IPCheckResult) {
	if len(res.Reasons) == 0 {
		return
	}
	ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
		for _, r := range res.Reasons {
			icon := "•"
			col := kit.Muted
			switch r.Kind {
			case "good":
				icon = "✓"
				col = kit.Green
			case "warn":
				icon = "!"
				col = amber
			case "bad":
				icon = "×"
				col = kit.Danger
			}
			delta := ""
			if r.Delta > 0 {
				delta = fmt.Sprintf("[+%d] ", r.Delta)
			} else if r.Delta < 0 {
				delta = fmt.Sprintf("[%d] ", r.Delta)
			}
			line := delta + r.Label
			if r.Detail != "" {
				line += " — " + r.Detail
			}
			ui.Row().Style(s.Gap(6), s.Width(s.Fill)).Children(func() {
				kit.Text(icon, 11.5, col).Style(s.FontWeight(s.Bold), s.Width(14), s.NoWrap(true), s.NoShrink(true))
				kit.Text(line, 12, col).Style(s.Grow(1), s.MinWidth(0))
			})
		}
	})
}

func filterTab(label string, active func() bool, onClick func()) {
	fg := func() s.Color {
		if active() {
			return kit.Accent
		}
		return kit.Muted
	}
	ui.ButtonBase().Label(label).Style(
		s.Height(28), s.Padding(0, 10), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
		s.Hover(s.Background(kit.Paper.Alpha(0.7))),
		s.When(active, s.Background(kit.Paper), s.BorderWidth(1), s.BorderColor(kit.Line.Alpha(0.8))),
		s.NoShrink(true),
	).OnClick(onClick).Children(func() {
		ui.Text(label).Style(s.FontSize(12.5), s.TextColor(fg), s.FontWeight(s.Semibold), s.NoWrap(true))
	})
}

func segmentedTray(children func()) {
	ui.Row().Style(
		s.Gap(2), s.Padding(3), s.Radius(9),
		s.Background(s.Hex("#EBF0F8")),
		s.Align(s.Center), s.NoShrink(true),
	).Children(children)
}

func stepBadge(num string, fg, bg s.Color) {
	ui.Box().Style(
		s.Width(20), s.Height(20), s.Radius(999), s.Background(bg),
		s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
	).Children(func() {
		kit.Text(num, 11, fg).Style(s.FontWeight(s.Bold), s.NoWrap(true))
	})
}

func toggleCheck(label string, checked func() bool, onClick func()) {
	ui.ButtonBase().Label(label).Role(ui.RoleCheckBox).Style(
		s.Width(18), s.Height(18), s.Radius(5),
		s.Align(s.Center), s.Justify(s.Center),
		s.BorderWidth(1), s.BorderColor(kit.Line),
		s.Background(kit.Paper),
		s.NoShrink(true),
		s.When(checked, s.Background(kit.Accent), s.BorderColor(kit.Accent)),
	).OnClick(onClick).Children(func() {
		ui.Show(checked, func() {
			kit.Icon(checkIc, 12, kit.Paper)
		})
	})
}
