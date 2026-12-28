// Package settingsui renders the unified Data & Settings page covering data
// directory migration, offline GeoIP database management, and optional Xray config.
package settingsui

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"dailytools/internal/appdata"
	"dailytools/internal/donut"
	"dailytools/internal/donutui"
	"dailytools/internal/kit"
	"dailytools/internal/updater"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	folderIc  = kit.SVG("M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z")
	dbIc      = kit.SVG("M4 6c0-1.66 3.58-3 8-3s8 1.34 8 3-3.58 3-8 3-8-1.34-8-3z M4 6v12c0 1.66 3.58 3 8 3s8-1.34 8-3V6 M4 12c0 1.66 3.58 3 8 3s8-1.34 8-3")
	cpuIc     = kit.SVG("M6 6h12v12H6z M9 2v4 M15 2v4 M9 18v4 M15 18v4 M2 9h4 M2 15h4 M18 9h4 M18 15h4")
	dlIc      = kit.SVG("M12 3v12m0 0-4-4m4 4 4-4 M4 17v3h16v-3")
	refreshIc = kit.SVG("M20 11a8 8 0 1 0 2 5.3 M20 4v7h-7")
	alertIc   = kit.SVG("M12 3 2 20h20z M12 9v5 M12 17v.1")
	checkIc   = kit.SVG("M4 12l5 5 11-11")
	greenBg   = s.Hex("#E6F6F2")
	amber     = s.Hex("#B45309")
	amberBg   = s.Hex("#FEF3C7")
	redBg     = s.Hex("#FDECEF")
)

// Hooks connects the settings page to host dialogs, OS explorer, and live reloads.
type Hooks struct {
	Version        string
	Updater        func(func())
	OpenDir        func(title, defaultPath string, done func(string))
	OpenInExplorer func(dir string)
	OpenURL        func(rawURL string)
	QuitApp        func()
	OnMigrated     func(report appdata.MigrateReport)

	// Optional overrides for deterministic unit tests.
	CheckUpdate    func(ctx context.Context, currentVersion string) (updater.ReleaseInfo, error)
	DownloadUpdate func(ctx context.Context, info updater.ReleaseInfo, onProgress func(updater.DownloadProgress)) (string, error)
	ApplyUpdate    func(stagedPath string) error
}

// App owns reactive state for the Data & Settings page.
type App struct {
	mgr   *appdata.Manager
	donut *donutui.App
	hooks Hooks

	dataDir        *ui.Signal[string]
	defaultDir     *ui.Signal[string]
	isCustom       *ui.Signal[bool]
	vaultExists    *ui.Signal[bool]
	vaultSize      *ui.Signal[int64]
	gptVaultExists *ui.Signal[bool]
	gptVaultSize   *ui.Signal[int64]
	migrating      *ui.Signal[bool]
	notice      *ui.Signal[string]
	errMsg      *ui.Signal[string]

	updChecking    *ui.Signal[bool]
	updDownloading *ui.Signal[bool]
	updApplying    *ui.Signal[bool]
	updInfo        *ui.Signal[*updater.ReleaseInfo]
	updStagedPath  *ui.Signal[string]
	updStatus      *ui.Signal[string]
	updErr         *ui.Signal[string]
	updCancel      context.CancelFunc
}

// New creates a settings controller backed by mgr (defaults to appdata package manager when nil)
// and the shared Donut controller for GeoIP and Xray state.
func New(mgr *appdata.Manager, donutApp *donutui.App, hooks Hooks) *App {
	a := &App{
		mgr:            mgr,
		donut:          donutApp,
		hooks:          hooks,
		dataDir:        ui.NewSignal(""),
		defaultDir:     ui.NewSignal(""),
		isCustom:       ui.NewSignal(false),
		vaultExists:    ui.NewSignal(false),
		vaultSize:      ui.NewSignal[int64](0),
		gptVaultExists: ui.NewSignal(false),
		gptVaultSize:   ui.NewSignal[int64](0),
		migrating:      ui.NewSignal(false),
		notice:         ui.NewSignal(""),
		errMsg:         ui.NewSignal(""),
		updChecking:    ui.NewSignal(false),
		updDownloading: ui.NewSignal(false),
		updApplying:    ui.NewSignal(false),
		updInfo:        ui.NewSignalFunc[*updater.ReleaseInfo](nil, nil),
		updStagedPath:  ui.NewSignal(""),
		updStatus:      ui.NewSignal(""),
		updErr:         ui.NewSignal(""),
	}
	a.refreshDataDir()
	return a
}

func (a *App) post(fn func()) {
	if a.hooks.Updater != nil {
		a.hooks.Updater(fn)
		return
	}
	fn()
}

func (a *App) activeDataDir() string {
	if a.mgr != nil {
		return a.mgr.DataDir()
	}
	return appdata.DataDir()
}

func (a *App) activeDefaultDir() string {
	if a.mgr != nil {
		return a.mgr.DefaultDir()
	}
	return appdata.DefaultDir()
}

func (a *App) activeIsCustom() bool {
	if a.mgr != nil {
		return a.mgr.IsCustomDir()
	}
	return appdata.IsCustomDir()
}

func (a *App) activeVaultPath() string {
	if a.mgr != nil {
		return a.mgr.VaultPath()
	}
	return appdata.VaultPath()
}

func (a *App) activeChatGPTVaultPath() string {
	if a.mgr != nil {
		return a.mgr.ChatGPTVaultPath()
	}
	return appdata.ChatGPTVaultPath()
}

func (a *App) runMigrate(target string) (appdata.MigrateReport, error) {
	if a.mgr != nil {
		return a.mgr.Migrate(target)
	}
	return appdata.Migrate(target)
}

func (a *App) refreshDataDir() {
	dir := a.activeDataDir()
	a.dataDir.Set(dir)
	a.defaultDir.Set(a.activeDefaultDir())
	a.isCustom.Set(a.activeIsCustom())
	st, err := os.Stat(a.activeVaultPath())
	if err == nil && !st.IsDir() {
		a.vaultExists.Set(true)
		a.vaultSize.Set(st.Size())
	} else {
		a.vaultExists.Set(false)
		a.vaultSize.Set(0)
	}
	gptSt, gptErr := os.Stat(a.activeChatGPTVaultPath())
	if gptErr == nil && !gptSt.IsDir() {
		a.gptVaultExists.Set(true)
		a.gptVaultSize.Set(gptSt.Size())
	} else {
		a.gptVaultExists.Set(false)
		a.gptVaultSize.Set(0)
	}
}

func (a *App) startMigrate(target string) {
	target = strings.TrimSpace(target)
	if target == "" || a.migrating.Peek() {
		return
	}
	a.migrating.Set(true)
	a.errMsg.Set("")
	a.notice.Set("正在迁移数据目录并校验文件完整性...")
	go func() {
		rep, err := a.runMigrate(target)
		a.post(func() {
			a.migrating.Set(false)
			if err != nil {
				a.errMsg.Set(err.Error())
				a.notice.Set("")
				return
			}
			a.refreshDataDir()
			if a.hooks.OnMigrated != nil {
				a.hooks.OnMigrated(rep)
			}
			var parts []string
			if rep.MovedVault {
				parts = append(parts, "2FA 账户库")
			}
			if rep.MovedChatGPTVault {
				parts = append(parts, "ChatGPT 账户库")
			}
			if len(rep.MovedGeoIP) > 0 {
				parts = append(parts, fmt.Sprintf("%d 个 GeoIP 文件", len(rep.MovedGeoIP)))
			}
			if rep.MovedXray {
				parts = append(parts, "Xray 内核")
			}
			summary := "已切换数据目录至 " + rep.ToDir
			if len(parts) > 0 {
				summary = "迁移完成（" + strings.Join(parts, "、") + "），当前目录：" + rep.ToDir
			}
			a.notice.Set(summary)
			a.errMsg.Set("")
		})
	}()
}

func (a *App) chooseMigrateDir() {
	if a.hooks.OpenDir == nil {
		return
	}
	a.hooks.OpenDir("选择新的 DailyTools 数据目录", a.activeDataDir(), func(path string) {
		path = strings.TrimSpace(path)
		if path != "" {
			a.startMigrate(path)
		}
	})
}

func (a *App) restoreDefaultDir() {
	def := a.activeDefaultDir()
	if def != "" {
		a.startMigrate(def)
	}
}

func (a *App) View() {
	c := ui.Current()
	c.SetTheme(kit.Theme)
	size := c.Size()
	compact := func() bool {
		sz := size.Get()
		return sz.Width < 660 || sz.Height < 620
	}

	ui.ScrollView().Style(
		s.Width(s.Fill), s.Height(s.Fill), s.Background(kit.Bg),
		s.Dynamic(func() s.Attr {
			if compact() {
				return s.Padding(kit.CompactPadY, kit.CompactPadX)
			}
			return s.Padding(kit.PagePadY, kit.PagePadX)
		}),
	).Children(func() {
		ui.Column().Style(
			s.Width(s.Fill), s.MaxWidth(860),
			s.Dynamic(func() s.Attr {
				if compact() {
					return s.Gap(kit.CompactGap)
				}
				return s.Gap(kit.SectionGap)
			}),
		).Children(func() {
			kit.PageHeader("数据与设置", func() {
				kit.StatusPill("本地存储", dbIc, kit.Accent, kit.Pale)
			})

			ui.Show(func() bool { return a.errMsg.Get() != "" }, func() {
				ui.Row().Style(s.Width(s.Fill), s.Padding(10, 14), s.Radius(10), s.Background(redBg), s.Gap(8), s.Align(s.Center)).Children(func() {
					kit.Icon(alertIc, 15, kit.Danger)
					kit.Text(a.errMsg, 12.5, kit.Danger).Style(s.Grow(1), s.MinWidth(0))
				})
			})
			ui.Show(func() bool { return a.notice.Get() != "" }, func() {
				ui.Row().Style(s.Width(s.Fill), s.Padding(10, 14), s.Radius(10), s.Background(greenBg), s.Gap(8), s.Align(s.Center)).Children(func() {
					kit.Icon(checkIc, 15, kit.Green)
					kit.Text(a.notice, 12.5, kit.Green).Style(s.Grow(1), s.MinWidth(0))
				})
			})

			a.updateCard()
			a.dataDirCard()
			if a.donut != nil {
				a.geoipCard()
				a.xrayCard()
			}
		})
	})
}

func (a *App) appVersion() string {
	v := strings.TrimSpace(a.hooks.Version)
	if v == "" {
		return "0.0.0"
	}
	return strings.TrimPrefix(strings.TrimPrefix(v, "v"), "V")
}

func (a *App) checkAppUpdate() {
	if a.updChecking.Peek() || a.updDownloading.Peek() || a.updApplying.Peek() {
		return
	}
	a.updChecking.Set(true)
	a.updErr.Set("")
	a.updStatus.Set("正在检查 GitHub Releases 最新版本...")
	ver := a.appVersion()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		var (
			info updater.ReleaseInfo
			err  error
		)
		if a.hooks.CheckUpdate != nil {
			info, err = a.hooks.CheckUpdate(ctx, ver)
		} else {
			info, err = updater.CheckLatest(ctx, updater.DefaultRepo, ver, "")
		}
		a.post(func() {
			a.updChecking.Set(false)
			if err != nil {
				a.updErr.Set(err.Error())
				a.updStatus.Set("")
				return
			}
			copyInfo := info
			a.updInfo.Set(&copyInfo)
			a.updStagedPath.Set("")
			a.updErr.Set("")
			if info.HasUpdate {
				a.updStatus.Set(fmt.Sprintf("发现新版本 v%s，可点击下方按钮自动下载更新", info.LatestVersion))
			} else {
				a.updStatus.Set(fmt.Sprintf("当前已是最新版本（v%s）", ver))
			}
		})
	}()
}

func (a *App) startAppUpdateDownload() {
	infoPtr := a.updInfo.Peek()
	if infoPtr == nil || !infoPtr.HasUpdate || a.updDownloading.Peek() || a.updApplying.Peek() {
		return
	}
	info := *infoPtr
	ctx, cancel := context.WithCancel(context.Background())
	a.updCancel = cancel
	a.updDownloading.Set(true)
	a.updErr.Set("")
	a.updStatus.Set(fmt.Sprintf("准备下载 v%s...", info.LatestVersion))

	go func() {
		var (
			staged string
			err    error
		)
		onProgress := func(p updater.DownloadProgress) {
			line := p.Format()
			a.post(func() { a.updStatus.Set(line) })
		}
		if a.hooks.DownloadUpdate != nil {
			staged, err = a.hooks.DownloadUpdate(ctx, info, onProgress)
		} else {
			staged, err = updater.DownloadUpdate(ctx, info, "", "", onProgress)
		}
		a.post(func() {
			a.updDownloading.Set(false)
			a.updCancel = nil
			if err != nil {
				if err == context.Canceled {
					a.updStatus.Set("已取消下载更新")
					return
				}
				a.updErr.Set(err.Error())
				a.updStatus.Set("")
				return
			}
			a.updStagedPath.Set(staged)
			a.updErr.Set("")
			a.updStatus.Set(fmt.Sprintf("v%s 已下载并校验通过，点击「立即重启并更新」完成升级", info.LatestVersion))
		})
	}()
}

func (a *App) cancelAppUpdateDownload() {
	if a.updCancel != nil {
		a.updCancel()
	}
}

func (a *App) applyAppUpdate() {
	staged := strings.TrimSpace(a.updStagedPath.Peek())
	if staged == "" || a.updApplying.Peek() {
		return
	}
	a.updApplying.Set(true)
	a.updErr.Set("")
	a.updStatus.Set("正在替换程序并重启...")

	var err error
	if a.hooks.ApplyUpdate != nil {
		err = a.hooks.ApplyUpdate(staged)
	} else {
		err = updater.ApplyAndRestart(staged, a.hooks.QuitApp)
	}
	if err != nil {
		a.updApplying.Set(false)
		a.updErr.Set(err.Error())
		a.updStatus.Set("")
	}
}

func (a *App) updateCard() {
	ui.Column().Style(s.Of(kit.CardStyle, s.Gap(12))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			kit.Icon(refreshIc, 16, kit.Accent)
			kit.Text("应用更新", 14.5, kit.Ink).Style(s.FontWeight(s.Bold))
			ui.Spacer()
			ui.Dynamic(func() {
				info := a.updInfo.Get()
				switch {
				case info != nil && info.HasUpdate:
					kit.StatusPill("新版本 v"+info.LatestVersion, nil, kit.Accent, kit.Pale)
				case info != nil && !info.HasUpdate:
					kit.StatusPill("已是最新", checkIc, kit.Green, greenBg)
				default:
					kit.StatusPill("v"+a.appVersion(), nil, kit.Muted, kit.Bg)
				}
			})
		})

		ui.Row().Style(s.Width(s.Fill), s.Padding(10, 12), s.Radius(9), s.Background(kit.Bg), s.Gap(10), s.Align(s.Center)).Children(func() {
			kit.Text(fmt.Sprintf("当前版本：v%s  ·  更新源：%s", a.appVersion(), updater.DefaultRepo), 12.5, kit.Ink).Style(s.Grow(1), s.MinWidth(0))
		})

		ui.Show(func() bool {
			info := a.updInfo.Get()
			return info != nil && info.HasUpdate
		}, func() {
			ui.Dynamic(func() {
				info := a.updInfo.Get()
				if info == nil || !info.HasUpdate {
					return
				}
				meta := "发现新版本 v" + info.LatestVersion
				if info.AssetSize > 0 {
					meta += fmt.Sprintf("（%.1f MB）", float64(info.AssetSize)/(1024*1024))
				}
				ui.Column().Style(s.Width(s.Fill), s.Padding(10, 12), s.Radius(9), s.Background(kit.Pale.Alpha(0.65)), s.Gap(5)).Children(func() {
					kit.Text(meta, 12.5, kit.Accent).Style(s.FontWeight(s.Semibold))
					if notes := strings.TrimSpace(info.Notes); notes != "" {
						lines := strings.Split(strings.ReplaceAll(notes, "\r\n", "\n"), "\n")
						if len(lines) > 6 {
							lines = append(lines[:6], "...")
						}
						kit.Text(strings.Join(lines, "\n"), 12, kit.Ink)
					}
				})
			})
		})

		ui.Show(func() bool {
			return a.updStatus.Get() != "" || a.updErr.Get() != ""
		}, func() {
			ui.Dynamic(func() {
				if errMsg := a.updErr.Get(); errMsg != "" {
					kit.Text(errMsg, 12, kit.Danger)
					return
				}
				kit.Text(a.updStatus.Get(), 12, kit.Accent)
			})
		})

		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Dynamic(func() {
				if a.updDownloading.Get() {
					softBtn("取消下载", amber, amberBg, nil, a.cancelAppUpdateDownload)
					return
				}
				if a.updStagedPath.Get() != "" {
					kit.ActionDyn(func() string {
						if a.updApplying.Get() {
							return "正在重启..."
						}
						return "立即重启并更新"
					}, refreshIc, kit.Paper, kit.Accent, func() bool { return !a.updApplying.Get() }, a.applyAppUpdate)
					if info := a.updInfo.Get(); info != nil && info.ReleaseURL != "" && a.hooks.OpenURL != nil {
						ghostBtn("查看发布页", kit.Ink, nil, func() { a.hooks.OpenURL(info.ReleaseURL) })
					}
					return
				}
				info := a.updInfo.Get()
				if info != nil && info.HasUpdate {
					kit.ActionDyn("下载新版本", dlIc, kit.Paper, kit.Accent, nil, a.startAppUpdateDownload)
					if info.ReleaseURL != "" && a.hooks.OpenURL != nil {
						softBtn("查看发布页", kit.Ink, kit.Bg, nil, func() { a.hooks.OpenURL(info.ReleaseURL) })
					}
					ghostBtn("重新检查", kit.Muted, func() bool { return !a.updChecking.Get() }, a.checkAppUpdate)
					return
				}
				kit.ActionDyn(func() string {
					if a.updChecking.Get() {
						return "检查中..."
					}
					return "检查更新"
				}, refreshIc, kit.Paper, kit.Accent, func() bool { return !a.updChecking.Get() }, a.checkAppUpdate)
			})
		})
	})
}

func (a *App) dataDirCard() {
	ui.Column().Style(s.Of(kit.CardStyle, s.Gap(14))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			kit.Icon(folderIc, 16, kit.Accent)
			kit.Text("数据目录与迁移", 14.5, kit.Ink).Style(s.FontWeight(s.Bold))
			ui.Spacer()
			ui.Dynamic(func() {
				if a.isCustom.Get() {
					kit.StatusPill("自定义目录", nil, kit.Accent, kit.Pale)
				} else {
					kit.StatusPill("默认目录", nil, kit.Green, greenBg)
				}
			})
		})

		ui.Column().Style(s.Width(s.Fill), s.Padding(12, 14), s.Radius(9), s.Background(kit.Bg), s.Gap(6)).Children(func() {
			kit.Text(a.dataDir, 12.5, kit.Ink).Tooltip(a.dataDir).Style(s.Font("Consolas"), s.FontWeight(s.Semibold))
			ui.Row().Style(s.Gap(16), s.Align(s.Center), s.Wrap(true)).Children(func() {
				kit.Text(func() string {
					if a.vaultExists.Get() {
						return fmt.Sprintf("2FA 账户库：accounts.vault (%.1f KB)", float64(a.vaultSize.Get())/1024)
					}
					return "2FA 账户库：尚未创建"
				}, 12, kit.Muted)
				kit.Text(func() string {
					if a.gptVaultExists.Get() {
						return fmt.Sprintf("ChatGPT 账户库：chatgpt.vault (%.1f KB)", float64(a.gptVaultSize.Get())/1024)
					}
					return "ChatGPT 账户库：尚未创建"
				}, 12, kit.Muted)
				if a.donut != nil {
					kit.Text(func() string {
						inv := a.donut.GeoIPInventory()
						if inv.Ready() {
							return "GeoIP 离线库：已就绪 (2/2)"
						}
						return fmt.Sprintf("GeoIP 离线库：缺失 %d 个文件", len(inv.Missing))
					}, 12, kit.Muted)
					kit.Text(func() string {
						if a.donut.XrayPath() != "" {
							return "Xray 内核：已配置"
						}
						return "Xray 内核：未配置"
					}, 12, kit.Muted)
				}
			})
		})

		kit.Text("迁移会自动复制并校验 2FA 账户库（accounts.vault）、ChatGPT 账户库（chatgpt.vault）和离线 GeoIP 库，校验通过后立即切换生效；若目标目录已有不同的账户库，将中止以防覆盖。", 12, kit.Muted)

		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			if a.hooks.OpenDir != nil {
				kit.ActionDyn(func() string {
					if a.migrating.Get() {
						return "迁移中..."
					}
					return "迁移数据目录"
				}, folderIc, kit.Paper, kit.Accent, func() bool { return !a.migrating.Get() }, a.chooseMigrateDir)
			}
			ui.Show(a.isCustom, func() {
				softBtn("恢复默认目录", kit.Ink, kit.Bg, func() bool { return !a.migrating.Get() }, a.restoreDefaultDir)
			})
			if a.hooks.OpenInExplorer != nil {
				ghostBtn("打开目录", kit.Ink, nil, func() {
					a.hooks.OpenInExplorer(a.activeDataDir())
				})
			}
		})
	})
}

func (a *App) geoipCard() {
	fileRow := func(name string, exists bool, size int64) {
		ui.Row().Style(
			s.Width(s.Fill), s.Padding(10, 12), s.Radius(9), s.Background(kit.Bg),
			s.Gap(10), s.Align(s.Center),
		).Children(func() {
			kit.Text(name, 12.5, kit.Ink).Style(s.Font("Consolas"), s.FontWeight(s.Semibold), s.Grow(1), s.MinWidth(0))
			if exists {
				kit.StatusPill(fmt.Sprintf("已就绪 · %.1f MB", float64(size)/(1024*1024)), checkIc, kit.Green, greenBg)
			} else {
				kit.StatusPill("缺失", alertIc, amber, amberBg)
			}
		})
	}

	ui.Column().Style(s.Of(kit.CardStyle, s.Gap(14))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			kit.Icon(dbIc, 16, kit.Accent)
			kit.Text("离线 GeoIP 数据库", 14.5, kit.Ink).Style(s.FontWeight(s.Bold))
			ui.Spacer()
			ui.Dynamic(func() {
				if a.donut.GeoIPInventory().Ready() {
					kit.StatusPill("完整就绪", nil, kit.Green, greenBg)
				} else {
					kit.StatusPill("待补齐", nil, amber, amberBg)
				}
			})
		})

		ui.Dynamic(func() {
			inv := a.donut.GeoIPInventory()
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				fileRow(donut.GeoIPCityFileName, inv.City.Exists, inv.City.Size)
				fileRow(donut.GeoIPASNFileName, inv.ASN.Exists, inv.ASN.Size)
			})
		})

		ui.Show(func() bool {
			return a.donut.GeoIPProgress() != "" || a.donut.GeoIPDownloadError() != ""
		}, func() {
			ui.Dynamic(func() {
				if errMsg := a.donut.GeoIPDownloadError(); errMsg != "" {
					kit.Text("下载失败："+errMsg, 12, kit.Danger)
					return
				}
				kit.Text(a.donut.GeoIPProgress(), 12, kit.Accent)
			})
		})

		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Show(a.donut.GeoIPDownloading, func() {
				softBtn("取消下载", amber, amberBg, nil, a.donut.CancelGeoIPDownload)
			}, func() {
				dlLabel := func() string {
					if a.donut.GeoIPInventory().Ready() {
						return "更新离线库"
					}
					return "一键下载缺失文件"
				}
				kit.ActionDyn(dlLabel, dlIc, kit.Paper, kit.Accent, nil, func() {
					force := a.donut.GeoIPInventory().Ready()
					a.donut.StartGeoIPDownload(force)
				})
				softBtn("手动选择目录", kit.Ink, kit.Bg, nil, a.donut.ChooseGeoIPDir)
				ghostBtn("重新检测", kit.Muted, nil, func() {
					a.donut.RefreshGeoIP("")
					a.refreshDataDir()
				})
			})
		})

		kit.Text("下载源使用 P3TERX/GeoLite.mmdb（GitHub 与 jsDelivr 镜像自动回退），自动跟随系统代理，并在落盘前执行 MMDB 格式校验。", 11.5, kit.Muted)
	})
}

func (a *App) xrayCard() {
	ui.Column().Style(s.Of(kit.CardStyle, s.Gap(12))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			kit.Icon(cpuIc, 16, kit.Accent)
			kit.Text("Xray 内核（可选）", 14.5, kit.Ink).Style(s.FontWeight(s.Bold))
			ui.Spacer()
			ui.Dynamic(func() {
				if a.donut.XrayPath() != "" {
					kit.StatusPill("已配置", nil, kit.Green, greenBg)
				} else {
					kit.StatusPill("未配置", nil, kit.Muted, kit.Bg)
				}
			})
		})

		kit.Text("仅在「订阅转换」中批量检测机场节点（VLESS / VMess / Trojan / Hysteria2 / Shadowsocks）的出口 IP 时才需要 xray.exe（通常在 Donut 安装目录内）。订阅转换、IP 检测（系统代理 / 手动查询）和固定出口均不依赖它。", 12.5, kit.Muted)

		ui.Box().Style(s.Width(s.Fill), s.Padding(10, 12), s.Radius(9), s.Background(kit.Bg)).Children(func() {
			kit.Text(func() string {
				if p := a.donut.XrayPath(); p != "" {
					return p
				}
				return "未设置 xray.exe 路径"
			}, 12, kit.Ink).Style(s.Font("Consolas"))
		})

		ui.Show(func() bool {
			return a.donut.XrayProgress() != "" || a.donut.XrayDownloadError() != ""
		}, func() {
			ui.Dynamic(func() {
				if errMsg := a.donut.XrayDownloadError(); errMsg != "" {
					kit.Text(errMsg, 12, kit.Danger)
					return
				}
				kit.Text(a.donut.XrayProgress(), 12, kit.Accent)
			})
		})

		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Show(a.donut.XrayDownloading, func() {
				softBtn("取消下载", amber, amberBg, nil, a.donut.CancelXrayDownload)
			}, func() {
				dlLabel := func() string {
					if a.donut.XrayPath() != "" {
						return "更新 Xray"
					}
					return "一键下载 Xray"
				}
				kit.ActionDyn(dlLabel, dlIc, kit.Paper, kit.Accent, nil, a.donut.StartXrayDownload)
				softBtn("手动选择 xray.exe", kit.Ink, kit.Bg, nil, a.donut.ChooseXray)
				ui.Show(func() bool { return a.donut.XrayPath() != "" }, func() {
					ghostBtn("清除", kit.Muted, nil, a.donut.ClearXray)
				})
			})
		})

		kit.Text("下载源使用官方 XTLS/Xray-core Releases（Xray-windows-64.zip），自动跟随系统代理，仅提取并校验 xray.exe 存至数据目录 bin\\。", 11.5, kit.Muted)
	})
}

func ghostBtn[T ui.StringValue](label T, fg s.Color, enabled func() bool, onClick func()) ui.Element {
	b := ui.ButtonBase().Label(label).Style(
		s.Height(30), s.Padding(0, 10), s.Radius(7),
		s.Align(s.Center), s.Justify(s.Center),
		s.Background(s.Transparent), s.NoShrink(true),
		s.Hover(s.Background(kit.Bg)),
		s.Pressed(s.Background(kit.Pale)),
		s.Disabled(s.Opacity(0.45)),
	)
	if enabled != nil {
		b.Disabled(func() bool { return !enabled() })
	}
	b.Children(func() {
		kit.Text(label, 12.5, fg).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
	})
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

func softBtn[T ui.StringValue](label T, fg, back s.Color, enabled func() bool, onClick func()) ui.Element {
	hover := kit.Pale
	if back == amberBg {
		hover = s.Hex("#FDE68A")
	}
	b := ui.ButtonBase().Label(label).Style(
		s.Height(34), s.Padding(0, 12), s.Radius(8),
		s.Align(s.Center), s.Justify(s.Center),
		s.Background(back), s.NoShrink(true),
		s.Hover(s.Background(hover)),
		s.Pressed(s.Background(hover)),
		s.Disabled(s.Opacity(0.45)),
	)
	if enabled != nil {
		b.Disabled(func() bool { return !enabled() })
	}
	b.Children(func() {
		kit.Text(label, 12.5, fg).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
	})
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}
