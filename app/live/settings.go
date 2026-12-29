package live

import (
	"slices"

	"github.com/liustack/mywhale/app/folders"
	"github.com/liustack/mywhale/app/models"
	"github.com/liustack/mywhale/app/notices"
	"github.com/liustack/mywhale/app/spending"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/whale"
)

// 设置里的几样：交出去的文件夹，花费，通知。

type cabinet struct{ l *Live }

func (c cabinet) Folders() []folders.Folder {
	all, err := c.l.eng.Folders(c.l.ctx)
	if err != nil {
		c.l.faults.tell(plain(reading(locales.ReadFolders, err)))
		return nil
	}
	out := make([]folders.Folder, len(all))
	for i, f := range all {
		out[i] = folders.Folder{Path: f.Path, Whales: f.WhaleIDs}
	}
	return out
}

func (c cabinet) Watch(fn func()) (stop func()) { return c.l.folderW.watch(fn) }

// change 改一头鲸鱼经手的那些文件夹。
func (c cabinet) change(whaleID int64, f func([]string) []string) error {
	return c.l.using(func() error {
		all, err := c.l.eng.Whales(c.l.ctx, true)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(all, func(w engine.Whale) bool { return w.ID == whaleID })
		if i < 0 {
			return whale.ErrWhaleNotFound
		}
		now := f(slices.Clone(all[i].Folders))
		return c.l.eng.UpdateWhale(c.l.ctx, whaleID, engine.WhaleUpdate{Folders: &now})
	})
}

func (c cabinet) Add(whaleID int64, path string) error {
	defer c.l.now(dirt{pod: true, folders: true})
	return c.change(whaleID, func(all []string) []string { return append(all, path) })
}

func (c cabinet) Drop(whaleID int64, path string) error {
	defer c.l.now(dirt{pod: true, folders: true})
	return c.change(whaleID, func(all []string) []string {
		return slices.DeleteFunc(all, func(p string) bool { return p == path })
	})
}

func (c cabinet) Remove(path string) error {
	defer c.l.now(dirt{pod: true, folders: true})
	all, err := c.l.eng.Folders(c.l.ctx)
	if err != nil {
		return plain(err)
	}
	for _, f := range all {
		if f.Path != path {
			continue
		}
		for _, id := range f.WhaleIDs {
			if err := c.change(id, func(all []string) []string {
				return slices.DeleteFunc(all, func(p string) bool { return p == path })
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

type purse struct{ l *Live }

func (p purse) Watch(fn func()) (stop func()) { return p.l.purseW.watch(fn) }

func (p purse) Limits() (spending.Limits, error) {
	s, err := p.l.eng.Settings(p.l.ctx)
	return spending.Limits(s.Limits), plain(reading(locales.ReadLimits, err))
}

func (p purse) SetDay(n int64) error {
	defer p.l.purseW.tell()
	return p.l.using(func() error { return p.l.eng.SetLimits(p.l.ctx, engine.Limits{Day: n}) })
}

func (p purse) Today() (spending.Today, error) {
	s, err := p.l.eng.SpentToday(p.l.ctx)
	out := spending.Today{Spent: s.Used, Guessed: s.Guessed, Limit: s.Cap}
	for _, on := range s.On {
		out.Parts = append(out.Parts, spending.Part{What: spentPlace(on), Spent: on.Tokens, Whale: on.WhaleID, Task: on.TaskID})
	}
	if err == nil && out.Over() { // 没到上限就不会有停着等它的，不去数
		out.Held, err = p.l.eng.HeldToday(p.l.ctx)
	}
	return out, plain(reading(locales.ReadUsage, err))
}

func (p purse) Widen(n int64) (gone int, err error) {
	defer p.l.purseW.tell()
	return gone, p.l.using(func() (err error) { gone, err = p.l.eng.WidenToday(p.l.ctx, n); return err })
}

// choice 是有哪些模型，和给所有鲸鱼选的那个。
type choice struct{ l *Live }

func (c choice) Watch(fn func()) (stop func()) { return c.l.modelW.watch(fn) }

func (c choice) List() models.List {
	now, err := c.l.eng.Models(c.l.ctx)
	if err != nil {
		c.l.faults.tell(plain(reading(locales.ReadModels, err)))
		return models.List{}
	}
	out := models.List{Default: now.Default, Choice: models.Choice{Model: now.Choice.ID, Effort: now.Choice.Effort}}
	for _, m := range now.Models {
		x := models.Model{ID: m.ID, Name: m.Name, Effort: m.DefaultEffort}
		for _, e := range m.Efforts {
			x.Efforts = append(x.Efforts, models.Effort(e))
		}
		out.Models = append(out.Models, x)
	}
	return out
}

func (c choice) Choose(to models.Choice) error {
	return c.l.using(func() error {
		return c.l.eng.SetModel(c.l.ctx, engine.ModelChoice{ID: to.Model, Effort: to.Effort})
	})
}

func (c choice) Refresh() { c.l.eng.RefreshModels() }

type bell struct{ l *Live }

func (b bell) Watch(fn func()) (stop func()) { return b.l.bellW.watch(fn) }

func (b bell) Muted(k notices.Kind) bool {
	s, err := b.l.eng.Settings(b.l.ctx)
	if err != nil {
		b.l.faults.tell(plain(reading(locales.ReadNotices, err)))
	}
	return slices.Contains(s.Muted, engine.NotificationKind(k))
}

func (b bell) Mute(k notices.Kind, on bool) error {
	defer b.l.bellW.tell()
	return b.l.using(func() error { return b.l.eng.Mute(b.l.ctx, engine.NotificationKind(k), on) })
}

func (b bell) Blocked() bool {
	b.l.mu.Lock()
	defer b.l.mu.Unlock()
	return b.l.blocked
}

// noticesPage 是系统设置里通知那一页。
const noticesPage = "x-apple.systempreferences:com.apple.Notifications-Settings.extension"

func (b bell) OpenSystem() error {
	b.l.mu.Lock()
	b.l.owned = true
	b.l.mu.Unlock()
	b.l.now(dirt{health: true})
	return b.l.Open(noticesPage)
}

// NoticesBlocked 由弹通知的那头来说：系统不让弹，或者又让弹了。
func (l *Live) NoticesBlocked(on bool) {
	l.mu.Lock()
	changed := l.blocked != on
	if l.blocked = on; !on {
		l.owned = false
	}
	l.mu.Unlock()
	if changed {
		l.now(dirt{health: true})
		l.bellW.tell()
	}
}
