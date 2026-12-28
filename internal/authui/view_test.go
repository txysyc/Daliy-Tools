package authui

import (
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dailytools/internal/totp"
	"github.com/egoist/mygo/ui"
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
	}
	snap(t, tt, "home")
	click("粘贴")
	snap(t, tt, "temporary")
	if !tt.HasText("287 082") || tt.HasText(sample) || len(m.items) != 0 {
		t.Fatal("temporary", tt.Texts())
	}
	click("复制验证码")
	if m.clip != "287082" {
		t.Fatal("copy", m.clip)
	}
	click("待核对验证码")
	tt.Type(m.clip)
	click("核对")
	if !tt.HasText("验证通过，与当前动态码一致。") {
		t.Fatal("check", tt.Texts())
	}
	now = time.Unix(72, 0)
	tt.Advance(time.Second)
	if !tt.HasText("验证码已刷新，请重新核对。") {
		t.Fatal("expired", tt.Texts())
	}
	click("保存账户")
	click("账户名称")
	tt.Type("工作邮箱")
	click("标注 ChatGPT")
	snap(t, tt, "modal")
	click("保存")
	if len(m.items) != 1 || m.items[0].Tag != "ChatGPT" || a.secret.Peek() != "" || a.selected.Peek() != 0 || a.candidate.Peek() != "" {
		t.Fatalf("save mismatch: items=%+v", m.items)
	}
	snap(t, tt, "saved")
	click("临时验证")
	if a.secret.Peek() != "" || a.selected.Peek() != -1 {
		t.Fatal("switch")
	}
	click("我的账户")
	snap(t, tt, "accounts-page")
	if tt.HasText("选择账户") {
		t.Fatal("accounts should be a full page instead of modal dialog")
	}
	click("工作邮箱")
	click("编辑")
	click("账户名称")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Daily Tools Test")
	click("类型标注")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("chatgpt")
	click("保存")
	if m.items[0].Name != "Daily Tools Test" || m.items[0].Tag != "ChatGPT" {
		t.Fatalf("rename/tag mismatch: %+v", m.items[0])
	}
	click("删除账户")
	snap(t, tt, "delete")
	click("取消")
	if len(m.items) != 1 {
		t.Fatal("cancel")
	}
	click("删除账户")
	click("删除")
	if len(m.items) != 0 || a.selected.Peek() != -1 {
		t.Fatal("delete")
	}
	assertClean(t, tt)
}

func TestTyping(t *testing.T) {
	m := &memory{}
	a := New(m, m, func() time.Time { return time.Unix(72, 0) })
	tt := ui.NewTester(a.View, 810, 580)
	if err := tt.Click("输入密钥"); err != nil {
		t.Fatal(err)
	}
	tt.Type(sample)
	snap(t, tt, "small")
	if a.secret.Peek() != sample {
		t.Fatal("typing")
	}
	if err := tt.Click("清空密钥"); err != nil {
		t.Fatal(err)
	}
	if a.secret.Peek() != "" {
		t.Fatal("clear")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if a.secret.Peek() != "" {
		t.Fatal("undo after clear")
	}
	assertClean(t, tt)
}

func TestWriteFailures(t *testing.T) {
	m := &memory{fail: true}
	a := New(m, m, time.Now)
	a.secret.Set(sample)
	a.name.Set("demo")
	a.save()
	if len(a.accounts.Peek()) != 0 || a.formError.Peek() == "" || a.secret.Peek() == "" {
		t.Fatal("failed save")
	}
	m.fail = false
	a.save()
	a.selectAccount(-1)
	a.secret.Set(sample)
	a.name.Set("DEMO")
	a.save()
	if len(a.accounts.Peek()) != 1 || a.formError.Peek() == "" {
		t.Fatal("duplicate")
	}
	m.fail = true
	a.selectAccount(0)
	a.remove()
	if len(a.accounts.Peek()) != 1 || a.problem.Peek() == "" {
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
	if !tt.HasText("287 082") || a.problem.Peek() == "" {
		t.Fatal("temporary mode should work with unavailable storage")
	}
	now = time.Unix(60, 0)
	tt.Advance(time.Second)
	if !tt.HasText("359 152") {
		t.Fatal("automatic refresh", tt.Texts())
	}
	if err := tt.Click("待核对验证码"); err != nil {
		t.Fatal(err)
	}
	tt.Type("287082")
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("验证码不匹配，请检查密钥、验证码和系统时间。") {
		t.Fatal("previous code accepted", tt.Texts())
	}
	assertClean(t, tt)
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
		t.Fatal("account filter", tt.Texts())
	}
	if err := tt.Click(one.Name); err != nil {
		t.Fatal(err)
	}
	if a.selected.Peek() != 0 {
		t.Fatal("filtered selection")
	}
	assertClean(t, tt)
}

func TestLinkedAccounts(t *testing.T) {
	parsed, err := totp.Parse(sample)
	if err != nil {
		t.Fatal(err)
	}
	linked := ui.NewSignalFunc([]LinkedAccount{
		{ID: "gpt-1", Name: "fake-plus@example.invalid", Badge: "ChatGPT", Account: parsed},
	}, nil)
	openedID := ""
	m := &memory{}
	a := New(m, m, func() time.Time { return time.Unix(59, 0) })
	a.SetLinkedProvider(linked.Get, linked.Peek, func(id string) { openedID = id })

	tt := ui.NewTester(a.View, 980, 680)
	if err := tt.Click("我的账户"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("fake-plus@example.invalid") || !tt.HasText("ChatGPT") || !tt.HasText("引用") {
		t.Fatalf("expected linked account on full accounts page, texts=%v", tt.Texts())
	}
	if tt.HasText("287 082") {
		t.Fatal("linked account code should be collapsed by default on list page")
	}
	// Expand inline dynamic code directly on list page.
	if err := tt.Click("查看动态码"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("287 082") {
		t.Fatalf("expected inline TOTP code on list card, texts=%v", tt.Texts())
	}
	snap(t, tt, "accounts-linked")
	// Click account title to open full detail view.
	if err := tt.Click("fake-plus@example.invalid"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("287 082") || !tt.HasText("管理账号") || !tt.HasText("ChatGPT") {
		t.Fatalf("expected linked TOTP code and manage button, texts=%v", tt.Texts())
	}
	if err := tt.Click("管理账号"); err != nil {
		t.Fatal(err)
	}
	if openedID != "gpt-1" {
		t.Fatalf("expected openLinkedOwner(gpt-1), got %q", openedID)
	}
	// Calling Leave clears linked selection cleanly.
	a.Leave()
	tt.Advance(20 * time.Millisecond)
	if tt.HasText("287 082") {
		t.Fatal("expected Leave to clear linked account")
	}
	assertClean(t, tt)
}
