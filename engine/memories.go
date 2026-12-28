package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/liustack/mywhale/memory"
	"github.com/liustack/mywhale/whale"
)

// showMemories puts a line into the conversation for each memory the whale
// wrote or changed since the last time. Those of a round of tidying up are in
// its record instead, see Tidies.
func (c *conversation) showMemories() {
	ctx := c.e.ctx
	p, _, err := c.e.store.progress(ctx, c.whale)
	if err != nil {
		c.check(err)
		return
	}
	all, last, err := c.e.memories.ChangesSince(ctx, c.whale, p.shown, memory.ByWhale)
	if err != nil || last == p.shown {
		c.check(err)
		return
	}
	was := map[int64]string{} // new memory to the text it replaced
	redone := map[int64]bool{}
	for _, ch := range all {
		// The one that was named comes first, any with the same words after it.
		if _, ok := was[ch.After.SupersededBy]; ch.Op == "supersede" && !ok {
			was[ch.After.SupersededBy] = ch.After.Content
		}
		if ch.Op == "supersede" && ch.After.Full != "" {
			redone[ch.After.SupersededBy] = true
		}
	}
	for _, ch := range all {
		if ch.Op == "supersede" {
			continue // told with the memory that took its place
		}
		batch, err := c.e.memories.Batch(ctx, ch.BatchID)
		if err != nil {
			c.check(err)
			return
		}
		if batch.Note == tidyBatch {
			continue
		}
		line := changeOf(ch)
		line.Redone = redone[ch.After.ID]
		if old := was[ch.After.ID]; old != ch.After.Content {
			line.Was = old
		}
		if ch.Before != nil && ch.Before.Content != ch.After.Content {
			line.Was = ch.Before.Content
		}
		c.notice(Notice{Kind: NoticeMemory, Memory: &line}, fmt.Sprintf("memory-change-%d", ch.ID))
	}
	c.check(c.e.store.setShown(ctx, c.whale, last))
}

func changeOf(ch memory.Change) MemoryChange {
	m := ch.After
	return MemoryChange{
		ChangeID: ch.ID, MemoryID: m.ID, Op: ch.Op, Content: m.Content, Quote: m.Quote,
		Origin: m.Origin, Resident: m.Resident, Profile: m.WhaleID == memory.Profile, Job: m.Job,
	}
}

// ErrNotMemory says that a message is not about a memory.
var ErrNotMemory = errors.New("engine: this message is not about a memory")

// UndoMemory takes back the change a NoticeMemory is about.
func (e *Engine) UndoMemory(ctx context.Context, messageID int64) error {
	m, err := e.whales.Message(ctx, messageID)
	if err != nil {
		return err
	}
	c, err := e.conversation(m.WhaleID)
	if err != nil {
		return err
	}
	return c.call(ctx, func() error {
		m, err := e.whales.Message(e.ctx, messageID)
		if err != nil {
			return err
		}
		var n Notice
		if m.Kind != whale.KindSystem || json.Unmarshal(m.Data, &n) != nil || n.Memory == nil {
			return ErrNotMemory
		}
		if n.Memory.Undone {
			return nil
		}
		if _, err := e.memories.UndoChange(e.ctx, n.Memory.ChangeID); err != nil {
			return err
		}
		n.Memory.Undone = true
		data, err := json.Marshal(n)
		if err != nil {
			return err
		}
		if err := e.whales.UpdateCard(e.ctx, messageID, string(n.Kind), data); err != nil {
			return err
		}
		c.changed(messageID)
		e.memoriesChanged(n.Memory.Profile, m.WhaleID)
		return nil
	})
}

func (e *Engine) memoriesChanged(profile bool, whaleID int64) {
	if profile {
		whaleID = memory.Profile
	}
	e.events.emit(Event{Kind: MemoriesChanged, WhaleID: whaleID})
}

// Profile is the owner of what every whale knows about the user.
const Profile = memory.Profile

type (
	// MemoryFilter narrows Memories. The zero one gives all not deleted.
	MemoryFilter = memory.Filter
	// NewMemory is a memory the user types in.
	NewMemory = memory.UserDraft
)

// Memories lists what a whale remembers, or the profile.
func (e *Engine) Memories(ctx context.Context, owner int64, f MemoryFilter) ([]Memory, error) {
	return e.memories.List(ctx, owner, f)
}

// MemoryRoom says how many characters of what is always in view are used.
func (e *Engine) MemoryRoom(ctx context.Context, owner int64) (used, limit int, err error) {
	return e.memories.Usage(ctx, owner)
}

// AddMemory saves what the user wrote.
func (e *Engine) AddMemory(ctx context.Context, n NewMemory) (Memory, error) {
	m, err := e.memories.WriteByUser(ctx, n)
	if err == nil {
		e.memoriesChanged(n.WhaleID == Profile, n.WhaleID)
	}
	return m, err
}

// EditMemory changes the words of a memory.
func (e *Engine) EditMemory(ctx context.Context, id int64, text string) error {
	return e.changeMemory(ctx, id, func() error { return e.memories.Edit(ctx, id, text) })
}

// DeleteMemory hides a memory until RestoreMemory.
func (e *Engine) DeleteMemory(ctx context.Context, id int64) error {
	return e.changeMemory(ctx, id, func() error { return e.memories.Delete(ctx, id) })
}

func (e *Engine) RestoreMemory(ctx context.Context, id int64) error {
	return e.changeMemory(ctx, id, func() error { return e.memories.Restore(ctx, id) })
}

// ConfirmMemory is the user vouching for a memory, which puts it always in view.
func (e *Engine) ConfirmMemory(ctx context.Context, id int64) error {
	return e.changeMemory(ctx, id, func() error { return e.memories.Confirm(ctx, id) })
}

// KeepMemoryInView pins a memory, or takes it out of view.
func (e *Engine) KeepMemoryInView(ctx context.Context, id int64, on bool) error {
	return e.changeMemory(ctx, id, func() error { return e.memories.SetResident(ctx, id, on) })
}

// RewriteMemory changes the line and the full text of a memory, was being what
// the user had in front of them. When it has become another since, nothing is.
func (e *Engine) RewriteMemory(ctx context.Context, was Memory, line, full string) error {
	return e.changeMemory(ctx, was.ID, func() error { return e.memories.Rewrite(ctx, was, line, full) })
}

// MemoryVersion is how a memory read at one time.
type MemoryVersion = memory.Version

// MemoryVersions gives how a memory has read, the newest first.
func (e *Engine) MemoryVersions(ctx context.Context, id int64) ([]MemoryVersion, error) {
	return e.memories.Versions(ctx, id)
}

func (e *Engine) changeMemory(ctx context.Context, id int64, f func() error) error {
	if err := f(); err != nil {
		return err
	}
	m, err := e.memories.Get(ctx, id)
	if err != nil {
		return err
	}
	e.memoriesChanged(m.WhaleID == Profile, m.WhaleID)
	return nil
}
