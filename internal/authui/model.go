package authui

import (
	"slices"
	"strings"
	"time"

	"dailytools/internal/totp"
	"github.com/egoist/mygo/ui"
)

type Storage interface {
	Load() ([]totp.Account, error)
	Save([]totp.Account) error
}

type Clipboard interface {
	ReadText() string
	WriteText(string)
}

const (
	modeTemp = iota
	modeList
	modeDetail
)

const untaggedKey = "__untagged__"

// TagPresets lists built-in one-click type annotations in canonical casing.
var TagPresets = []string{"ChatGPT"}

// LinkedAccount exposes a read-only 2FA entry managed by another tool
// (such as ChatGPT accounts) without duplicating its secret in accounts.vault.
type LinkedAccount struct {
	ID      string
	Name    string
	Badge   string
	Account totp.Account
}

type App struct {
	store           Storage
	clip            Clipboard
	clock           func() time.Time
	accounts        *ui.Signal[[]totp.Account]
	page            *ui.Signal[int]
	selected        *ui.Signal[int]
	linkedID        *ui.Signal[string]
	linkedGet       func() []LinkedAccount
	linkedPeek      func() []LinkedAccount
	openLinkedOwner func(id string)
	query           *ui.Signal[string]
	filterTags      *ui.Signal[map[string]bool]
	open2FAKey      *ui.Signal[string]
	copiedInline    *ui.Signal[string]
	secret          *ui.Signal[string]
	candidate       *ui.Signal[string]
	reveal          *ui.Signal[bool]
	editing         *ui.Signal[bool]
	editTarget      *ui.Signal[int]
	deleting        *ui.Signal[bool]
	deleteTarget    *ui.Signal[int]
	name            *ui.Signal[string]
	tag             *ui.Signal[string]
	formError       *ui.Signal[string]
	problem         *ui.Signal[string]
	checked         *ui.Signal[time.Time]
	copied          *ui.Signal[bool]
	tick            *ui.Signal[time.Time]
	generation      *ui.Signal[int]
	copyCancel      func()
	inlineCancel    func()
}

// SetLinkedProvider registers read-only 2FA entries managed by another tool.
// get must be safe to call inside reactive scopes (reading signals with Get);
// peek must read the same snapshot without tracking (using Peek).
func (a *App) SetLinkedProvider(get, peek func() []LinkedAccount, openOwner func(id string)) {
	a.linkedGet = get
	a.linkedPeek = peek
	a.openLinkedOwner = openOwner
}

// UseLinked selects a linked 2FA account by ID for immediate use.
func (a *App) UseLinked(id string) bool {
	if id == "" {
		return false
	}
	found := false
	for _, it := range a.linkedItemsPeek() {
		if it.ID == id && it.Account.Valid() {
			found = true
			break
		}
	}
	if !found {
		return false
	}
	a.selectAccount(-1)
	a.linkedID.Set(id)
	a.page.Set(modeDetail)
	a.tick.Set(a.clock())
	return true
}

func (a *App) linkedItems() []LinkedAccount {
	if a.linkedGet == nil {
		return nil
	}
	return a.linkedGet()
}

func (a *App) linkedItemsPeek() []LinkedAccount {
	if a.linkedPeek != nil {
		return a.linkedPeek()
	}
	if a.linkedGet != nil {
		return a.linkedGet()
	}
	return nil
}

func (a *App) activeLinked() (LinkedAccount, bool) {
	id := a.linkedID.Get()
	if id == "" {
		return LinkedAccount{}, false
	}
	for _, it := range a.linkedItems() {
		if it.ID == id && it.Account.Valid() {
			return it, true
		}
	}
	return LinkedAccount{}, false
}

func (a *App) activeLinkedPeek() (LinkedAccount, bool) {
	id := a.linkedID.Peek()
	if id == "" {
		return LinkedAccount{}, false
	}
	for _, it := range a.linkedItemsPeek() {
		if it.ID == id && it.Account.Valid() {
			return it, true
		}
	}
	return LinkedAccount{}, false
}

func (a *App) hasSelection() bool {
	if a.selected.Get() >= 0 {
		return true
	}
	_, ok := a.activeLinked()
	return ok
}

// Leave drops transient state before the shell shows another page.
func (a *App) Leave() {
	a.selectAccount(-1)
	a.page.Set(modeTemp)
	a.query.Set("")
	a.filterTags.Set(map[string]bool{})
	a.open2FAKey.Set("")
	a.clearInlineCopy()
	a.deleteTarget.Set(-1)
	a.editTarget.Set(-1)
}

// Reload re-reads saved accounts from storage (used after migrating the data directory).
func (a *App) Reload() error {
	a.Leave()
	if a.store == nil {
		a.accounts.Set(nil)
		a.problem.Set("无法读取账户，已停用保存。可继续临时验证。")
		return nil
	}
	loaded, err := a.store.Load()
	if err != nil {
		a.accounts.Set(nil)
		a.problem.Set("无法读取账户，已停用保存。可继续临时验证。")
		return err
	}
	a.accounts.Set(loaded)
	a.problem.Set("")
	return nil
}

func New(store Storage, clip Clipboard, clock func() time.Time) *App {
	if clock == nil {
		clock = time.Now
	}
	var loaded []totp.Account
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
		problem = "无法读取账户，已停用保存。可继续临时验证。"
	}
	return &App{
		store:        store,
		clip:         clip,
		clock:        clock,
		accounts:     ui.NewSignalFunc(loaded, nil),
		page:         ui.NewSignal(modeTemp),
		selected:     ui.NewSignal(-1),
		linkedID:     ui.NewSignal(""),
		query:        ui.NewSignal(""),
		filterTags:   ui.NewSignalFunc(map[string]bool{}, nil),
		open2FAKey:   ui.NewSignal(""),
		copiedInline: ui.NewSignal(""),
		secret:       ui.NewSignal(""),
		candidate:    ui.NewSignal(""),
		reveal:       ui.NewSignal(false),
		editing:      ui.NewSignal(false),
		editTarget:   ui.NewSignal(-1),
		deleting:     ui.NewSignal(false),
		deleteTarget: ui.NewSignal(-1),
		name:         ui.NewSignal(""),
		tag:          ui.NewSignal(""),
		formError:    ui.NewSignal(""),
		problem:      ui.NewSignal(problem),
		checked:      ui.NewSignal(time.Time{}),
		copied:       ui.NewSignal(false),
		tick:         ui.NewSignal(clock()),
		generation:   ui.NewSignal(0),
	}
}

func (a *App) current() (totp.Account, error) {
	if it, ok := a.activeLinked(); ok {
		return it.Account, nil
	}
	if idx := a.selected.Get(); idx >= 0 {
		list := a.accounts.Get()
		if idx < len(list) {
			return list[idx], nil
		}
		return totp.Account{}, nil
	}
	raw := a.secret.Get()
	if strings.TrimSpace(raw) == "" {
		return totp.Account{}, nil
	}
	return totp.Parse(raw)
}

func (a *App) currentPeek() (totp.Account, error) {
	if it, ok := a.activeLinkedPeek(); ok {
		return it.Account, nil
	}
	if idx := a.selected.Peek(); idx >= 0 {
		list := a.accounts.Peek()
		if idx < len(list) {
			return list[idx], nil
		}
		return totp.Account{}, nil
	}
	raw := a.secret.Peek()
	if strings.TrimSpace(raw) == "" {
		return totp.Account{}, nil
	}
	return totp.Parse(raw)
}

func (a *App) resetCheck() {
	a.checked.Set(time.Time{})
	if a.copyCancel != nil {
		a.copyCancel()
		a.copyCancel = nil
	}
	a.copied.Set(false)
	a.candidate.Set("")
}

func (a *App) clearInlineCopy() {
	if a.inlineCancel != nil {
		a.inlineCancel()
		a.inlineCancel = nil
	}
	a.copiedInline.Set("")
}

func (a *App) toggleInline2FA(key string) {
	if a.open2FAKey.Peek() == key {
		a.open2FAKey.Set("")
		return
	}
	a.tick.Set(a.clock())
	a.open2FAKey.Set(key)
}

func (a *App) toggleFilterTag(tag string) {
	prev := a.filterTags.Peek()
	next := make(map[string]bool, len(prev)+1)
	for k, v := range prev {
		if v {
			next[k] = true
		}
	}
	if next[tag] {
		delete(next, tag)
	} else {
		next[tag] = true
	}
	a.filterTags.Set(next)
}

func (a *App) selectAccount(i int) {
	a.selected.Set(i)
	a.linkedID.Set("")
	a.secret.Set("")
	a.reveal.Set(false)
	a.editing.Set(false)
	a.editTarget.Set(-1)
	a.deleting.Set(false)
	a.deleteTarget.Set(-1)
	a.name.Set("")
	a.tag.Set("")
	a.formError.Set("")
	a.open2FAKey.Set("")
	a.generation.Update(func(v int) int { return v + 1 })
	a.resetCheck()
	if i >= 0 {
		a.page.Set(modeDetail)
		a.tick.Set(a.clock())
	} else {
		a.page.Set(modeTemp)
	}
}

func (a *App) openListPage() {
	a.selectAccount(-1)
	a.page.Set(modeList)
	a.query.Set("")
}

func (a *App) openEditDialog(idx int) {
	list := a.accounts.Peek()
	if idx < 0 || idx >= len(list) {
		return
	}
	a.editTarget.Set(idx)
	a.name.Set(list[idx].Name)
	a.tag.Set(totp.NormalizeTag(list[idx].Tag))
	a.formError.Set("")
	a.editing.Set(true)
}

func (a *App) openSaveDialog() {
	item, _ := a.currentPeek()
	a.editTarget.Set(-1)
	a.name.Set(item.Name)
	a.tag.Set(totp.NormalizeTag(item.Tag))
	a.formError.Set("")
	a.editing.Set(true)
}

func (a *App) persist(next []totp.Account, i int, nextPage int) bool {
	if a.store == nil || a.store.Save(next) != nil {
		a.formError.Set("保存失败，请检查磁盘空间或重启以重新加载账户。")
		return false
	}
	a.accounts.Set(next)
	a.query.Set("")
	a.selectAccount(i)
	if i < 0 {
		a.page.Set(nextPage)
	}
	return true
}

func (a *App) save() {
	editIdx := a.editTarget.Peek()
	cur := a.accounts.Peek()
	var item totp.Account
	if editIdx >= 0 && editIdx < len(cur) {
		item = cur[editIdx]
	} else {
		var err error
		item, err = a.currentPeek()
		if err != nil || !item.Valid() {
			a.formError.Set("请先输入有效密钥")
			return
		}
	}
	item.Name = strings.TrimSpace(a.name.Peek())
	if !totp.ValidName(item.Name) {
		a.formError.Set("请输入有效的账户名称（最多 80 个字符）")
		return
	}
	item.Tag = totp.NormalizeTag(a.tag.Peek())
	if !totp.ValidTag(item.Tag) {
		a.formError.Set("类型标注过长或包含无效字符（最多 40 个字符）")
		return
	}
	for i, old := range cur {
		if i != editIdx && strings.EqualFold(old.Name, item.Name) {
			a.formError.Set("该名称已存在，请换一个名称")
			return
		}
	}
	next := slices.Clone(cur)
	if editIdx < 0 {
		i := len(next)
		next = append(next, item)
		a.persist(next, i, modeDetail)
		return
	}
	next[editIdx] = item
	if a.page.Peek() == modeList {
		a.persist(next, -1, modeList)
	} else {
		a.persist(next, editIdx, modeDetail)
	}
}

func (a *App) remove() {
	i := a.deleteTarget.Peek()
	if i < 0 {
		i = a.selected.Peek()
	}
	if i < 0 {
		return
	}
	cur := a.accounts.Peek()
	if i >= len(cur) {
		return
	}
	nextPage := modeTemp
	if a.page.Peek() == modeList {
		nextPage = modeList
	}
	next := slices.Delete(slices.Clone(cur), i, i+1)
	if a.persist(next, -1, nextPage) {
		a.problem.Set("")
	} else {
		a.problem.Set(a.formError.Peek())
	}
}

func (a *App) lookupInlinePeek(key string) (totp.Account, bool) {
	if strings.HasPrefix(key, "saved:") {
		name := strings.TrimPrefix(key, "saved:")
		for _, it := range a.accounts.Peek() {
			if it.Name == name && it.Valid() {
				return it, true
			}
		}
		return totp.Account{}, false
	}
	if strings.HasPrefix(key, "linked:") {
		id := strings.TrimPrefix(key, "linked:")
		for _, it := range a.linkedItemsPeek() {
			if it.ID == id && it.Account.Valid() {
				return it.Account, true
			}
		}
	}
	return totp.Account{}, false
}

func matchesTagFilter(tag string, filters map[string]bool) bool {
	any := false
	for _, on := range filters {
		if on {
			any = true
			break
		}
	}
	if !any {
		return true
	}
	norm := totp.NormalizeTag(tag)
	if norm == "" {
		return filters[untaggedKey]
	}
	for f, on := range filters {
		if on && f != untaggedKey && strings.EqualFold(f, norm) {
			return true
		}
	}
	return false
}

func hasActiveTagFilter(filters map[string]bool) bool {
	for _, on := range filters {
		if on {
			return true
		}
	}
	return false
}
