package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/liustack/mywhale/putback"
	"github.com/liustack/mywhale/task"
)

type (
	// KeptRound is what a round of a long task changed in the folder it works in,
	// as far as it is known and can be put back.
	KeptRound = putback.Round
	// FileChange is one file a round changed, or a whole folder it made or took away.
	FileChange = putback.Change
	// PutBackDone is what came of putting back, or of undoing that.
	PutBackDone = putback.Done
	// WhyLeft is why something was not kept, or not put back.
	WhyLeft = putback.Why
)

const (
	LeftOtherDisk = putback.WhyOtherDisk
	LeftTooMuch   = putback.WhyTooMuch
	LeftNoRoom    = putback.WhyNoRoom
	LeftUnread    = putback.WhyUnread
	LeftInCloud   = putback.WhyCloud
	LeftSince     = putback.WhySince
	LeftTaken     = putback.WhyTaken
	LeftFailed    = putback.WhyError
)

// OriginalsFor is how long the originals of what a round changed are kept.
const OriginalsFor = 30 * 24 * time.Hour

var (
	// ErrTaskAtWork refuses to put files back under a long task that changes them.
	ErrTaskAtWork = errors.New("engine: this task is at work")
	// ErrNothingKept says that there is nothing to put back: it was not kept, or
	// was kept longer than OriginalsFor.
	ErrNothingKept = putback.ErrNothing
	// ErrFolderGone says that the folder is not where the task worked in it.
	ErrFolderGone = putback.ErrFolderGone
	// ErrNotLookedYet says that it is not known yet what the round changed. Trying
	// again a moment later works.
	ErrNotLookedYet = putback.ErrOpen
)

// FolderBusy refuses to put files back in a folder that another long task changes.
type FolderBusy struct {
	Task  int64
	Title string
}

func (b *FolderBusy) Error() string {
	return fmt.Sprintf("engine: task %d, %q, is changing this folder", b.Task, b.Title)
}

// originalsDir is where originals are kept, out of reach of the whales. Spotlight
// leaves a folder of such a name out.
func (c Config) originalsDir() string {
	return filepath.Join(cmp.Or(c.Records, c.Dir), "originals.noindex")
}

// keepOriginals has the folder kept as it is before the task changes it. It is
// false until that is done, and next goes on by itself then. When the folder cannot
// be kept the task goes on all the same, and Task.Rounds says why.
func (c *conversation) keepOriginals() bool {
	k := c.work
	switch {
	case k.kept || k.folder == "": // what it makes in its own folder is no file of the user
		return true
	case k.keeping != nil:
		return false
	}
	dir, err := filepath.EvalSymlinks(c.runDir())
	if err != nil {
		c.check(err)
		c.breakOffFor(Failure{Problem: Broken, Detail: err.Error()}, false)
		return false
	}
	ctx, cancel := context.WithCancel(c.e.ctx)
	k.keeping = cancel
	round := k.round
	c.e.spawn(func() {
		err := c.e.originals.Begin(ctx, c.whale, k.id, round, dir)
		c.post(func() {
			stopped := ctx.Err() != nil
			cancel()
			k.keeping = nil
			if stopped {
				return
			}
			if err != nil {
				c.check(err)
				c.breakOffFor(Failure{Problem: Broken, Detail: err.Error()}, false)
				return
			}
			k.kept = true
			c.next()
		})
	})
	return false
}

// worked notes that what changed in the folder until now is the task's.
func (c *conversation) worked() {
	if k := c.work; k != nil && k.kept {
		c.check(c.e.originals.Mark(c.e.ctx, k.id))
	}
}

// settleOriginals finds out beside the task what its round changed, and lets the
// others have the folder after that: what they change is not its work. free is
// called in the end.
func (c *conversation) settleOriginals(free func()) {
	k := c.work
	c.worked()
	if k.keeping != nil {
		k.keeping()
	}
	had := k.kept || k.keeping != nil
	k.kept = false
	if !had {
		free()
		return
	}
	id := k.id
	c.e.spawn(func() {
		c.e.settled(id)
		free()
		c.e.clearOriginals()
	})
}

// settled brings the record of what a task changed up to date.
func (e *Engine) settled(id int64) {
	if err := e.originals.Settle(e.ctx, id); err != nil {
		// A folder that is gone is told of once somebody wants files back.
		if !errors.Is(err, putback.ErrFolderGone) && e.ctx.Err() == nil {
			e.log(fmt.Errorf("engine: what task %d changed: %w", id, err))
		}
		return
	}
	k, err := e.tasks.Get(e.ctx, id)
	if err == nil {
		var rounds []KeptRound
		if rounds, err = e.originals.Rounds(e.ctx, id); err == nil && len(rounds) > 0 && rounds[0].Number == k.Round && rounds[0].Why == "" {
			err = e.tasks.SetChanged(e.ctx, id, rounds[0].Files)
		}
	}
	if err == nil {
		err = e.tellTask(id)
	}
	if err != nil && !errors.Is(err, task.ErrNotFound) && e.ctx.Err() == nil {
		e.log(fmt.Errorf("engine: what task %d changed: %w", id, err))
	}
}

// clearOriginals removes what is not to be kept any more. It gives way to Close.
func (e *Engine) clearOriginals() {
	err := e.originals.Expire(e.ctx, OriginalsFor)
	if err == nil {
		err = e.originals.Clear(e.closing)
	}
	if err != nil && e.closing.Err() == nil {
		e.log(fmt.Errorf("engine: clear the originals: %w", err))
	}
}

// tendOriginals takes up what the last run left, and from then on looks once a day
// for what has been kept long enough.
func (e *Engine) tendOriginals() {
	open, err := e.originals.Unsettled(e.ctx)
	if e.ctx.Err() != nil {
		return // the engine is closing, the next run takes it up
	}
	if err != nil {
		e.log(err)
	}
	for _, id := range open {
		if w := e.worker(id); w == nil { // else it is at work again
			e.settled(id)
		}
	}
	e.clearOriginals()
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.closed {
		e.stopTending = e.cfg.Clock.AfterFunc(24*time.Hour, func() { e.spawn(e.tendOriginals) })
	}
}

// PutBackPlan lists what PutBack would do now, by path: every file the round
// changed, made or took away. One that changed since, or whose original was not
// kept, says so.
func (e *Engine) PutBackPlan(ctx context.Context, id int64, round int) ([]FileChange, error) {
	if _, err := e.restingTask(ctx, id); err != nil {
		return nil, err
	}
	if err := e.originals.Settle(ctx, id); err != nil {
		return nil, err
	}
	return e.originals.Plan(ctx, id, round)
}

// PutBack puts files a round of a long task changed back as they were before it:
// those at paths, as PutBackPlan gives them. One that changed after the round is
// left alone unless it is in over too. What was not put back is in Left, with why.
// UndoPutBack takes it back.
func (e *Engine) PutBack(ctx context.Context, id int64, round int, paths, over []string) (PutBackDone, error) {
	return e.trade(ctx, id, func(k task.Task) (PutBackDone, error) {
		done, err := e.originals.PutBack(ctx, id, round, paths, over)
		if done.Files > 0 {
			back := slices.DeleteFunc(slices.Clone(paths), func(p string) bool {
				return slices.ContainsFunc(done.Left, func(l putback.Left) bool { return l.Path == p })
			})
			err = errors.Join(err, e.store.addNews(e.ctx, k.WhaleID, PutBackText(id, k.Title, back, done.Files), false))
		}
		return done, err
	})
}

// UndoPutBack brings back what the round had made of the files, as far as they did
// not change since they were put back.
func (e *Engine) UndoPutBack(ctx context.Context, id int64, round int) (PutBackDone, error) {
	return e.trade(ctx, id, func(k task.Task) (PutBackDone, error) {
		done, err := e.originals.Undo(ctx, id, round)
		if done.Files > 0 {
			err = errors.Join(err, e.store.addNews(e.ctx, k.WhaleID, putBackUndoneText(id, k.Title, done.Files), false))
		}
		return done, err
	})
}

// trade has files change places in the folder of a task while no task works there.
func (e *Engine) trade(ctx context.Context, id int64, f func(k task.Task) (PutBackDone, error)) (PutBackDone, error) {
	if !e.isOpen() {
		return PutBackDone{}, ErrClosed
	}
	k, err := e.restingTask(ctx, id)
	if err != nil {
		return PutBackDone{}, err
	}
	if k.Copy == "" {
		// Not under its own number, which it holds the folder by when it is woken.
		if other := e.writers.hold(-id, k.WorkDir); other != 0 {
			busy := &FolderBusy{Task: other}
			if by, err := e.tasks.Get(ctx, other); err == nil {
				busy.Title = by.Title
			}
			return PutBackDone{}, busy
		}
		defer e.freeFolder(-id)
	}
	done, err := f(k)
	return done, errors.Join(err, e.tellTask(id))
}

// restingTask gives a task that does not work now.
func (e *Engine) restingTask(ctx context.Context, id int64) (task.Task, error) {
	k, err := e.tasks.Get(ctx, id)
	if err == nil && atWork(k.Phase) {
		err = ErrTaskAtWork
	}
	return k, err
}

// freeFolder lets go of what a task holds, and has those try again that waited for
// it.
func (e *Engine) freeFolder(id int64) {
	for _, next := range e.writers.leave(id) {
		if w := e.worker(next); w != nil {
			w.post(w.next)
		}
	}
}
