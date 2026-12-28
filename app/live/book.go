package live

import (
	"cmp"
	"crypto/rand"
	"errors"
	"slices"

	"github.com/liustack/mywhale/app/memories"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/memory"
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
	out, became := []memories.Memory{}, map[int64]int64{}
	for _, m := range slices.Concat(own, shared) {
		if m.SupersededBy != 0 {
			became[m.ID] = m.SupersededBy
			continue // 换成新的了
		}
		out = append(out, memories.Memory{
			ID: m.ID, Text: m.Content, Job: m.Job, Full: m.Full, Origin: memories.Origin(m.Origin), Source: m.Quote, Entry: m.MessageID, At: m.CreatedAt,
			Shared: m.WhaleID == engine.Profile, Resident: m.Resident, Confirmed: m.Confirmed,
		})
	}
	slices.SortFunc(out, func(a, b memories.Memory) int { return cmp.Or(b.At.Compare(a.At), cmp.Compare(b.ID, a.ID)) })
	l.mu.Lock()
	was, had := l.memories[whaleID]
	l.memories[whaleID], l.became[whaleID] = out, became
	l.mu.Unlock()
	if had && !slices.Equal(was, out) {
		l.memoryW.tell()
	}
	return nil
}

func (b book) Find(whaleID, id int64) (memories.Memory, bool) {
	all := b.Memories(whaleID)
	b.l.mu.Lock()
	next := b.l.became[whaleID]
	b.l.mu.Unlock()
	for next[id] != 0 {
		id = next[id]
	}
	i := slices.IndexFunc(all, func(m memories.Memory) bool { return m.ID == id })
	if i < 0 {
		return memories.Memory{}, false
	}
	return all[i], true
}

func (b book) Rewrite(was memories.Memory, text, full string) error {
	err := b.l.using(func() error {
		return b.l.eng.RewriteMemory(b.l.ctx, engine.Memory{ID: was.ID, Content: was.Text, Full: was.Full}, text, full)
	})
	if errors.Is(err, memory.ErrConflict) || errors.Is(err, memory.ErrSuperseded) {
		return memories.Changed{}
	}
	return err
}

func (b book) Versions(id int64) ([]memories.Version, error) {
	all, err := b.l.eng.MemoryVersions(b.l.ctx, id)
	out := make([]memories.Version, len(all))
	for i, v := range all {
		out[i] = memories.Version{Text: v.Memory.Content, Full: v.Memory.Full, At: v.At, Mine: v.By == 0}
	}
	return out, plain(reading(locales.ReadMemory, err))
}

// Keep 每点一次是你说的一句话，没说出去的那句留在对话里，能再试。
func (b book) Keep(whaleID, entry int64, text string) error {
	done, err := b.l.work.begin()
	if err != nil {
		return err
	}
	defer done()
	_, err = b.l.eng.KeepWay(b.l.ctx, whaleID, rand.Text(), text, entry)
	return plain(err)
}

func (b book) Take(offer int64) error {
	return b.l.using(func() error { _, err := b.l.eng.TakeWay(b.l.ctx, offer); return err })
}
func (b book) Decline(offer int64) error {
	return b.l.using(func() error { return b.l.eng.DeclineWay(b.l.ctx, offer) })
}
func (b book) TakeBack(offer int64) error {
	return b.l.using(func() error { return b.l.eng.UndoWay(b.l.ctx, offer) })
}

// wayOffer 是一条建议在界面上的样子。
func wayOffer(o engine.WayOffer) *memories.Offer {
	return &memories.Offer{ID: o.ID, Job: o.Job, Text: o.Content, Full: o.Full, Was: o.WasFull, Outside: o.Outside, Status: memories.OfferStatus(o.Status), Memory: o.MemoryID}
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
