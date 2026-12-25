package main

import (
	_ "embed"
	"encoding/json"
	"log"
	"time"

	"dailytools/internal/authui"
	"dailytools/internal/shell"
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
	var meta struct{ Name, Version string }
	if err := json.Unmarshal(config, &meta); err != nil {
		log.Fatal(err)
	}
	mygo.App.SetName(meta.Name)
	mygo.App.WhenReady(func() {
		var storage authui.Storage
		if db, err := vault.Default(); err == nil {
			storage = db
		}
		auth := authui.New(storage, mygo.Clipboard, time.Now)
		app := shell.New(meta.Name, meta.Version, guide, notices,
			authTool(auth),
		)
		mygo.NewWindow(mygo.WindowOptions{
			Title: meta.Name, StateKey: "main",
			Width: 1000, Height: 690, MinWidth: 810, MinHeight: 580,
			BackgroundColor: "#F5F7FC", Content: ui.View(app.View),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func authTool(auth *authui.App) shell.Tool {
	return shell.Tool{
		ID: "totp", Name: "2FA 验证器", Group: "安全",
		Keywords: "动态码 验证码 双重身份验证 OTP TOTP authenticator",
		Icon:     authui.Icon, View: auth.View, Leave: auth.Leave,
	}
}
