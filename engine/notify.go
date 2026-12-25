package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/task"
	"github.com/liustack/mywhale/whale"
)

// NotificationKind is a sort of notification, which the user can mute.
type NotificationKind string

const (
	NotifyNeedsYou    NotificationKind = "needs_you"    // something waits for the user
	NotifyTaskDone    NotificationKind = "task_done"    // a long task was closed as done
	NotifyTaskFailed  NotificationKind = "task_failed"  // or did not get there
	NotifyRoutineDone NotificationKind = "routine_done" // a run of a routine has ended
	NotifyOverLimit   NotificationKind = "over_limit"   // work was stopped at a limit
)

// NotificationKinds are all there are, in the order to show them.
var NotificationKinds = []NotificationKind{NotifyNeedsYou, NotifyTaskDone, NotifyTaskFailed, NotifyRoutineDone, NotifyOverLimit}

// Notification is what the system shows outside the window.
type Notification struct {
	Kind  NotificationKind
	Title string // the whale, or how many things there are
	Text  string
	Count int // of things it stands for
	// Where a click leads: the message in the chat of the whale, or with
	// WhaleID 0, as they are of several, to the list.
	WhaleID   int64
	MessageID int64
	TaskID    int64
	ThreadID  int64 // the message whose thread it is in, 0 for the chat
}

// Notifier shows notifications. The engine calls it from one goroutine at a
// time, and only with what the user has not muted and is not looking at.
type Notifier interface {
	Notify(ctx context.Context, n Notification) error
}

const (
	// gather is how long the first of a sort waits for others.
	gather = 3 * time.Second
	// notifyPause is the least time between two of a sort.
	notifyPause = time.Minute
)

// ErrNotificationKind refuses a sort there is not.
var ErrNotificationKind = errors.New("engine: unknown kind of notification")

const settingMuted = "muted"

// Mute keeps notifications of a sort from being shown, or lets them again.
func (e *Engine) Mute(ctx context.Context, kind NotificationKind, on bool) error {
	if !slices.Contains(NotificationKinds, kind) {
		return ErrNotificationKind
	}
	e.settingMu.Lock()
	defer e.settingMu.Unlock()
	muted, err := e.muted(ctx)
	if err != nil {
		return err
	}
	muted = slices.DeleteFunc(muted, func(k NotificationKind) bool { return k == kind })
	if on {
		muted = append(muted, kind)
	}
	return e.store.set(ctx, settingMuted, muted)
}

func (e *Engine) muted(ctx context.Context) (muted []NotificationKind, err error) {
	return muted, e.store.setting(ctx, settingMuted, &muted)
}

// SetFocus says which whale the user is looking at, in a window that is in
// front. 0 is none.
func (e *Engine) SetFocus(whaleID int64) { e.notices.focus.Store(whaleID) }

// notifications gathers what is to be shown, and leaves out what the user does
// not want or need to be told by the time it is.
type notifications struct {
	*actor
	e       *Engine
	focus   atomic.Int64
	waiting map[NotificationKind][]heads
	timers  map[NotificationKind]func()
	next    map[NotificationKind]time.Time // not before
	dayTold string                         // the day the limit of the day was last told
}

// heads is one thing the user should know of.
type heads struct {
	Notification
	ask int64 // the request it is about, 0 for none
	day bool  // nothing began or went on as the day's limit is reached, which is told once a day
}

func newNotifications(e *Engine) *notifications {
	return &notifications{
		actor: newActor(), e: e, waiting: map[NotificationKind][]heads{},
		timers: map[NotificationKind]func(){}, next: map[NotificationKind]time.Time{},
	}
}

// tell takes one more thing.
func (n *notifications) tell(h heads) {
	if n.e.cfg.Notifier == nil {
		return
	}
	n.post(func() {
		// Where the user is looking now is what counts, not where they are
		// once it would be shown.
		if n.focus.Load() == h.WhaleID {
			return
		}
		if h.day {
			today := n.e.now().In(n.e.cfg.Location).Format(time.DateOnly)
			if n.dayTold == today {
				return
			}
			n.dayTold = today
		}
		n.waiting[h.Kind] = append(n.waiting[h.Kind], h)
		if n.timers[h.Kind] != nil {
			return
		}
		wait := max(gather, n.next[h.Kind].Sub(n.e.now()))
		n.timers[h.Kind] = n.e.cfg.Clock.AfterFunc(wait, func() {
			n.post(func() {
				n.timers[h.Kind] = nil
				n.show(h.Kind)
			})
		})
	})
}

func (n *notifications) show(kind NotificationKind) {
	all := n.waiting[kind]
	delete(n.waiting, kind)
	fail := func(err error) { n.e.log(fmt.Errorf("engine: notification %s: %w", kind, err)) }
	muted, err := n.e.muted(n.e.ctx)
	if err != nil {
		fail(err)
		return
	}
	if slices.Contains(muted, kind) {
		return
	}
	names := map[int64]string{}
	var left []heads
	for _, h := range all {
		w, err := n.e.whales.Whale(n.e.ctx, h.WhaleID)
		if errors.Is(err, whale.ErrWhaleNotFound) {
			continue
		}
		if err != nil {
			fail(err)
			return
		}
		if !w.Notify || n.focus.Load() == h.WhaleID {
			continue
		}
		if h.ask != 0 {
			if r, err := n.e.approvals.Get(n.e.ctx, h.ask); err != nil || r.Status != approval.Pending {
				continue
			}
		}
		names[w.ID] = w.Name
		left = append(left, h)
	}
	if len(left) == 0 {
		return
	}
	out := left[len(left)-1].Notification
	out.Count, out.Title = len(left), names[out.WhaleID]
	if len(left) > 1 {
		out.MessageID, out.TaskID, out.ThreadID = 0, 0, 0
		var lines []string
		for _, h := range left {
			line := oneLine(h.Text)
			if len(names) > 1 {
				line = names[h.WhaleID] + "：" + line
			}
			lines = append(lines, cut(line, 60))
		}
		out.Text = strings.Join(lines, "\n")
		out.Title = fmt.Sprintf("%s：%d 件", out.Title, len(left))
		if len(names) > 1 {
			out.WhaleID, out.Title = 0, fmt.Sprintf(mergedTitle[kind], len(left))
		}
	}
	n.next[kind] = n.e.now().Add(notifyPause)
	if err := n.e.cfg.Notifier.Notify(n.e.ctx, out); err != nil {
		fail(err)
	}
}

var mergedTitle = map[NotificationKind]string{
	NotifyNeedsYou: "%d 件事等你拿主意", NotifyTaskDone: "%d 件长活做完了", NotifyTaskFailed: "%d 件长活没做完",
	NotifyRoutineDone: "%d 件例行任务跑完了", NotifyOverLimit: "%d 件活花到上限停了",
}

func (n *notifications) shut() {
	n.post(func() {
		for _, stop := range n.timers {
			if stop != nil {
				stop()
			}
		}
	})
	n.close()
	<-n.done
}

// needsUser tells of a new card. message is where it is.
func (c *conversation) needsUser(r approval.Request, message int64) {
	text := r.Summary
	if text == "" {
		text = (&call{tool: r.Tool, args: json.RawMessage(r.Detail)}).String()
	}
	c.e.notices.tell(heads{ask: r.ID, Notification: Notification{
		Kind: NotifyNeedsYou, Text: cut(oneLine(text), 200), WhaleID: r.WhaleID, TaskID: r.TaskID, ThreadID: r.ThreadID, MessageID: message,
	}})
}

// parting tells how a long task ended, unless the user ended it, or closed
// the application on it.
func parting(k task.Task, why *Notice) (NotificationKind, bool) {
	run := k.Origin.RoutineRunID != 0
	switch {
	case why != nil && why.Kind == NoticeOverLimit:
		return NotifyOverLimit, true
	case k.Phase == task.Stopped, why != nil && why.Kind == NoticeQuit:
		return "", false
	case run:
		return NotifyRoutineDone, true
	case k.Phase == task.Verified, k.Phase == task.Claimed:
		return NotifyTaskDone, true
	}
	return NotifyTaskFailed, true
}
