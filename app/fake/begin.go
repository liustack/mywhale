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
	w.enlist([]whales.Whale{{ID: Main, Name: locales.OneThingFirstName(), Duty: locales.OneThingFirstGoal(), Main: true, Pinned: true, State: whales.Idle}})
	w.mu.Unlock()
	w.changed()
}

// joining 是刚建的一头要几步才接得上。
const joining = 60

// Unsettled 是引擎里那种还没有代号的一头：头一句是你说的，名字先用这句话的开头。
// 界面上已经没有这样建的入口，引擎还会有这样的鲸鱼，演示和测试从这里拿。
func (w *World) Unsettled(text string) int64 {
	id, err := talks{w}.Begin(chat.Draft{Text: text})
	if err != nil {
		panic(err)
	}
	return id
}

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
	k.Unnamed = true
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
	if m := about(d.Text); m.name != "" {
		w.after(joining+20, func() { w.TakeOn(id, m.name, m.duty) })
	}
	return id, nil
}

// topic 是演示里听得懂的一件事：听见 about 就回 says，给自己起名字。
type topic struct{ about, name, duty, says string }

var knows = []topic{
	{"东京", "全家去东京", "三月底全家去东京玩五天", "好。先定三件事：几个人，有没有老人孩子，想住热闹的地方还是安静的地方。你答完，我先排一版五天的给你看。"},
	{"对账", "月底对账", "每个月底对账，对不上的列出来", "好。把上个月的对账单和流水放进来，我先对一遍，对不上的列给你看。没问题的话，以后每个月最后一天我自己对。"},
	{"口语", "早上练口语", "每天早上陪我练二十分钟英语口语", "好，每天早上二十分钟。先说说你最近一次用英语是在哪，说了什么，我听听从哪开始。"},
	{"面包", "学做面包", "教会我做天然酵种面包", "好，先养酵种，要一个星期左右。\n\n1. 今天：50 克全麦粉加 50 克水，搅匀，盖上，放在暖和的地方。\n2. 第二天起：每天倒掉一半，再加同样多的粉和水。\n3. 喂完四到六小时能涨一倍，就能用了。\n\n你家里现在大概多少度？天冷要多等两天。"},
}

func about(text string) topic {
	for _, m := range knows {
		if strings.Contains(text, m.about) {
			return m
		}
	}
	return topic{}
}

// enrol 加一头鲸鱼，拿着锁叫。
func (w *World) enrol(name, duty string) *whales.Whale {
	var looks []whales.Look
	for _, k := range w.whales {
		looks = append(looks, k.Look)
	}
	w.whales = append(w.whales, whales.Whale{ID: w.id(), Name: name, Duty: duty, Look: whales.NewLook(name, looks), State: whales.Idle, LastAt: w.now(), Permission: whales.OwnFolders})
	return &w.whales[len(w.whales)-1]
}

// proposal 是小鲸提议新开的一头，whale 是你同意以后建出来的。
type proposal struct {
	name, duty, message string
	files               []chat.Attachment // 提议的那一回合你给小鲸的，跟着开头过去
	whale               int64
}

// request 是这个提议的卡片。blank 是你按了「新目标」，小鲸还没写上。
func (p *proposal) request(id int64, at time.Time, blank bool) approvals.Request {
	title := locales.ApprovalNewWhale(p.name)
	if blank {
		title = locales.ApprovalGoal()
	}
	return approvals.Request{ID: id, Whale: Main, Title: title, Goal: &approvals.Goal{Codename: p.name, Goal: p.duty, Blank: blank}, Verdict: approvals.Pending, At: at}
}

// blankGoal 是按了「新目标」说的那一句底下当场就有的卡片，空着等小鲸写。拿着锁叫。
func (w *World) blankGoal(said int64, text string, files []chat.Attachment) chat.Entry {
	p := &proposal{message: text, files: files}
	r := p.request(w.id(), w.now(), true)
	w.proposals[r.ID] = p
	e := w.add(Main, chat.Entry{Kind: chat.Approval, Request: &r})
	w.goals[said] = e.ID
	return e
}

// fillGoal 是小鲸写上代号和目标，照它听得懂的那件事写。你已经改过的不动。
func (w *World) fillGoal(card int64, text string) {
	m := about(text)
	if m.name == "" {
		m.name, m.duty = kit.Fold(strings.TrimSpace(text), 6), strings.TrimSpace(text)
	}
	w.mu.Lock()
	e := w.entry(Main, card)
	if e == nil || e.Request == nil || e.Request.Verdict != approvals.Pending {
		w.mu.Unlock()
		return
	}
	p := w.proposals[e.Request.ID]
	if p.name == "" {
		p.name, p.duty = m.name, m.duty
	}
	r := p.request(e.Request.ID, e.Request.At, false)
	e.Request = &r
	ch := *e
	w.mu.Unlock()
	w.emit(Main, chat.Event{What: chat.Changed, Entry: ch})
	w.changed()
}

func (d desk) AmendProposal(id int64, codename, goal string) error {
	w := d.w
	w.mu.Lock()
	p := w.proposals[id]
	if p == nil {
		w.mu.Unlock()
		return errNotFound
	}
	for _, k := range w.whales {
		if strings.EqualFold(k.Name, codename) {
			w.mu.Unlock()
			return errors.New(locales.ErrorWhaleName())
		}
	}
	p.name, p.duty = codename, goal
	w.mu.Unlock()
	return d.touch(func(e *chat.Entry) bool { return e.Request != nil && e.Request.ID == id }, func(e *chat.Entry) {
		r := p.request(id, e.Request.At, false)
		e.Request = &r
	})
}

// Propose 演示小鲸提议把一件事交给一头新鲸鱼。files 是那一回合你给它的文件，同意了跟着过去。
func (w *World) Propose(files ...chat.Attachment) {
	w.mu.Lock()
	p := &proposal{name: "学做面包", duty: "教会我做天然酵种面包", message: "想学会做天然酵种面包，从养酵种开始，家里只有一个小烤箱", files: files}
	r := p.request(w.id(), w.now(), false)
	w.proposals[r.ID] = p
	said := w.add(Main, chat.Entry{Kind: chat.Whale, Text: "这件事要一阵子，你会常回来问，单开一头更合适。"})
	card := w.add(Main, chat.Entry{Kind: chat.Approval, Request: &r})
	w.mu.Unlock()
	w.emit(Main, chat.Event{What: chat.Added, Entry: said})
	w.emit(Main, chat.Event{What: chat.Added, Entry: card})
	w.changed()
}

// accept 照提议建一头，小鲸写的开头交给它，它开工。两边的对话里各一行。
func (w *World) accept(id int64) {
	w.mu.Lock()
	p := w.proposals[id]
	if p == nil || p.whale != 0 {
		w.mu.Unlock()
		return
	}
	k := w.enrol(p.name, p.duty)
	p.whale, k.State = k.ID, whales.Thinking
	h := chat.Handover{From: Main, To: k.ID, FromName: w.whale(Main).Name, ToName: k.Name, What: p.message, Forward: true, Opening: true, Status: chat.HandoverDone, Files: p.files}
	there := w.add(k.ID, chat.Entry{Kind: chat.Handoff, Handover: &h})
	here := w.add(Main, chat.Entry{Kind: chat.Handoff, Handover: &h})
	w.mu.Unlock()
	w.emit(k.ID, chat.Event{What: chat.Added, Entry: there})
	w.emit(Main, chat.Event{What: chat.Added, Entry: here})
}

func (d desk) Proposed(id int64) int64 {
	d.w.mu.Lock()
	defer d.w.mu.Unlock()
	if p := d.w.proposals[id]; p != nil && d.w.whale(p.whale) != nil {
		return p.whale
	}
	return 0
}

// TakeOn 是一头鲸鱼给自己起名字，写下目标。空着的那样不动。头一回是它自己起的，后来是你要它改的。
func (w *World) TakeOn(id int64, name, duty string) {
	w.mu.Lock()
	k := w.whale(id)
	m := whales.Matter{Name: name, Duty: duty, Again: k.Duty != "", Back: k.Duty != ""}
	was := change{wasName: k.Name, wasDuty: k.Duty, name: cmp.Or(name, k.Name), duty: cmp.Or(duty, k.Duty)}
	k.Name, k.Duty, k.Unnamed = was.name, was.duty, false
	e := chat.Entry{Kind: chat.Notice, Notice: chat.NoticeInfo, Matter: &m}
	e.Text, e.Detail = m.Words()
	e = w.add(id, e)
	w.changes[e.ID] = was
	w.mu.Unlock()
	w.emit(id, chat.Event{What: chat.Added, Entry: e})
	w.changed()
}

// Counts 是鲸鱼自己补上目标怎么算数，对话里一行。
func (w *World) Counts(id int64, kind whales.Kind, doneWhen string) {
	w.mu.Lock()
	k := w.whale(id)
	m := whales.Matter{Back: true, Kind: kind, DoneWhen: doneWhen, Keep: kind == whales.Kept}
	if kind == k.Kind {
		m.Kind = whales.Unknown
	}
	k.Kind, k.DoneWhen = kind, doneWhen
	e := chat.Entry{Kind: chat.Notice, Notice: chat.NoticeInfo, Matter: &m}
	e.Text, e.Detail = m.Words()
	e = w.add(id, e)
	w.mu.Unlock()
	w.emit(id, chat.Event{What: chat.Added, Entry: e})
	w.changed()
}

// change 是鲸鱼给自己改的一回：改之前和改成的名字、目标。
type change struct{ wasName, wasDuty, name, duty string }

// ChangeBack 照引擎的规矩改回去：改过的那几样还是改成的样子才行。
func (t talks) ChangeBack(whale, entry int64) error {
	w := t.w
	w.mu.Lock()
	e, c, ok := w.entry(whale, entry), w.changes[entry], false
	if e != nil && e.Matter != nil && e.Matter.Back {
		ok = true
	}
	if !ok {
		w.mu.Unlock()
		return errNotFound
	}
	k := w.whale(whale)
	if k.Name != c.name || k.Duty != c.duty {
		w.mu.Unlock()
		return errors.New(locales.OneThingMovedOn())
	}
	k.Name, k.Duty = c.wasName, c.wasDuty
	m := *e.Matter
	m.Back, m.Backed = false, true
	e.Matter = &m
	ch := *e
	w.mu.Unlock()
	w.emit(whale, chat.Event{What: chat.Changed, Entry: ch})
	w.changed()
	return nil
}

// ClaimDone 演示鲸鱼说它的目标做成了：一张卡片，你点了「做成了」才算，接着归档。
func (w *World) ClaimDone(whale int64, summary string, outside bool, proofs ...approvals.Proof) int64 {
	w.mu.Lock()
	k := w.whale(whale)
	g := &approvals.Reached{Goal: k.Duty, Summary: summary, Proofs: proofs, Outside: outside}
	r := approvals.Request{ID: w.id(), Whale: whale, Title: locales.ReachedTitle(k.Duty), Reached: g, Verdict: approvals.Pending, At: w.now()}
	card := w.add(whale, chat.Entry{Kind: chat.Approval, Request: &r})
	k.State, k.Waiting = whales.Waiting, k.Waiting+1
	w.mu.Unlock()
	w.emit(whale, chat.Event{What: chat.Added, Entry: card})
	w.changed()
	return r.ID
}

// Stuck 演示鲸鱼说它卡住了，missed 是守着的没守住：一张没有按钮的卡片，你回一句它就收掉。
func (w *World) Stuck(whale int64, what, need string, missed, outside bool) int64 {
	w.mu.Lock()
	k := w.whale(whale)
	g := &approvals.Stuck{Goal: k.Duty, Missed: missed, What: what, Need: need, Outside: outside}
	title := locales.StuckTitle(what)
	if missed {
		title = locales.MissedTitle(what)
	}
	r := approvals.Request{ID: w.id(), Whale: whale, Title: title, Stuck: g, Verdict: approvals.Pending, At: w.now()}
	card := w.add(whale, chat.Entry{Kind: chat.Approval, Request: &r})
	k.State, k.Waiting = whales.Waiting, k.Waiting+1
	w.mu.Unlock()
	w.emit(whale, chat.Event{What: chat.Added, Entry: card})
	w.changed()
	return r.ID
}

// spoke 收掉一头鲸鱼卡住、没守住的卡片：你回了一句。调用时拿着锁。
func (w *World) spoke(whale int64) (closed []chat.Entry) {
	for i := range w.talks[whale] {
		e := &w.talks[whale][i]
		if r := e.Request; r != nil && r.Stuck != nil && r.Verdict == approvals.Pending {
			c := *r
			c.Verdict = approvals.Lapsed
			e.Request = &c
			k := w.whale(whale)
			k.Waiting = max(k.Waiting-1, 0)
			closed = append(closed, *e)
		}
	}
	return closed
}

// reached 记下做成了，归档。
func (w *World) reached(id int64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, it := range w.undecided() {
		if it.Request != nil && it.Request.ID == id && it.Request.Reached != nil {
			k := w.whale(it.Whale)
			k.Reached, k.Archived, k.Waiting, k.State = w.now(), true, max(k.Waiting-1, 0), whales.Idle
		}
	}
}
