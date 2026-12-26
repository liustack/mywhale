package engine

import (
	"context"
	"database/sql"
	"errors"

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

// WrapUp puts a whale away when what it looked after is over. It is Hidden from
// then on, other whales cannot ask it, and its routines stop. Its chat, memory
// and files stay, and it can be looked at. It comes back with the next thing
// the user has it do: a message, a long task to go on with, or a routine.
//
// The routines do not come back with it. Whale.StoppedRoutines says how many
// there are, for the interface to ask, see SettleRoutines.
func (e *Engine) WrapUp(ctx context.Context, id int64) error {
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
			if why, err := c.inHand(); err != nil {
				return err
			} else if why != "" {
				return &heldBack{why}
			}
			return e.whales.WrapUp(e.ctx, id, func(tx *sql.Tx) error { return e.routines.StopAll(e.ctx, tx, id) })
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
// memory does not count, that can go on.
func (c *conversation) inHand() (BusyWith, error) {
	e := c.e
	if at := c.at(); at != atRest && at != BusyTidying {
		return BusyAnswering, nil
	}
	busy := false
	e.workStates.Range(func(_, v any) bool {
		s := v.(workState)
		busy = busy || s.whale == c.whale && (s.phase == task.Running || s.phase == task.AwaitingApproval || s.phase == task.AwaitingAnswer)
		return !busy
	})
	if busy {
		return BusyTask, nil
	}
	waiting, err := e.approvals.PendingCounts(e.ctx)
	if err != nil {
		return "", err
	}
	if waiting[c.whale] > 0 {
		return BusyAsking, nil
	}
	open, err := e.store.handoffs(e.ctx, `WHERE (from_whale = ? OR to_whale = ?) AND status = ?`, c.whale, c.whale, HandoffOpen)
	if err != nil || len(open) == 0 {
		return "", err
	}
	return BusyHandoff, nil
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
