package main

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dailytools/internal/authui"
	"dailytools/internal/shell"
	"dailytools/internal/totp"
	"github.com/egoist/mygo/ui"
)

type fixtures struct{}

func (fixtures) Load() ([]totp.Account, error) {
	a, err := totp.Parse("GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ")
	a.Name = "工作邮箱"
	return []totp.Account{a}, err
}
func (fixtures) Save([]totp.Account) error { return nil }
func (fixtures) ReadText() string          { return "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ" }
func (fixtures) WriteText(string)          {}

func TestDesktop(t *testing.T) {
	var meta struct{ Name, Version string }
	if err := json.Unmarshal(config, &meta); err != nil {
		t.Fatal(err)
	}
	if guide == "" || !strings.Contains(notices, "github.com/egoist/mygo") {
		t.Fatal("missing embedded documents")
	}
	a := authui.New(fixtures{}, fixtures{}, func() time.Time { return time.Unix(72, 0) })
	app := shell.New(meta.Name, meta.Version, guide, notices, authTool(a))
	tt := ui.NewTester(app.View, 1000, 690)
	click := func(s string) {
		t.Helper()
		if err := tt.Click(s); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	snap := func(name string) {
		if dir := os.Getenv("DAILY_PREVIEW"); dir != "" {
			f, err := os.Create(filepath.Join(dir, name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err = png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
		}
	}
	if !tt.HasText("v" + meta.Version) {
		t.Fatal("app version")
	}
	snap("desktop")
	click("粘贴")
	if !tt.HasText("359 152") {
		t.Fatal("code")
	}
	snap("code")
	click("我的账户")
	snap("accounts")
	click("关闭")
	if !tt.HasText("359 152") {
		t.Fatal("dismissal lost input")
	}
	click("使用指南")
	snap("help")
	if !tt.HasText("查找工具") {
		t.Fatal("guide")
	}
	click("关于")
	snap("about")
	if !tt.HasText("第三方许可") {
		t.Fatal("licenses")
	}
	click("2FA 验证器")
	if tt.HasText("359 152") {
		t.Fatal("temporary state persisted")
	}
	tt.SetSize(810, 580)
	click("我的账户")
	click("工作邮箱")
	snap("compact")
	if !tt.HasText("359 152") {
		t.Fatal("account")
	}
	click("临时验证")
	if tt.HasText("359 152") {
		t.Fatal("account not cleared")
	}
}

func TestToolNavigation(t *testing.T) {
	left := 0
	tool := func(id, name, group, kw string) shell.Tool {
		return shell.Tool{ID: id, Name: name, Group: group, Keywords: kw, Icon: authui.Icon, View: func(c *ui.Context) { ui.Text(c, "page-"+id) }, Leave: func() { left++ }}
	}
	app := shell.New("Daily Tools", "test", guide, notices, tool("a", "测试一", "通用", "first"), tool("b", "测试二", "文本", "second"))
	tt := ui.NewTester(app.View, 900, 620)
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("SECOND")
	if tt.HasText("测试一") || !tt.HasText("测试二") {
		t.Fatal("keyword filtering", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !tt.HasText("page-b") || left != 1 {
		t.Fatal("keyboard navigation", tt.Texts())
	}
	if err := tt.Click("测试一"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("page-a") || left != 2 {
		t.Fatal("navigation")
	}
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("xyz")
	if !tt.HasText("未找到工具") {
		t.Fatal("empty state")
	}
	tt.Key(0, ui.KeyEscape)
	if !tt.HasText("测试二") {
		t.Fatal("reset")
	}
}
