package codexws

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	targetRemoteControlWS = "codex_app_server_transport::transport::remote_control::websocket"
	targetWS              = "codex_api::endpoint::responses_websocket"
	targetPrewarm         = "codex_core::session::startup_prewarm"
	targetHTTPClient      = "codex_http_client::client"
	targetCoreClient      = "codex_core::client"
	targetFeedbackTags    = "feedback_tags"
	maxEvidencePerThread  = 16
)

var (
	reTurnQuoted = regexp.MustCompile(`turn\.id="([^"]+)"`)
	reTurnPlain  = regexp.MustCompile(`turn_id=([A-Za-z0-9_-]+)`)
	reModel      = regexp.MustCompile(`\bmodel=([A-Za-z0-9._-]+)`)
	reProvider   = regexp.MustCompile(`\bprovider=([A-Za-z0-9._ -]+?)(?:\s+wire_api=|\s+transport=|\}|$)`)
	reStage      = regexp.MustCompile(`\bstage=([A-Za-z0-9._-]+)`)
	reStatus     = regexp.MustCompile(`\bstatus=([0-9]+)`)
)

// Analyzer aggregates transport records per thread without retaining raw log bodies.
type Analyzer struct {
	threads       map[string]*threadAcc
	globalWSOK    int
	globalWSFail  int
	globalPreFail int
}

type threadAcc struct {
	report    ThreadReport
	wsTurns   map[string]struct{}
	httpTurns map[string]struct{}
	evidences []Evidence
}

// NewAnalyzer creates an empty transport analyzer.
func NewAnalyzer() *Analyzer {
	return &Analyzer{threads: map[string]*threadAcc{}}
}

func (a *Analyzer) acc(id string) *threadAcc {
	t, ok := a.threads[id]
	if !ok {
		t = &threadAcc{
			report:    ThreadReport{ID: id, Kind: KindMain, Protocol: ProtoUnknown},
			wsTurns:   map[string]struct{}{},
			httpTurns: map[string]struct{}{},
		}
		a.threads[id] = t
	}
	return t
}

// AddMeta attaches metadata from state_5.sqlite.
func (a *Analyzer) AddMeta(m ThreadMeta) {
	if m.ID == "" {
		return
	}
	t := a.acc(m.ID)
	t.report.InStateDB = true
	title := strings.TrimSpace(m.Name)
	if title == "" {
		title = strings.TrimSpace(m.Title)
	}
	if title == "" {
		title = strings.TrimSpace(m.Preview)
	}
	title = strings.Join(strings.Fields(title), " ")
	if r := []rune(title); len(r) > 120 {
		title = string(r[:120]) + "…"
	}
	t.report.Title = title
	t.report.AgentNickname = strings.TrimSpace(m.AgentNickname)
	t.report.AgentPath = strings.TrimSpace(m.AgentPath)
	t.report.AgentRole = strings.TrimSpace(m.AgentRole)

	ts := strings.ToLower(strings.TrimSpace(m.ThreadSource))
	src := strings.ToLower(strings.TrimSpace(m.Source))
	lowTitle := strings.ToLower(title)
	switch {
	case ts == "subagent" || strings.Contains(src, "subagent") || t.report.AgentNickname != "" || t.report.AgentPath != "":
		t.report.Kind = KindSubagent
	case strings.Contains(lowTitle, "guardian review") || strings.EqualFold(strings.TrimSpace(m.Model), "codex-auto-review"):
		t.report.Kind = KindReview
		if strings.Contains(lowTitle, "guardian") {
			t.report.ReviewTag = "guardian"
		} else {
			t.report.ReviewTag = "auto-review"
		}
	}

	if t.report.Model == "" {
		t.report.Model = strings.TrimSpace(m.Model)
	}
	if t.report.Provider == "" {
		t.report.Provider = strings.TrimSpace(m.Provider)
	}
	t.report.CWD = strings.TrimSpace(m.CWD)
	t.report.Archived = m.Archived
	if m.CreatedAt > 0 {
		t.report.CreatedAt = time.Unix(m.CreatedAt, 0)
	}
	if m.UpdatedAt > 0 {
		t.report.UpdatedAt = time.Unix(m.UpdatedAt, 0)
	}
}

// AddLog classifies one log row and updates thread or global counters.
func (a *Analyzer) AddLog(row LogRow) {
	// Exclude unrelated transports such as remote-control WebSocket and MCP stdio.
	if row.Target == targetRemoteControlWS {
		return
	}
	body := row.Body
	ev, isWarmup, ok := classifyLog(row.TS, row.Level, row.Target, body)
	if !ok {
		return
	}

	tid := strings.TrimSpace(row.ThreadID)
	if tid == "" {
		switch ev.Kind {
		case "ws_ok":
			a.globalWSOK++
		case "ws_fail":
			a.globalWSFail++
		case "ws_prewarm_fail":
			a.globalPreFail++
		}
		return
	}

	t := a.acc(tid)
	lowBody := strings.ToLower(body)
	if t.report.Kind == KindMain {
		switch {
		case strings.Contains(lowBody, "codex-auto-review"):
			t.report.Kind = KindReview
			t.report.ReviewTag = "auto-review"
		case strings.Contains(lowBody, "guardian_review") || strings.Contains(lowBody, "guardian review"):
			t.report.Kind = KindReview
			t.report.ReviewTag = "guardian"
		case strings.Contains(lowBody, `"subagent"`) || strings.Contains(lowBody, "thread_spawn"):
			t.report.Kind = KindSubagent
		}
	}
	if !ev.Time.IsZero() {
		if t.report.FirstLogAt.IsZero() || ev.Time.Before(t.report.FirstLogAt) {
			t.report.FirstLogAt = ev.Time
		}
		if ev.Time.After(t.report.LastLogAt) {
			t.report.LastLogAt = ev.Time
		}
	}
	if ev.Model != "" && t.report.Model == "" {
		t.report.Model = ev.Model
	}
	if ev.Provider != "" && (t.report.Provider == "" || t.report.Provider == "openai") {
		t.report.Provider = ev.Provider
	}

	switch ev.Kind {
	case "ws_ok":
		t.report.WSConnectOK++
		t.report.WSEvents++
		if !isWarmup && ev.TurnID != "" {
			t.wsTurns[ev.TurnID] = struct{}{}
		}
	case "ws_req":
		t.report.WSEvents++
		if !isWarmup && ev.TurnID != "" {
			t.wsTurns[ev.TurnID] = struct{}{}
		}
	case "ws_fail":
		t.report.WSConnectFail++
	case "ws_prewarm_fail":
		t.report.WSPrewarmFail++
	case "http_req", "sse_resp":
		t.report.HTTPEvents++
		if ev.TurnID != "" {
			t.httpTurns[ev.TurnID] = struct{}{}
		}
	}

	// Keep the most recent concise evidence entries, deduplicating consecutive repeats.
	if len(t.evidences) == 0 || !sameEvidence(t.evidences[len(t.evidences)-1], ev) {
		t.evidences = append(t.evidences, ev)
		if len(t.evidences) > maxEvidencePerThread {
			t.evidences = t.evidences[len(t.evidences)-maxEvidencePerThread:]
		}
	}
}

func sameEvidence(a, b Evidence) bool {
	return a.Kind == b.Kind && a.TurnID == b.TurnID && a.Summary == b.Summary && a.Time.Equal(b.Time)
}

func classifyLog(ts int64, level, target, body string) (ev Evidence, isWarmup bool, ok bool) {
	lvl := strings.ToUpper(strings.TrimSpace(level))
	isWarmup = strings.Contains(body, "websocket.warmup=true")
	low := strings.ToLower(body)

	hasWSReq := strings.Contains(body, `transport="responses_websocket"`) ||
		strings.Contains(body, "model_client.stream_responses_websocket") ||
		strings.Contains(body, "model_client.websocket_connection")
	hasHTTPReq := strings.Contains(body, `transport="responses_http"`) ||
		strings.Contains(body, "model_client.stream_responses_api") ||
		strings.Contains(body, "responses.stream_request")
	hasSSE := target == targetHTTPClient && strings.Contains(low, "text/event-stream")

	ev = Evidence{
		Level:    lvl,
		TurnID:   extractTurnID(body),
		Model:    extractFirst(reModel, body),
		Provider: strings.TrimSpace(extractFirst(reProvider, body)),
	}
	if ts > 0 {
		ev.Time = time.Unix(ts, 0)
	}

	switch {
	case target == targetWS && (strings.Contains(low, "successfully connected") || strings.Contains(body, "status=101")):
		ev.Kind = "ws_ok"
		status := extractFirst(reStatus, body)
		if status != "" {
			ev.Summary = "Responses WebSocket 握手成功 (HTTP " + status + ")"
		} else {
			ev.Summary = "Responses WebSocket 握手成功"
		}
		return ev, isWarmup, true

	case target == targetWS && (lvl == "ERROR" || strings.Contains(low, "failed to connect")):
		ev.Kind = "ws_fail"
		stage := extractFirst(reStage, body)
		if stage != "" {
			ev.Summary = "Responses WebSocket 连接失败 (stage=" + stage + ")"
		} else {
			ev.Summary = "Responses WebSocket 连接失败"
		}
		return ev, isWarmup, true

	case target == targetPrewarm && strings.Contains(low, "startup websocket prewarm setup failed"):
		ev.Kind = "ws_prewarm_fail"
		ev.Summary = "WebSocket 预热连接失败"
		if strings.Contains(low, "tls handshake eof") {
			ev.Summary = "WebSocket 预热失败 (TLS 握手中断)"
		} else if strings.Contains(low, "timeout") {
			ev.Summary = "WebSocket 预热失败 (超时)"
		}
		return ev, true, true

	case hasWSReq:
		if target == targetWS && strings.Contains(low, "connecting to responses websocket") {
			ev.Kind = "ws_req"
			ev.Summary = "正在建立 Responses WebSocket 连接"
			return ev, isWarmup, true
		}
		ev.Kind = "ws_req"
		if isWarmup {
			ev.Summary = "WebSocket 预热请求 (responses_websocket)"
		} else if target == targetFeedbackTags || target == targetCoreClient {
			ev.Summary = "使用 WebSocket 发送对话请求 (responses_websocket)"
		} else {
			ev.Summary = "观察到 responses_websocket 传输"
		}
		return ev, isWarmup, true

	case hasHTTPReq:
		ev.Kind = "http_req"
		ev.Summary = "使用 HTTP 发送对话请求 (responses_http)"
		return ev, false, true

	case hasSSE:
		ev.Kind = "sse_resp"
		ev.Summary = "收到 HTTP SSE 流式响应 (text/event-stream)"
		return ev, false, true
	}

	return Evidence{}, false, false
}

func extractTurnID(body string) string {
	if s := extractFirst(reTurnQuoted, body); s != "" {
		return s
	}
	return extractFirst(reTurnPlain, body)
}

func extractFirst(re *regexp.Regexp, s string) string {
	m := re.FindStringSubmatch(s)
	if len(m) < 2 {
		return ""
	}
	return m[1]
}

// Finalize computes protocol verdicts, counts, and returns the sorted report.
func (a *Analyzer) Finalize(base Report) Report {
	base.GlobalWSConnectOK = a.globalWSOK
	base.GlobalWSConnectFail = a.globalWSFail
	base.GlobalWSPrewarmFail = a.globalPreFail

	out := make([]ThreadReport, 0, len(a.threads))
	for _, t := range a.threads {
		r := t.report
		if r.Kind == "" {
			r.Kind = KindMain
		}
		if r.Kind == KindMain && !r.InStateDB && strings.EqualFold(r.Model, "codex-auto-review") {
			r.Kind = KindReview
			r.ReviewTag = "auto-review"
		}
		// Unregistered helper threads without metadata are usually internal review/subagent spawns.
		if r.Kind.IsInternal() {
			base.InternalCount++
		}
		r.WSTurns = len(t.wsTurns)
		r.HTTPTurns = len(t.httpTurns)
		// Show newest evidence first in the detail panel.
		r.Evidence = slices.Clone(t.evidences)
		slices.Reverse(r.Evidence)

		switch {
		case r.WSEvents > 0 && r.HTTPEvents > 0:
			r.Protocol = ProtoMixed
			base.MixedCount++
		case r.WSEvents > 0:
			r.Protocol = ProtoWS
			base.WSCount++
		case r.HTTPEvents > 0:
			r.Protocol = ProtoHTTP
			base.HTTPCount++
		case r.WSConnectFail > 0 || r.WSPrewarmFail > 0:
			r.Protocol = ProtoFailed
			base.FailedCount++
		default:
			r.Protocol = ProtoUnknown
			base.UnknownCount++
			if !r.UpdatedAt.IsZero() && !base.LogMinAt.IsZero() && r.UpdatedAt.Before(base.LogMinAt) {
				r.LogExpired = true
				base.ExpiredCount++
			} else {
				base.NoProtoCount++
			}
		}
		out = append(out, r)
	}

	slices.SortFunc(out, func(x, y ThreadReport) int {
		tx, ty := x.LastTime(), y.LastTime()
		if !tx.Equal(ty) {
			if tx.After(ty) {
				return -1
			}
			return 1
		}
		return cmp.Compare(x.ID, y.ID)
	})
	base.TotalThreads = len(out)
	base.Threads = out
	return base
}
