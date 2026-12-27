package main

import (
	"context"
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dailytools/internal/authui"
	"dailytools/internal/codexui"
	"dailytools/internal/codexws"
	"dailytools/internal/donutui"
	"dailytools/internal/settingsui"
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

func assertClean(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Fatalf("static effects: %v", se)
	}
	if ow := tt.OwnedWrites(); len(ow) > 0 {
		t.Fatalf("owned writes: %v", ow)
	}
}

func TestDesktop(t *testing.T) {
	var meta struct{ Name, Version string }
	if err := json.Unmarshal(config, &meta); err != nil {
		t.Fatal(err)
	}
	if guide == "" || !strings.Contains(notices, "github.com/egoist/mygo") {
		t.Fatal("missing embedded documents")
	}
	a := authui.New(fixtures{}, fixtures{}, func() time.Time { return time.Unix(72, 0) })
	codex := codexui.New(`C:\demo\.codex`, func(context.Context, string) (codexws.Report, error) {
		return codexws.Report{
			Dir:          `C:\demo\.codex`,
			LogFile:      "logs_2.sqlite",
			TotalThreads: 1,
			WSCount:      1,
			Threads: []codexws.ThreadReport{
				{ID: "thr-demo-1", Title: "示例 WS 对话", Model: "gpt-demo", Protocol: codexws.ProtoWS, WSTurns: 2, WSEvents: 4},
			},
		}, nil
	}, fixtures{}, func() time.Time { return time.Unix(72, 0) })
	donutApp := donutui.New(fixtures{}, func() time.Time { return time.Unix(72, 0) })
	app := shell.New(meta.Name, meta.Version, guide, notices,
		authTool(a),
		codexTool(codex),
		donutSubTool(donutApp),
		donutIPTool(donutApp),
		donutChainTool(donutApp),
	)
	settings := settingsui.New(nil, donutApp, settingsui.Hooks{Version: meta.Version})
	app.SetSettingsView(settings.View)
	tt := ui.NewTester(app.View, 1080, 740)
	click := func(s string) {
		t.Helper()
		if err := tt.Click(s); err != nil {
			t.Fatal(err)
		}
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
	tt.Resize(840, 600)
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
	tt.Resize(1080, 740)
	click("Codex 协议")
	tt.Advance(20 * time.Millisecond)
	if !tt.HasText("Codex 协议分析") || !tt.HasText("示例 WS 对话") {
		t.Fatal("codex tool", tt.Texts())
	}
	snap("codex-shell")
	click("订阅转换")
	if !tt.HasText("解析节点") {
		t.Fatal("donut sub tool", tt.Texts())
	}
	snap("donut-shell")
	click("数据与设置")
	if !tt.HasText("数据目录与迁移") || !tt.HasText("离线 GeoIP 数据库") {
		t.Fatal("settings page", tt.Texts())
	}
	snap("settings-shell")
	assertClean(t, tt)
}

func TestToolNavigation(t *testing.T) {
	left := 0
	tool := func(id, name, group, kw string) shell.Tool {
		return shell.Tool{ID: id, Name: name, Group: group, Keywords: kw, Icon: authui.Icon, View: func() { ui.Text("page-" + id) }, Leave: func() { left++ }}
	}
	app := shell.New("Daily Tools", "test", guide, notices, tool("a", "测试一", "通用", "first"), tool("b", "测试二", "文本", "second"))
	tt := ui.NewTester(app.View, 900, 620)
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("SECOND")
	if tt.HasText("测试一") || !tt.HasText("测试二") {
		t.Fatal("keyword filtering", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("page-b") || left != 1 {
		t.Fatal("keyboard navigation", tt.Texts())
	}
	if err := tt.Click("测试一"); err != nil {
		t.Fatal(err)
	}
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
	// Collapse and expand group tree node.
	if err := tt.Click("文本"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("测试二") {
		t.Fatal("expected group to collapse")
	}
	// Searching temporarily reveals matching tool inside collapsed group.
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("second")
	if !tt.HasText("测试二") {
		t.Fatal("search should auto-expand matching group")
	}
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("page-b") || !tt.HasText("测试二") {
		t.Fatal("opening a tool should expand its group")
	}
	assertClean(t, tt)
}
