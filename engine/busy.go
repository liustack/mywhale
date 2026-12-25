package engine

import (
	"cmp"
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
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

// BusyReason is one thing to wait for.
type BusyReason struct {
	WhaleID   int64
	TaskID    int64 // 0 unless it is a long task
	RoutineID int64 // 0 unless it is a routine about to run
	ThreadID  int64 // 0 unless it is in the thread under a message
	// ForUser says that it waits for the user, and may do so for long.
	ForUser bool
	Text    string // for the user, such as "小蓝正在做「整理发票」"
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
		r := BusyReason{WhaleID: s.whale, TaskID: s.task, Text: fmt.Sprintf("%s正在做「%s」", names[s.whale], s.title)}
		switch s.phase {
		case task.Running:
		case task.AwaitingApproval, task.AwaitingAnswer:
			r.ForUser, r.Text = true, fmt.Sprintf("%s的「%s」在等你拿主意", names[s.whale], s.title)
		default:
			return true
		}
		out.Reasons = append(out.Reasons, r)
		return true
	})
	slices.SortFunc(out.Reasons, func(a, b BusyReason) int { return cmp.Compare(a.TaskID, b.TaskID) })
	for _, w := range all {
		if at, ok := e.chatsAt.Load(who{whale: w.ID}); ok && at != atRest {
			out.Reasons = append(out.Reasons, BusyReason{WhaleID: w.ID, ForUser: at == atAsking, Text: w.Name + string(at.(chatAt))})
		}
	}
	var aside []BusyReason
	e.chatsAt.Range(func(k, v any) bool {
		if w, at := k.(who), v.(chatAt); w.thread != 0 && at != atRest {
			aside = append(aside, BusyReason{WhaleID: w.whale, ThreadID: w.thread, ForUser: at == atAsking, Text: names[w.whale] + "在消息串里" + string(at)})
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
					out.Reasons = append(out.Reasons, BusyReason{WhaleID: w.ID, RoutineID: r.ID, Text: fmt.Sprintf("例行任务「%s」马上到点", r.Title)})
				}
			}
		}
	}
	out.Busy = len(out.Reasons) > 0
	return out, nil
}

// Hold keeps anything new from starting, if nothing is under way. When
// something is, busy says what, for the user, and nothing is held. What comes
// in while it is held waits for release. It is what an updater asks before it
// closes the application.
func (e *Engine) Hold() (release func(), busy string) {
	if !e.isOpen() {
		return func() {}, ""
	}
	// The schedule starts runs, so it stands still meanwhile. For everything
	// else the gate is shut first and then looked behind: what got through
	// before shows, and nothing gets through after.
	err := e.schedule.call(e.ctx, func() error {
		e.keeper.bar(true)
		r, err := e.Busy(e.ctx)
		if err != nil {
			busy = "记录读不出来，先不重启"
			return err
		}
		texts := make([]string, 0, len(r.Reasons))
		for _, x := range r.Reasons {
			texts = append(texts, x.Text)
		}
		busy = strings.Join(texts, "、")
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
	if busy != "" {
		free()
		return nil, busy
	}
	return sync.OnceFunc(free), ""
}

// chatAt is what a whale is at in its chat, in words that follow its name.
type chatAt string

const (
	atRest      chatAt = ""
	atAsking    chatAt = "在等你拿主意"
	atAnswering chatAt = "正在回话"
	atCommands  chatAt = "还有命令在跑"
	atTidying   chatAt = "在整理记忆"
)

func (c *conversation) at() chatAt {
	switch {
	case len(c.asks) > 0:
		return atAsking
	case c.round != nil || c.compacting:
		return atTidying
	case !c.atRest() || c.waking != nil || c.sending != nil || len(c.outbox) > 0 && !c.e.health.has(NoMemory, c.whale):
		return atAnswering
	case len(c.jobs) > 0:
		return atCommands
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
