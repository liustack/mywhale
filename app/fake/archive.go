package fake

import (
	"errors"
	"slices"

	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
)

func (p pod) Archive(id int64) error {
	w := p.w
	w.mu.Lock()
	k := w.whale(id)
	busy := k.State.Busy() || slices.ContainsFunc(w.tasks, func(t tasks.Task) bool { return t.Whale == id && t.Phase == tasks.Running })
	for _, it := range w.pending() {
		busy = busy || it.Whale == id
	}
	switch {
	case k.Main:
		defer w.mu.Unlock()
		return errors.New(locales.OneThingMainStays(k.Name))
	case busy:
		w.mu.Unlock()
		return errors.New(locales.OneThingAtWork())
	}
	k.Archived, k.Stopped = true, 0
	for i := range w.routines[id] {
		if r := &w.routines[id][i]; !r.Paused {
			r.Paused = true
			w.plan(r)
			w.stopped[r.ID] = true
			k.Stopped++
		}
	}
	w.mu.Unlock()
	w.changed()
	return nil
}

func (p pod) Unarchive(id int64) error {
	return p.edit(id, func(k *whales.Whale) { k.Archived = false })
}

func (p pod) Settle(id int64, goOn bool) error {
	return p.edit(id, func(k *whales.Whale) {
		k.Stopped, k.Archived = 0, k.Archived && !goOn
		for i := range p.w.routines[id] {
			if r := &p.w.routines[id][i]; p.w.stopped[r.ID] {
				delete(p.w.stopped, r.ID)
				r.Paused = !goOn
				p.w.plan(r)
			}
		}
	})
}
