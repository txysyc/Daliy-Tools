package main

import (
	_ "embed"
	"encoding/json"
	"log"
	"os/exec"
	"time"

	"dailytools/internal/appdata"
	"dailytools/internal/authui"
	"dailytools/internal/chatgpt"
	"dailytools/internal/chatgptui"
	"dailytools/internal/codexui"
	"dailytools/internal/codexws"
	"dailytools/internal/donutui"
	"dailytools/internal/kit"
	"dailytools/internal/settingsui"
	"dailytools/internal/shell"
	"dailytools/internal/updater"
	"dailytools/internal/vault"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

//go:embed mygo.json
var config []byte

//go:embed docs/THIRD-PARTY.txt
var notices string

//go:embed docs/guide.md
var guide string

func main() {
	updater.CleanupOldBinary()
	var meta struct{ Name, Version string }
	if err := json.Unmarshal(config, &meta); err != nil {
		log.Fatal(err)
	}
	mygo.App.SetName(meta.Name)
	mygo.App.WhenReady(func() {
		var vaultStore *vault.Store
		var storage authui.Storage
		if db, err := vault.Default(); err == nil {
			vaultStore = db
			storage = db
		}
		var gptStore *vault.ChatGPTStore
		var gptStorage chatgptui.Storage
		if db, err := vault.DefaultChatGPT(); err == nil {
			gptStore = db
			gptStorage = db
		}
		auth := authui.New(storage, mygo.Clipboard, time.Now)
		gpt := chatgptui.New(gptStorage, mygo.Clipboard, time.Now)
		codex := codexui.New(codexws.DefaultDir(), codexws.ScanDir, mygo.Clipboard, time.Now)
		donutApp := donutui.New(mygo.Clipboard, time.Now)
		app := shell.New(meta.Name, meta.Version, guide, notices,
			authTool(auth),
			chatgptTool(gpt),
			codexTool(codex),
			donutSubTool(donutApp),
			donutIPTool(donutApp),
			donutChainTool(donutApp),
		)
		auth.SetLinkedProvider(gpt.LinkedAccounts, gpt.LinkedAccountsPeek, func(accountID string) {
			app.OpenID(chatgptui.ToolID)
			gpt.FocusAccount(accountID)
		})
		win := mygo.NewWindow(mygo.WindowOptions{
			Title: meta.Name, StateKey: "main",
			Width: 1080, Height: 740, MinWidth: 840, MinHeight: 600,
			BackgroundColor: "#F5F7FC", Content: ui.View(app.View),
		})
		codex.SetUpdater(win.Update)
		gpt.SetUpdater(win.Update)
		gpt.SetOpenURL(func(rawURL string) {
			if chatgpt.IsSafeMailURL(rawURL) {
				_ = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", rawURL).Start()
			}
		})
		gpt.SetOpenFile(func(title string, extensions []string, done func(string)) {
			go func() {
				var filters []mygo.FileFilter
				if len(extensions) > 0 {
					filters = []mygo.FileFilter{
						{Name: "文本文件", Extensions: extensions},
						{Name: "所有文件", Extensions: []string{"*"}},
					}
				}
				paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
					Parent:  win,
					Title:   title,
					Filters: filters,
				})
				if err == nil && len(paths) > 0 {
					done(paths[0])
				}
			}()
		})
		codex.SetPicker(func(current string, done func(string)) {
			go func() {
				paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
					Parent:      win,
					Title:       "选择 Codex 数据目录（包含 logs_2.sqlite）",
					DefaultPath: current,
					Directory:   true,
				})
				if err == nil && len(paths) > 0 {
					done(paths[0])
				}
			}()
		})
		donutApp.SetUpdater(win.Update)
		donutApp.SetNavigator(func(id string) {
			win.Update(func() {
				app.OpenID(id)
			})
		})
		openDir := func(title, defaultPath string, done func(string)) {
			go func() {
				paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
					Parent:      win,
					Title:       title,
					DefaultPath: defaultPath,
					Directory:   true,
				})
				if err == nil && len(paths) > 0 {
					done(paths[0])
				}
			}()
		}
		donutApp.SetDialogs(donutui.Dialogs{
			OpenFile: func(title string, extensions []string, done func(string)) {
				go func() {
					var filters []mygo.FileFilter
					if len(extensions) > 0 {
						filters = []mygo.FileFilter{
							{Name: "支持的文件", Extensions: extensions},
							{Name: "所有文件", Extensions: []string{"*"}},
						}
					}
					paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
						Parent:  win,
						Title:   title,
						Filters: filters,
					})
					if err == nil && len(paths) > 0 {
						done(paths[0])
					}
				}()
			},
			SaveFile: func(title, defaultName, ext string, done func(string)) {
				go func() {
					var filters []mygo.FileFilter
					if ext != "" {
						filters = []mygo.FileFilter{{Name: ext + " 文件", Extensions: []string{ext}}}
					}
					path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
						Parent:      win,
						Title:       title,
						DefaultPath: defaultName,
						Filters:     filters,
					})
					if err == nil && path != "" {
						done(path)
					}
				}()
			},
			OpenDir: openDir,
		})
		settings := settingsui.New(nil, donutApp, settingsui.Hooks{
			Version: meta.Version,
			Updater: win.Update,
			OpenDir: openDir,
			OpenInExplorer: func(dir string) {
				_ = exec.Command("explorer.exe", dir).Start()
			},
			OpenURL: func(rawURL string) {
				_ = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", rawURL).Start()
			},
			QuitApp: mygo.App.Quit,
			OnMigrated: func(rep appdata.MigrateReport) {
				if vaultStore != nil {
					vaultStore.SetPath(appdata.VaultPath())
					_ = auth.Reload()
				}
				if gptStore != nil {
					gptStore.SetPath(appdata.ChatGPTVaultPath())
					_ = gpt.Reload()
				}
				donutApp.RefreshGeoIP(appdata.GeoIPDir())
				donutApp.RefreshXray()
			},
		})
		app.SetSettingsView(settings.View)
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

var (
	groupSecurity = kit.SVG("M5 10h14v11H5z M8 10V7a4 4 0 1 1 8 0v3 M12 14v3")
	groupCodex    = kit.SVG("M8 8l-5 4 5 4 M16 8l5 4-5 4 M14 5l-4 14")
	groupNetwork  = kit.SVG("M22 12a10 10 0 1 1-20 0a10 10 0 1 1 20 0 M2 12h20 M12 2a15 15 0 0 1 0 20 a15 15 0 0 1 0-20")
)

func authTool(auth *authui.App) shell.Tool {
	return shell.Tool{
		ID: "totp", Name: "2FA 验证器", Group: "安全", GroupIcon: groupSecurity,
		Keywords: "动态码 验证码 双重身份验证 OTP TOTP authenticator ChatGPT 标注",
		Icon:     authui.Icon, View: auth.View, Leave: auth.Leave,
	}
}

func chatgptTool(gpt *chatgptui.App) shell.Tool {
	return shell.Tool{
		ID: chatgptui.ToolID, Name: "ChatGPT 账号", Group: "Codex", GroupIcon: groupCodex,
		Keywords: "chatgpt codex openai 账号 密码 2fa team1x team5x team10x plus pro100 pro200 pro500 分组 存储",
		Icon:     chatgptui.Icon, View: gpt.View, Leave: gpt.Leave,
	}
}

func codexTool(codex *codexui.App) shell.Tool {
	return shell.Tool{
		ID: "codex-ws", Name: "Codex 协议", Group: "Codex", GroupIcon: groupCodex,
		Keywords: "codex ws websocket http sse 协议 对话 分析 日志 responses",
		Icon:     codexui.Icon, View: codex.View, Leave: codex.Leave,
	}
}

func donutSubTool(d *donutui.App) shell.Tool {
	return shell.Tool{
		ID: donutui.ToolSubID, Name: "订阅转换", Group: "网络", GroupIcon: groupNetwork,
		Keywords: "donut 订阅 转换 clash base64 trojan vless vmess hysteria2 ss 节点 证书 指纹",
		Icon:     donutui.SubIcon, View: d.SubView, Leave: d.Leave,
	}
}

func donutIPTool(d *donutui.App) shell.Tool {
	return shell.Tool{
		ID: donutui.ToolIPID, Name: "IP 检测", Group: "网络", GroupIcon: groupNetwork,
		Keywords: "ip 检测 纯净度 原生 geoip mmdb rdap peeringdb 系统代理 openai 评分",
		Icon:     donutui.IPIcon, View: d.IPView, Leave: d.Leave,
	}
}

func donutChainTool(d *donutui.App) shell.Tool {
	return shell.Tool{
		ID: donutui.ToolChainID, Name: "固定出口", Group: "网络", GroupIcon: groupNetwork,
		Keywords: "clash verge 链式 出口 固定端口 script.js 静态ip 中转 落地",
		Icon:     donutui.ChainIcon, View: d.ChainView, Leave: d.Leave,
	}
}
