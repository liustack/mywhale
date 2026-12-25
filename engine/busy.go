package engine

import (
	"cmp"
	"context"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/liustack/mywhale/task"
)

// soon is how close a routine has to be to count as busy. Quitting, replacing
// the application and coming up again takes less, so one further off is not
// missed.
const soon = 2 * time.Minute

// BusyReport says whether the application can be closed without cutting
// anything off.
type BusyReport struct {
	Busy    bool
	Reasons []BusyReason // the long tasks first
}

// BusyWith is what something is at that must not be cut off.
type BusyWith string

const (
	BusyAsking     BusyWith = "asking"     // waits for an answer or an approval from the user
	BusyAnswering  BusyWith = "answering"  // is answering a message, or about to
	BusyCommands   BusyWith = "commands"   // has commands running that it left behind
	BusyTidying    BusyWith = "tidying"    // is tidying up its memory
	BusyTask       BusyWith = "task"       // a long task is at work
	BusyRoutine    BusyWith = "routine"    // a routine is about to run
	BusyUnreadable BusyWith = "unreadable" // the records cannot be read, so nobody knows. Only from Hold
)

// BusyReason is one thing to wait for. The interface puts it into words.
type BusyReason struct {
	What      BusyWith
	WhaleID   int64
	TaskID    int64 // 0 unless it is a long task
	RoutineID int64 // 0 unless it is a routine about to run
	ThreadID  int64 // 0 unless it is in the thread under a message
	// ForUser says that it waits for the user, and may do so for long.
	ForUser bool
	Whale   string // its name
	Title   string // of the long task or the routine
}

// Busy says what would be cut off if the application closed now: long tasks,
// also those that wait for the user, whales that are answering or tidying up,
// commands they left running, and a routine due within two minutes. A card
// that outlives a restart, such as a proposed whale, does not count.
func (e *Engine) Busy(ctx context.Context) (BusyReport, error) {
	var out BusyReport
	all, err := e.whales.Whales(ctx, true)
	if err != nil {
		return out, err
	}
	names := map[int64]string{}
	for _, w := range all {
		names[w.ID] = w.Name
	}
	e.workStates.Range(func(_, v any) bool {
		s := v.(workState)
		r := BusyReason{WhaleID: s.whale, TaskID: s.task, What: BusyTask, Whale: names[s.whale], Title: s.title}
		switch s.phase {
		case task.Running:
		case task.AwaitingApproval, task.AwaitingAnswer:
			r.ForUser, r.What = true, BusyAsking
		default:
			return true
		}
		out.Reasons = append(out.Reasons, r)
		return true
	})
	slices.SortFunc(out.Reasons, func(a, b BusyReason) int { return cmp.Compare(a.TaskID, b.TaskID) })
	for _, w := range all {
		if at, ok := e.chatsAt.Load(who{whale: w.ID}); ok && at != atRest {
			out.Reasons = append(out.Reasons, BusyReason{WhaleID: w.ID, ForUser: at == BusyAsking, What: at.(BusyWith), Whale: w.Name})
		}
	}
	var aside []BusyReason
	e.chatsAt.Range(func(k, v any) bool {
		if w, at := k.(who), v.(BusyWith); w.thread != 0 && at != atRest {
			aside = append(aside, BusyReason{WhaleID: w.whale, ThreadID: w.thread, ForUser: at == BusyAsking, What: at, Whale: names[w.whale]})
		}
		return true
	})
	slices.SortFunc(aside, func(a, b BusyReason) int { return cmp.Compare(a.ThreadID, b.ThreadID) })
	out.Reasons = append(out.Reasons, aside...)
	now := e.now()
	if near, err := e.routines.UpcomingWithin(ctx, now, soon); err != nil {
		return out, err
	} else if near {
		for _, w := range all {
			list, err := e.routines.List(ctx, w.ID, now)
			if err != nil {
				return out, err
			}
			for _, r := range list {
				if !r.Next.IsZero() && !r.Next.After(now.Add(soon)) {
					out.Reasons = append(out.Reasons, BusyReason{WhaleID: w.ID, RoutineID: r.ID, What: BusyRoutine, Whale: w.Name, Title: r.Title})
				}
			}
		}
	}
	out.Busy = len(out.Reasons) > 0
	return out, nil
}

// Hold keeps anything new from starting, if nothing is under way. When
// something is, busy says what and nothing is held. What comes in while it is
// held waits for release. It is what an updater asks before it closes the
// application.
func (e *Engine) Hold() (release func(), busy []BusyReason) {
	if !e.isOpen() {
		return func() {}, nil
	}
	// The schedule starts runs, so it stands still meanwhile. For everything
	// else the gate is shut first and then looked behind: what got through
	// before shows, and nothing gets through after.
	err := e.schedule.call(e.ctx, func() error {
		e.keeper.bar(true)
		r, err := e.Busy(e.ctx)
		if err != nil {
			busy = []BusyReason{{What: BusyUnreadable}}
			return err
		}
		busy = r.Reasons
		return nil
	})
	if err != nil {
		e.log(fmt.Errorf("engine: hold: %w", err))
	}
	free := func() {
		e.keeper.bar(false)
		for _, c := range e.everyone() {
			c.post(c.next)
		}
		e.schedule.post(e.schedule.look)
	}
	if len(busy) > 0 {
		free()
		return nil, busy
	}
	return sync.OnceFunc(free), nil
}

// atRest is a whale that is at nothing in its chat.
const atRest BusyWith = ""

// at is what a whale is at in its chat.
func (c *conversation) at() BusyWith {
	switch {
	case len(c.asks) > 0:
		return BusyAsking
	case c.round != nil || c.compacting:
		return BusyTidying
	case !c.atRest() || c.waking != nil || c.sending != nil || len(c.outbox) > 0 && !c.e.health.has(NoMemory, c.whale):
		return BusyAnswering
	case len(c.jobs) > 0:
		return BusyCommands
	}
	return atRest
}

// busyNote remembers the last report that was sent out.
type busyNote struct {
	mu   lock
	last BusyReport
}

// noteBusy sends out a change of what the engine is busy with. It is called
// after everything that may have made one.
func (e *Engine) noteBusy() {
	e.busy.mu.Lock()
	defer e.busy.mu.Unlock()
	r, err := e.Busy(e.ctx)
	if err != nil {
		if e.ctx.Err() == nil {
			e.log(fmt.Errorf("engine: busy: %w", err))
		}
		return
	}
	if reflect.DeepEqual(r, e.busy.last) {
		return
	}
	e.busy.last = r
	e.events.emit(Event{Kind: BusyChanged, Busy: &r})
}
