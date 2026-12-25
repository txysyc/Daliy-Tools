// Command icon draws the desktop application icon using the same MyGo renderer.
package main

import (
	"image/png"
	"log"
	"os"

	"github.com/egoist/mygo/ui"
)

func main() {
	if err := os.MkdirAll("assets", 0755); err != nil {
		log.Fatal(err)
	}
	img := ui.Render(func(c *ui.Context) {
		theme := ui.LightTheme()
		theme.Background = ui.Color{}
		c.SetTheme(theme)
		ui.Box(c).Fill().Radius(57).Gradient(ui.Hex("#315EEB"), ui.Hex("#6497FF"), 145).Center().Children(func() {
			ui.Icon(c, ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round"><path d="M3 5a2 2 0 0 1 2-2h5v7H3z M14 3h5a2 2 0 0 1 2 2v5h-7z M3 14h7v7H5a2 2 0 0 1-2-2z M14 17.5h7 M17.5 14v7"/></svg>`))).FontSize(198).TextColor(ui.Hex("#FFFFFF"))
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
