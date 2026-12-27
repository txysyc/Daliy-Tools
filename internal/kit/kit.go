package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	Ink        = s.Hex("#19243B")
	Muted      = s.Hex("#657490")
	Line       = s.Hex("#DFE5EF")
	Accent     = s.Hex("#315EEB")
	AccentDark = s.Hex("#244AC9")
	Pale       = s.Hex("#EAF0FF")
	PaleHover  = s.Hex("#DAE6FF")
	Paper      = s.Hex("#FFFFFF")
	Bg         = s.Hex("#F5F7FC")
	Green      = s.Hex("#0B826B")
	Danger     = s.Hex("#C13946")
	Theme      = makeTheme()

	// Unified spacing and surface tokens shared across every tool page.
	PagePadY     float32 = 24
	PagePadX     float32 = 30
	CompactPadY  float32 = 14
	CompactPadX  float32 = 16
	SectionGap   float32 = 16
	CompactGap   float32 = 10
	CardRadius   float32 = 12
	ControlRad   float32 = 8
	PageTitleSz  float32 = 22
	CardPadY     float32 = 16
	CardPadX     float32 = 18
	CardStyle    = s.Of(
		s.Width(s.Fill),
		s.Padding(CardPadY, CardPadX),
		s.Gap(10),
		s.Radius(CardRadius),
		s.Background(Paper),
		s.BorderWidth(1),
		s.BorderColor(Line),
	)
)

func makeTheme() *ui.Theme {
	t := ui.LightTheme()
	t.Background = Bg
	t.Surface = Paper
	t.Text = Ink
	t.TextMuted = Muted
	t.Border = Line
	t.Accent = Accent
	t.InactiveAccent = Accent
	t.Focus = Accent
	t.Radius = 9
	t.FontSize = 14
	return t
}

func SVG(d string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="` + d + `"/></svg>`))
}

func Icon(ic *ui.SVG, size float32, color s.Color) ui.Element {
	return ui.Icon(ic).Style(s.FontSize(size), s.TextColor(color), s.NoShrink(true))
}

func Text[T ui.StringValue](text T, size float32, color s.Color) ui.Element {
	return ui.Text(text).Style(s.FontSize(size), s.TextColor(color))
}

func actionHover(back s.Color) s.Color {
	switch back {
	case Accent:
		return AccentDark
	case Paper:
		return Bg
	default:
		return PaleHover
	}
}

func Action(label string, ic *ui.SVG, fg, back s.Color, onClick func()) ui.Element {
	return ActionDyn(label, ic, fg, back, nil, onClick)
}

func ActionDyn[T ui.StringValue](label T, ic *ui.SVG, fg, back s.Color, enabled func() bool, onClick func()) ui.Element {
	hover := actionHover(back)
	b := ui.ButtonBase().Label(label).Style(
		s.Radius(9),
		s.Padding(0, 14),
		s.Height(38),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Gap(7),
		s.Background(back),
		s.NoShrink(true),
		s.Hover(s.Background(hover)),
		s.Pressed(s.Background(hover)),
		s.Disabled(s.Opacity(0.5)),
	)
	if enabled != nil {
		b.Disabled(func() bool { return !enabled() })
	}
	b.Children(func() {
		if ic != nil {
			Icon(ic, 17, fg)
		}
		Text(label, 14, fg).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
	})
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

func Small(id string, ic *ui.SVG, fg s.Color, onClick func()) ui.Element {
	b := ui.ButtonBase().Label(id).Tooltip(id).Style(
		s.Width(32),
		s.Height(32),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Radius(7),
		s.NoShrink(true),
		s.Hover(s.Background(Pale)),
		s.Pressed(s.Background(PaleHover)),
	)
	b.Children(func() { Icon(ic, 18, fg) })
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// PageHeader renders the consistent top title bar anchored at the same spot on every page.
func PageHeader(title string, right func()) {
	ui.Row().Style(s.Width(s.Fill), s.Height(34), s.Gap(10), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		Text(title, PageTitleSz, Ink).Style(s.FontWeight(s.Bold), s.NoWrap(true))
		ui.Spacer()
		if right != nil {
			right()
		}
	})
}

// StatusPill renders a subtle colored status chip used in page headers.
func StatusPill(label string, ic *ui.SVG, fg, bg s.Color) {
	ui.Row().Style(s.Padding(4, 10), s.Radius(999), s.Background(bg), s.Gap(5), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		if ic != nil {
			Icon(ic, 13, fg)
		}
		Text(label, 12, fg).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
	})
}
