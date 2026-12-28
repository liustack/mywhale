package fake

import (
	"cmp"
	"slices"
	"strings"

	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/memories"
	"github.com/liustack/mywhale/locales"
)

// 一件活怎么做，记在记忆里。

// Weekly 是记着的周报怎么写，看样子和测试都用它。
var Weekly = memories.Memory{
	Job: "周报", Text: "周报先写结论，再写数字，不超过一屏", Source: "以后周报都照这样写",
	Full: "1. 开头一句话说这周最要紧的结论。\n2. 每一点配一个数字，数字都来自原始资料，找不到就写还不知道。\n3. 分成「做完了」「在做」「要你定」三段，每段不超过三条。\n\n写完念一遍，念不顺的改短。发之前核对：\n\n- 日期是这周的\n- 链接都打得开",
}

// Learn 演示一头鲸鱼记住了一件事，对话里多一行，给出是哪一条记忆。m.Job 有名字的是一件活怎么做，
// 那一行能打开那一篇。
func (w *World) Learn(whale int64, m memories.Memory) int64 {
	w.mu.Lock()
	m.ID, m.At, m.Resident, m.Origin = w.id(), w.now(), true, cmp.Or(m.Origin, memories.Said)
	w.memories[whale] = slices.Insert(slices.Clone(w.memories[whale]), 0, m)
	e := chat.Entry{Kind: chat.Notice, Notice: chat.NoticeMemory, Text: locales.RememberAdd(m.Text), Undo: true}
	if m.Job != "" {
		e.Text, e.Recalls = locales.WayRemembered(m.Job), m.ID
	}
	if m.Source != "" {
		e.Detail = locales.Quoted(m.Source)
	}
	e = w.add(whale, e)
	w.learned[e.ID] = m.ID
	w.last(whale, e.Text)
	w.mu.Unlock()
	w.emit(whale, chat.Event{What: chat.Added, Entry: e})
	w.changed()
	return m.ID
}

// Wonder 演示一头鲸鱼问一件活以后是不是都这样做，给出那条建议。改的是已经记着的，o.Memory 是哪一条。
func (w *World) Wonder(whale int64, o memories.Offer) int64 {
	w.mu.Lock()
	o.ID, o.Status = w.id(), memories.OfferOpen
	for _, m := range w.memories[whale] {
		if m.ID == o.Memory {
			o.Was = m.Full
		}
	}
	e := w.add(whale, chat.Entry{Kind: chat.Way, Way: &o})
	w.last(whale, o.Title())
	w.mu.Unlock()
	w.emit(whale, chat.Event{What: chat.Added, Entry: e})
	w.changed()
	return o.ID
}

// Keep 的话进它的对话，过一会儿它就记住了。
func (b book) Keep(whale, _ int64, text string) error {
	w := b.w
	w.mu.Lock()
	e := w.add(whale, chat.Entry{Kind: chat.User, Text: text, Delivery: chat.Sent})
	w.last(whale, text)
	w.mu.Unlock()
	w.emit(whale, chat.Event{What: chat.Added, Entry: e})
	w.after(60, func() {
		m := Weekly
		if _, name, ok := strings.Cut(text, "「"); ok {
			m.Job, _, _ = strings.Cut(name, "」")
		}
		m.Source = strings.TrimSuffix(text, "。")
		w.Learn(whale, m)
	})
	return nil
}

func (b book) Find(whale, id int64) (memories.Memory, bool) {
	all := b.Memories(whale)
	i := slices.IndexFunc(all, func(m memories.Memory) bool { return m.ID == id })
	if i < 0 {
		return memories.Memory{}, false
	}
	return all[i], true
}

func (b book) Rewrite(was memories.Memory, text, full string) (err error) {
	b.w.mu.Lock()
	err = errNotFound
	for whale, ms := range b.w.memories {
		i := slices.IndexFunc(ms, func(m memories.Memory) bool { return m.ID == was.ID })
		if i < 0 {
			continue
		}
		if err = nil; ms[i].Text != was.Text || ms[i].Full != was.Full {
			err = memories.Changed{}
			break
		}
		b.w.versions[was.ID] = slices.Insert(b.was(ms[i]), 0, memories.Version{Text: text, Full: full, At: b.w.now(), Mine: true})
		ms = slices.Clone(ms)
		ms[i].Text, ms[i].Full = text, full
		b.w.memories[whale] = ms
		break
	}
	b.w.mu.Unlock()
	b.w.changed()
	return err
}

// was 是一条记忆到现在为止的样子，要拿着锁叫。
func (b book) was(m memories.Memory) []memories.Version {
	if vs := b.w.versions[m.ID]; vs != nil {
		return vs
	}
	return []memories.Version{{Text: m.Text, Full: m.Full, At: m.At}}
}

func (b book) Versions(id int64) ([]memories.Version, error) {
	b.w.mu.Lock()
	defer b.w.mu.Unlock()
	for _, ms := range b.w.memories {
		for _, m := range ms {
			if m.ID == id {
				return slices.Clone(b.was(m)), nil
			}
		}
	}
	return nil, nil
}

func (b book) Take(offer int64) error {
	return b.settle(offer, memories.OfferTaken, func(whale int64, o *memories.Offer) {
		m := memories.Memory{ID: b.w.id(), Job: o.Job, Text: o.Text, Full: o.Full, Origin: memories.Inferred, Confirmed: true, Resident: true, At: b.w.now()}
		ms := slices.DeleteFunc(slices.Clone(b.w.memories[whale]), func(x memories.Memory) bool { return x.ID == o.Memory })
		b.w.memories[whale], o.Memory = slices.Insert(ms, 0, m), m.ID
	})
}

func (b book) Decline(offer int64) error {
	return b.settle(offer, memories.OfferDeclined, func(int64, *memories.Offer) {})
}

func (b book) TakeBack(offer int64) error {
	return b.settle(offer, memories.OfferUndone, func(whale int64, o *memories.Offer) {
		b.w.memories[whale] = slices.DeleteFunc(slices.Clone(b.w.memories[whale]), func(x memories.Memory) bool { return x.ID == o.Memory })
	})
}

func (b book) settle(offer int64, as memories.OfferStatus, do func(whale int64, o *memories.Offer)) error {
	w := b.w
	w.mu.Lock()
	var whale int64
	var ev chat.Event
	for id, es := range w.talks {
		for i := range es {
			if o := es[i].Way; o != nil && o.ID == offer {
				now := *o
				now.Status, whale = as, id
				do(id, &now)
				es[i].Way = &now
				ev = chat.Event{What: chat.Changed, Entry: es[i]}
			}
		}
	}
	w.mu.Unlock()
	if whale == 0 {
		return errNotFound
	}
	w.emit(whale, ev)
	w.changed()
	return nil
}
