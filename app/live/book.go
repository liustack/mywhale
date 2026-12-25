package live

import (
	"cmp"
	"errors"
	"slices"

	"github.com/liustack/mywhale/app/memories"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
)

type book struct{ l *Live }

// Memories 是这头鲸鱼记住的和「我的资料」，合在一起按新旧排。
func (b book) Memories(whaleID int64) []memories.Memory {
	l := b.l
	l.mu.Lock()
	ms, ok := l.memories[whaleID]
	l.mu.Unlock()
	if ok {
		return slices.Clone(ms)
	}
	l.turn.Lock()
	defer l.turn.Unlock()
	l.check("memories", l.readMemories(whaleID))
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.memories[whaleID])
}

func (b book) Watch(fn func()) (stop func()) { return b.l.memoryW.watch(fn) }

func (l *Live) readMemories(whaleID int64) error {
	own, err := l.eng.Memories(l.ctx, whaleID, engine.MemoryFilter{})
	shared, err2 := l.eng.Memories(l.ctx, engine.Profile, engine.MemoryFilter{})
	if err := errors.Join(err, err2); err != nil {
		return reading(locales.ReadMemory, err)
	}
	out := []memories.Memory{}
	for _, m := range slices.Concat(own, shared) {
		if m.SupersededBy != 0 {
			continue // 换成新的了
		}
		out = append(out, memories.Memory{
			ID: m.ID, Text: m.Content, Origin: memories.Origin(m.Origin), Source: m.Quote, Entry: m.MessageID, At: m.CreatedAt,
			Shared: m.WhaleID == engine.Profile, Resident: m.Resident, Confirmed: m.Confirmed,
		})
	}
	slices.SortFunc(out, func(a, b memories.Memory) int { return cmp.Or(b.At.Compare(a.At), cmp.Compare(b.ID, a.ID)) })
	l.mu.Lock()
	was, had := l.memories[whaleID]
	l.memories[whaleID] = out
	l.mu.Unlock()
	if had && !slices.Equal(was, out) {
		l.memoryW.tell()
	}
	return nil
}

func (b book) Edit(id int64, text string) error {
	return b.l.using(func() error { return b.l.eng.EditMemory(b.l.ctx, id, text) })
}
func (b book) Forget(id int64) error {
	return b.l.using(func() error { return b.l.eng.DeleteMemory(b.l.ctx, id) })
}
func (b book) Restore(id int64) error {
	return b.l.using(func() error { return b.l.eng.RestoreMemory(b.l.ctx, id) })
}
func (b book) Confirm(id int64) error {
	return b.l.using(func() error { return b.l.eng.ConfirmMemory(b.l.ctx, id) })
}
func (b book) SetResident(id int64, on bool) error {
	return b.l.using(func() error { return b.l.eng.KeepMemoryInView(b.l.ctx, id, on) })
}

// tidies 是整理记录最多列多少次。
const tidies = 50

func (b book) Tidies(whaleID int64) []memories.Tidy {
	all, err := b.l.eng.Tidies(b.l.ctx, whaleID, tidies)
	if err != nil {
		b.l.faults.tell(plain(reading(locales.ReadCleanups, err)))
		return nil
	}
	out := make([]memories.Tidy, len(all))
	for i, t := range all {
		out[i] = memories.Tidy{ID: t.ID, At: t.At, Done: t.Outcome == "done", Note: t.Handoff}
		for _, c := range t.Changes {
			out[i].Changes = append(out[i].Changes, memories.Change{Text: c.Content, Was: c.Was, Gone: c.Op == "delete"})
		}
	}
	return out
}

func (b book) UndoTidy(whaleID, id int64) error {
	return b.l.using(func() error { return b.l.eng.UndoTidy(b.l.ctx, whaleID, id) })
}
