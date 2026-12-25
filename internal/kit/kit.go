package kit

import "github.com/egoist/mygo/ui"

var (
	Ink    = ui.Hex("#19243B")
	Muted  = ui.Hex("#657490")
	Line   = ui.Hex("#DFE5EF")
	Accent = ui.Hex("#315EEB")
	Pale   = ui.Hex("#EAF0FF")
	Paper  = ui.Hex("#FFFFFF")
	Bg     = ui.Hex("#F5F7FC")
	Green  = ui.Hex("#0B826B")
	Danger = ui.Hex("#C13946")
	Theme  = makeTheme()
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

func Icon(c *ui.Context, ic *ui.SVG, size float32, color ui.Color) {
	ui.Icon(c, ic).FontSize(size).TextColor(color)
}
func Text(c *ui.Context, s string, size float32, color ui.Color) ui.Element {
	return ui.Text(c, s).FontSize(size).TextColor(color)
}

func Action(c *ui.Context, label string, ic *ui.SVG, fg, back ui.Color, enabled bool) bool {
	b := ui.ButtonBase(c.Key(label)).Radius(9).Padding(0, 14).Height(38).Center().Gap(7).Disabled(!enabled).Label(label)
	if enabled && (b.Hovered() || b.Pressed()) {
		if back == Accent {
			back = ui.Hex("#244AC9")
		} else {
			back = ui.Hex("#DAE6FF")
		}
	}
	b.Background(back).Children(func() {
		if ic != nil {
			Icon(c, ic, 17, fg)
		}
		Text(c, label, 14, fg).FontWeight(600).SingleLine()
	})
	return b.Clicked()
}
func Small(c *ui.Context, id string, ic *ui.SVG, fg ui.Color) bool {
	b := ui.ButtonBase(c.Key(id)).Size(32, 32).Center().Radius(7).Label(id).Tooltip(id)
	if b.Hovered() {
		b.Background(Pale)
	}
	b.Children(func() { Icon(c, ic, 18, fg) })
	return b.Clicked()
}
