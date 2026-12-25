package authui

import (
	"slices"
	"strings"
	"time"

	"dailytools/internal/totp"
)

type Storage interface {
	Load() ([]totp.Account, error)
	Save([]totp.Account) error
}
type Clipboard interface {
	ReadText() string
	WriteText(string)
}

type App struct {
	store                              Storage
	clip                               Clipboard
	clock                              func() time.Time
	accounts                           []totp.Account
	selected                           int
	query, secret, candidate           string
	reveal, editing, deleting, picking bool
	name, formError, problem           string
	checked, copiedUntil               time.Time
	generation                         int
}

// Leave drops transient state before the shell shows another page.
func (a *App) Leave() {
	a.selectAccount(-1)
	a.query = ""
	a.picking = false
}

func New(store Storage, clip Clipboard, clock func() time.Time) *App {
	a := &App{store: store, clip: clip, clock: clock, selected: -1}
	if store != nil {
		var err error
		a.accounts, err = store.Load()
		if err != nil {
			a.store = nil
			a.accounts = nil
		}
	}
	if a.store == nil {
		a.problem = "无法读取账户，已停用保存。可继续临时验证。"
	}
	return a
}

func (a *App) current() (totp.Account, error) {
	if a.selected >= 0 {
		return a.accounts[a.selected], nil
	}
	if strings.TrimSpace(a.secret) == "" {
		return totp.Account{}, nil
	}
	return totp.Parse(a.secret)
}

func (a *App) resetCheck() {
	a.checked = time.Time{}
	a.copiedUntil = time.Time{}
	a.candidate = ""
}

func (a *App) selectAccount(i int) {
	a.selected = i
	a.secret = ""
	a.reveal = false
	a.editing = false
	a.deleting = false
	a.name = ""
	a.formError = ""
	a.generation++
	a.resetCheck()
}

func (a *App) persist(next []totp.Account, i int) bool {
	if a.store == nil || a.store.Save(next) != nil {
		a.formError = "保存失败，请检查磁盘空间或重启以重新加载账户。"
		return false
	}
	a.accounts = next
	a.query = ""
	a.selectAccount(i)
	return true
}

func (a *App) save() {
	item, err := a.current()
	if err != nil || !item.Valid() {
		a.formError = "请先输入有效密钥"
		return
	}
	item.Name = strings.TrimSpace(a.name)
	if !totp.ValidName(item.Name) {
		a.formError = "请输入有效的账户名称（最多 80 个字符）"
		return
	}
	for i, old := range a.accounts {
		if i != a.selected && strings.EqualFold(old.Name, item.Name) {
			a.formError = "该名称已存在，请换一个名称"
			return
		}
	}
	next := slices.Clone(a.accounts)
	i := a.selected
	if i < 0 {
		i = len(next)
		next = append(next, item)
	} else {
		next[i] = item
	}
	a.persist(next, i)
}

func (a *App) remove() {
	i := a.selected
	if i < 0 {
		return
	}
	next := slices.Delete(slices.Clone(a.accounts), i, i+1)
	if a.persist(next, -1) {
		a.problem = ""
	} else {
		a.problem = a.formError
	}
}
