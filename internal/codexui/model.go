package codexui

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"dailytools/internal/codexws"
	"github.com/egoist/mygo/ui"
)

// Clipboard writes summary text or IDs to the system clipboard.
type Clipboard interface {
	WriteText(string)
}

// Scanner analyzes one Codex directory read-only.
type Scanner func(ctx context.Context, dir string) (codexws.Report, error)

// Picker asks the user to choose a Codex directory and invokes done with the chosen path (or "" if cancelled).
type Picker func(current string, done func(string))

// Updater runs a state mutation on the UI thread and schedules a frame.
type Updater func(func())

type filterKind string

const (
	filterDetected filterKind = "detected"
	filterWS       filterKind = "ws"
	filterHTTP     filterKind = "http"
	filterMixed    filterKind = "mixed"
	filterFailed   filterKind = "failed"
	filterUnknown  filterKind = "unknown"
)

type App struct {
	scanner      Scanner
	clip         Clipboard
	picker       Picker
	updater      Updater
	clock        func() time.Time
	dir          *ui.Signal[string]
	report       *ui.Signal[codexws.Report]
	hasReport    *ui.Signal[bool]
	initialized  bool
	scanning     *ui.Signal[bool]
	scanErr      *ui.Signal[string]
	scanSeq      int
	cancel       context.CancelFunc
	filter       *ui.Signal[filterKind]
	showInternal *ui.Signal[bool]
	query        *ui.Signal[string]
	selectedID   *ui.Signal[string]
	copiedKey    *ui.Signal[string]
	copyCancel   func()
}

// New constructs a Codex WebSocket protocol analyzer view model.
func New(dir string, scanner Scanner, clip Clipboard, clock func() time.Time) *App {
	if clock == nil {
		clock = time.Now
	}
	return &App{
		scanner:      scanner,
		clip:         clip,
		clock:        clock,
		dir:          ui.NewSignal(strings.TrimSpace(dir)),
		report:       ui.NewSignalFunc(codexws.Report{}, nil),
		hasReport:    ui.NewSignal(false),
		scanning:     ui.NewSignal(false),
		scanErr:      ui.NewSignal(""),
		filter:       ui.NewSignal(filterDetected),
		showInternal: ui.NewSignal(false),
		query:        ui.NewSignal(""),
		selectedID:   ui.NewSignal(""),
		copiedKey:    ui.NewSignal(""),
	}
}

// SetUpdater configures how asynchronous scan results publish back to the UI thread.
func (a *App) SetUpdater(fn Updater) { a.updater = fn }

// SetPicker configures the optional native directory picker callback.
func (a *App) SetPicker(fn Picker) { a.picker = fn }

// Leave cancels any in-flight scan and clears transient UI feedback.
func (a *App) Leave() {
	if a.cancel != nil {
		a.cancel()
		a.cancel = nil
	}
	a.scanSeq++
	a.scanning.Set(false)
	a.query.Set("")
	if a.copyCancel != nil {
		a.copyCancel()
		a.copyCancel = nil
	}
	a.copiedKey.Set("")
}

func (a *App) startScan() {
	if a.scanner == nil {
		a.scanErr.Set("当前环境未启用本地日志扫描")
		return
	}
	if a.cancel != nil {
		a.cancel()
		a.cancel = nil
	}
	dir := strings.TrimSpace(a.dir.Peek())
	if dir == "" {
		a.scanErr.Set("未找到默认 .codex 目录，请手动选择目录")
		a.scanning.Set(false)
		return
	}
	a.scanSeq++
	seq := a.scanSeq
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.scanning.Set(true)
	a.scanErr.Set("")

	apply := func(rep codexws.Report, err error) {
		if seq != a.scanSeq {
			return
		}
		a.cancel = nil
		a.scanning.Set(false)
		if err != nil {
			a.scanErr.Set(err.Error())
			return
		}
		a.report.Set(rep)
		a.hasReport.Set(true)
		a.scanErr.Set("")
		a.ensureSelection()
	}

	if a.updater == nil {
		rep, err := a.scanner(ctx, dir)
		apply(rep, err)
		return
	}

	updater := a.updater
	scanner := a.scanner
	go func() {
		rep, err := scanner(ctx, dir)
		if ctx.Err() != nil {
			return
		}
		updater(func() { apply(rep, err) })
	}()
}

func (a *App) chooseDir() {
	if a.picker == nil {
		return
	}
	updater := a.updater
	a.picker(a.dir.Peek(), func(next string) {
		next = strings.TrimSpace(next)
		if next == "" {
			return
		}
		apply := func() {
			a.dir.Set(next)
			a.selectedID.Set("")
			a.startScan()
		}
		if updater != nil {
			updater(apply)
		} else {
			apply()
		}
	})
}

func isInternalWith(rep codexws.Report, t codexws.ThreadReport) bool {
	if t.Kind.IsInternal() {
		return true
	}
	return rep.HasStateDB && !t.InStateDB
}

func (a *App) visiblePool(rep codexws.Report, showInternal bool) []codexws.ThreadReport {
	out := make([]codexws.ThreadReport, 0, len(rep.Threads))
	for _, t := range rep.Threads {
		if !showInternal && isInternalWith(rep, t) {
			continue
		}
		out = append(out, t)
	}
	return out
}

func (a *App) internalCount(rep codexws.Report) int {
	n := 0
	for _, t := range rep.Threads {
		if isInternalWith(rep, t) {
			n++
		}
	}
	return n
}

func (a *App) poolStats(rep codexws.Report, showInternal bool) (ws, http, mixed, failed, unknown, expired, noProto int) {
	for _, t := range a.visiblePool(rep, showInternal) {
		switch t.Protocol {
		case codexws.ProtoWS:
			ws++
		case codexws.ProtoHTTP:
			http++
		case codexws.ProtoMixed:
			mixed++
		case codexws.ProtoFailed:
			failed++
		default:
			unknown++
			if t.LogExpired {
				expired++
			} else {
				noProto++
			}
		}
	}
	return
}

func matchesFilter(f filterKind, t codexws.ThreadReport) bool {
	switch f {
	case filterWS:
		return t.Protocol == codexws.ProtoWS
	case filterHTTP:
		return t.Protocol == codexws.ProtoHTTP
	case filterMixed:
		return t.Protocol == codexws.ProtoMixed
	case filterFailed:
		return t.Protocol == codexws.ProtoFailed || t.WSConnectFail > 0 || t.WSPrewarmFail > 0
	case filterUnknown:
		return t.Protocol == codexws.ProtoUnknown
	default:
		return t.Protocol != codexws.ProtoUnknown
	}
}

func (a *App) filteredWith(rep codexws.Report, f filterKind, showInternal bool, query string) []codexws.ThreadReport {
	q := strings.ToLower(strings.TrimSpace(query))
	pool := a.visiblePool(rep, showInternal)
	out := make([]codexws.ThreadReport, 0, len(pool))
	for _, t := range pool {
		if !matchesFilter(f, t) {
			continue
		}
		if q != "" {
			hay := strings.ToLower(t.DisplayTitle() + " " + t.ID + " " + t.Model + " " + t.Provider + " " + t.CWD + " " + t.Kind.Label() + " " + t.StatusLabel())
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, t)
	}
	return out
}

func (a *App) ensureSelection() {
	if !a.hasReport.Peek() {
		a.selectedID.Set("")
		return
	}
	list := a.filteredWith(a.report.Peek(), a.filter.Peek(), a.showInternal.Peek(), a.query.Peek())
	if len(list) == 0 {
		a.selectedID.Set("")
		return
	}
	cur := a.selectedID.Peek()
	for _, t := range list {
		if t.ID == cur {
			return
		}
	}
	a.selectedID.Set(list[0].ID)
}

func (a *App) countFor(rep codexws.Report, showInternal bool, f filterKind) int {
	ws, http, mixed, failed, unknown, _, _ := a.poolStats(rep, showInternal)
	switch f {
	case filterWS:
		return ws
	case filterHTTP:
		return http
	case filterMixed:
		return mixed
	case filterFailed:
		n := 0
		for _, t := range a.visiblePool(rep, showInternal) {
			if t.Protocol == codexws.ProtoFailed || t.WSConnectFail > 0 || t.WSPrewarmFail > 0 {
				n++
			}
		}
		return n
	case filterUnknown:
		return unknown
	default:
		return ws + http + mixed + failed
	}
}

func threadRoleLabel(rep codexws.Report, t codexws.ThreadReport) string {
	switch t.Kind {
	case codexws.KindSubagent:
		return "子代理"
	case codexws.KindReview:
		if t.ReviewTag == "guardian" {
			return "Guardian"
		}
		return "自动审查"
	default:
		if rep.HasStateDB && !t.InStateDB {
			return "未登记"
		}
		return "主对话"
	}
}

func (a *App) summaryText(rep codexws.Report, t codexws.ThreadReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Codex 对话协议分析\n")
	fmt.Fprintf(&b, "对话: %s\n", t.DisplayTitle())
	fmt.Fprintf(&b, "类型: %s\n", threadRoleLabel(rep, t))
	fmt.Fprintf(&b, "ID: %s\n", t.ID)
	fmt.Fprintf(&b, "结论: %s\n", t.StatusLabel())
	if t.Model != "" || t.Provider != "" {
		fmt.Fprintf(&b, "模型/提供商: %s / %s\n", valueOrDash(t.Model), valueOrDash(t.Provider))
	}
	fmt.Fprintf(&b, "WS 轮次: %d | HTTP 轮次: %d | 握手成功(101): %d | 连接失败: %d | 预热失败: %d\n",
		t.WSTurns, t.HTTPTurns, t.WSConnectOK, t.WSConnectFail, t.WSPrewarmFail)
	if !t.LastLogAt.IsZero() {
		fmt.Fprintf(&b, "最近协议日志: %s\n", t.LastLogAt.Format("2006-01-02 15:04:05"))
	}
	return b.String()
}

func (a *App) copyText(c *ui.Context, key, text string) {
	if a.clip == nil || text == "" {
		return
	}
	a.clip.WriteText(text)
	a.copiedKey.Set(key)
	if a.copyCancel != nil {
		a.copyCancel()
	}
	a.copyCancel = c.After(1500*time.Millisecond, func() {
		a.copiedKey.Set("")
		a.copyCancel = nil
	})
}

func valueOrDash(v string) string {
	if strings.TrimSpace(v) == "" {
		return "—"
	}
	return v
}

func shortCWD(cwd string) string {
	cwd = strings.TrimSpace(cwd)
	if cwd == "" {
		return "—"
	}
	base := filepath.Base(cwd)
	if base == "." || base == string(filepath.Separator) || base == "" {
		return cwd
	}
	return base
}

func fmtTime(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.Format("01-02 15:04")
}

func fmtFullTime(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.Format("2006-01-02 15:04:05")
}
