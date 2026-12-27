package codexui

import (
	"dailytools/internal/codexws"
	"dailytools/internal/kit"
	s "github.com/egoist/mygo/style"
)

var (
	Icon    = kit.SVG("M4 7a3 3 0 1 1 6 0a3 3 0 1 1-6 0 M14 17a3 3 0 1 1 6 0a3 3 0 1 1-6 0 M10 7h3q4 0 4 4v3 M14 17h-3q-4 0-4-4v-3")
	refresh = kit.SVG("M20 11a8 8 0 1 0 2 5.3 M20 4v7h-7")
	folder  = kit.SVG("M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z")
	shield  = kit.SVG("M12 2 4 5v6.5Q4 18 12 22q8-4 8-10.5V5z M9 12l2 2 4-4")
	copyIc  = kit.SVG("M10 8h9q2 0 2 2v9q0 2-2 2h-9q-2 0-2-2v-9q0-2 2-2z M15 5q0-2-2-2H5Q3 3 3 5v8q0 2 2 2")
	check   = kit.SVG("M4 12l5 5 11-11")
	bolt    = kit.SVG("M13.5 2 4 13h7l-.5 9L20 10h-7z")
	globe   = kit.SVG("M22 12a10 10 0 1 1-20 0a10 10 0 1 1 20 0 M2 12h20 M12 2a15 15 0 0 1 0 20 a15 15 0 0 1 0-20")
	alert   = kit.SVG("M12 3 2 20h20z M12 9v5 M12 17v.1")
	users   = kit.SVG("M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2 M9 11a4 4 0 1 0 0-8a4 4 0 1 0 0 8 M22 21v-2a4 4 0 0 0-3-3.87 M16 3.13a4 4 0 0 1 0 7.75")
	clockIc = kit.SVG("M22 12a10 10 0 1 1-20 0a10 10 0 1 1 20 0 M12 6v6l4 2")

	greenBg = s.Hex("#E6F6F2")
	amber   = s.Hex("#B45309")
	amberBg = s.Hex("#FEF3C7")
	redBg   = s.Hex("#FDECEF")
	grayBg  = s.Hex("#EDF1F7")
)

func protoColors(p codexws.Protocol) (fg, bg s.Color) {
	switch p {
	case codexws.ProtoWS:
		return kit.Green, greenBg
	case codexws.ProtoHTTP:
		return kit.Accent, kit.Pale
	case codexws.ProtoMixed:
		return amber, amberBg
	case codexws.ProtoFailed:
		return kit.Danger, redBg
	default:
		return kit.Muted, grayBg
	}
}
