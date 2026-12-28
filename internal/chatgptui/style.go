package chatgptui

import (
	"dailytools/internal/chatgpt"
	"dailytools/internal/kit"
	s "github.com/egoist/mygo/style"
)

var (
	Icon      = kit.SVG("M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2 M9 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8 M22 21v-2a4 4 0 0 0-3-3.87 M16 3.13a4 4 0 0 1 0 7.75")
	lockIc    = kit.SVG("M5 10h14v11H5z M8 10V7a4 4 0 1 1 8 0v3 M12 14v3")
	plusIc    = kit.SVG("M12 5v14M5 12h14")
	uploadIc  = kit.SVG("M12 16V4m0 0-4 4m4-4 4 4 M4 17v3h16v-3")
	copyIc    = kit.SVG("M10 8h9q2 0 2 2v9q0 2-2 2h-9q-2 0-2-2v-9q0-2 2-2z M15 5q0-2-2-2H5Q3 3 3 5v8q0 2 2 2")
	eyeIc     = kit.SVG("M2 12Q12-4 22 12Q12 28 2 12Z M15 12a3 3 0 1 1-6 0a3 3 0 1 1 6 0")
	hideIc    = kit.SVG("M3 3l18 18 M9 5q7-2 13 7l-3 4M5 8l-3 4q6 9 13 7")
	editIc    = kit.SVG("M4 16 17 3l4 4L8 20l-5 1z M14 6l4 4")
	trashIc   = kit.SVG("M3 6h18M9 6V3h6v3M6 6l1 15h10l1-15M10 10v7m4-7v7")
	checkIc   = kit.SVG("M4 12l5 5 11-11")
	shieldIc  = kit.SVG("M12 2 3.8 5v6.2Q4 18 12 22q8-4 8.2-10.8V5z M8.6 11.8l2.4 2.5 4.8-5")
	keyIc     = kit.SVG("M12 14a6 6 0 1 0-2-3L3 18v3h4v-3h3v-2z M16 8h.1")
	alertIc   = kit.SVG("M12 3 2 20h20z M12 9v5 M12 17v.1")
	folderIc  = kit.SVG("M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z")
	listIc    = kit.SVG("M8 6h13 M8 12h13 M8 18h13 M3 6h.01 M3 12h.01 M3 18h.01")
	extLinkIc = kit.SVG("M14 4h6v6 M10 14 20 4 M19 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1h5")
	mailIc    = kit.SVG("M4 6h16v12H4z M4 7l8 6 8-6")
	greenBg   = s.Hex("#E6F6F2")
	amber     = s.Hex("#B45309")
	amberBg   = s.Hex("#FEF3C7")
	redBg     = s.Hex("#FDECEF")
	grayBg    = s.Hex("#EDF1F7")
	teal      = s.Hex("#0F766E")
	tealBg    = s.Hex("#E6F6F4")
	violet    = s.Hex("#6D28D9")
	violetBg  = s.Hex("#F1ECFF")
	indigo    = s.Hex("#4338CA")
	indigoBg  = s.Hex("#EEF2FF")
	sky       = s.Hex("#0369A1")
	skyBg     = s.Hex("#E6F4FC")
	trayBg    = s.Hex("#EBF0F8")
	noticeBg  = s.Hex("#E6F6F2")
	dotBorder = s.Hex("#CFD8E8")
)

func groupColors(group string) (fg, bg s.Color) {
	switch group {
	case "TEAM1X":
		return kit.Accent, kit.Pale
	case "TEAM5X":
		return indigo, indigoBg
	case "TEAM10X":
		return violet, violetBg
	case "Plus":
		return kit.Green, greenBg
	case "PRO100":
		return teal, tealBg
	case "PRO200":
		return sky, skyBg
	case "PRO500":
		return amber, amberBg
	case chatgpt.UngroupedKey:
		return kit.Muted, grayBg
	default:
		return kit.Muted, grayBg
	}
}

func groupDisplayName(group string) string {
	if group == chatgpt.UngroupedKey {
		return "未分组"
	}
	return group
}
