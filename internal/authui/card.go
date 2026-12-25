package authui

import (
	"dailytools/internal/kit"
	"fmt"
	"math"
	"time"

	"dailytools/internal/totp"
	"github.com/egoist/mygo/ui"
)

// Contours are clipped to the card, leaving the digits unobstructed.
func contours(p *ui.Painter, r ui.Rect) {
	p.Clip(r, 18, func() {
		for i := 0; i < 24; i++ {
			var path ui.Path
			x, y := r.X+r.W, r.Y+r.H
			d := float32(i)
			path.MoveTo(x-365+d*6, y+5)
			path.CubeTo(x-250+d*6, y-44-d*4, x-225+d*4, y-55+d*5, x-155+d*4, r.Y-22)
			p.StrokePath(&path, 1, ui.RGBA(255, 255, 255, .09))
		}
	})
}
func dial(p *ui.Painter, r ui.Rect, fraction float64, urgent bool) {
	x, y := r.X+r.W/2, r.Y+r.H/2
	ring := func(f float64, color ui.Color) {
		var path ui.Path
		n := int(math.Ceil(f * 120))
		for i := 0; i <= n; i++ {
			angle := float64(i) * 2 * math.Pi / float64(n) * f
			px, py := x+42*float32(math.Sin(angle)), y-42*float32(math.Cos(angle))
			if i == 0 {
				path.MoveTo(px, py)
			} else {
				path.LineTo(px, py)
			}
		}
		p.StrokePath(&path, 5, color)
	}
	ring(1, ui.RGBA(255, 255, 255, .22))
	if fraction > 0 {
		color := ui.Hex("#8DF2DD")
		if urgent {
			color = ui.Hex("#FFD08B")
		}
		ring(fraction, color)
	}
}

func (a *App) card(c *ui.Context, item totp.Account, now time.Time) {
	code, left := item.Current(now)
	period := item.Period
	shown := "––– –––"
	if code != "" {
		mid := len(code) / 2
		shown = code[:mid] + " " + code[mid:]
		c.After(time.Second - time.Duration(now.Nanosecond()))
	} else {
		period = 30
	}
	ui.Row(c).Height(186).Radius(18).Gradient(ui.Hex("#233EAB"), ui.Hex("#4678FA"), 112).
		Shadow(0, 6, 16, -5, ui.RGBA(35, 69, 178, .28)).Padding(22, 32).Draw(contours).Children(func() {
		ui.Column(c).Grow(1).AlignItems(ui.Start).Gap(7).Children(func() {
			ui.Row(c).Gap(7).Children(func() {
				kit.Icon(c, Icon, 18, kit.Paper)
				kit.Text(c, "动态验证码", 14, kit.Paper).FontWeight(600)
			})
			kit.Text(c, shown, 44, kit.Paper).Font("Consolas").LetterSpacing(2).Bold().SingleLine()
			caption, ic := "复制验证码", copyIcon
			if now.Before(a.copiedUntil) {
				caption = "已复制"
				ic = check
			}
			if kit.Action(c, caption, ic, ui.Hex("#244AC9"), kit.Paper, code != "") {
				fresh, _ := item.Current(a.clock())
				if fresh != "" {
					a.clip.WriteText(fresh)
					a.copiedUntil = now.Add(1500 * time.Millisecond)
					c.Invalidate()
				}
			}
		})
		ui.Column(c).Width(112).Center().Gap(6).Children(func() {
			ui.Column(c).Size(96, 96).Center().Draw(func(p *ui.Painter, r ui.Rect) {
				dial(p, r, float64(left)/float64(period), left <= 5)
			}).Children(func() {
				seconds := "--"
				if left > 0 {
					seconds = fmt.Sprint(left)
				}
				kit.Text(c, seconds, 27, kit.Paper).Bold()
				kit.Text(c, "秒", 12, kit.Paper)
			})
			hint := "等待密钥"
			if left > 0 {
				hint = "自动刷新"
			}
			kit.Text(c, hint, 13, kit.Paper)
		})
	})
}
