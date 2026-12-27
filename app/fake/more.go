package fake

import (
	"slices"
	"strings"

	"github.com/liustack/mywhale/app/artifacts"
	"github.com/liustack/mywhale/app/folders"
	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/app/notices"
	"github.com/liustack/mywhale/app/spending"
)

func (p pod) Facing(int64) {}

func (s shelf) Search(whale int64, query string) []artifacts.File {
	return slices.DeleteFunc(s.Files(whale), func(f artifacts.File) bool {
		return !strings.Contains(strings.ToLower(f.Name), strings.ToLower(query))
	})
}

func (m monitor) All() []health.Item {
	if p := m.Problem(); p != health.None {
		return []health.Item{{Problem: p, Since: m.w.now()}}
	}
	return nil
}

// 设置里的几样。

type cabinet struct{ w *World }

func (c cabinet) Folders() []folders.Folder {
	c.w.mu.Lock()
	defer c.w.mu.Unlock()
	return slices.Clone(c.w.folders)
}
func (c cabinet) Watch(fn func()) func() { return c.w.watch(fn) }

func (c cabinet) Add(whale int64, path string) error {
	c.w.mu.Lock()
	all := slices.Clone(c.w.folders)
	if i := slices.IndexFunc(all, func(f folders.Folder) bool { return f.Path == path }); i < 0 {
		all = append(all, folders.Folder{Path: path, Whales: []int64{whale}})
	} else if !slices.Contains(all[i].Whales, whale) {
		all[i].Whales = append(slices.Clone(all[i].Whales), whale)
	}
	c.w.folders = all
	c.w.mu.Unlock()
	c.w.changed()
	return nil
}

func (c cabinet) Drop(whale int64, path string) error {
	c.w.mu.Lock()
	all := slices.Clone(c.w.folders)
	if i := slices.IndexFunc(all, func(f folders.Folder) bool { return f.Path == path }); i >= 0 {
		all[i].Whales = slices.DeleteFunc(slices.Clone(all[i].Whales), func(w int64) bool { return w == whale })
		if len(all[i].Whales) == 0 {
			all = slices.Delete(all, i, i+1)
		}
	}
	c.w.folders = all
	c.w.mu.Unlock()
	c.w.changed()
	return nil
}

func (c cabinet) Remove(path string) error {
	c.w.mu.Lock()
	c.w.folders = slices.DeleteFunc(slices.Clone(c.w.folders), func(f folders.Folder) bool { return f.Path == path })
	c.w.mu.Unlock()
	c.w.changed()
	return nil
}

type purse struct{ w *World }

func (p purse) Limits() (spending.Limits, error) {
	p.w.mu.Lock()
	defer p.w.mu.Unlock()
	return p.w.limits, nil
}

func (p purse) SetDay(n int64) error {
	p.w.mu.Lock()
	p.w.limits.Day = n
	p.w.mu.Unlock()
	p.w.changed()
	return nil
}

func (p purse) Today() (spending.Today, error) {
	p.w.mu.Lock()
	defer p.w.mu.Unlock()
	out := spending.Today{Limit: p.w.limits.Day}
	for _, t := range p.w.tasks {
		out.Spent, out.Guessed = out.Spent+t.Spent, out.Guessed+t.Guessed
		out.Parts = append(out.Parts, spending.Part{What: t.Title, Spent: t.Spent, Whale: t.Whale, Task: t.ID})
	}
	slices.SortStableFunc(out.Parts, func(a, b spending.Part) int { return int(b.Spent - a.Spent) })
	return out, nil
}
func (p purse) Watch(fn func()) func() { return p.w.watch(fn) }

type bell struct{ w *World }

func (b bell) Muted(k notices.Kind) bool {
	b.w.mu.Lock()
	defer b.w.mu.Unlock()
	return b.w.muted[k]
}

func (b bell) Mute(k notices.Kind, on bool) error {
	b.w.mu.Lock()
	b.w.muted[k] = on
	b.w.mu.Unlock()
	b.w.changed()
	return nil
}
func (b bell) OpenSystem() error      { return nil }
func (b bell) Watch(fn func()) func() { return b.w.watch(fn) }
