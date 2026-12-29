package fake

import (
	"errors"
	"slices"
	"time"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/chat"

	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
)

func (p pod) Archive(id int64, done bool) error {
	w := p.w
	w.mu.Lock()
	k := w.whale(id)
	busy := k.State.Busy() || slices.ContainsFunc(w.tasks, func(t tasks.Task) bool { return t.Whale == id && t.Phase == tasks.Running })
	for _, it := range w.undecided() {
		busy = busy || it.Whale == id && it.Task == nil && (it.Request == nil || it.Request.Reached == nil && it.Request.Stuck == nil) // 停在半路的支线不碍事，同引擎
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
	var closed []chat.Entry
	for _, it := range w.undecided() {
		if r := it.Request; it.Whale == id && r != nil && (r.Reached != nil || r.Stuck != nil) {
			c := *r
			c.Verdict = approvals.Lapsed
			if r.Reached != nil {
				c.Verdict = map[bool]approvals.Verdict{true: approvals.Approved, false: approvals.Denied}[done]
			}
			e := w.entry(id, it.Entry)
			e.Request = &c
			closed = append(closed, *e)
			k.Waiting = max(k.Waiting-1, 0)
		}
	}
	if done && k.Reached.IsZero() {
		k.Reached, w.reachedHere[id] = w.now(), true
	}
	for i := range w.routines[id] {
		if r := &w.routines[id][i]; !r.Paused {
			r.Paused = true
			w.plan(r)
			w.stopped[r.ID] = true
			k.Stopped++
		}
	}
	w.mu.Unlock()
	for _, e := range closed {
		w.emit(id, chat.Event{What: chat.Changed, Entry: e})
	}
	w.changed()
	return nil
}

func (p pod) Unreach(id int64) error {
	return p.edit(id, func(k *whales.Whale) {
		if p.w.reachedHere[id] {
			k.Reached = time.Time{}
			delete(p.w.reachedHere, id)
		}
	})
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
