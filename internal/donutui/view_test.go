package donutui

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dailytools/internal/donut"
	"github.com/egoist/mygo/ui"
)

type fakeClip struct{ text string }

func (f *fakeClip) WriteText(s string) { f.text = s }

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

func TestSubViewParseAndCopy(t *testing.T) {
	clip := &fakeClip{}
	app := New(clip, func() time.Time { return time.Unix(1000, 0) })
	app.geoipReady.Set(true)
	app.geoipStatus.Set("离线库已就绪")
	app.rawInput.Set(strings.Join([]string{
		"trojan://pass1@us.example.com:443?sni=us.example.com#US-Node",
		"vless://11111111-1111-1111-1111-111111111111@jp.example.com:443?security=tls&sni=jp.example.com#JP-Node",
	}, "\n"))

	tt := ui.NewTester(app.SubView, 852, 740)
	snap(t, tt, "donut-sub-empty")
	if err := tt.Click("解析节点"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("US-Node") || !tt.HasText("JP-Node") {
		t.Fatal("parsed nodes not displayed", tt.Texts())
	}
	snap(t, tt, "donut-sub")
	tt.Resize(1360, 820)
	snap(t, tt, "donut-sub-wide")
	tt.Resize(852, 740)

	if err := tt.Click("复制链接"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(clip.text, "trojan://") || !strings.Contains(clip.text, "vless://") {
		t.Fatalf("unexpected copied links: %q", clip.text)
	}
	assertClean(t, tt)
}

func TestIPViewReportAndHistory(t *testing.T) {
	clip := &fakeClip{}
	app := New(clip, func() time.Time { return time.Unix(1000, 0) })
	res := donut.IPCheckResult{
		OK:           true,
		IP:           "38.92.26.69",
		Country:      "美国",
		Code:         "US",
		City:         "盐湖城",
		Timezone:     "America/Denver",
		ASN:          "AS26042",
		ISP:          "FiberState, LLC",
		Category:     "机房/托管",
		NativeStatus: "原生 IP",
		BaseScore:    52,
		Score:        48,
		Grade:        "C",
		Confidence:   "高",
		SourceCount:  3,
		Advice: donut.ScenarioAdvice{
			ChatGPT:  "可试",
			Browsing: "推荐",
			HighRisk: "不推荐",
		},
		Reasons: []donut.ScoreReason{
			{Kind: "warn", Delta: -4, Label: "机房/托管网络", Detail: "FiberState"},
		},
	}
	app.ipToolResult.Set(&res)
	app.ipToolLabel.Set("手动查询")
	app.pushIPHistory("手动查询", res)

	tt := ui.NewTester(app.IPView, 852, 740)
	if !tt.HasText("38.92.26.69") || !tt.HasText("评分明细") {
		t.Fatal("IP report not rendered", tt.Texts())
	}
	snap(t, tt, "donut-ip")
	app.ipToolResult.Set(nil)
	app.ipHistory.Set(nil)
	tt.Resize(1360, 820)
	snap(t, tt, "donut-ip-empty-wide")
	tt.Resize(852, 740)
	app.ipToolResult.Set(&res)
	app.pushIPHistory("手动查询", res)
	tt.Advance(20 * time.Millisecond)

	if err := tt.Click("复制 IP"); err != nil {
		t.Fatal(err)
	}
	if clip.text != "38.92.26.69" {
		t.Fatalf("expected copied IP, got %q", clip.text)
	}
	assertClean(t, tt)
}

func TestChainViewRuleAndNavigation(t *testing.T) {
	clip := &fakeClip{}
	app := New(clip, func() time.Time { return time.Unix(1000, 0) })
	app.clashInited = true
	app.clashDir.Set(`C:\demo\clash`)
	relay1 := donut.ClashProxyItem{ID: "p1", Name: "香港中转 01 | 电信移动联通推荐", Type: "trojan", Server: "hk.example.com", Port: 443, Source: "当前生效配置", Raw: map[string]any{"name": "香港中转 01", "type": "trojan", "server": "hk.example.com", "port": 443}}
	relay2 := donut.ClashProxyItem{ID: "p2", Name: "日本中转 02 | 电信移动联通推荐", Type: "vless", Server: "jp.example.com", Port: 443, Source: "当前生效配置", Raw: map[string]any{"name": "日本中转 02", "type": "vless", "server": "jp.example.com", "port": 443}}
	exit1 := donut.ClashProxyItem{ID: "p3", Name: "美国静态-出口 1", Type: "socks5", Server: "15.204.89.179", Port: 1080, Source: "当前生效配置", Raw: map[string]any{"name": "美国静态-出口 1", "type": "socks5", "server": "15.204.89.179", "port": 1080}}
	exit2 := donut.ClashProxyItem{ID: "p4", Name: "美国静态-出口 2", Type: "trojan", Server: "15.204.89.179", Port: 443, Source: "当前生效配置", Raw: map[string]any{"name": "美国静态-出口 2", "type": "trojan", "server": "15.204.89.179", "port": 443}}
	app.clashSources.Set([]donut.ClashProfileSource{
		{
			ID:      "src-1",
			Name:    "当前生效配置",
			Proxies: []donut.ClashProxyItem{relay1, relay2, exit1, exit2},
		},
	})
	app.selectedSourceID.Set("src-1")
	app.ensureDefaultChainRule()
	app.addProxyToActiveRule(relay1, false, false)
	app.addProxyToActiveRule(relay2, false, false)
	app.addProxyToActiveRule(exit1, true, false)
	app.addProxyToActiveRule(exit2, true, false)

	tt := ui.NewTester(app.ChainView, 852, 740)
	if !tt.HasText("香港中转 01 | 电信移动联通推荐") || !tt.HasText("美国静态-出口 1") {
		t.Fatal("clash library not rendered", tt.Texts())
	}
	if err := tt.Click("+ 新增端口"); err != nil {
		t.Fatal(err)
	}
	if len(app.chainRules.Peek()) != 2 {
		t.Fatalf("expected 2 rules, got %d", len(app.chainRules.Peek()))
	}
	snap(t, tt, "donut-chain")
	// Switch back to rule-1 with populated hops for wide screenshot inspection.
	app.activeRuleID.Set("rule-1")
	app.syncInputsFromActiveRule()
	tt.Resize(1360, 820)
	snap(t, tt, "donut-chain-wide")
	tt.Resize(852, 740)

	// Cross-tool navigation from chain test result to IP view.
	navigated := ""
	app.SetNavigator(func(id string) { navigated = id })
	app.chainTestResult.Set(&donut.IPCheckResult{OK: true, IP: "1.2.3.4", Score: 75, Grade: "B", Code: "US", City: "LA", NativeStatus: "原生 IP"})
	tt.Advance(20 * time.Millisecond)
	if err := tt.Click("查看明细"); err != nil {
		t.Fatal(err)
	}
	if navigated != ToolIPID || app.ipToolResult.Peek() == nil || app.ipToolResult.Peek().IP != "1.2.3.4" {
		t.Fatalf("cross-tool navigation failed: id=%q", navigated)
	}
	assertClean(t, tt)
}
