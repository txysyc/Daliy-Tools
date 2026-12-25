package authui

import (
	"dailytools/internal/totp"
	"errors"
	"github.com/egoist/mygo/ui"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const sample = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"

type memory struct {
	items []totp.Account
	clip  string
	fail  bool
}

func (m *memory) ReadText() string              { return m.clip }
func (m *memory) WriteText(s string)            { m.clip = s }
func (m *memory) Load() ([]totp.Account, error) { return m.items, nil }
func (m *memory) Save(items []totp.Account) error {
	if m.fail {
		return errors.New("simulated failure")
	}
	m.items = items
	return nil
}
func snap(t *testing.T, tt *ui.Tester, name string) {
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
func TestFlow(t *testing.T) {
	now := time.Unix(59, 0)
	m := &memory{clip: sample}
	a := New(m, m, func() time.Time { return now })
	tt := ui.NewTester(a.View, 980, 680)
	click := func(id string) {
		t.Helper()
		if err := tt.Click(id); err != nil {
			t.Fatal(id, err)
		}
		tt.Frame()
	}
	snap(t, tt, "home")
	click("粘贴")
	snap(t, tt, "temporary")
	if !tt.HasText("287 082") || tt.HasText(sample) || len(m.items) != 0 {
		t.Fatal("temporary")
	}
	click("复制验证码")
	if m.clip != "287082" {
		t.Fatal("copy")
	}
	click("待核对验证码")
	tt.Type(m.clip)
	click("核对")
	if !tt.HasText("验证通过，与当前动态码一致。") {
		t.Fatal("check")
	}
	now = time.Unix(72, 0)
	tt.Frame()
	if !tt.HasText("验证码已刷新，请重新核对。") {
		t.Fatal("expired")
	}
	click("保存账户")
	click("账户名称")
	tt.Type("工作邮箱")
	snap(t, tt, "modal")
	click("保存")
	if len(m.items) != 1 || a.secret != "" || a.selected != 0 || a.candidate != "" {
		t.Fatal("save")
	}
	snap(t, tt, "saved")
	click("临时验证")
	if a.secret != "" || a.selected != -1 {
		t.Fatal("switch")
	}
	click("我的账户")
	click("工作邮箱")
	click("重命名")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Daily Tools Test")
	click("保存")
	if m.items[0].Name != "Daily Tools Test" {
		t.Fatal("rename", m.items[0].Name)
	}
	click("删除账户")
	snap(t, tt, "delete")
	click("取消")
	if len(m.items) != 1 {
		t.Fatal("cancel")
	}
	click("删除账户")
	click("删除")
	if len(m.items) != 0 || a.selected != -1 {
		t.Fatal("delete")
	}
}
func TestTyping(t *testing.T) {
	m := &memory{}
	a := New(m, m, func() time.Time { return time.Unix(72, 0) })
	tt := ui.NewTester(a.View, 810, 580)
	if err := tt.Click("输入密钥"); err != nil {
		t.Fatal(err)
	}
	tt.Type(sample)
	tt.Frame()
	snap(t, tt, "small")
	if a.secret != sample {
		t.Fatal("typing")
	}
	if err := tt.Click("清空密钥"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.secret != "" {
		t.Fatal("clear")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if a.secret != "" {
		t.Fatal("undo after clear")
	}
}
func TestWriteFailures(t *testing.T) {
	m := &memory{fail: true}
	a := New(m, m, time.Now)
	a.secret = sample
	a.name = "demo"
	a.save()
	if len(a.accounts) != 0 || a.formError == "" || a.secret == "" {
		t.Fatal("failed save")
	}
	m.fail = false
	a.save()
	a.selectAccount(-1)
	a.secret = sample
	a.name = "DEMO"
	a.save()
	if len(a.accounts) != 1 || a.formError == "" {
		t.Fatal("duplicate")
	}
	m.fail = true
	a.selectAccount(0)
	a.remove()
	if len(a.accounts) != 1 || a.problem == "" {
		t.Fatal("failed delete")
	}
}

func TestOfflineAndRollover(t *testing.T) {
	now := time.Unix(59, 0)
	m := &memory{clip: sample}
	a := New(nil, m, func() time.Time { return now })
	tt := ui.NewTester(a.View, 980, 680)
	if err := tt.Click("粘贴"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("287 082") || a.problem == "" {
		t.Fatal("temporary mode should work with unavailable storage")
	}
	now = time.Unix(60, 0)
	tt.Advance(time.Second)
	if !tt.HasText("359 152") {
		t.Fatal("automatic refresh")
	}
	if err := tt.Click("待核对验证码"); err != nil {
		t.Fatal(err)
	}
	tt.Type("287082")
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("验证码不匹配，请检查密钥、验证码和系统时间。") {
		t.Fatal("previous code accepted")
	}
}

func TestSearch(t *testing.T) {
	one, err := totp.Parse(sample)
	if err != nil {
		t.Fatal(err)
	}
	two := one
	one.Name, two.Name = "Example", "工作邮箱"
	m := &memory{items: []totp.Account{one, two}}
	a := New(m, m, time.Now)
	tt := ui.NewTester(a.View, 810, 580)
	if err := tt.Click("我的账户"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("搜索账户"); err != nil {
		t.Fatal(err)
	}
	tt.Type("EXAMP")
	if tt.HasText(two.Name) || !tt.HasText(one.Name) {
		t.Fatal("account filter")
	}
	if err := tt.Click(one.Name); err != nil {
		t.Fatal(err)
	}
	if a.selected != 0 {
		t.Fatal("filtered selection")
	}
}
