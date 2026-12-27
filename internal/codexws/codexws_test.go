package codexws

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"
)

func TestClassifyProtocolsAndNoise(t *testing.T) {
	a := NewAnalyzer()

	// Metadata
	a.AddMeta(ThreadMeta{ID: "t-ws", Name: "WS 对话", Model: "gpt-test", Provider: "openai", UpdatedAt: 200})
	a.AddMeta(ThreadMeta{ID: "t-http", Title: "HTTP 对话", Model: "gpt-http", Provider: "local", UpdatedAt: 150})
	a.AddMeta(ThreadMeta{ID: "t-mixed", Preview: "混合回退对话", UpdatedAt: 180})
	a.AddMeta(ThreadMeta{ID: "t-fail", Name: "预热失败对话", UpdatedAt: 120})
	a.AddMeta(ThreadMeta{ID: "t-none", Name: "无日志对话", UpdatedAt: 100})

	// Noise: remote control WS & stdio must be completely ignored.
	a.AddLog(LogRow{TS: 190, Level: "INFO", Target: targetRemoteControlWS, ThreadID: "t-none", Body: "websocket connected"})
	a.AddLog(LogRow{TS: 191, Level: "INFO", Target: "rmcp::service", ThreadID: "t-none", Body: `rpc.transport="stdio"`})

	// Thread t-ws: 1 handshake + 2 events in same turn + 1 warmup (excluded from WSTurns).
	a.AddLog(LogRow{
		TS: 201, Level: "INFO", Target: targetWS, ThreadID: "t-ws",
		Body: `turn{turn.id="turn-1" model=gpt-test}:model_client.websocket_connection{provider=OpenAI wire_api=responses transport="responses_websocket" api.path="/responses"}:responses_websocket.connect{transport="responses_websocket"}: successfully connected to Responses WebSocket status=101`,
	})
	a.AddLog(LogRow{
		TS: 202, Level: "TRACE", Target: targetCoreClient, ThreadID: "t-ws",
		Body: `turn_id=turn-1 model=gpt-test:stream_request:model_client.stream_responses_websocket{model=gpt-test wire_api=responses transport="responses_websocket" websocket.warmup=false api.path="/responses"}: secret-auth-token=SHOULD_NOT_LEAK`,
	})
	a.AddLog(LogRow{
		TS: 203, Level: "TRACE", Target: targetCoreClient, ThreadID: "t-ws",
		Body: `startup_prewarm:model_client.stream_responses_websocket{model=gpt-test wire_api=responses transport="responses_websocket" websocket.warmup=true api.path="/responses"}: non-incremental`,
	})

	// Thread t-http: HTTP request + SSE response.
	a.AddLog(LogRow{
		TS: 151, Level: "INFO", Target: targetFeedbackTags, ThreadID: "t-http",
		Body: `turn.id="turn-h1" model=gpt-http:stream_request:model_client.stream_responses_api{transport="responses_http" http.method="POST" api.path="/responses"}: Request complete`,
	})
	a.AddLog(LogRow{
		TS: 152, Level: "DEBUG", Target: targetHTTPClient, ThreadID: "t-http",
		Body: `turn.id="turn-h1": {"content-type": "text/event-stream"} version=HTTP/1.1`,
	})

	// Thread t-mixed: WS failure + WS request + HTTP request.
	a.AddLog(LogRow{
		TS: 181, Level: "ERROR", Target: targetWS, ThreadID: "t-mixed",
		Body: `responses_websocket.connect{transport="responses_websocket"}: failed to connect to Responses WebSocket stage=Unknown`,
	})
	a.AddLog(LogRow{
		TS: 182, Level: "INFO", Target: targetFeedbackTags, ThreadID: "t-mixed",
		Body: `turn.id="turn-m1":model_client.stream_responses_websocket{transport="responses_websocket" websocket.warmup=false}`,
	})
	a.AddLog(LogRow{
		TS: 183, Level: "INFO", Target: targetFeedbackTags, ThreadID: "t-mixed",
		Body: `turn.id="turn-m1":model_client.stream_responses_api{transport="responses_http"}`,
	})

	// Thread t-fail: only prewarm failure.
	a.AddLog(LogRow{
		TS: 121, Level: "WARN", Target: targetPrewarm, ThreadID: "t-fail",
		Body: `turn_id=turn-f1: startup websocket prewarm setup failed: stream disconnected before completion: tls handshake eof`,
	})

	// Global (no thread_id) events.
	a.AddLog(LogRow{TS: 300, Level: "INFO", Target: targetWS, Body: `successfully connected to Responses WebSocket status=101`})
	a.AddLog(LogRow{TS: 301, Level: "ERROR", Target: targetWS, Body: `failed to connect to Responses WebSocket stage=Unknown`})

	rep := a.Finalize(Report{LogMinAt: time.Unix(150, 0), LogMaxAt: time.Unix(301, 0)})
	if rep.TotalThreads != 5 || rep.WSCount != 1 || rep.HTTPCount != 1 || rep.MixedCount != 1 || rep.FailedCount != 1 || rep.UnknownCount != 1 {
		t.Fatalf("unexpected counts: %+v", rep)
	}
	if rep.ExpiredCount != 1 || rep.NoProtoCount != 0 {
		t.Fatalf("expected 1 expired thread, got expired=%d no_proto=%d", rep.ExpiredCount, rep.NoProtoCount)
	}
	if rep.GlobalWSConnectOK != 1 || rep.GlobalWSConnectFail != 1 {
		t.Fatalf("unexpected global counts: ok=%d fail=%d", rep.GlobalWSConnectOK, rep.GlobalWSConnectFail)
	}

	byID := map[string]ThreadReport{}
	for _, tr := range rep.Threads {
		byID[tr.ID] = tr
		for _, ev := range tr.Evidence {
			if strings.Contains(ev.Summary, "SHOULD_NOT_LEAK") {
				t.Fatalf("raw log leaked into evidence: %+v", ev)
			}
		}
	}
	if got := byID["t-ws"]; got.Protocol != ProtoWS || got.WSTurns != 1 || got.WSConnectOK != 1 || got.Provider != "OpenAI" {
		t.Fatalf("t-ws mismatch: %+v", got)
	}
	if got := byID["t-http"]; got.Protocol != ProtoHTTP || got.HTTPTurns != 1 || got.HTTPEvents != 2 {
		t.Fatalf("t-http mismatch: %+v", got)
	}
	if got := byID["t-mixed"]; got.Protocol != ProtoMixed || got.WSConnectFail != 1 || got.WSTurns != 1 || got.HTTPTurns != 1 {
		t.Fatalf("t-mixed mismatch: %+v", got)
	}
	if got := byID["t-fail"]; got.Protocol != ProtoFailed || got.WSPrewarmFail != 1 {
		t.Fatalf("t-fail mismatch: %+v", got)
	}
	if got := byID["t-none"]; got.Protocol != ProtoUnknown || !got.LogExpired || got.ShortStatusLabel() != "已过期" || len(got.Evidence) != 0 {
		t.Fatalf("t-none mismatch: %+v", got)
	}
}

func TestInternalThreadClassificationAndNaming(t *testing.T) {
	a := NewAnalyzer()
	a.AddMeta(ThreadMeta{
		ID:            "sub-1",
		ThreadSource:  "subagent",
		AgentNickname: "Lagrange",
		AgentPath:     "/root/go_lantern",
		Model:         "gpt-6.3-astra",
		UpdatedAt:     200,
	})
	a.AddLog(LogRow{
		TS: 201, Level: "INFO", Target: targetCoreClient, ThreadID: "sub-1",
		Body: `turn_id=t1:model_client.stream_responses_websocket{transport="responses_websocket" websocket.warmup=false}`,
	})
	a.AddLog(LogRow{
		TS: 210, Level: "INFO", Target: targetCoreClient, ThreadID: "rev-1234567890",
		Body: `turn_id=t2 model=codex-auto-review:model_client.stream_responses_websocket{transport="responses_websocket" websocket.warmup=false}`,
	})
	rep := a.Finalize(Report{HasStateDB: true, LogMinAt: time.Unix(100, 0), LogMaxAt: time.Unix(300, 0)})
	if rep.InternalCount != 2 {
		t.Fatalf("expected 2 internal threads, got %d", rep.InternalCount)
	}
	byID := map[string]ThreadReport{}
	for _, tr := range rep.Threads {
		byID[tr.ID] = tr
	}
	if got := byID["sub-1"]; got.Kind != KindSubagent || got.DisplayTitle() != "子代理 · Lagrange (/root/go_lantern)" {
		t.Fatalf("subagent naming mismatch: kind=%s title=%q", got.Kind, got.DisplayTitle())
	}
	if got := byID["rev-1234567890"]; got.Kind != KindReview || got.DisplayTitle() != "自动审查 · rev-1234" {
		t.Fatalf("review naming mismatch: kind=%s title=%q", got.Kind, got.DisplayTitle())
	}
}

func TestScanDirWithTempSQLite(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows only")
	}
	dir := t.TempDir()
	execSQL := func(path string, stmts ...string) {
		t.Helper()
		if err := winSQLite.Load(); err != nil {
			t.Fatal(err)
		}
		p := cString(path)
		var db uintptr
		procOpen := winSQLite.NewProc("sqlite3_open_v2")
		procExec := winSQLite.NewProc("sqlite3_exec")
		rc, _, _ := procOpen.Call(uintptr(unsafe.Pointer(&p[0])), uintptr(unsafe.Pointer(&db)), 0x00000002|0x00000004, 0)
		runtime.KeepAlive(p)
		if rc != sqliteOK {
			t.Fatalf("open %s rc=%d", path, rc)
		}
		defer procCloseV2.Call(db)
		for _, s := range stmts {
			cs := cString(s)
			rc, _, _ = procExec.Call(db, uintptr(unsafe.Pointer(&cs[0])), 0, 0, 0)
			runtime.KeepAlive(cs)
			if rc != sqliteOK {
				t.Fatalf("exec rc=%d sql=%s", rc, s)
			}
		}
	}

	execSQL(filepath.Join(dir, "logs_2.sqlite"),
		`CREATE TABLE logs (id INTEGER PRIMARY KEY AUTOINCREMENT, ts INTEGER, level TEXT, target TEXT, thread_id TEXT, feedback_log_body TEXT);`,
		`INSERT INTO logs(ts, level, target, thread_id, feedback_log_body) VALUES (1700000010, 'INFO', 'codex_api::endpoint::responses_websocket', 'thr-1', 'turn.id="t1" model=gpt-test provider=OpenAI wire_api=responses transport="responses_websocket": successfully connected to Responses WebSocket status=101');`,
		`INSERT INTO logs(ts, level, target, thread_id, feedback_log_body) VALUES (1700000020, 'INFO', 'feedback_tags', 'thr-2', 'turn.id="t2" model=gpt-alt:model_client.stream_responses_api{transport="responses_http"}: done');`,
		`INSERT INTO logs(ts, level, target, thread_id, feedback_log_body) VALUES (1700000030, 'INFO', 'codex_app_server_transport::transport::remote_control::websocket', 'thr-3', 'connected websocket');`,
	)
	execSQL(filepath.Join(dir, "state_5.sqlite"),
		`CREATE TABLE threads (id TEXT PRIMARY KEY, name TEXT, title TEXT, preview TEXT, model TEXT, model_provider TEXT, cwd TEXT, created_at INTEGER, updated_at INTEGER, archived INTEGER);`,
		`INSERT INTO threads VALUES ('thr-1', '测试 WS 会话', '', '', 'gpt-test', 'openai', 'C:\work', 1700000000, 1700000015, 0);`,
		`INSERT INTO threads VALUES ('thr-2', '', '测试 HTTP 会话', '', 'gpt-alt', 'custom', 'C:\work', 1700000000, 1700000025, 0);`,
	)

	rep, err := ScanDir(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if rep.LogFile != "logs_2.sqlite" || !rep.HasStateDB {
		t.Fatalf("unexpected report header: %+v", rep)
	}
	if rep.WSCount != 1 || rep.HTTPCount != 1 || rep.MixedCount != 0 || rep.UnknownCount != 0 {
		t.Fatalf("unexpected counts: %+v", rep)
	}
	if rep.Threads[0].ID != "thr-2" || rep.Threads[0].Protocol != ProtoHTTP || rep.Threads[0].DisplayTitle() != "测试 HTTP 会话" {
		t.Fatalf("unexpected first thread: %+v", rep.Threads[0])
	}
	if rep.Threads[1].ID != "thr-1" || rep.Threads[1].Protocol != ProtoWS || rep.Threads[1].DisplayTitle() != "测试 WS 会话" {
		t.Fatalf("unexpected second thread: %+v", rep.Threads[1])
	}
}

func TestScanCustomDir(t *testing.T) {
	dir := os.Getenv("DAILY_CODEX_DIR")
	if dir == "" {
		t.Skip("set DAILY_CODEX_DIR to run against a real Codex directory")
	}
	rep, err := ScanDir(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("log=%s state=%v immutable=%v range=%s..%s dur=%s", rep.LogFile, rep.HasStateDB, rep.ImmutableFallback, rep.LogMinAt.Format("01-02 15:04"), rep.LogMaxAt.Format("01-02 15:04"), rep.Duration)
	t.Logf("total=%d internal=%d ws=%d http=%d mixed=%d failed=%d expired=%d no_proto=%d", rep.TotalThreads, rep.InternalCount, rep.WSCount, rep.HTTPCount, rep.MixedCount, rep.FailedCount, rep.ExpiredCount, rep.NoProtoCount)
	t.Logf("global ws_ok=%d ws_fail=%d prewarm_fail=%d", rep.GlobalWSConnectOK, rep.GlobalWSConnectFail, rep.GlobalWSPrewarmFail)
}
