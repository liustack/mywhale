package engine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/liustack/mywhale/task"
)

// writers keeps one long task at a time changing a folder in place: two at once
// would undo each other's work. A folder inside another counts as the same. The
// others wait in the order they came.
type writers struct {
	mu      sync.Mutex
	holding map[int64]string // long task to the folder it changes
	waiting []waiter
}

type waiter struct {
	task   int64
	folder string
}

func overlap(a, b string) bool { return within(a, b) || within(b, a) }

// take gives a task a folder to change. When another one changes it, or one that
// came earlier waits for it, it gives that one and the task waits.
func (w *writers) take(id int64, folder string) (other int64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.holding == nil {
		w.holding = map[int64]string{}
	}
	for k, f := range w.holding {
		if k != id && overlap(f, folder) {
			other = k
		}
	}
	for _, x := range w.waiting {
		if other != 0 || x.task == id {
			break
		}
		if overlap(x.folder, folder) {
			other = x.task
		}
	}
	if other == 0 {
		w.holding[id] = folder
		w.forget(id)
		return 0
	}
	if !slices.ContainsFunc(w.waiting, func(x waiter) bool { return x.task == id }) {
		w.waiting = append(w.waiting, waiter{id, folder})
	}
	return other
}

// hold gives a folder to who does not wait for it. It gives the task that has it,
// or that waits for it, when it cannot be had.
func (w *writers) hold(id int64, folder string) (other int64) {
	if other = w.take(id, folder); other != 0 {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.forget(id)
	}
	return other
}

// leave lets go of whatever a task holds or waits for. It gives those that
// waited for the same folder, which may try again now.
func (w *writers) leave(id int64) []int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.forget(id)
	folder, ok := w.holding[id]
	if !ok {
		return nil
	}
	delete(w.holding, id)
	var next []int64
	for _, x := range w.waiting {
		if overlap(x.folder, folder) {
			next = append(next, x.task)
		}
	}
	return next
}

// forget takes a task off the queue. mu is held.
func (w *writers) forget(id int64) {
	w.waiting = slices.DeleteFunc(w.waiting, func(x waiter) bool { return x.task == id })
}

const (
	// copyTime is how long git may take to make a copy.
	copyTime = 2 * time.Minute
	// lookTime is how long a folder is gone through for what changed in it.
	lookTime = 3 * time.Second
)

// copiesDir holds the git worktrees that long tasks work in. It is not in the
// folders of the whales: from there a task would see the briefing of its whale.
func (e *Engine) copiesDir() string { return filepath.Join(e.cfg.Dir, "copies") }

// runDir is where a long task works. One without a folder works in that of its
// whale, where what it makes goes.
func (c *conversation) runDir() string {
	switch k := c.work; {
	case k.copy != "":
		return k.copy
	case k.folder != "":
		return k.folder
	}
	return c.e.whaleDir(c.whale)
}

// atDesk sees that a long task may change its folder before it is sent
// anything: nobody else changes it, or it has a copy of its own. Otherwise it
// waits, and says what for. It is false when it may not go on now.
//
// What a task does that finds another in its folder is decided here and
// nowhere else. It waits its turn. It gets a copy only when the whale asked for
// the two to go on at once, the folder is a git repository, and the task has
// not begun yet: the engine never chooses that by itself.
func (c *conversation) atDesk() bool {
	k := c.work
	if k.folder == "" {
		return true
	}
	if k.copy == "" && !k.holds {
		other := c.e.writers.take(k.id, k.folder)
		switch {
		case other == 0:
			k.holds, k.queued = true, 0
		case k.parallel && k.fresh && task.Repo(k.folder) && c.makeCopy():
			c.e.writers.leave(k.id)
			k.queued = 0
		default:
			k.queued = other
			return false
		}
	}
	return c.lookAround() && c.keepOriginals()
}

// makeCopy checks the last commit of the folder out for the task, on a branch of
// its own. It says whether that worked.
func (c *conversation) makeCopy() bool {
	k := c.work
	k.fresh = false
	b := make([]byte, 2)
	if _, err := rand.Read(b); err != nil {
		panic(err) // never fails
	}
	dir, branch := filepath.Join(c.e.copiesDir(), fmt.Sprint(k.id)), fmt.Sprintf("mywhale/task-%d-%s", k.id, hex.EncodeToString(b))
	ctx, cancel := context.WithTimeout(c.e.ctx, copyTime)
	defer cancel()
	if err := task.MakeCopy(ctx, k.folder, dir, branch); err != nil {
		// It waits its turn in the folder itself.
		c.e.log(fmt.Errorf("engine: task %d: %w", k.id, err))
		return false
	}
	if err := c.e.tasks.SetCopy(c.e.ctx, k.id, dir, branch); err != nil {
		c.check(err)
		return false
	}
	k.copy, k.branch = dir, branch
	return true
}

// lookAround notes what the folder holds as the task begins to work in it, and
// tells it what changed since it last did. A folder that is not there stops it.
func (c *conversation) lookAround() bool {
	k := c.work
	if k.looked {
		return true
	}
	dir := c.runDir()
	ctx, cancel := context.WithTimeout(c.e.ctx, lookTime)
	defer cancel()
	now, err := task.Take(ctx, dir)
	if err != nil {
		// The user moved or deleted it, and is told so.
		c.breakOff(task.Interrupted, Notice{Kind: NoticeFolderGone, Detail: dir}, false)
		return false
	}
	before, ok, err := c.e.tasks.Snapshot(c.e.ctx, k.id)
	if err == nil && ok && len(c.outbox) > 0 {
		paths, complete := before.Changes(now)
		if text := ChangedText(paths, complete, before.AtRest); text != "" {
			c.outbox[0].text = text + c.outbox[0].text
		}
	}
	if err == nil {
		err = c.e.tasks.SaveSnapshot(c.e.ctx, k.id, now)
	}
	if err != nil {
		c.check(err)
		c.breakOffFor(Failure{Problem: Broken, Detail: err.Error()}, false)
		return false
	}
	k.looked = true
	return true
}

// leftWork is for a task that has stopped working: the folder is free for the
// next one, and what it changed is counted. what came of the round is in at
// rest.
func (c *conversation) leftWork(count bool) {
	k := c.work
	if k.looked && count {
		c.check(c.countChanges())
	}
	k.looked = false
	held := k.holds
	k.holds = false
	c.settleOriginals(func() {
		if held {
			c.e.freeFolder(k.id)
		}
	})
	if k.queued != 0 {
		k.queued = 0
		c.e.writers.leave(k.id)
	}
}

// countChanges keeps how many files the round changed, and what the folder holds
// now for the next time.
func (c *conversation) countChanges() error {
	k := c.work
	ctx, cancel := context.WithTimeout(c.e.ctx, lookTime)
	defer cancel()
	now, err := task.Take(ctx, c.runDir())
	if err != nil {
		return c.e.tasks.SetChanged(c.e.ctx, k.id, -1) // it is gone, and the next round says so
	}
	n := -1
	before, ok, err := c.e.tasks.Snapshot(c.e.ctx, k.id)
	if err != nil {
		return err
	}
	if paths, complete := before.Changes(now); ok && complete {
		n = len(paths)
	}
	now.AtRest = true
	if err := c.e.tasks.SaveSnapshot(c.e.ctx, k.id, now); err != nil {
		return err
	}
	return c.e.tasks.SetChanged(c.e.ctx, k.id, n)
}

// inCopies says whether a path, given without links, is in the copy a task works
// in.
func (e *Engine) inCopies(real string) bool {
	dir, err := realFolder(e.copiesDir())
	return err == nil && strings.HasPrefix(real, dir+string(filepath.Separator))
}
