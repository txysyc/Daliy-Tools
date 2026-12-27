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

type App struct {
	store      Storage
	clip       Clipboard
	clock      func() time.Time
	accounts   *ui.Signal[[]totp.Account]
	selected   *ui.Signal[int]
	query      *ui.Signal[string]
	secret     *ui.Signal[string]
	candidate  *ui.Signal[string]
	reveal     *ui.Signal[bool]
	editing    *ui.Signal[bool]
	deleting   *ui.Signal[bool]
	picking    *ui.Signal[bool]
	name       *ui.Signal[string]
	formError  *ui.Signal[string]
	problem    *ui.Signal[string]
	checked    *ui.Signal[time.Time]
	copied     *ui.Signal[bool]
	tick       *ui.Signal[time.Time]
	generation *ui.Signal[int]
	copyCancel func()
}

// Leave drops transient state before the shell shows another page.
func (a *App) Leave() {
	a.selectAccount(-1)
	a.query.Set("")
	a.picking.Set(false)
}

// Reload re-reads saved accounts from storage (used after migrating the data directory).
func (a *App) Reload() error {
	a.selectAccount(-1)
	a.query.Set("")
	a.picking.Set(false)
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
		store:      store,
		clip:       clip,
		clock:      clock,
		accounts:   ui.NewSignalFunc(loaded, nil),
		selected:   ui.NewSignal(-1),
		query:      ui.NewSignal(""),
		secret:     ui.NewSignal(""),
		candidate:  ui.NewSignal(""),
		reveal:     ui.NewSignal(false),
		editing:    ui.NewSignal(false),
		deleting:   ui.NewSignal(false),
		picking:    ui.NewSignal(false),
		name:       ui.NewSignal(""),
		formError:  ui.NewSignal(""),
		problem:    ui.NewSignal(problem),
		checked:    ui.NewSignal(time.Time{}),
		copied:     ui.NewSignal(false),
		tick:       ui.NewSignal(clock()),
		generation: ui.NewSignal(0),
	}
}

func (a *App) current() (totp.Account, error) {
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

func (a *App) selectAccount(i int) {
	a.selected.Set(i)
	a.secret.Set("")
	a.reveal.Set(false)
	a.editing.Set(false)
	a.deleting.Set(false)
	a.name.Set("")
	a.formError.Set("")
	a.generation.Update(func(v int) int { return v + 1 })
	a.resetCheck()
}

func (a *App) persist(next []totp.Account, i int) bool {
	if a.store == nil || a.store.Save(next) != nil {
		a.formError.Set("保存失败，请检查磁盘空间或重启以重新加载账户。")
		return false
	}
	a.accounts.Set(next)
	a.query.Set("")
	a.selectAccount(i)
	return true
}

func (a *App) save() {
	item, err := a.currentPeek()
	if err != nil || !item.Valid() {
		a.formError.Set("请先输入有效密钥")
		return
	}
	item.Name = strings.TrimSpace(a.name.Peek())
	if !totp.ValidName(item.Name) {
		a.formError.Set("请输入有效的账户名称（最多 80 个字符）")
		return
	}
	cur := a.accounts.Peek()
	sel := a.selected.Peek()
	for i, old := range cur {
		if i != sel && strings.EqualFold(old.Name, item.Name) {
			a.formError.Set("该名称已存在，请换一个名称")
			return
		}
	}
	next := slices.Clone(cur)
	i := sel
	if i < 0 {
		i = len(next)
		next = append(next, item)
	} else {
		next[i] = item
	}
	a.persist(next, i)
}

func (a *App) remove() {
	i := a.selected.Peek()
	if i < 0 {
		return
	}
	next := slices.Delete(slices.Clone(a.accounts.Peek()), i, i+1)
	if a.persist(next, -1) {
		a.problem.Set("")
	} else {
		a.problem.Set(a.formError.Peek())
	}
}
