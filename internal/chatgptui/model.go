// Package chatgptui renders the local ChatGPT account storage page with group
// filtering (Business, plus, pro100, pro200, pro500) and direct 2FA integration.
package chatgptui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"dailytools/internal/authui"
	"dailytools/internal/chatgpt"
	"github.com/egoist/mygo/ui"
)

// ToolID is the stable shell navigation identifier for this page.
const ToolID = "chatgpt-accounts"

const maxImportFileBytes = 5 << 20 // 5 MB safety limit for batch text import

type Storage interface {
	Load() ([]chatgpt.Account, error)
	Save([]chatgpt.Account) error
}

type Clipboard interface {
	ReadText() string
	WriteText(string)
}

type App struct {
	store    Storage
	clip     Clipboard
	clock    func() time.Time
	updater  func(func())
	openFile func(title string, extensions []string, done func(string))
	openURL  func(rawURL string)

	accounts     *ui.Signal[[]chatgpt.Account]
	query        *ui.Signal[string]
	filterGroups *ui.Signal[map[string]bool]
	groupedView  *ui.Signal[bool]
	focusID      *ui.Signal[string]

	revealedPwd *ui.Signal[map[string]bool]
	revealedSec *ui.Signal[map[string]bool]
	copiedTag   *ui.Signal[string]
	notice      *ui.Signal[string]
	problem     *ui.Signal[string]
	tick        *ui.Signal[time.Time]

	// On-demand embedded 2FA state: nothing ticks or computes HMAC until expanded.
	open2FAID     *ui.Signal[string]
	verifyOpen    *ui.Signal[bool]
	verifyInput   *ui.Signal[string]
	verifyChecked *ui.Signal[time.Time]
	verifyGen     *ui.Signal[int]

	// Single-account add/edit dialog state.
	editing    *ui.Signal[bool]
	editID     *ui.Signal[string]
	quickLine  *ui.Signal[string]
	quickErr   *ui.Signal[string]
	username   *ui.Signal[string]
	password   *ui.Signal[string]
	secret     *ui.Signal[string]
	mailURL    *ui.Signal[string]
	note       *ui.Signal[string]
	formGroups *ui.Signal[map[string]bool]
	showFormPw *ui.Signal[bool]
	showForm2F *ui.Signal[bool]
	formError  *ui.Signal[string]
	formGen    *ui.Signal[int]

	// Batch import dialog state.
	importing       *ui.Signal[bool]
	importRaw       *ui.Signal[string]
	importFileLabel *ui.Signal[string]
	importLoading   *ui.Signal[bool]
	importGroups    *ui.Signal[map[string]bool]
	importError     *ui.Signal[string]
	importGen       *ui.Signal[int]

	// Delete confirmation dialog state.
	deleting *ui.Signal[bool]
	deleteID *ui.Signal[string]

	copyCancel   func()
	noticeCancel func()
}

// New builds a ChatGPT account manager controller.
// Passing a nil store disables persistence while keeping the page viewable.
func New(store Storage, clip Clipboard, clock func() time.Time) *App {
	if clock == nil {
		clock = time.Now
	}
	var loaded []chatgpt.Account
	problem := ""
	if store != nil {
		var err error
		loaded, err = store.Load()
		if err != nil {
			store = nil
			loaded = nil
		}
	}
	if store == nil {
		problem = "无法读取 ChatGPT 账户库，已停用保存。"
	}
	return &App{
		store:        store,
		clip:         clip,
		clock:        clock,
		accounts:     ui.NewSignalFunc(loaded, nil),
		query:        ui.NewSignal(""),
		filterGroups: ui.NewSignalFunc(map[string]bool{}, nil),
		groupedView:  ui.NewSignal(true),
		focusID:      ui.NewSignal(""),
		revealedPwd:  ui.NewSignalFunc(map[string]bool{}, nil),
		revealedSec:  ui.NewSignalFunc(map[string]bool{}, nil),
		copiedTag:    ui.NewSignal(""),
		notice:       ui.NewSignal(""),
		problem:       ui.NewSignal(problem),
		tick:          ui.NewSignal(clock()),
		open2FAID:     ui.NewSignal(""),
		verifyOpen:    ui.NewSignal(false),
		verifyInput:   ui.NewSignal(""),
		verifyChecked: ui.NewSignal(time.Time{}),
		verifyGen:     ui.NewSignal(0),

		editing:    ui.NewSignal(false),
		editID:     ui.NewSignal(""),
		quickLine:  ui.NewSignal(""),
		quickErr:   ui.NewSignal(""),
		username:   ui.NewSignal(""),
		password:   ui.NewSignal(""),
		secret:     ui.NewSignal(""),
		mailURL:    ui.NewSignal(""),
		note:       ui.NewSignal(""),
		formGroups: ui.NewSignalFunc(map[string]bool{}, nil),
		showFormPw: ui.NewSignal(false),
		showForm2F: ui.NewSignal(false),
		formError:  ui.NewSignal(""),
		formGen:    ui.NewSignal(0),

		importing:       ui.NewSignal(false),
		importRaw:       ui.NewSignal(""),
		importFileLabel: ui.NewSignal(""),
		importLoading:   ui.NewSignal(false),
		importGroups:    ui.NewSignalFunc(map[string]bool{}, nil),
		importError:     ui.NewSignal(""),
		importGen:       ui.NewSignal(0),

		deleting: ui.NewSignal(false),
		deleteID: ui.NewSignal(""),
	}
}

// SetUpdater registers the UI-thread dispatcher used by async file loading.
func (a *App) SetUpdater(fn func(func())) {
	a.updater = fn
}

// SetOpenFile registers the native file picker callback for batch import.
func (a *App) SetOpenFile(fn func(title string, extensions []string, done func(string))) {
	a.openFile = fn
}

// SetOpenURL registers the callback invoked when the user explicitly clicks a
// stored http(s) email link. The app never fetches or probes the link itself.
func (a *App) SetOpenURL(fn func(rawURL string)) {
	a.openURL = fn
}

func (a *App) post(fn func()) {
	if a.updater != nil {
		a.updater(fn)
		return
	}
	fn()
}

// LinkedAccounts returns all stored ChatGPT accounts that carry a valid TOTP
// secret, tracking the accounts signal for reactive callers such as authui.
func (a *App) LinkedAccounts() []authui.LinkedAccount {
	return toLinked(a.accounts.Get())
}

// LinkedAccountsPeek returns the same linked list without reactive tracking.
func (a *App) LinkedAccountsPeek() []authui.LinkedAccount {
	return toLinked(a.accounts.Peek())
}

func toLinked(list []chatgpt.Account) []authui.LinkedAccount {
	var out []authui.LinkedAccount
	for _, acc := range list {
		totpAcc, ok := acc.ParseTOTP()
		if !ok {
			continue
		}
		totpAcc.Tag = "ChatGPT"
		out = append(out, authui.LinkedAccount{
			ID:      acc.ID,
			Name:    strings.TrimSpace(acc.Username),
			Badge:   "ChatGPT",
			Account: totpAcc,
		})
	}
	return out
}

// FocusAccount reveals and highlights the given account after jumping back from 2FA.
func (a *App) FocusAccount(id string) {
	a.query.Set("")
	a.filterGroups.Set(map[string]bool{})
	a.focusID.Set(id)
}

// Reload re-reads saved accounts from storage (used after migrating data directory).
func (a *App) Reload() error {
	a.Leave()
	if a.store == nil {
		a.accounts.Set(nil)
		a.problem.Set("无法读取 ChatGPT 账户库，已停用保存。")
		return nil
	}
	loaded, err := a.store.Load()
	if err != nil {
		a.accounts.Set(nil)
		a.problem.Set("无法读取 ChatGPT 账户库，已停用保存。")
		return err
	}
	a.accounts.Set(loaded)
	a.problem.Set("")
	return nil
}

// Leave drops transient state (revealed secrets, form drafts, timers, and filters).
func (a *App) Leave() {
	if a.copyCancel != nil {
		a.copyCancel()
		a.copyCancel = nil
	}
	if a.noticeCancel != nil {
		a.noticeCancel()
		a.noticeCancel = nil
	}
	a.copiedTag.Set("")
	a.notice.Set("")
	a.query.Set("")
	a.focusID.Set("")
	a.revealedPwd.Set(map[string]bool{})
	a.revealedSec.Set(map[string]bool{})
	a.close2FA()
	a.closeEditor()
	a.closeImporter()
	a.deleting.Set(false)
	a.deleteID.Set("")
}

func (a *App) toggle2FA(id string) {
	if a.open2FAID.Peek() == id {
		a.close2FA()
		return
	}
	a.tick.Set(a.clock())
	a.open2FAID.Set(id)
	a.verifyOpen.Set(false)
	a.verifyInput.Set("")
	a.verifyChecked.Set(time.Time{})
	a.verifyGen.Update(func(v int) int { return v + 1 })
}

func (a *App) close2FA() {
	a.open2FAID.Set("")
	a.verifyOpen.Set(false)
	a.verifyInput.Set("")
	a.verifyChecked.Set(time.Time{})
	a.verifyGen.Update(func(v int) int { return v + 1 })
}

func (a *App) toggleVerifier() {
	if a.verifyOpen.Peek() {
		a.verifyOpen.Set(false)
		a.verifyInput.Set("")
		a.verifyChecked.Set(time.Time{})
		a.verifyGen.Update(func(v int) int { return v + 1 })
		return
	}
	a.verifyOpen.Set(true)
	a.verifyInput.Set("")
	a.verifyChecked.Set(time.Time{})
	a.verifyGen.Update(func(v int) int { return v + 1 })
}

func (a *App) closeEditor() {
	a.editing.Set(false)
	a.editID.Set("")
	a.quickLine.Set("")
	a.quickErr.Set("")
	a.username.Set("")
	a.password.Set("")
	a.secret.Set("")
	a.mailURL.Set("")
	a.note.Set("")
	a.formGroups.Set(map[string]bool{})
	a.showFormPw.Set(false)
	a.showForm2F.Set(false)
	a.formError.Set("")
	a.formGen.Update(func(v int) int { return v + 1 })
}

func (a *App) closeImporter() {
	a.importing.Set(false)
	a.importRaw.Set("")
	a.importFileLabel.Set("")
	a.importLoading.Set(false)
	a.importGroups.Set(map[string]bool{})
	a.importError.Set("")
	a.importGen.Update(func(v int) int { return v + 1 })
}

func (a *App) openAdd() {
	a.closeEditor()
	// Pre-check currently active filter group(s) as a helpful default.
	defaults := map[string]bool{}
	for g, on := range a.filterGroups.Peek() {
		if on && g != chatgpt.UngroupedKey {
			defaults[g] = true
		}
	}
	a.formGroups.Set(defaults)
	a.editing.Set(true)
}

func (a *App) openEdit(id string) {
	list := a.accounts.Peek()
	idx := findByID(list, id)
	if idx < 0 {
		return
	}
	it := list[idx]
	a.closeEditor()
	a.editID.Set(it.ID)
	a.username.Set(it.Username)
	a.password.Set(it.Password)
	a.secret.Set(it.Secret)
	a.mailURL.Set(it.MailURL)
	a.note.Set(it.Note)
	groups := map[string]bool{}
	for _, g := range chatgpt.NormalizeGroups(it.Groups) {
		groups[g] = true
	}
	a.formGroups.Set(groups)
	a.editing.Set(true)
}

func (a *App) openImport() {
	a.closeImporter()
	defaults := map[string]bool{}
	for g, on := range a.filterGroups.Peek() {
		if on && g != chatgpt.UngroupedKey {
			defaults[g] = true
		}
	}
	a.importGroups.Set(defaults)
	a.importing.Set(true)
}

func (a *App) applyQuickLine() {
	raw := a.quickLine.Peek()
	acc, err := chatgpt.ParseLine(raw)
	if err != nil {
		a.quickErr.Set(err.Error())
		return
	}
	a.quickErr.Set("")
	a.username.Set(acc.Username)
	a.password.Set(acc.Password)
	a.secret.Set(acc.Secret)
	a.mailURL.Set(acc.MailURL)
	a.quickLine.Set("")
	a.formError.Set("")
	a.formGen.Update(func(v int) int { return v + 1 })
}

func (a *App) chooseImportFile() {
	if a.openFile == nil || a.importLoading.Peek() {
		return
	}
	a.openFile("选择账号导入文件", []string{"txt", "csv", "log", "md"}, func(path string) {
		path = strings.TrimSpace(path)
		if path == "" {
			return
		}
		a.post(func() {
			a.importLoading.Set(true)
			a.importError.Set("")
		})
		go func() {
			st, err := os.Stat(path)
			if err != nil {
				a.post(func() {
					a.importLoading.Set(false)
					a.importError.Set("无法读取所选文件")
				})
				return
			}
			if st.IsDir() {
				a.post(func() {
					a.importLoading.Set(false)
					a.importError.Set("请选择文本文件而不是目录")
				})
				return
			}
			if st.Size() > maxImportFileBytes {
				a.post(func() {
					a.importLoading.Set(false)
					a.importError.Set("文件超过 5 MB 上限，请拆分后导入")
				})
				return
			}
			b, err := os.ReadFile(path)
			if err != nil {
				a.post(func() {
					a.importLoading.Set(false)
					a.importError.Set("读取文件失败，请确认文件可读")
				})
				return
			}
			if !utf8.Valid(b) {
				a.post(func() {
					a.importLoading.Set(false)
					a.importError.Set("文件不是有效的 UTF-8 文本，请转换编码后重试")
				})
				return
			}
			content := strings.TrimPrefix(string(b), "\ufeff")
			label := fmt.Sprintf("%s（%.1f KB）", filepath.Base(path), float64(len(b))/1024)
			a.post(func() {
				a.importLoading.Set(false)
				a.importError.Set("")
				a.importFileLabel.Set(label)
				a.importRaw.Set(content)
				a.importGen.Update(func(v int) int { return v + 1 })
			})
		}()
	})
}

func (a *App) toggleMapKey(sig *ui.Signal[map[string]bool], key string) {
	prev := sig.Peek()
	next := make(map[string]bool, len(prev)+1)
	for k, v := range prev {
		if v {
			next[k] = true
		}
	}
	if next[key] {
		delete(next, key)
	} else {
		next[key] = true
	}
	sig.Set(next)
}

func selectedGroupsFromMap(m map[string]bool) []string {
	var list []string
	for _, g := range chatgpt.Groups {
		if m[g] {
			list = append(list, g)
		}
	}
	return list
}

func findByID(list []chatgpt.Account, id string) int {
	for i := range list {
		if list[i].ID == id {
			return i
		}
	}
	return -1
}

func (a *App) persist(next []chatgpt.Account, errSig *ui.Signal[string]) bool {
	if a.store == nil {
		errSig.Set("账户库不可用，无法保存。")
		return false
	}
	if err := a.store.Save(next); err != nil {
		errSig.Set("保存失败，请检查磁盘空间或重启以重新加载账户库。")
		return false
	}
	a.accounts.Set(next)
	a.problem.Set("")
	return true
}

func (a *App) saveEditor() {
	// If user typed a quick-parse line and didn't click "解析填入", parse it automatically when username is empty.
	if strings.TrimSpace(a.username.Peek()) == "" && strings.TrimSpace(a.quickLine.Peek()) != "" {
		acc, err := chatgpt.ParseLine(a.quickLine.Peek())
		if err != nil {
			a.quickErr.Set(err.Error())
			a.formError.Set("请检查快速粘贴格式或手动填写账号")
			return
		}
		a.username.Set(acc.Username)
		a.password.Set(acc.Password)
		a.secret.Set(acc.Secret)
		a.mailURL.Set(acc.MailURL)
		a.quickErr.Set("")
		a.quickLine.Set("")
	}

	user := strings.TrimSpace(a.username.Peek())
	if user == "" {
		a.formError.Set("账号不能为空")
		return
	}
	groups := selectedGroupsFromMap(a.formGroups.Peek())
	editID := a.editID.Peek()
	cur := a.accounts.Peek()
	next := slices.Clone(cur)
	item := chatgpt.Account{
		ID:       editID,
		Username: user,
		Password: a.password.Peek(),
		Secret:   strings.TrimSpace(a.secret.Peek()),
		MailURL:  strings.TrimSpace(a.mailURL.Peek()),
		Groups:   groups,
		Note:     strings.TrimSpace(a.note.Peek()),
	}
	if editID == "" {
		item.ID = chatgpt.NewID()
		next = append(next, item)
	} else {
		idx := findByID(next, editID)
		if idx < 0 {
			item.ID = chatgpt.NewID()
			next = append(next, item)
		} else {
			next[idx] = item
		}
	}
	if !a.persist(next, a.formError) {
		return
	}
	a.closeEditor()
	if editID == "" {
		a.focusID.Set(item.ID)
		a.showNotice("已保存账号：" + item.Username)
	} else {
		a.focusID.Set(item.ID)
		a.showNotice("已更新账号：" + item.Username)
	}
}

func (a *App) commitImport() {
	raw := a.importRaw.Peek()
	groups := selectedGroupsFromMap(a.importGroups.Peek())
	parsed, _ := chatgpt.ParseBatch(raw, groups)
	if len(parsed) == 0 {
		a.importError.Set("未识别到可导入的账号，请检查格式：账号-密码-2FABase32字符串")
		return
	}
	next := append(slices.Clone(a.accounts.Peek()), parsed...)
	if !a.persist(next, a.importError) {
		return
	}
	a.closeImporter()
	a.showNotice(fmt.Sprintf("已导入 %d 个账号", len(parsed)))
}

func (a *App) confirmDelete() {
	id := a.deleteID.Peek()
	a.deleting.Set(false)
	a.deleteID.Set("")
	if id == "" {
		return
	}
	cur := a.accounts.Peek()
	idx := findByID(cur, id)
	if idx < 0 {
		return
	}
	removed := cur[idx].Username
	next := slices.Delete(slices.Clone(cur), idx, idx+1)
	if !a.persist(next, a.problem) {
		return
	}
	if a.focusID.Peek() == id {
		a.focusID.Set("")
	}
	if a.open2FAID.Peek() == id {
		a.close2FA()
	}
	a.showNotice("已删除账号：" + removed)
}

func (a *App) showNotice(msg string) {
	a.notice.Set(msg)
	if a.noticeCancel != nil {
		a.noticeCancel()
		a.noticeCancel = nil
	}
}

func (a *App) scheduleNoticeClear(c *ui.Context, msg string) {
	a.notice.Set(msg)
	if a.noticeCancel != nil {
		a.noticeCancel()
	}
	a.noticeCancel = c.After(2000*time.Millisecond, func() {
		a.notice.Set("")
		a.noticeCancel = nil
	})
}

func (a *App) copyValue(c *ui.Context, tag, value, label string) {
	if a.clip == nil || value == "" {
		return
	}
	a.clip.WriteText(value)
	a.copiedTag.Set(tag)
	if a.copyCancel != nil {
		a.copyCancel()
	}
	a.copyCancel = c.After(1500*time.Millisecond, func() {
		a.copiedTag.Set("")
		a.copyCancel = nil
	})
	a.scheduleNoticeClear(c, "已复制"+label)
}

func (a *App) filteredAccounts(list []chatgpt.Account, query string, filters map[string]bool) []chatgpt.Account {
	q := strings.ToLower(strings.TrimSpace(query))
	var out []chatgpt.Account
	for _, it := range list {
		if !it.MatchesGroups(filters) {
			continue
		}
		if q != "" {
			hay := strings.ToLower(it.Username + " " + it.Note + " " + it.MailURL + " " + strings.Join(it.Groups, " "))
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, it)
	}
	return out
}

func (a *App) groupCounts(list []chatgpt.Account) map[string]int {
	counts := make(map[string]int, len(chatgpt.Groups)+1)
	for _, it := range list {
		norm := chatgpt.NormalizeGroups(it.Groups)
		if len(norm) == 0 {
			counts[chatgpt.UngroupedKey]++
			continue
		}
		for _, g := range norm {
			counts[g]++
		}
	}
	return counts
}

func hasActiveFilter(filters map[string]bool) bool {
	for _, on := range filters {
		if on {
			return true
		}
	}
	return false
}
