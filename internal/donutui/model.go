package donutui

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"dailytools/internal/donut"
	"dailytools/internal/kit"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Clipboard writes copied text to the system clipboard.
type Clipboard interface {
	WriteText(string)
}

// Updater runs state updates on the UI thread and schedules a redraw.
type Updater func(func())

// Navigator switches the host shell to another tool by ID.
type Navigator func(toolID string)

// Dialogs abstracts native file/directory pickers so tests remain deterministic.
type Dialogs struct {
	OpenFile func(title string, extensions []string, done func(string))
	SaveFile func(title, defaultName, ext string, done func(string))
	OpenDir  func(title, defaultPath string, done func(string))
}

const (
	// Tool IDs registered in the host shell.
	ToolSubID   = "donut-sub"
	ToolIPID    = "donut-ip"
	ToolChainID = "donut-chain"

	filterAll     = 0
	filterLink    = 1
	filterSS      = 2
	filterOK      = 3
	filterNonHost = 4
	filterHigh    = 5
	filterUnsup   = 6
)

type ipHistoryItem struct {
	Label  string
	Result donut.IPCheckResult
}

// App holds shared reactive state across the three integrated Donut tools:
// subscription converter, IP purity analyzer, and Clash Verge chain manager.
type App struct {
	clip       Clipboard
	updater    Updater
	dialogs    Dialogs
	navigate   Navigator
	clock      func() time.Time
	copiedKey  *ui.Signal[string]
	copyCancel func()

	// Shared environment & probe flags
	geoipReady          *ui.Signal[bool]
	geoipStatus         *ui.Signal[string]
	geoipDir            *ui.Signal[string]
	geoipMissing        *ui.Signal[[]string]
	geoipDownloading    *ui.Signal[bool]
	geoipProgress       *ui.Signal[string]
	geoipDownloadErr    *ui.Signal[string]
	geoipDownloadCancel context.CancelFunc
	xrayPath            *ui.Signal[string]
	xrayDownloading     *ui.Signal[bool]
	xrayProgress        *ui.Signal[string]
	xrayDownloadErr     *ui.Signal[string]
	xrayDownloadCancel  context.CancelFunc
	probeOpenAI         *ui.Signal[bool]
	autoDeepVerify      *ui.Signal[bool]
	deepVerifying       *ui.Signal[bool]

	// Subscription converter state
	inputTab      *ui.Signal[int]
	inputExpanded *ui.Signal[bool]
	rawInput      *ui.Signal[string]
	subURL        *ui.Signal[string]
	proxyURL      *ui.Signal[string]
	asClash       *ui.Signal[bool]
	loading       *ui.Signal[bool]
	pinning       *ui.Signal[bool]
	pinProgress   *ui.Signal[string]
	checkingIP    *ui.Signal[bool]
	checkProgress *ui.Signal[string]
	checkCancel   context.CancelFunc
	query         *ui.Signal[string]
	filterMode    *ui.Signal[int]
	formatLabel   *ui.Signal[string]
	statusMsg     *ui.Signal[string]
	errorMsg      *ui.Signal[string]
	nodes         *ui.Signal[[]donut.Node]
	selected      map[string]bool
	selRev        *ui.Signal[int]
	ipResults     map[string]donut.IPCheckResult
	ipRev         *ui.Signal[int]
	inspectID     *ui.Signal[string]

	// IP tool state
	sysProxyAddr  *ui.Signal[string]
	manualIPInput *ui.Signal[string]
	ipToolBusy    *ui.Signal[bool]
	ipToolStatus  *ui.Signal[string]
	ipToolError   *ui.Signal[string]
	ipToolResult  *ui.Signal[*donut.IPCheckResult]
	ipToolLabel   *ui.Signal[string]
	ipHistory     *ui.Signal[[]ipHistoryItem]

	// Clash Verge fixed exit chain manager state
	clashInited      bool
	clashDir         *ui.Signal[string]
	clashMixedPort   *ui.Signal[int]
	clashSources     *ui.Signal[[]donut.ClashProfileSource]
	selectedSourceID *ui.Signal[string]
	sourceQuery      *ui.Signal[string]
	chainRules       *ui.Signal[[]donut.ChainRule]
	activeRuleID     *ui.Signal[string]
	ruleNameInput    *ui.Signal[string]
	rulePortInput    *ui.Signal[string]
	ruleRelayMode    *ui.Signal[string]
	quickNodeInput   *ui.Signal[string]
	quickImportOpen  *ui.Signal[bool]
	chainStatus      *ui.Signal[string]
	chainError       *ui.Signal[string]
	chainTesting     *ui.Signal[bool]
	chainTestResult  *ui.Signal[*donut.IPCheckResult]
}

// New creates a shared Donut toolset controller.
func New(clip Clipboard, clock func() time.Time) *App {
	if clock == nil {
		clock = time.Now
	}
	geo := donut.GetLocalGeoIP()
	inv := donut.InspectGeoIP(geo.Dir)
	sysProxy := donut.DetectSystemProxy()
	initIPStatus := "未检测到系统代理；你仍可在下方直接输入公网 IP 查询"
	if sysProxy != "" {
		initIPStatus = fmt.Sprintf("已检测到系统代理 %s，可直接检测出口 IP 或手动查询任意公网 IP", sysProxy)
	}
	return &App{
		clip:             clip,
		clock:            clock,
		copiedKey:        ui.NewSignal(""),
		geoipReady:       ui.NewSignal(geo.Ready()),
		geoipStatus:      ui.NewSignal(geo.Status()),
		geoipDir:         ui.NewSignal(inv.Dir),
		geoipMissing:     ui.NewSignalFunc(inv.Missing, nil),
		geoipDownloading: ui.NewSignal(false),
		geoipProgress:    ui.NewSignal(""),
		geoipDownloadErr: ui.NewSignal(""),
		xrayPath:         ui.NewSignal(donut.DetectXrayPath()),
		xrayDownloading:  ui.NewSignal(false),
		xrayProgress:     ui.NewSignal(""),
		xrayDownloadErr:  ui.NewSignal(""),
		probeOpenAI:      ui.NewSignal(false),
		autoDeepVerify:   ui.NewSignal(false),
		deepVerifying:    ui.NewSignal(false),
		inputTab:         ui.NewSignal(0),
		inputExpanded:    ui.NewSignal(true),
		rawInput:         ui.NewSignal(""),
		subURL:           ui.NewSignal(""),
		proxyURL:         ui.NewSignal(sysProxy),
		asClash:          ui.NewSignal(false),
		loading:          ui.NewSignal(false),
		pinning:          ui.NewSignal(false),
		pinProgress:      ui.NewSignal(""),
		checkingIP:       ui.NewSignal(false),
		checkProgress:    ui.NewSignal(""),
		query:            ui.NewSignal(""),
		filterMode:       ui.NewSignal(filterAll),
		formatLabel:      ui.NewSignal(""),
		statusMsg:        ui.NewSignal("请粘贴 Base64 订阅、Clash YAML、节点链接，或导入本地文件"),
		errorMsg:         ui.NewSignal(""),
		nodes:            ui.NewSignalFunc([]donut.Node{}, nil),
		selected:         make(map[string]bool),
		selRev:           ui.NewSignal(0),
		ipResults:        make(map[string]donut.IPCheckResult),
		ipRev:            ui.NewSignal(0),
		inspectID:        ui.NewSignal(""),
		sysProxyAddr:     ui.NewSignal(sysProxy),
		manualIPInput:    ui.NewSignal(""),
		ipToolBusy:       ui.NewSignal(false),
		ipToolStatus:     ui.NewSignal(initIPStatus),
		ipToolError:      ui.NewSignal(""),
		ipToolResult:     ui.NewSignalFunc[*donut.IPCheckResult](nil, nil),
		ipToolLabel:      ui.NewSignal(""),
		ipHistory:        ui.NewSignalFunc([]ipHistoryItem{}, nil),
		clashDir:         ui.NewSignal(donut.DetectClashVergeDir()),
		clashMixedPort:   ui.NewSignal(7900),
		clashSources:     ui.NewSignalFunc([]donut.ClashProfileSource{}, nil),
		selectedSourceID: ui.NewSignal(""),
		sourceQuery:      ui.NewSignal(""),
		chainRules:       ui.NewSignalFunc([]donut.ChainRule{}, nil),
		activeRuleID:     ui.NewSignal(""),
		ruleNameInput:    ui.NewSignal(""),
		rulePortInput:    ui.NewSignal(""),
		ruleRelayMode:    ui.NewSignal("fallback"),
		quickNodeInput:   ui.NewSignal(""),
		quickImportOpen:  ui.NewSignal(false),
		chainStatus:      ui.NewSignal("点击「重新读取」加载 Clash Verge 订阅节点，或直接粘贴节点链接"),
		chainError:       ui.NewSignal(""),
		chainTesting:     ui.NewSignal(false),
		chainTestResult:  ui.NewSignalFunc[*donut.IPCheckResult](nil, nil),
	}
}

// SetUpdater configures thread-safe UI callbacks for background operations.
func (a *App) SetUpdater(fn Updater) { a.updater = fn }

// SetDialogs configures native open/save file and directory pickers.
func (a *App) SetDialogs(d Dialogs) { a.dialogs = d }

// SetNavigator configures cross-tool navigation within the host shell.
func (a *App) SetNavigator(fn Navigator) { a.navigate = fn }

// Leave clears only transient copy feedback so shared parsed nodes, history,
// and in-flight checks stay alive when switching between Network tools.
func (a *App) Leave() {
	if a.copyCancel != nil {
		a.copyCancel()
		a.copyCancel = nil
	}
	a.copiedKey.Set("")
}

func (a *App) post(fn func()) {
	if a.updater != nil {
		a.updater(fn)
		return
	}
	fn()
}

func (a *App) copyText(c *ui.Context, key, text string) {
	if a.clip == nil || text == "" {
		return
	}
	a.clip.WriteText(text)
	a.copiedKey.Set(key)
	if a.copyCancel != nil {
		a.copyCancel()
	}
	if c != nil {
		a.copyCancel = c.After(1500*time.Millisecond, func() {
			a.copiedKey.Set("")
			a.copyCancel = nil
		})
	}
}

func (a *App) envBar(showFormat, showXray bool) {
	ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
		if showFormat {
			ui.Show(func() bool { return a.formatLabel.Get() != "" }, func() {
				kit.Text(a.formatLabel, 11.5, kit.Accent).Style(
					s.FontWeight(s.Semibold), s.Background(kit.Pale), s.Padding(4, 9), s.Radius(7), s.NoWrap(true),
				)
			})
		}
		envBadge(func() string { return "GeoIP " + a.geoipStatus.Get() }, a.geoipReady.Get, a.dialogs.OpenDir != nil, a.chooseGeoIPDir, "")
		if showXray {
			ui.Show(func() bool { return a.xrayPath.Get() != "" }, func() {
				envBadge(func() string { return "Xray 已就绪" }, func() bool { return true }, a.dialogs.OpenFile != nil, a.chooseXrayBinary,
					"可选：仅在「订阅转换」批量检测 VLESS/VMess/Trojan/Hy2/SS 节点 IP 时需要；点击可更换 xray.exe")
			}, func() {
				ui.Show(func() bool { return !a.xrayDownloading.Get() }, func() {
					softBtn("下载 Xray", kit.Accent, kit.Pale, nil, a.StartXrayDownload).
						Tooltip("自动从官方 XTLS/Xray-core Releases 下载 xray.exe 到数据目录 bin\\")
				})
				envBadge(func() string { return "选择 xray.exe" }, func() bool { return false }, a.dialogs.OpenFile != nil, a.chooseXrayBinary,
					"可选：仅在「订阅转换」批量检测 VLESS/VMess/Trojan/Hy2/SS 节点 IP 时需要；不影响订阅转换、IP 检测与固定出口")
			})
		}
	})
}

// RefreshGeoIP re-inspects and reloads the local GeoIP databases from dir
// (or auto-discovers if dir is empty).
func (a *App) RefreshGeoIP(dir string) {
	geo := donut.ReloadLocalGeoIP(dir)
	invDir := geo.Dir
	if invDir == "" {
		invDir = donut.DefaultGeoIPDir()
	}
	inv := donut.InspectGeoIP(invDir)
	a.geoipDir.Set(inv.Dir)
	a.geoipReady.Set(geo.Ready())
	a.geoipStatus.Set(geo.Status())
	a.geoipMissing.Set(inv.Missing)
}

// GeoIPInventory returns the current presence and size status for both MMDB files.
func (a *App) GeoIPInventory() donut.GeoIPInventory {
	_ = a.geoipReady.Get()
	_ = a.geoipMissing.Get()
	return donut.InspectGeoIP(a.geoipDir.Get())
}

// GeoIPDownloading reports whether an automatic MMDB download is in flight.
func (a *App) GeoIPDownloading() bool { return a.geoipDownloading.Get() }

// GeoIPProgress returns the current download progress line.
func (a *App) GeoIPProgress() string { return a.geoipProgress.Get() }

// GeoIPDownloadError returns the last automatic download error message, if any.
func (a *App) GeoIPDownloadError() string { return a.geoipDownloadErr.Get() }

// StartGeoIPDownload downloads missing (or all when force is true) GeoLite2 MMDB files
// into the active DailyTools geoip directory, validates them, and reloads LocalGeoIP.
func (a *App) StartGeoIPDownload(force bool) {
	if a.geoipDownloading.Peek() {
		return
	}
	targetDir := a.geoipDir.Peek()
	if targetDir == "" || !force && donut.InspectGeoIP(targetDir).Ready() {
		targetDir = donut.DefaultGeoIPDir()
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.geoipDownloadCancel = cancel
	a.geoipDownloading.Set(true)
	a.geoipDownloadErr.Set("")
	a.geoipProgress.Set("准备下载离线 GeoIP 数据库...")

	go func() {
		err := donut.DownloadGeoIP(ctx, targetDir, a.proxyURL.Peek(), force, func(p donut.GeoIPDownloadProgress) {
			text := p.Format()
			a.post(func() {
				a.geoipProgress.Set(text)
			})
		})
		a.post(func() {
			a.geoipDownloading.Set(false)
			a.geoipDownloadCancel = nil
			if err != nil {
				if err == context.Canceled {
					a.geoipProgress.Set("已取消下载")
					return
				}
				a.geoipDownloadErr.Set(err.Error())
				a.geoipProgress.Set("")
				return
			}
			a.RefreshGeoIP(targetDir)
			a.geoipDownloadErr.Set("")
			a.geoipProgress.Set("离线 GeoIP 数据库已下载并就绪")
			a.statusMsg.Set("已下载并加载离线 GeoIP 库：" + targetDir)
		})
	}()
}

// CancelGeoIPDownload aborts an in-flight MMDB download.
func (a *App) CancelGeoIPDownload() {
	if a.geoipDownloadCancel != nil {
		a.geoipDownloadCancel()
	}
}

// XrayPath returns the currently configured xray.exe path.
func (a *App) XrayPath() string { return a.xrayPath.Get() }

// RefreshXray re-detects xray.exe (e.g. after migrating the data directory).
func (a *App) RefreshXray() { a.xrayPath.Set(donut.DetectXrayPath()) }

// XrayDownloading reports whether an automatic Xray download is in flight.
func (a *App) XrayDownloading() bool { return a.xrayDownloading.Get() }

// XrayProgress returns the current Xray download progress line.
func (a *App) XrayProgress() string { return a.xrayProgress.Get() }

// XrayDownloadError returns the last Xray download error message, if any.
func (a *App) XrayDownloadError() string { return a.xrayDownloadErr.Get() }

// StartXrayDownload downloads the latest official Xray-windows-64.zip, extracts
// and verifies xray.exe into the active DailyTools bin directory, and activates it.
func (a *App) StartXrayDownload() {
	if a.xrayDownloading.Peek() {
		return
	}
	target := donut.DefaultXrayPath()
	ctx, cancel := context.WithCancel(context.Background())
	a.xrayDownloadCancel = cancel
	a.xrayDownloading.Set(true)
	a.xrayDownloadErr.Set("")
	a.xrayProgress.Set("准备下载 Xray-core...")

	go func() {
		saved, err := donut.DownloadXray(ctx, target, a.proxyURL.Peek(), func(p donut.XrayDownloadProgress) {
			text := p.Format()
			a.post(func() {
				a.xrayProgress.Set(text)
			})
		})
		a.post(func() {
			a.xrayDownloading.Set(false)
			a.xrayDownloadCancel = nil
			if err != nil {
				if err == context.Canceled {
					a.xrayProgress.Set("已取消下载 Xray")
					return
				}
				a.xrayDownloadErr.Set(err.Error())
				a.xrayProgress.Set("")
				return
			}
			a.xrayPath.Set(saved)
			a.xrayDownloadErr.Set("")
			a.errorMsg.Set("")
			a.xrayProgress.Set("Xray 内核已下载并就绪")
			a.statusMsg.Set("已安装 Xray 内核：" + saved)
		})
	}()
}

// CancelXrayDownload aborts an in-flight Xray download.
func (a *App) CancelXrayDownload() {
	if a.xrayDownloadCancel != nil {
		a.xrayDownloadCancel()
	}
}

func (a *App) xrayStatusBanner() {
	show := func() bool {
		return a.xrayDownloading.Get() || a.xrayDownloadErr.Get() != ""
	}
	ui.Show(show, func() {
		ui.Row().Style(
			s.Width(s.Fill), s.Padding(10, 14), s.Radius(10),
			s.Background(kit.Pale), s.BorderWidth(1), s.BorderColor(kit.Accent.Alpha(0.25)),
			s.Gap(10), s.Align(s.Center), s.NoShrink(true),
		).Children(func() {
			msg := func() string {
				if a.xrayDownloading.Get() {
					return a.xrayProgress.Get()
				}
				return a.xrayDownloadErr.Get()
			}
			fg := func() s.Color {
				if a.xrayDownloadErr.Get() != "" {
					return kit.Danger
				}
				return kit.Accent
			}
			ui.Text(msg).Style(s.FontSize(12), s.TextColor(fg), s.Grow(1), s.MinWidth(0))
			ui.Show(a.xrayDownloading, func() {
				softBtn("取消", kit.Accent, kit.Paper, nil, a.CancelXrayDownload)
			}, func() {
				softBtn("重试下载", kit.Paper, kit.Accent, nil, a.StartXrayDownload)
				ghostBtn("关闭", kit.Muted, nil, func() { a.xrayDownloadErr.Set("") })
			})
		})
	})
}

// ChooseXray opens a file picker for selecting xray.exe.
func (a *App) ChooseXray() { a.chooseXrayBinary() }

// ClearXray clears the configured xray.exe path.
func (a *App) ClearXray() {
	a.xrayPath.Set("")
	a.statusMsg.Set("已清除 Xray 路径")
}

// ChooseGeoIPDir opens a directory picker to select a custom GeoIP directory.
func (a *App) ChooseGeoIPDir() { a.chooseGeoIPDir() }

func (a *App) geoipMissingBanner() {
	show := func() bool {
		return !a.geoipReady.Get() || a.geoipDownloading.Get() || a.geoipDownloadErr.Get() != ""
	}
	ui.Show(show, func() {
		ui.Row().Style(
			s.Width(s.Fill), s.Padding(10, 14), s.Radius(10),
			s.Background(amberBg.Alpha(0.75)), s.BorderWidth(1), s.BorderColor(amber.Alpha(0.25)),
			s.Gap(10), s.Align(s.Center), s.NoShrink(true),
		).Children(func() {
			kit.Icon(alertIc, 15, amber)
			msg := func() string {
				if a.geoipDownloading.Get() {
					return a.geoipProgress.Get()
				}
				if err := a.geoipDownloadErr.Get(); err != "" {
					return "下载失败：" + err
				}
				miss := a.geoipMissing.Get()
				if len(miss) > 0 {
					return "缺少离线 GeoIP 库：" + strings.Join(miss, "、") + "（点击一键下载即可自动补齐）"
				}
				return "未检测到离线 GeoIP 数据库，点击一键下载即可自动补齐"
			}
			kit.Text(msg, 12, amber).Style(s.Grow(1), s.MinWidth(0))
			ui.Show(a.geoipDownloading, func() {
				softBtn("取消", amber, kit.Paper, nil, a.CancelGeoIPDownload)
			}, func() {
				softBtn("一键下载", kit.Paper, amber, nil, func() { a.StartGeoIPDownload(false) })
				if a.dialogs.OpenDir != nil {
					ghostBtn("选择目录", amber, nil, a.chooseGeoIPDir)
				}
			})
		})
	})
}

func (a *App) chooseGeoIPDir() {
	if a.dialogs.OpenDir == nil {
		return
	}
	a.dialogs.OpenDir("选择 GeoIP 目录（含 GeoLite2-City.mmdb / GeoLite2-ASN.mmdb）", a.geoipDir.Peek(), func(path string) {
		path = strings.TrimSpace(path)
		if path == "" {
			return
		}
		go func() {
			geo := donut.ReloadLocalGeoIP(path)
			inv := donut.InspectGeoIP(path)
			a.post(func() {
				a.geoipDir.Set(inv.Dir)
				a.geoipReady.Set(geo.Ready())
				a.geoipStatus.Set(geo.Status())
				a.geoipMissing.Set(inv.Missing)
				a.geoipDownloadErr.Set("")
				if !geo.Ready() {
					a.statusMsg.Set("所选目录未包含完整的 GeoLite2-City.mmdb 与 GeoLite2-ASN.mmdb")
				} else {
					a.statusMsg.Set("已加载离线 GeoIP 库：" + path)
				}
			})
		}()
	})
}

func (a *App) chooseXrayBinary() {
	if a.dialogs.OpenFile == nil {
		return
	}
	a.dialogs.OpenFile("选择 xray.exe（通常在 Donut 安装目录内）", []string{"exe"}, func(path string) {
		path = strings.TrimSpace(path)
		if path == "" {
			return
		}
		a.post(func() {
			a.xrayPath.Set(path)
			a.errorMsg.Set("")
			a.statusMsg.Set("已设置 Xray 路径：" + path)
		})
	})
}

func (a *App) writeFileAsync(path string, data []byte, onErr func(string), onOK func()) {
	go func() {
		err := os.WriteFile(path, data, 0o600)
		a.post(func() {
			if err != nil {
				onErr(err.Error())
				return
			}
			onOK()
		})
	}()
}

func (a *App) pushIPHistory(label string, res donut.IPCheckResult) {
	if !res.OK || res.IP == "" {
		return
	}
	cur := a.ipHistory.Peek()
	next := make([]ipHistoryItem, 0, 8)
	next = append(next, ipHistoryItem{Label: label, Result: res})
	for _, it := range cur {
		if it.Result.IP == res.IP {
			continue
		}
		if len(next) >= 8 {
			break
		}
		next = append(next, it)
	}
	a.ipHistory.Set(next)
}
