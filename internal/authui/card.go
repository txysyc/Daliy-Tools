package authui

import (
	"fmt"
	"math"
	"time"

	"dailytools/internal/kit"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	cardStyle = s.Of(
		s.Width(s.Fill),
		s.Height(186),
		s.Radius(18),
		ui.GradientFill(ui.LinearGradient{
			From:  s.Hex("#233EAB"),
			To:    s.Hex("#4678FA"),
			Angle: 112,
		}),
		s.Shadow(s.BoxShadow{Y: 6, Blur: 16, Spread: -5, Color: s.RGBA(35, 69, 178, 0.28)}),
		s.Padding(22, 32),
		s.Align(s.Center),
	)
	digitStyle = s.Of(
		s.Font("Consolas"),
		s.FontSize(44),
		s.TextColor(kit.Paper),
		s.LetterSpacing(2),
		s.FontWeight(s.Bold),
		s.NoWrap(true),
	)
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
			p.StrokePath(&path, 1, s.RGBA(255, 255, 255, 0.09))
		}
	})
}

func dial(p *ui.Painter, r ui.Rect, fraction float64, urgent bool) {
	x, y := r.X+r.W/2, r.Y+r.H/2
	ring := func(f float64, color s.Color) {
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
	ring(1, s.RGBA(255, 255, 255, 0.22))
	if fraction > 0 {
		color := s.Hex("#8DF2DD")
		if urgent {
			color = s.Hex("#FFD08B")
		}
		ring(fraction, color)
	}
}

func (a *App) card() {
	c := ui.Current()
	var dialEl ui.Element

	// Schedule the next second rollover timer only while a valid code is shown.
	ui.Effect(func() {
		item, err := a.current()
		now := a.tick.Get()
		if dialEl.Valid() {
			dialEl.Repaint()
		}
		if err != nil || !item.Valid() {
			return
		}
		code, _ := item.Current(now)
		if code == "" {
			return
		}
		wait := time.Second - time.Duration(now.Nanosecond())
		cancel := c.After(wait, func() {
			a.tick.Set(a.clock())
		})
		ui.OnCleanup(cancel)
	})

	shown := func() string {
		item, err := a.current()
		if err != nil {
			return "––– –––"
		}
		code, _ := item.Current(a.tick.Get())
		if code == "" {
			return "––– –––"
		}
		mid := len(code) / 2
		return code[:mid] + " " + code[mid:]
	}
	leftSeconds := func() string {
		item, err := a.current()
		if err != nil {
			return "--"
		}
		_, left := item.Current(a.tick.Get())
		if left <= 0 {
			return "--"
		}
		return fmt.Sprint(left)
	}
	hintText := func() string {
		item, err := a.current()
		if err != nil {
			return "等待密钥"
		}
		_, left := item.Current(a.tick.Get())
		if left > 0 {
			return "自动刷新"
		}
		return "等待密钥"
	}
	copyCaption := func() string {
		if a.copied.Get() {
			return "已复制"
		}
		return "复制验证码"
	}
	copyIconFn := func() *ui.SVG {
		if a.copied.Get() {
			return check
		}
		return copyIcon
	}
	canCopy := func() bool {
		item, err := a.current()
		if err != nil {
			return false
		}
		code, _ := item.Current(a.tick.Get())
		return code != ""
	}

	ui.Row().Style(cardStyle).Draw(contours).Children(func() {
		ui.Column().Style(s.Grow(1), s.Align(s.Start), s.Gap(7)).Children(func() {
			ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
				kit.Icon(Icon, 18, kit.Paper)
				kit.Text("动态验证码", 14, kit.Paper).Style(s.FontWeight(s.Semibold))
			})
			ui.Text(shown).Style(digitStyle)
			ui.ButtonBase().Label(copyCaption).Disabled(func() bool { return !canCopy() }).Style(
				s.Radius(9),
				s.Padding(0, 14),
				s.Height(38),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Gap(7),
				s.Background(kit.Paper),
				s.Hover(s.Background(kit.PaleHover)),
				s.Pressed(s.Background(kit.PaleHover)),
				s.Disabled(s.Opacity(0.5)),
			).OnClick(func() {
				item, err := a.currentPeek()
				if err != nil {
					return
				}
				fresh, _ := item.Current(a.clock())
				if fresh != "" {
					a.clip.WriteText(fresh)
					a.copied.Set(true)
					if a.copyCancel != nil {
						a.copyCancel()
					}
					a.copyCancel = c.After(1500*time.Millisecond, func() {
						a.copied.Set(false)
						a.copyCancel = nil
					})
				}
			}).Children(func() {
				ui.Icon(copyIconFn).Style(s.FontSize(17), s.TextColor(kit.AccentDark))
				kit.Text(copyCaption, 14, kit.AccentDark).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
			})
		})

		ui.Column().Style(s.Width(112), s.Align(s.Center), s.Justify(s.Center), s.Gap(6)).Children(func() {
			ui.Column().Ref(&dialEl).Style(s.Width(96), s.Height(96), s.Align(s.Center), s.Justify(s.Center)).Draw(func(p *ui.Painter, r ui.Rect) {
				item, err := a.currentPeek()
				var left int
				period := 30
				if err == nil && item.Valid() {
					_, left = item.Current(a.tick.Peek())
					period = item.Period
				}
				dial(p, r, float64(left)/float64(period), left <= 5)
			}).Children(func() {
				kit.Text(leftSeconds, 27, kit.Paper).Style(s.FontWeight(s.Bold))
				kit.Text("秒", 12, kit.Paper)
			})
			kit.Text(hintText, 13, kit.Paper)
		})
	})
}
