package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"time"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/routine"
	"github.com/liustack/mywhale/task"
	"github.com/liustack/mywhale/whale"
)

// Away is what came of the work of a whale while the user was not in its chat.
// It is counted from what is recorded, no whale writes it.
type Away struct {
	// After is the last message from before they left. What came is below it.
	After   int64
	Threads Came // long tasks that came to a result, proven or only claimed
	Runs    Came // runs of routines that got done, reminders among them
	Failed  Came // of either, what did not get done, unless the user stopped it
	// Waiting are the requests that came and still wait for the user, the
	// oldest first. Those they put off are not among them.
	Waiting []int64
	// Halted are the long tasks that were interrupted meanwhile and still are,
	// the oldest first: they wait for the user too, see Engine.Halted.
	Halted []int64
}

// None says that nothing came.
func (a Away) None() bool {
	return a.Threads.Count+a.Runs.Count+a.Failed.Count+len(a.Waiting)+len(a.Halted) == 0
}

// Came is how many things of a sort came, and the message of the first.
type Came struct {
	Count int
	First int64
}

func (c *Came) one(message int64) {
	if c.Count++; c.Count == 1 {
		c.First = message
	}
}

// awayFor is how long the first of what came has to be there. Someone who only
// looked into another chat was not away.
const awayFor = 10 * time.Minute

// Seen says that the user is in the chat of a whale, or was until now, and has
// seen all there is. It gives what came since they were last there, zero when
// nothing did.
func (e *Engine) Seen(ctx context.Context, whaleID int64) (out Away, err error) {
	c, err := e.conversation(whaleID)
	if err != nil {
		return out, err
	}
	return out, c.call(ctx, func() error {
		u, err := e.whales.Unseen(e.ctx, whaleID, whale.KindTask, whale.KindRoutine, whale.KindApproval, whale.KindQuestion)
		if err != nil || u.Newest == 0 {
			return err
		}
		if out, err = e.cameAway(e.ctx, u); err != nil {
			return err
		}
		if err := e.whales.MarkRead(e.ctx, whaleID, u.Newest); err != nil {
			return err
		}
		c.unseen = false
		c.publish()
		e.events.emit(Event{Kind: WhalesChanged})
		return nil
	})
}

func (e *Engine) cameAway(ctx context.Context, u whale.Unseen) (Away, error) {
	ms, out := u.Messages, Away{After: u.After}
	var since time.Time
	count := func(m whale.Message, c *Came) {
		c.one(m.ID)
		if since.IsZero() || m.CreatedAt.Before(since) {
			since = m.CreatedAt
		}
	}
	last := lastEnds(ms)
	for _, m := range ms {
		switch m.Kind {
		case whale.KindTask:
			if last[m.Ref] != m.ID {
				continue // where it began, or an earlier end
			}
			k, notice, err := e.ending(ctx, m)
			if err != nil {
				return Away{}, err
			}
			if k.Phase == task.Interrupted {
				if !k.Later.IsZero() {
					continue // put off: not now, as a card put off is not
				}
				out.Halted = append(out.Halted, k.ID)
				if since.IsZero() || m.CreatedAt.Before(since) {
					since = m.CreatedAt
				}
				continue
			}
			switch kind, tells := parting(k, notice); {
			case !tells:
			case kind == NotifyRoutineDone:
				count(m, &out.Runs)
			case kind == NotifyTaskDone:
				count(m, &out.Threads)
			default:
				count(m, &out.Failed)
			}
		case whale.KindRoutine:
			var r Run
			if err := json.Unmarshal(m.Data, &r); err != nil {
				return Away{}, err
			}
			switch {
			case r.TaskID != 0: // told by the end of the task
			case r.Status == routine.StatusDone:
				count(m, &out.Runs)
			case r.Outcome != nil:
				count(m, &out.Failed)
			}
		case whale.KindApproval, whale.KindQuestion:
			r, err := e.approvals.Get(ctx, m.Ref)
			if err != nil {
				return Away{}, err
			}
			if r.Status == approval.Pending && r.Later.IsZero() {
				out.Waiting = append(out.Waiting, r.ID)
				if since.IsZero() || m.CreatedAt.Before(since) {
					since = m.CreatedAt
				}
			}
		}
	}
	if since.IsZero() || e.now().Sub(since) < awayFor {
		return Away{}, nil
	}
	return out, nil
}

// lastEnds gives the last end of each long task among these messages. One that
// was woken again ends more than once, and the last end is how it went.
func lastEnds(ms []whale.Message) map[int64]int64 {
	last := map[int64]int64{}
	for _, m := range ms {
		if m.Kind == whale.KindTask && len(m.Data) > 0 {
			last[m.Ref] = m.ID
		}
	}
	return last
}

// ending is a long task as it was at an end of it in the chat, and why it ended.
// One that is interrupted now is as it is now: it waits for the user.
func (e *Engine) ending(ctx context.Context, m whale.Message) (task.Task, *Notice, error) {
	k, err := e.tasks.Get(ctx, m.Ref)
	if err != nil {
		return task.Task{}, nil, err
	}
	var d outcomeData
	if err := json.Unmarshal(m.Data, &d); err != nil {
		return task.Task{}, nil, err
	}
	if k.Phase != task.Interrupted {
		k.Phase = cmp.Or(d.Phase, k.Phase) // as the task may have gone on since
	}
	return k, d.Notice, nil
}
