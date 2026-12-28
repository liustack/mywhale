package engine

import (
	"context"
	"errors"

	"github.com/liustack/mywhale/task"
	"github.com/liustack/mywhale/whale"
)

var (
	// ErrTaskFolderGone keeps a task asleep whose folder is not there any more.
	// It is not looked for elsewhere: the user says where it went.
	ErrTaskFolderGone = errors.New("engine: the folder of this task is gone")
	// ErrTaskCopyGone keeps a task asleep whose copy of the folder was deleted.
	// It is not made again.
	ErrTaskCopyGone = errors.New("engine: the copy this task worked in is gone")
	// ErrTooManyTasks refuses to wake a task while a whale has as many at work
	// as there can be.
	ErrTooManyTasks = errors.New("engine: too many long tasks are at work")
	// ErrTaskEnding refuses to wake a task in the moment it closes. Trying again
	// a moment later works.
	ErrTaskEnding = errors.New("engine: this task is just ending")
)

// TellTask gives what the user says to a long task on its own page, and returns
// it as it is kept in the task's log. One at work hears it at once, as the chat
// does. One that is done is woken for it in its own session and folder, as
// task_continue wakes it. One that was cut off goes on with it. One the user
// stopped refuses it with ErrTaskOver.
func (e *Engine) TellTask(ctx context.Context, id int64, o Outgoing) (Message, error) {
	if err := o.check(); err != nil {
		return Message{}, err
	}
	k, err := e.tasks.Get(ctx, id)
	if err != nil {
		return Message{}, err
	}
	if o.Spots, err = e.spotsNow(k.WhaleID, o.Spots); err != nil {
		return Message{}, err
	}
	return e.sayToTask(ctx, k, func(c *conversation) (Message, bool, error) { return c.heard(o) })
}

// retryTask sends again what the user said on a task's page and the task did
// not get. It goes to that task, as TellTask would send it.
func (e *Engine) retryTask(ctx context.Context, m whale.Message) error {
	k, err := e.tasks.OnCard(ctx, m.CardID)
	if err != nil {
		return err
	}
	_, err = e.sayToTask(ctx, k, func(c *conversation) (Message, bool, error) {
		if err := e.whales.SetSendState(e.ctx, m.ID, whale.StateSending); err != nil {
			return Message{}, false, err
		}
		c.changed(m.ID)
		got, err := e.whales.Message(e.ctx, m.ID)
		if err != nil {
			return Message{}, false, err
		}
		v, err := e.view(e.ctx, got)
		return v, true, err
	})
	return err
}

// sayToTask gives a task what say keeps in its log as being sent.
func (e *Engine) sayToTask(ctx context.Context, k task.Task, say func(c *conversation) (m Message, fresh bool, err error)) (Message, error) {
	switch {
	case k.Phase == task.Stopped:
		return Message{}, ErrTaskOver
	case task.Asleep(k.Phase):
		return e.wakeWith(ctx, k, say)
	}
	var out Message
	err := e.onTask(ctx, k.ID, func(c *conversation) error {
		if err := e.back(e.ctx, c.whale); err != nil {
			return err
		}
		m, fresh, err := say(c)
		if out = m; err != nil || !fresh {
			return err
		}
		if c.work.phase == task.Interrupted {
			if err := c.goAgain("continue", ContinueTaskText, 0); err != nil {
				c.sendState(m.ID, whale.StateFailed)
				return err
			}
		}
		c.outbox = append(c.outbox, userMessage(m.ID))
		c.post(c.next)
		return nil
	})
	return out, err
}

// wakeWith wakes a task that is done for what the user said to it.
func (e *Engine) wakeWith(ctx context.Context, k task.Task, say func(c *conversation) (Message, bool, error)) (Message, error) {
	if err := e.findable(k); err != nil {
		return Message{}, err
	}
	limits, err := e.limits(ctx)
	if err != nil {
		return Message{}, err
	}
	if left, err := e.dayLeft(ctx); err != nil {
		return Message{}, err
	} else if !left {
		return Message{}, ErrOverLimit
	}
	main, err := e.conversation(k.WhaleID)
	if err != nil {
		return Message{}, err
	}
	var w *conversation
	if err := main.call(ctx, func() error {
		if n := e.atWork(k.WhaleID); n >= maxTasks {
			return ErrTooManyTasks
		}
		if e.worker(k.ID) != nil {
			return ErrTaskEnding
		}
		w, err = main.worker(k.ID, true)
		return err
	}); err != nil {
		return Message{}, err
	}
	var out Message
	err = w.call(ctx, func() error {
		if err := e.back(e.ctx, w.whale); err != nil {
			w.dismissWork()
			return err
		}
		m, _, err := say(w)
		if err != nil {
			w.dismissWork()
			return err
		}
		out = m
		if err := w.wakeFor("", m.ID, limits.Task, m.ID); err != nil {
			w.sendState(m.ID, whale.StateFailed)
			return err
		}
		return nil
	})
	return out, err
}

// findable says whether the folder a task works in is still where it was:
// the user's, or the copy of it. One of its own is always there.
func (e *Engine) findable(k task.Task) error {
	if k.Copy != "" {
		if _, err := realFolder(k.Copy); err != nil {
			return ErrTaskCopyGone
		}
		return nil
	}
	if k.WorkDir != e.taskDir(k) {
		if _, err := realFolder(k.WorkDir); err != nil {
			return ErrTaskFolderGone
		}
	}
	return nil
}

// heard keeps what the user said to the task in its log, as being sent. fresh
// is false for a key it already has, which adds nothing.
func (c *conversation) heard(o Outgoing) (m Message, fresh bool, err error) {
	e := c.e
	before, err := e.whales.Before(e.ctx, c.whale, c.work.card, 0, 1)
	if err != nil {
		return m, false, err
	}
	n := c.here(whale.NewMessage{Kind: whale.KindUser, State: whale.StateSending, Body: o.Text, Data: userData{Spots: o.Spots}.raw(), ClientKey: o.Key, Attachments: o.Attachments})
	got, err := e.whales.Append(e.ctx, n)
	if err != nil {
		return m, false, err
	}
	if m, err = e.view(e.ctx, got); err != nil {
		return m, false, err
	}
	if len(before) > 0 && got.ID <= before[0].ID {
		return m, false, nil
	}
	c.emitMessage(MessageAdded, got)
	return m, true, nil
}
