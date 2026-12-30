package engine

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/task"
	"github.com/liustack/mywhale/whale"
)

// ErrAtWork refuses to wrap up a whale that still has something in hand: it is
// answering or at a long task, something waits for the user, or it waits for
// another whale or one waits for it.
var ErrAtWork = errors.New("engine: the whale still has something in hand")

// heldBack is an ErrAtWork that says what is in hand.
type heldBack struct{ why BusyWith }

func (a *heldBack) Error() string        { return ErrAtWork.Error() + ": " + string(a.why) }
func (a *heldBack) Is(target error) bool { return target == ErrAtWork }

// HeldBy says what an ErrAtWork says is in hand, "" for any other error.
func HeldBy(err error) BusyWith {
	var held *heldBack
	if errors.As(err, &held) {
		return held.why
	}
	return ""
}

// WrapUp puts a whale away when what it looked after is over. It is Hidden from
// then on, other whales cannot ask it, and its routines stop. Its chat, memory
// and files stay, and it can be looked at. It comes back with the next thing
// the user has it do: a message, a long task to go on with, or a routine.
//
// The routines do not come back with it. Whale.StoppedRoutines says how many
// there are, for the interface to ask, see SettleRoutines.
//
// done says that its goal came true, and it counts as reached: a card that says
// so counts as agreed. Otherwise it is let go, and such a card as turned down.
// The cards of where it is stuck or what slipped close either way. Undo done
// with Unreach.
func (e *Engine) WrapUp(ctx context.Context, id int64, done bool) error {
	return e.wrapUp(ctx, id, done, false)
}

// stopsFor is how long StopAndWrapUp waits for what it stopped, at the most.
// One stop waits StopTimeout for dsh, and then for what dsh is behind with.
const stopsFor = 3

// StopAndWrapUp is WrapUp for a whale that has something in hand, which it
// stops first: its turn, and its long tasks and routines at work, as Stop and
// StopTask do. Once all of that has ended it is put away, and the cards it left
// waiting for the user are cancelled with it. Tasks that were interrupted stay
// as they are, to go on with when it comes back. It waits for the stops, and
// what would not stop is an ErrAtWork that says so, as is waiting for another
// whale or another waiting for it, which it does not cut off. Then it is not
// put away.
func (e *Engine) StopAndWrapUp(ctx context.Context, id int64, done bool) error {
	c, err := e.conversation(id)
	if err != nil {
		return err
	}
	sub := e.events.subscribe()
	defer sub.Close()
	wait, cancel := context.WithTimeout(ctx, stopsFor*e.cfg.StopTimeout)
	defer cancel()
	stopped := map[int64]bool{}
	for {
		err := e.wrapUp(ctx, id, done, true)
		if why := HeldBy(err); why == "" || why == BusyHandoff {
			return err
		}
		if err := e.stopAll(wait, c, stopped); err != nil {
			return err
		}
		if _, ok := sub.Next(wait); !ok {
			return err
		}
	}
}

// stopAll stops a whale's turn and each of its long tasks at work that it did
// not stop before.
func (e *Engine) stopAll(ctx context.Context, c *conversation, stopped map[int64]bool) error {
	err := c.call(ctx, func() error {
		if at := c.at(); at != atRest && at != BusyTidying {
			c.stop()
			c.publish()
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, w := range e.workers(c.whale) {
		err := w.call(ctx, func() error {
			if k := w.work; k.atWork() && !stopped[k.id] {
				stopped[k.id] = true
				w.breakOff(task.Stopped, Notice{Kind: NoticeStopped}, false)
			}
			return nil
		})
		if err != nil && !errors.Is(err, ErrClosed) { // one that ended in between has nothing left to stop
			return err
		}
	}
	return nil
}

// wrapUp is WrapUp. With stop, the cards waiting for the user are no reason to
// keep it, and are cancelled.
func (e *Engine) wrapUp(ctx context.Context, id int64, done, stop bool) error {
	w, err := e.whales.Whale(ctx, id)
	if err != nil {
		return err
	}
	if w.Primary {
		return whale.ErrPrimaryStays
	}
	c, err := e.conversation(id)
	if err != nil {
		return err
	}
	if !e.isOpen() {
		return ErrClosed
	}
	// No routine can come up and no other whale can ask while this runs, so
	// that nothing is given to it that it would never do.
	err = e.schedule.call(ctx, func() error {
		return c.call(e.ctx, func() error {
			e.handing.Lock()
			defer e.handing.Unlock()
			if why, err := c.inHand(stop); err != nil {
				return err
			} else if why != "" {
				return &heldBack{why}
			}
			goals, err := c.goalCards(stop)
			if err != nil {
				return err
			}
			card := int64(0)
			for _, r := range goals {
				if r.Tool == AskReached {
					card = r.ID
				}
			}
			if err := e.whales.WrapUp(e.ctx, id, done, card, func(tx *sql.Tx) error {
				for _, r := range goals {
					status := approval.Cancelled
					if r.Tool == AskReached {
						status = map[bool]approval.Status{true: approval.Allowed, false: approval.Denied}[done]
					}
					if _, err := e.approvals.DecideIn(e.ctx, tx, r.ID, status); err != nil {
						return err
					}
				}
				return e.routines.StopAll(e.ctx, tx, id)
			}); err != nil {
				return err
			}
			for _, r := range goals {
				c.closeRequest(r.ID)
			}
			return nil
		})
	})
	if err != nil {
		return err
	}
	e.events.emit(Event{Kind: WhalesChanged})
	e.routinesChanged(id)
	return nil
}

// inHand says what is left for the whale to do, "" for nothing. Tidying up its
// memory does not count, that can go on. With stop, what is to be stopped comes
// after waiting for another whale, which is not, and cards waiting for the user
// do not count.
func (c *conversation) inHand(stop bool) (BusyWith, error) {
	e := c.e
	if stop {
		if open, err := e.store.handoffs(e.ctx, `WHERE (from_whale = ? OR to_whale = ?) AND status = ?`, c.whale, c.whale, HandoffOpen); err != nil || len(open) > 0 {
			return BusyHandoff, err
		}
	}
	if at := c.at(); at != atRest && at != BusyTidying {
		return BusyAnswering, nil
	}
	busy := BusyWith("")
	e.workStates.Range(func(_, v any) bool {
		if s := v.(workState); s.whale == c.whale && atWork(s.phase) {
			if busy = BusyTask; s.look {
				busy = BusyTrial
			}
		}
		return busy == ""
	})
	if busy != "" {
		return busy, nil
	}
	all, err := e.approvals.Pending(e.ctx)
	if err != nil {
		return "", err
	}
	if !stop && slices.ContainsFunc(all, func(r approval.Request) bool { return r.WhaleID == c.whale && !aboutGoal(r) }) {
		return BusyAsking, nil
	}
	open, err := e.store.handoffs(e.ctx, `WHERE (from_whale = ? OR to_whale = ?) AND status = ?`, c.whale, c.whale, HandoffOpen)
	if err != nil || len(open) == 0 {
		return "", err
	}
	return BusyHandoff, nil
}

// aboutGoal reports a card of what became of a whale's goal. It is no reason
// not to archive it: archiving settles it.
func aboutGoal(r approval.Request) bool {
	return r.Standing && (r.Tool == AskReached || tellsOnly(r.Tool))
}

// goalCards are the cards of the whale's goal that wait for the user, with
// all the others too.
func (c *conversation) goalCards(all bool) ([]approval.Request, error) {
	out, err := c.e.approvals.Pending(c.e.ctx)
	return slices.DeleteFunc(out, func(r approval.Request) bool { return r.WhaleID != c.whale || !all && !aboutGoal(r) }), err
}

// Unreach takes back that a whale's goal was reached, when that came of
// archiving it as done. What the user agreed to on a card stays.
func (e *Engine) Unreach(ctx context.Context, id int64) error {
	if err := e.whales.Unreach(ctx, id); err != nil {
		return err
	}
	return e.whalesChanged(ctx)
}

// back brings a whale back that was wrapped up, before it does something for
// the user.
func (e *Engine) back(ctx context.Context, id int64) error {
	was, err := e.whales.ComeBack(ctx, id)
	if was {
		e.events.emit(Event{Kind: WhalesChanged})
	}
	return err
}

// ComeBack takes a whale out again that was wrapped up, with nothing for it to
// do. Its routines stay stopped until SettleRoutines.
func (e *Engine) ComeBack(ctx context.Context, id int64) error { return e.back(ctx, id) }

// SettleRoutines is the answer of the user to whether the routines go on that
// stopped when the whale was wrapped up. Either way Whale.StoppedRoutines is 0
// afterwards. Times that passed and files that came meanwhile are not made up.
func (e *Engine) SettleRoutines(ctx context.Context, whaleID int64, goOn bool) error {
	if goOn {
		if err := e.back(ctx, whaleID); err != nil {
			return err
		}
		all, err := e.routines.List(ctx, whaleID, e.now())
		if err != nil {
			return err
		}
		for _, r := range all { // one the user paused is looked at again when that ends
			if err := e.passOver(ctx, r.Routine); err != nil {
				return err
			}
		}
	}
	if err := e.routines.Settle(ctx, whaleID, goOn); err != nil {
		return err
	}
	e.events.emit(Event{Kind: WhalesChanged})
	e.routinesChanged(whaleID)
	return nil
}
