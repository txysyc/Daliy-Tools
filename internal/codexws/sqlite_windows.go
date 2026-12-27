//go:build windows

package codexws

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const (
	sqliteOK           = 0
	sqliteRow          = 100
	sqliteDone         = 101
	sqliteNull         = 5
	sqliteOpenReadOnly = 0x00000001
	sqliteOpenURI      = 0x00000040
)

var (
	winSQLite         = syscall.NewLazyDLL("winsqlite3.dll")
	kernel32          = syscall.NewLazyDLL("kernel32.dll")
	procLstrlenA      = kernel32.NewProc("lstrlenA")
	procRtlMoveMemory = kernel32.NewProc("RtlMoveMemory")
	procOpenV2        = winSQLite.NewProc("sqlite3_open_v2")
	procCloseV2       = winSQLite.NewProc("sqlite3_close_v2")
	procBusyTimeout   = winSQLite.NewProc("sqlite3_busy_timeout")
	procPrepareV2     = winSQLite.NewProc("sqlite3_prepare_v2")
	procStep          = winSQLite.NewProc("sqlite3_step")
	procFinalize      = winSQLite.NewProc("sqlite3_finalize")
	procColumnType    = winSQLite.NewProc("sqlite3_column_type")
	procColumnInt64   = winSQLite.NewProc("sqlite3_column_int64")
	procColumnText    = winSQLite.NewProc("sqlite3_column_text")
	procColumnBytes   = winSQLite.NewProc("sqlite3_column_bytes")
	procErrMsg        = winSQLite.NewProc("sqlite3_errmsg")
	procErrCode       = winSQLite.NewProc("sqlite3_errcode")
	errNoCodexLogFile = errors.New("未找到 logs_2.sqlite 或 logs_1.sqlite")
)

type sqliteDB struct {
	handle uintptr
}

func cString(s string) []byte {
	b := make([]byte, len(s)+1)
	copy(b, s)
	return b
}

func readCStr(ptr uintptr) string {
	if ptr == 0 {
		return ""
	}
	n, _, _ := procLstrlenA.Call(ptr)
	if n == 0 {
		return ""
	}
	if n > 4096 {
		n = 4096
	}
	return readCStrN(ptr, int(n))
}

func fileURI(path string, immutable bool) string {
	abs := path
	if p, err := filepath.Abs(path); err == nil {
		abs = p
	}
	slash := filepath.ToSlash(abs)
	var b strings.Builder
	b.WriteString("file:///")
	for _, c := range []byte(strings.TrimPrefix(slash, "/")) {
		switch c {
		case '%':
			b.WriteString("%25")
		case '?':
			b.WriteString("%3F")
		case '#':
			b.WriteString("%23")
		case ' ':
			b.WriteString("%20")
		default:
			b.WriteByte(c)
		}
	}
	b.WriteString("?mode=ro")
	if immutable {
		b.WriteString("&immutable=1")
	}
	return b.String()
}

func openReadOnly(path string, immutable bool) (*sqliteDB, error) {
	if err := winSQLite.Load(); err != nil {
		return nil, fmt.Errorf("无法加载系统组件 winsqlite3.dll: %w", err)
	}
	uri := cString(fileURI(path, immutable))
	var db uintptr
	rc, _, _ := procOpenV2.Call(
		uintptr(unsafe.Pointer(&uri[0])),
		uintptr(unsafe.Pointer(&db)),
		uintptr(sqliteOpenReadOnly|sqliteOpenURI),
		0,
	)
	runtime.KeepAlive(uri)
	if rc != sqliteOK {
		msg := ""
		if db != 0 {
			if p, _, _ := procErrMsg.Call(db); p != 0 {
				msg = readCStr(p)
			}
			procCloseV2.Call(db)
		}
		if msg == "" {
			msg = fmt.Sprintf("SQLite 错误码 %d", rc)
		}
		return nil, errors.New(msg)
	}
	procBusyTimeout.Call(db, 1500)
	return &sqliteDB{handle: db}, nil
}

func (db *sqliteDB) close() {
	if db != nil && db.handle != 0 {
		procCloseV2.Call(db.handle)
		db.handle = 0
	}
}

func (db *sqliteDB) errString() string {
	p, _, _ := procErrMsg.Call(db.handle)
	msg := readCStr(p)
	if msg == "" {
		rc, _, _ := procErrCode.Call(db.handle)
		return fmt.Sprintf("SQLite 错误码 %d", rc)
	}
	return msg
}

func (db *sqliteDB) query(ctx context.Context, sqlText string, fn func(stmt uintptr)) error {
	q := cString(sqlText)
	var stmt uintptr
	rc, _, _ := procPrepareV2.Call(
		db.handle,
		uintptr(unsafe.Pointer(&q[0])),
		uintptr(len(q)-1),
		uintptr(unsafe.Pointer(&stmt)),
		0,
	)
	runtime.KeepAlive(q)
	if rc != sqliteOK {
		return errors.New(db.errString())
	}
	defer procFinalize.Call(stmt)

	for {
		if ctx != nil && ctx.Err() != nil {
			return ctx.Err()
		}
		stepRC, _, _ := procStep.Call(stmt)
		switch stepRC {
		case sqliteRow:
			fn(stmt)
		case sqliteDone:
			return nil
		default:
			return errors.New(db.errString())
		}
	}
}

func colInt64(stmt uintptr, idx int) int64 {
	t, _, _ := procColumnType.Call(stmt, uintptr(idx))
	if t == sqliteNull {
		return 0
	}
	v, _, _ := procColumnInt64.Call(stmt, uintptr(idx))
	return int64(v)
}

func colText(stmt uintptr, idx int) string {
	t, _, _ := procColumnType.Call(stmt, uintptr(idx))
	if t == sqliteNull {
		return ""
	}
	ptr, _, _ := procColumnText.Call(stmt, uintptr(idx))
	if ptr == 0 {
		return ""
	}
	n, _, _ := procColumnBytes.Call(stmt, uintptr(idx))
	if n == 0 {
		return ""
	}
	return readCStrN(ptr, int(n))
}

func readCStrN(ptr uintptr, n int) string {
	if ptr == 0 || n <= 0 {
		return ""
	}
	out := make([]byte, n)
	procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&out[0])), ptr, uintptr(n))
	runtime.KeepAlive(out)
	return string(out)
}

func openWithFallback(path string, probeSQL string, ctx context.Context) (*sqliteDB, bool, error) {
	db, err := openReadOnly(path, false)
	if err == nil {
		if err2 := db.query(ctx, probeSQL, func(uintptr) {}); err2 == nil {
			return db, false, nil
		}
		db.close()
	}
	// Fallback to immutable=1 when the directory is read-only or WAL/SHM cannot be created.
	db, err = openReadOnly(path, true)
	if err != nil {
		return nil, true, err
	}
	if err2 := db.query(ctx, probeSQL, func(uintptr) {}); err2 != nil {
		db.close()
		return nil, true, err2
	}
	return db, true, nil
}

// ScanDir reads Codex logs_2.sqlite (or logs_1.sqlite) and optional state_5.sqlite
// strictly read-only, classifying WebSocket vs HTTP/SSE usage per conversation.
func ScanDir(ctx context.Context, dir string) (Report, error) {
	start := time.Now()
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return Report{}, errors.New("未指定 Codex 数据目录")
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return Report{}, errors.New("目录不存在或无法访问：" + dir)
	}

	logName := ""
	for _, candidate := range []string{"logs_2.sqlite", "logs_1.sqlite"} {
		if st, err := os.Stat(filepath.Join(dir, candidate)); err == nil && !st.IsDir() {
			logName = candidate
			break
		}
	}
	if logName == "" {
		return Report{}, fmt.Errorf("%w（目录：%s）", errNoCodexLogFile, dir)
	}

	logPath := filepath.Join(dir, logName)
	logDB, immutableLogs, err := openWithFallback(logPath, "SELECT 1 FROM logs LIMIT 1", ctx)
	if err != nil {
		return Report{}, fmt.Errorf("无法读取 %s: %w", logName, err)
	}
	defer logDB.close()

	analyzer := NewAnalyzer()

	var logMinTS, logMaxTS int64
	_ = logDB.query(ctx, "SELECT ts FROM logs ORDER BY id ASC LIMIT 1", func(stmt uintptr) {
		logMinTS = colInt64(stmt, 0)
	})
	_ = logDB.query(ctx, "SELECT ts FROM logs ORDER BY id DESC LIMIT 1", func(stmt uintptr) {
		logMaxTS = colInt64(stmt, 0)
	})

	const logSQL = `
		SELECT ts, level, target, COALESCE(thread_id, ''), COALESCE(feedback_log_body, '')
		FROM logs
		WHERE target != 'codex_app_server_transport::transport::remote_control::websocket'
		  AND (
			target = 'codex_api::endpoint::responses_websocket'
			OR target = 'codex_core::session::startup_prewarm'
			OR feedback_log_body LIKE '%transport="responses_websocket"%'
			OR feedback_log_body LIKE '%transport="responses_http"%'
			OR feedback_log_body LIKE '%model_client.stream_responses_websocket%'
			OR feedback_log_body LIKE '%model_client.stream_responses_api%'
			OR feedback_log_body LIKE '%model_client.websocket_connection%'
			OR feedback_log_body LIKE '%responses.stream_request%'
			OR (target = 'codex_http_client::client' AND lower(feedback_log_body) LIKE '%text/event-stream%')
		  )
		ORDER BY id ASC`

	err = logDB.query(ctx, logSQL, func(stmt uintptr) {
		analyzer.AddLog(LogRow{
			TS:       colInt64(stmt, 0),
			Level:    colText(stmt, 1),
			Target:   colText(stmt, 2),
			ThreadID: colText(stmt, 3),
			Body:     colText(stmt, 4),
		})
	})
	if err != nil {
		return Report{}, fmt.Errorf("扫描 %s 失败: %w", logName, err)
	}

	hasState := false
	immutableState := false
	statePath := filepath.Join(dir, "state_5.sqlite")
	if st, err := os.Stat(statePath); err == nil && !st.IsDir() {
		if stateDB, imm, err := openWithFallback(statePath, "SELECT 1 FROM threads LIMIT 1", ctx); err == nil {
			defer stateDB.close()
			hasState = true
			immutableState = imm
			const metaSQL = `
				SELECT id, COALESCE(name, ''), COALESCE(title, ''), COALESCE(preview, ''),
				       COALESCE(model, ''), COALESCE(model_provider, ''), COALESCE(cwd, ''),
				       COALESCE(source, ''), COALESCE(thread_source, ''),
				       COALESCE(agent_nickname, ''), COALESCE(agent_path, ''), COALESCE(agent_role, ''),
				       COALESCE(created_at, 0), COALESCE(updated_at, 0), COALESCE(archived, 0)
				FROM threads`
			if err := stateDB.query(ctx, metaSQL, func(stmt uintptr) {
				analyzer.AddMeta(ThreadMeta{
					ID:            colText(stmt, 0),
					Name:          colText(stmt, 1),
					Title:         colText(stmt, 2),
					Preview:       colText(stmt, 3),
					Model:         colText(stmt, 4),
					Provider:      colText(stmt, 5),
					CWD:           colText(stmt, 6),
					Source:        colText(stmt, 7),
					ThreadSource:  colText(stmt, 8),
					AgentNickname: colText(stmt, 9),
					AgentPath:     colText(stmt, 10),
					AgentRole:     colText(stmt, 11),
					CreatedAt:     colInt64(stmt, 12),
					UpdatedAt:     colInt64(stmt, 13),
					Archived:      colInt64(stmt, 14) != 0,
				})
			}); err != nil {
				// Fallback for older state_5.sqlite schemas without subagent/thread_source columns.
				const legacyMetaSQL = `
					SELECT id, COALESCE(name, ''), COALESCE(title, ''), COALESCE(preview, ''),
					       COALESCE(model, ''), COALESCE(model_provider, ''), COALESCE(cwd, ''),
					       COALESCE(created_at, 0), COALESCE(updated_at, 0), COALESCE(archived, 0)
					FROM threads`
				_ = stateDB.query(ctx, legacyMetaSQL, func(stmt uintptr) {
					analyzer.AddMeta(ThreadMeta{
						ID:        colText(stmt, 0),
						Name:      colText(stmt, 1),
						Title:     colText(stmt, 2),
						Preview:   colText(stmt, 3),
						Model:     colText(stmt, 4),
						Provider:  colText(stmt, 5),
						CWD:       colText(stmt, 6),
						CreatedAt: colInt64(stmt, 7),
						UpdatedAt: colInt64(stmt, 8),
						Archived:  colInt64(stmt, 9) != 0,
					})
				})
			}
		}
	}

	var logMinAt, logMaxAt time.Time
	if logMinTS > 0 {
		logMinAt = time.Unix(logMinTS, 0)
	}
	if logMaxTS > 0 {
		logMaxAt = time.Unix(logMaxTS, 0)
	}

	rep := analyzer.Finalize(Report{
		Dir:               dir,
		LogFile:           logName,
		HasStateDB:        hasState,
		ImmutableFallback: immutableLogs || immutableState,
		LogMinAt:          logMinAt,
		LogMaxAt:          logMaxAt,
		ScannedAt:         time.Now(),
		Duration:          time.Since(start),
	})
	return rep, nil
}
