// Package codexws reads local Codex logs read-only to determine whether each
// conversation used WebSocket (responses_websocket) or HTTP/SSE (responses_http).
package codexws

import (
	"os"
	"path/filepath"
	"time"
)

// Protocol classifies the model transport observed for a Codex thread.
type Protocol string

const (
	ProtoWS      Protocol = "ws"
	ProtoHTTP    Protocol = "http"
	ProtoMixed   Protocol = "mixed"
	ProtoFailed  Protocol = "failed"
	ProtoUnknown Protocol = "unknown"
)

// Label returns a concise Chinese label for display.
func (p Protocol) Label() string {
	switch p {
	case ProtoWS:
		return "WebSocket"
	case ProtoHTTP:
		return "HTTP/SSE"
	case ProtoMixed:
		return "混合/回退"
	case ProtoFailed:
		return "WS 失败"
	default:
		return "无记录"
	}
}

// ShortLabel returns a compact badge label.
func (p Protocol) ShortLabel() string {
	switch p {
	case ProtoWS:
		return "WS"
	case ProtoHTTP:
		return "HTTP"
	case ProtoMixed:
		return "混合"
	case ProtoFailed:
		return "失败"
	default:
		return "无日志"
	}
}

// ThreadKind distinguishes primary user conversations from internal helper threads.
type ThreadKind string

const (
	KindMain     ThreadKind = "main"
	KindSubagent ThreadKind = "subagent"
	KindReview   ThreadKind = "review"
)

// Label returns a concise Chinese label for the thread kind.
func (k ThreadKind) Label() string {
	switch k {
	case KindSubagent:
		return "子代理"
	case KindReview:
		return "自动审查"
	default:
		return "主对话"
	}
}

// IsInternal reports whether the thread is a helper thread spawned internally.
func (k ThreadKind) IsInternal() bool {
	return k == KindSubagent || k == KindReview
}

// Evidence is a sanitized summary of a single transport log record.
// It never stores raw log lines, auth headers, prompts, or response bodies.
type Evidence struct {
	Time     time.Time
	Level    string
	Kind     string // "ws_req", "ws_ok", "ws_fail", "ws_prewarm_fail", "http_req", "sse_resp"
	Summary  string
	TurnID   string
	Model    string
	Provider string
}

// ThreadReport summarizes transport evidence for one Codex thread.
type ThreadReport struct {
	ID            string
	Title         string
	Kind          ThreadKind
	AgentNickname string
	AgentPath     string
	AgentRole     string
	ReviewTag     string // "auto-review" or "guardian" when detected
	InStateDB     bool
	LogExpired    bool // updated before logs_2.sqlite retention window
	Model         string
	Provider      string
	CWD           string
	Archived      bool
	CreatedAt     time.Time
	UpdatedAt     time.Time
	FirstLogAt    time.Time
	LastLogAt     time.Time
	Protocol      Protocol
	WSTurns       int
	HTTPTurns     int
	WSEvents      int
	HTTPEvents    int
	WSConnectOK   int
	WSConnectFail int
	WSPrewarmFail int
	Evidence      []Evidence
}

// StatusLabel returns the full protocol or missing-log reason label.
func (t ThreadReport) StatusLabel() string {
	if t.Protocol == ProtoUnknown {
		if t.LogExpired {
			return "日志已过期"
		}
		return "无传输日志"
	}
	return t.Protocol.Label()
}

// ShortStatusLabel returns a compact badge label including expired-log status.
func (t ThreadReport) ShortStatusLabel() string {
	if t.Protocol == ProtoUnknown {
		if t.LogExpired {
			return "已过期"
		}
		return "无日志"
	}
	return t.Protocol.ShortLabel()
}

// DisplayTitle returns the best available human-readable name for the thread.
func (t ThreadReport) DisplayTitle() string {
	if t.Title != "" {
		return t.Title
	}
	short := t.ID
	if len(short) > 8 {
		short = short[:8]
	}
	switch t.Kind {
	case KindSubagent:
		if t.AgentNickname != "" && t.AgentPath != "" {
			return "子代理 · " + t.AgentNickname + " (" + t.AgentPath + ")"
		}
		if t.AgentNickname != "" {
			return "子代理 · " + t.AgentNickname
		}
		if t.AgentPath != "" {
			return "子代理 · " + t.AgentPath
		}
		if short != "" {
			return "子代理 · " + short
		}
		return "子代理"
	case KindReview:
		if t.ReviewTag == "guardian" {
			if short != "" {
				return "Guardian 审查 · " + short
			}
			return "Guardian 审查"
		}
		if short != "" {
			return "自动审查 · " + short
		}
		return "自动审查"
	}
	if short != "" {
		return "内部/未登记对话 · " + short
	}
	return "未登记对话"
}

// LastTime returns the most recent timestamp associated with this thread.
func (t ThreadReport) LastTime() time.Time {
	if t.LastLogAt.After(t.UpdatedAt) {
		return t.LastLogAt
	}
	return t.UpdatedAt
}

// Report contains the result of scanning one Codex data directory.
type Report struct {
	Dir                 string
	LogFile             string
	HasStateDB          bool
	ImmutableFallback   bool
	LogMinAt            time.Time
	LogMaxAt            time.Time
	ScannedAt           time.Time
	Duration            time.Duration
	TotalThreads        int
	InternalCount       int
	WSCount             int
	HTTPCount           int
	MixedCount          int
	FailedCount         int
	UnknownCount        int
	ExpiredCount        int
	NoProtoCount        int
	GlobalWSConnectOK   int
	GlobalWSConnectFail int
	GlobalWSPrewarmFail int
	Threads             []ThreadReport
}

// LogRow is a single row projected from Codex logs_2.sqlite (or logs_1.sqlite).
type LogRow struct {
	TS       int64
	Level    string
	Target   string
	ThreadID string
	Body     string
}

// ThreadMeta is metadata projected from Codex state_5.sqlite threads table.
type ThreadMeta struct {
	ID            string
	Name          string
	Title         string
	Preview       string
	Model         string
	Provider      string
	CWD           string
	Source        string
	ThreadSource  string
	AgentNickname string
	AgentPath     string
	AgentRole     string
	CreatedAt     int64
	UpdatedAt     int64
	Archived      bool
}

// DefaultDir returns ~/.codex if available.
func DefaultDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".codex")
}
