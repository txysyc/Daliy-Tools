package codexui

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dailytools/internal/codexws"
	"github.com/egoist/mygo/ui"
)

type fakeClip struct{ text string }

func (f *fakeClip) WriteText(s string) { f.text = s }

func sampleReport() codexws.Report {
	base := time.Date(2026, 12, 25, 22, 30, 0, 0, time.Local)
	return codexws.Report{
		Dir:                 `C:\Users\demo\.codex`,
		LogFile:             "logs_2.sqlite",
		HasStateDB:          true,
		LogMinAt:            base.Add(-24 * time.Hour),
		LogMaxAt:            base,
		ScannedAt:           base,
		Duration:            42 * time.Millisecond,
		TotalThreads:        5,
		InternalCount:       1,
		WSCount:             2,
		HTTPCount:           1,
		MixedCount:          1,
		UnknownCount:        1,
		ExpiredCount:        1,
		GlobalWSConnectOK:   12,
		GlobalWSConnectFail: 2,
		Threads: []codexws.ThreadReport{
			{
				ID:          "thr-ws-0001",
				Title:       "评估第三方 Codex App 可行性",
				Kind:        codexws.KindMain,
				InStateDB:   true,
				Model:       "gpt-6.3-astra",
				Provider:    "OpenAI",
				CWD:         `D:\Work\codex-app`,
				UpdatedAt:   base,
				FirstLogAt:  base.Add(-10 * time.Minute),
				LastLogAt:   base,
				Protocol:    codexws.ProtoWS,
				WSTurns:     6,
				WSEvents:    18,
				WSConnectOK: 2,
				Evidence: []codexws.Evidence{
					{Time: base, Level: "INFO", Kind: "ws_ok", Summary: "Responses WebSocket 握手成功 (HTTP 101)", Model: "gpt-6.3-astra", TurnID: "turn-abcdef012345"},
					{Time: base.Add(-time.Minute), Level: "INFO", Kind: "ws_req", Summary: "使用 WebSocket 发送对话请求 (responses_websocket)", Model: "gpt-6.3-astra", TurnID: "turn-abcdef012345"},
				},
			},
			{
				ID:            "thr-sub-0009",
				Kind:          codexws.KindSubagent,
				InStateDB:     true,
				AgentNickname: "Lagrange",
				AgentPath:     "/root/go_lantern",
				Model:         "gpt-6.3-astra",
				UpdatedAt:     base.Add(-5 * time.Minute),
				LastLogAt:     base.Add(-5 * time.Minute),
				Protocol:      codexws.ProtoWS,
				WSTurns:       2,
				WSEvents:      4,
			},
			{
				ID:         "thr-http-0002",
				Title:      "Guardian review",
				Kind:       codexws.KindMain,
				InStateDB:  true,
				Model:      "gpt-5.6-luna",
				Provider:   "codex_local_access",
				CWD:        `D:\Work\codex-app`,
				UpdatedAt:  base.Add(-20 * time.Minute),
				LastLogAt:  base.Add(-20 * time.Minute),
				Protocol:   codexws.ProtoHTTP,
				HTTPTurns:  3,
				HTTPEvents: 6,
				Evidence: []codexws.Evidence{
					{Time: base.Add(-20 * time.Minute), Level: "INFO", Kind: "http_req", Summary: "使用 HTTP 发送对话请求 (responses_http)", Model: "gpt-5.6-luna", TurnID: "turn-http-1"},
				},
			},
			{
				ID:            "thr-mix-0003",
				Title:         "回退测试会话",
				Kind:          codexws.KindMain,
				InStateDB:     true,
				Model:         "gpt-6.2-sol",
				Provider:      "OpenAI",
				CWD:           `D:\Work\demo`,
				UpdatedAt:     base.Add(-30 * time.Minute),
				LastLogAt:     base.Add(-30 * time.Minute),
				Protocol:      codexws.ProtoMixed,
				WSTurns:       1,
				HTTPTurns:     2,
				WSEvents:      2,
				HTTPEvents:    4,
				WSConnectFail: 1,
				Evidence: []codexws.Evidence{
					{Time: base.Add(-30 * time.Minute), Level: "ERROR", Kind: "ws_fail", Summary: "Responses WebSocket 连接失败 (stage=Unknown)"},
				},
			},
			{
				ID:         "thr-unk-0004",
				Title:      "历史无日志会话",
				Kind:       codexws.KindMain,
				InStateDB:  true,
				LogExpired: true,
				UpdatedAt:  base.Add(-48 * time.Hour),
				Model:      "gpt-5",
				Protocol:   codexws.ProtoUnknown,
			},
		},
	}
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

func TestAnalyzerFlow(t *testing.T) {
	now := time.Date(2026, 12, 25, 22, 35, 0, 0, time.Local)
	clip := &fakeClip{}
	app := New(`C:\Users\demo\.codex`, func(context.Context, string) (codexws.Report, error) {
		return sampleReport(), nil
	}, clip, func() time.Time { return now })

	tt := ui.NewTester(app.View, 776, 690)
	tt.Advance(20 * time.Millisecond)
	if !tt.HasText("评估第三方 Codex App 可行性") || !tt.HasText("Responses WebSocket 握手成功 (HTTP 101)") {
		t.Fatal("initial report not rendered", tt.Texts())
	}
	if tt.HasText("历史无日志会话") {
		t.Fatal("unknown threads should be hidden in detected filter")
	}
	if tt.HasText("子代理 · Lagrange (/root/go_lantern)") {
		t.Fatal("internal threads should be hidden by default")
	}
	snap(t, tt, "codexws-default")

	if err := tt.Click("含内部线程 (1)"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("子代理 · Lagrange (/root/go_lantern)") {
		t.Fatal("internal thread should appear after toggle", tt.Texts())
	}
	if err := tt.Click("含内部线程 (1)"); err != nil {
		t.Fatal(err)
	}

	if err := tt.Click("复制诊断摘要"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(clip.text, "结论: WebSocket") || !strings.Contains(clip.text, "thr-ws-0001") {
		t.Fatalf("unexpected summary: %q", clip.text)
	}

	if err := tt.Click("HTTP"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Guardian review") || tt.HasText("评估第三方 Codex App 可行性") {
		t.Fatal("HTTP filter failed", tt.Texts())
	}

	if err := tt.Click("无记录"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("历史无日志会话") || !tt.HasText("已过期") {
		t.Fatal("unknown/expired filter failed", tt.Texts())
	}

	if err := tt.Click("已判定"); err != nil {
		t.Fatal(err)
	}
	tt.Resize(586, 580)
	snap(t, tt, "codexws-compact")

	app.Leave()
	if app.query.Peek() != "" || app.copiedKey.Peek() != "" {
		t.Fatal("Leave did not clear transient state")
	}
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
