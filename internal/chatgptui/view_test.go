package chatgptui

import (
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"dailytools/internal/chatgpt"
	"github.com/egoist/mygo/ui"
)

const fakeSecret = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"

type memStore struct {
	items []chatgpt.Account
	clip  string
	fail  bool
}

func (m *memStore) ReadText() string                  { return m.clip }
func (m *memStore) WriteText(s string)                { m.clip = s }
func (m *memStore) Load() ([]chatgpt.Account, error)  { return slices.Clone(m.items), nil }
func (m *memStore) Save(items []chatgpt.Account) error {
	if m.fail {
		return errors.New("simulated save error")
	}
	m.items = slices.Clone(items)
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

func TestAddFilterRevealAnd2FA(t *testing.T) {
	now := time.Unix(59, 0)
	m := &memStore{}
	a := New(m, m, func() time.Time { return now })
	openedURL := ""
	a.SetOpenURL(func(rawURL string) { openedURL = rawURL })

	tt := ui.NewTester(a.View, 852, 740)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err)
		}
	}

	if !tt.HasText("暂无已存储的 ChatGPT 账号") {
		t.Fatalf("expected empty state, texts=%v", tt.Texts())
	}
	snap(t, tt, "chatgpt-empty")

	// Add single fake account via quick-parse line with "---" and optional mail URL.
	click("新增账号")
	click("快速粘贴")
	tt.Type("fake-bus@example.invalid---FakePass!2026---" + fakeSecret + "---https://mail.example.invalid/inbox")
	click("解析填入")
	if !tt.HasText("287 082") {
		t.Fatalf("expected one-shot 2FA preview in dialog, texts=%v", tt.Texts())
	}
	click("TEAM1X")
	click("PRO200")
	snap(t, tt, "chatgpt-add")
	click("保存")

	if len(m.items) != 1 {
		t.Fatalf("expected 1 saved account, got %d", len(m.items))
	}
	if m.items[0].MailURL != "https://mail.example.invalid/inbox" {
		t.Fatalf("unexpected mail URL: %q", m.items[0].MailURL)
	}
	if !slices.Equal(m.items[0].Groups, []string{"TEAM1X", "PRO200"}) {
		t.Fatalf("unexpected saved groups: %v", m.items[0].Groups)
	}
	// Password, secret, AND live TOTP code must stay hidden/collapsed by default.
	if tt.HasText("FakePass!2026") || tt.HasText(fakeSecret) {
		t.Fatalf("secrets must be masked by default, texts=%v", tt.Texts())
	}
	if tt.HasText("287 082") || tt.HasText("动态验证码") {
		t.Fatalf("embedded 2FA panel must be collapsed by default, texts=%v", tt.Texts())
	}
	snap(t, tt, "chatgpt-list")

	// Test clicking email link button without fetching anything.
	click("打开邮箱")
	if openedURL != "https://mail.example.invalid/inbox" {
		t.Fatalf("expected openURL called with fake mail link, got %q", openedURL)
	}

	// Copy password directly without expanding 2FA.
	click("复制密码")
	if m.clip != "FakePass!2026" {
		t.Fatalf("copied password = %q", m.clip)
	}

	// Expand 2FA on demand.
	click("查看动态码")
	if !tt.HasText("287 082") || !tt.HasText("动态验证码") {
		t.Fatalf("expected live TOTP code after expanding, texts=%v", tt.Texts())
	}
	click("复制动态码")
	if m.clip != "287082" {
		t.Fatalf("copied OTP = %q", m.clip)
	}

	// Built-in 2FA verification directly inside the card (no jump out).
	if tt.HasText("在 2FA 中打开") {
		t.Fatal("should not show jump-to-2FA button")
	}
	click("核对验证码")
	click("待核对验证码")
	tt.Type("287082")
	click("核对")
	if !tt.HasText("验证通过，与当前动态码一致。") {
		t.Fatalf("expected inline 2FA verify pass, texts=%v", tt.Texts())
	}
	snap(t, tt, "chatgpt-verify")

	// Reveal & rollover verification while expanded.
	click("显示密码")
	if !tt.HasText("FakePass!2026") {
		t.Fatal("expected revealed password")
	}
	now = time.Unix(60, 0)
	tt.Advance(time.Second)
	if !tt.HasText("359 152") {
		t.Fatalf("expected rolled TOTP code 359 152, texts=%v", tt.Texts())
	}
	if !tt.HasText("验证码已刷新，请重新核对。") {
		t.Fatalf("expected inline verify rollover warning, texts=%v", tt.Texts())
	}
	// Collapsing 2FA stops live display immediately.
	click("收起动态码")
	if tt.HasText("359 152") || tt.HasText("核对验证码") || tt.HasText("收起动态码") {
		t.Fatalf("expected 2FA panel collapsed after clicking 收起动态码, texts=%v", tt.Texts())
	}

	// Filter by unchecked group hides the account.
	click("筛选 Plus")
	if !tt.HasText("没有匹配的账号") {
		t.Fatalf("expected filtered empty state, texts=%v", tt.Texts())
	}
	click("筛选 TEAM1X")
	if !tt.HasText("fake-bus@example.invalid") {
		t.Fatalf("expected TEAM1X account visible again, texts=%v", tt.Texts())
	}
	click("清空筛选")

	// Edit group assignment.
	click("编辑")
	click("PRO200")
	click("PRO500")
	click("保存")
	if !slices.Equal(m.items[0].Groups, []string{"TEAM1X", "PRO500"}) {
		t.Fatalf("expected updated groups, got %v", m.items[0].Groups)
	}

	// Delete cancel & confirm.
	click("删除")
	click("取消")
	if len(m.items) != 1 {
		t.Fatal("cancel should preserve account")
	}
	click("删除")
	click("删除")
	if len(m.items) != 0 || !tt.HasText("暂无已存储的 ChatGPT 账号") {
		t.Fatal("expected empty list after delete")
	}

	// Check linked account export (auto-tagged "ChatGPT").
	m.items = []chatgpt.Account{{
		ID:       "fake-id-1",
		Username: "fake-plus@example.invalid",
		Password: "pw",
		Secret:   fakeSecret,
		Groups:   []string{"Plus"},
	}}
	_ = a.Reload()
	linked := a.LinkedAccountsPeek()
	if len(linked) != 1 || linked[0].Badge != "ChatGPT" || linked[0].Name != "fake-plus@example.invalid" {
		t.Fatalf("unexpected linked accounts: %+v", linked)
	}
	assertClean(t, tt)
}

func TestBatchFileImportAndNonBase32Storage(t *testing.T) {
	importPath := filepath.Join(t.TempDir(), "fake-accounts.txt")
	content := "\ufeff" +
		"fake-one@example.invalid---FakePass1---" + fakeSecret + "---https://mail.example.invalid/one\n" +
		"fake-two@example.invalid--FakePass2--not_base32_0189--javascript:alert(1)\n" +
		"badline\n"
	if err := os.WriteFile(importPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	var (
		mu      sync.Mutex
		pending []func()
	)
	drain := func() {
		mu.Lock()
		batch := pending
		pending = nil
		mu.Unlock()
		for _, fn := range batch {
			fn()
		}
	}

	m := &memStore{}
	a := New(m, m, func() time.Time { return time.Unix(72, 0) })
	a.SetUpdater(func(fn func()) {
		mu.Lock()
		pending = append(pending, fn)
		mu.Unlock()
	})
	a.SetOpenFile(func(title string, extensions []string, done func(string)) {
		done(importPath)
	})
	a.SetOpenURL(func(string) {})

	tt := ui.NewTester(a.View, 612, 600)
	if err := tt.Click("批量导入"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("选择文件"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		drain()
		tt.Advance(20 * time.Millisecond)
		if tt.HasText("已识别 2 条可导入账号（含邮箱链接 1 条） · 忽略 1 行格式错误") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !tt.HasText("已识别 2 条可导入账号（含邮箱链接 1 条） · 忽略 1 行格式错误") {
		t.Fatalf("expected batch file summary, texts=%v", tt.Texts())
	}
	if !tt.HasText("fake-accounts.txt") {
		t.Fatalf("expected loaded filename badge, texts=%v", tt.Texts())
	}
	if err := tt.Click("PRO100"); err != nil {
		t.Fatal(err)
	}
	snap(t, tt, "chatgpt-import")
	if err := tt.Click("导入并保存"); err != nil {
		t.Fatal(err)
	}
	if len(m.items) != 2 {
		t.Fatalf("expected 2 imported accounts, got %d", len(m.items))
	}
	if m.items[0].MailURL != "https://mail.example.invalid/one" {
		t.Fatalf("expected mail URL from file import, got %q", m.items[0].MailURL)
	}
	if !tt.HasText("非标准 Base32 · 仅存储") {
		t.Fatalf("expected non-Base32 hint pill, texts=%v", tt.Texts())
	}
	if linked := a.LinkedAccountsPeek(); len(linked) != 1 || linked[0].Name != "fake-one@example.invalid" {
		t.Fatalf("only valid TOTP account should link to 2FA, got %+v", linked)
	}
	snap(t, tt, "chatgpt-compact")

	// Leave hides secrets and clears transient state.
	a.Leave()
	assertClean(t, tt)
}

func TestWriteFailureHandling(t *testing.T) {
	m := &memStore{fail: true}
	a := New(m, m, time.Now)
	a.username.Set("fake@example.invalid")
	a.password.Set("FakePass")
	a.saveEditor()
	if len(a.accounts.Peek()) != 0 || a.formError.Peek() == "" {
		t.Fatal("failed save must keep dialog error and empty list")
	}
}
