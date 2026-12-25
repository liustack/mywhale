package fake

import (
	"cmp"
	"errors"
	"strings"
	"time"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
)

// Empty 是第一次打开的样子：只有小鲸，还没说过话。
func Empty(now func() time.Time) *World {
	w := Nobody(now)
	w.Hatch()
	return w
}

// Hatch 是引擎建好了小鲸，Nobody 之后叫。
func (w *World) Hatch() {
	w.mu.Lock()
	w.enlist([]whales.Whale{{ID: Main, Name: locales.OneThingFirstName(), Main: true, Pinned: true, State: whales.Idle}})
	w.mu.Unlock()
	w.changed()
}

// joining 是刚建的一头要几步才接得上。
const joining = 60

// Begin 用第一句建一头，名字先用这句话的开头。
func (t talks) Begin(d chat.Draft) (int64, error) {
	w := t.w
	w.mu.Lock()
	if w.refuse {
		w.refuse = false
		w.mu.Unlock()
		return 0, errors.New("fake: refused")
	}
	name, _, _ := strings.Cut(strings.TrimSpace(d.Text), "\n")
	if name == "" && len(d.Attachments) > 0 {
		name = d.Attachments[0].Name
	}
	k := w.enrol(kit.Fold(name, 10), "")
	k.State, k.Doing, k.Wait = whales.Thinking, locales.OneThingWaitJoining(), locales.OneThingWaitJoining()
	e := w.add(k.ID, chat.Entry{Kind: chat.User, Text: d.Text, Attachments: d.Attachments, Delivery: chat.Sending})
	w.last(k.ID, cmp.Or(d.Text, name))
	id := k.ID
	w.mu.Unlock()
	w.changed()
	w.after(joining, func() {
		w.Alter(id, func(k *whales.Whale) { k.State, k.Doing, k.Wait = whales.Idle, "", "" })
		t.settle(id, e.ID, true)
	})
	return id, nil
}

// enrol 加一头鲸鱼，拿着锁叫。
func (w *World) enrol(name, duty string) *whales.Whale {
	var looks []whales.Look
	for _, k := range w.whales {
		looks = append(looks, k.Look)
	}
	w.whales = append(w.whales, whales.Whale{ID: w.id(), Name: name, Duty: duty, Look: whales.NewLook(name, looks), State: whales.Idle, LastAt: w.now()})
	return &w.whales[len(w.whales)-1]
}

// proposal 是小鲸提议新开的一头，whale 是你同意以后建出来的。
type proposal struct {
	name, duty, message string
	whale               int64
}

// Propose 演示小鲸提议把一件事交给一头新鲸鱼。
func (w *World) Propose() {
	w.mu.Lock()
	p := &proposal{name: "学做面包", duty: "教会我做天然酵种面包", message: "想学会做天然酵种面包，从养酵种开始，家里只有一个小烤箱"}
	r := approvals.Request{ID: w.id(), Whale: Main, Title: locales.ApprovalNewWhale(p.name), Why: p.duty, NewWhale: true, Verdict: approvals.Pending, At: w.now()}
	w.proposals[r.ID] = p
	said := w.add(Main, chat.Entry{Kind: chat.Whale, Text: "这件事要一阵子，你会常回来问，单开一头更合适。"})
	card := w.add(Main, chat.Entry{Kind: chat.Approval, Request: &r})
	w.mu.Unlock()
	w.emit(Main, chat.Event{What: chat.Added, Entry: said})
	w.emit(Main, chat.Event{What: chat.Added, Entry: card})
	w.changed()
}

// accept 照提议建一头，该对它说的话放进它的输入框。
func (w *World) accept(id int64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if p := w.proposals[id]; p != nil && p.whale == 0 {
		k := w.enrol(p.name, p.duty)
		p.whale = k.ID
		w.drafts[k.ID] = p.message
	}
}

func (d desk) Proposed(id int64) int64 {
	d.w.mu.Lock()
	defer d.w.mu.Unlock()
	if p := d.w.proposals[id]; p != nil && d.w.whale(p.whale) != nil {
		return p.whale
	}
	return 0
}
