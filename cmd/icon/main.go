// Command icon draws the desktop application icon using the same MyGo renderer.
package main

import (
	"image/png"
	"log"
	"os"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var iconSVG = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round"><path d="M3 5a2 2 0 0 1 2-2h5v7H3z M14 3h5a2 2 0 0 1 2 2v5h-7z M3 14h7v7H5a2 2 0 0 1-2-2z M14 17.5h7 M17.5 14v7"/></svg>`))

func main() {
	if err := os.MkdirAll("assets", 0o755); err != nil {
		log.Fatal(err)
	}
	img := ui.Render(func() {
		c := ui.Current()
		theme := ui.LightTheme()
		theme.Background = s.Transparent
		c.SetTheme(theme)
		ui.Box().Style(
			s.Width(s.Fill),
			s.Height(s.Fill),
			s.Radius(57),
			ui.GradientFill(ui.LinearGradient{
				From:  s.Hex("#315EEB"),
				To:    s.Hex("#6497FF"),
				Angle: 145,
			}),
			s.Align(s.Center),
			s.Justify(s.Center),
		).Children(func() {
			ui.Icon(iconSVG).Style(s.FontSize(198), s.TextColor(s.Hex("#FFFFFF")))
		})
	}, 256, 256, 4)
	f, err := os.Create("assets/icon.png")
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	if err = png.Encode(f, img); err != nil {
		log.Fatal(err)
	}
}
