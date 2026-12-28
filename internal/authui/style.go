package authui

import (
	"dailytools/internal/kit"
	s "github.com/egoist/mygo/style"
)

var (
	Icon     = kit.SVG("M12 2 3.8 5v6.2Q4 18 12 22q8-4 8.2-10.8V5z M8.6 11.8l2.4 2.5 4.8-5")
	bolt     = kit.SVG("M13.5 2 4 13h7l-.5 9L20 10h-7z")
	trash    = kit.SVG("M3 6h18M9 6V3h6v3M6 6l1 15h10l1-15M10 10v7m4-7v7")
	paste    = kit.SVG("M9 5H5v16h14V5h-4 M9 3h6v4H9z M9 12h6m-6 4h4")
	copyIcon = kit.SVG("M10 8h9q2 0 2 2v9q0 2-2 2h-9q-2 0-2-2v-9q0-2 2-2z M15 5q0-2-2-2H5Q3 3 3 5v8q0 2 2 2")
	eye      = kit.SVG("M2 12Q12-4 22 12Q12 28 2 12Z M15 12a3 3 0 1 1-6 0a3 3 0 1 1 6 0")
	hide     = kit.SVG("M3 3l18 18 M9 5q7-2 13 7l-3 4M5 8l-3 4q6 9 13 7")
	plus     = kit.SVG("M12 5v14M5 12h14")
	check    = kit.SVG("M4 12l5 5 11-11")
	key      = kit.SVG("M12 14a6 6 0 1 0-2-3L3 18v3h4v-3h3v-2z M16 8h.1")
	edit     = kit.SVG("M4 16 17 3l4 4L8 20l-5 1z M14 6l4 4")
	lock     = kit.SVG("M5 10h14v11H5z M8 10V7a4 4 0 1 1 8 0v3M12 14v3")
	inbox    = kit.SVG("M3 13l4-9h10l4 9v7H3zM3 13h5l2 3h4l2-3h5")
	backIc   = kit.SVG("M15 18l-6-6 6-6")
	tagIc    = kit.SVG("M20.59 13.41l-7.17 7.17a2 2 0 0 1-2.83 0L2 12V2h10l8.59 8.59a2 2 0 0 1 0 2.82z M7 7h.01")
	greenBg  = s.Hex("#E6F6F2")
	amber    = s.Hex("#B45309")
	amberBg  = s.Hex("#FEF3C7")
	grayBg   = s.Hex("#EDF1F7")
	dotBorder = s.Hex("#CFD8E8")
)
