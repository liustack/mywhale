package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"time"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/task"
	"github.com/liustack/mywhale/whale"
)

// NotificationKind is a sort of notification.
type NotificationKind string

const (
	NotifyNeedsYou    NotificationKind = "needs_you"    // something waits for the user
	NotifyTaskDone    NotificationKind = "task_done"    // a long task was closed as done
	NotifyTaskFailed  NotificationKind = "task_failed"  // or did not get there
	NotifyRoutineDone NotificationKind = "routine_done" // a run of a routine was closed as done
	NotifyOverLimit   NotificationKind = "over_limit"   // work was stopped at a limit
	NotifyReminder    NotificationKind = "reminder"     // what the user wanted to be told at a time
)

// NotificationSwitches are the kinds the user can mute, in the order to show
// them. The others go with one of them.
var NotificationSwitches = []NotificationKind{NotifyNeedsYou, NotifyTaskDone, NotifyRoutineDone}

// under gives the switch a kind goes with. What failed and what stopped at a
// limit wait for the user as much as a question does: nothing goes on until
// they look. A reminder is for them to act on, and is none of what a whale did.
func (k NotificationKind) under() NotificationKind {
	switch k {
	case NotifyTaskFailed, NotifyOverLimit, NotifyReminder:
		return NotifyNeedsYou
	}
	return k
}

// off gives the switch to offer on a notification of the kind. What waits for
// the user has none: approvals, failures, limits and reminders share a switch,
// and one stray click must not hide them all.
func (k NotificationKind) off() NotificationKind {
	if on := k.under(); on != NotifyNeedsYou {
		return on
	}
	return ""
}

// Notification is what the system shows outside the window.
type Notification struct {
	Kind  NotificationKind
	Whale string  // its name, empty when they are of several
	About []About // the things it stands for, the oldest first
	// Off is the switch the user can turn off on the notification itself, one
	// of the NotificationSwitches, or empty when it is to be found in the
	// settings only.
	Off NotificationKind
	// Offer is what the user can settle on the notification itself, with Press.
	// It is about the Ask in About, which is then the only thing there.
	Offer Offer
	// Reply says that they can answer in words of their own on it, with a
	// PressReply, besides what there is in Offer. Only a question takes words.
	Reply bool
	// Where a click leads: the message in the chat of the whale, or with
	// WhaleID 0, as they are of several, to the list.
	WhaleID   int64
	MessageID int64
	TaskID    int64
}

// About is one thing a notification tells of. Exactly one of Ask, Outcome, Over
// and Told is set. The interface puts it into words.
type About struct {
	Whale   string   // its name
	Ask     *Ask     // it waits for the user
	Outcome *Outcome // a long task ended
	Over    *Spending
	Told    *Run   // a reminder, or that no files came in time
	Title   string // with Over, the routine that did not begin, empty for the whale itself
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

// ErrNotificationKind refuses a kind that has no switch.
var ErrNotificationKind = errors.New("engine: no switch for this kind of notification")

const settingMuted = "muted"

// Mute keeps the notifications under one of the NotificationSwitches from
// being shown, or lets them again.
func (e *Engine) Mute(ctx context.Context, kind NotificationKind, on bool) error {
	if !slices.Contains(NotificationSwitches, kind) {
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

// heads is one thing the user should know of. Its About has that one.
type heads struct {
	Notification
	ask  int64 // the request it is about, 0 for none
	halt int64 // the task that was interrupted, which it is about, 0 for none
	day  bool  // nothing began or went on as the day's limit is reached, which is told once a day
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
	if slices.Contains(muted, kind.under()) {
		return
	}
	whales := map[int64]bool{}
	var left []heads
	offer, reply := OfferNone, false // of the last one left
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
		offer, reply = OfferNone, false
		if h.ask != 0 {
			r, err := n.e.approvals.Get(n.e.ctx, h.ask)
			if err != nil || r.Status != approval.Pending || !r.Later.IsZero() {
				continue
			}
			offer, reply = n.e.offer(r), takesWords(r)
		}
		if h.halt != 0 {
			k, err := n.e.tasks.Get(n.e.ctx, h.halt)
			if err != nil || k.Phase != task.Interrupted {
				continue // it went on, or was given up
			}
		}
		whales[w.ID] = true
		h.Whale = w.Name
		left = append(left, h)
	}
	if len(left) == 0 {
		return
	}
	out := left[len(left)-1].Notification
	out.About, out.Off = nil, kind.off()
	for _, h := range left {
		about := h.About[0]
		about.Whale = h.Whale
		out.About = append(out.About, about)
	}
	if len(left) > 1 {
		out.MessageID, out.TaskID = 0, 0
	} else {
		out.Offer, out.Reply = offer, reply
	}
	if len(whales) > 1 {
		out.WhaleID, out.Whale = 0, ""
	}
	n.next[kind] = n.e.now().Add(notifyPause)
	if err := n.e.cfg.Notifier.Notify(n.e.ctx, out); err != nil {
		fail(err)
	}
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
	a, err := viewAsk(r)
	if err != nil {
		c.check(err)
		return
	}
	a.MessageID = message
	c.e.notices.tell(heads{ask: r.ID, Notification: Notification{
		Kind: NotifyNeedsYou, About: []About{{Ask: &a}}, WhaleID: r.WhaleID, TaskID: r.TaskID, MessageID: message,
	}})
}

// parting tells how a long task ended, unless the user ended it, or closed
// the application on it. One that was interrupted waits for them to say
// whether it goes on, as a question does.
func parting(k task.Task, why *Notice) (NotificationKind, bool) {
	done := k.Phase == task.Verified || k.Phase == task.Claimed
	switch {
	case why != nil && why.Kind == NoticeOverLimit:
		return NotifyOverLimit, true
	case k.Phase == task.Stopped, why != nil && why.Kind == NoticeQuit:
		return "", false
	case k.Phase == task.Interrupted:
		return NotifyNeedsYou, true
	case !done:
		return NotifyTaskFailed, true
	case k.Origin.RoutineRunID != 0:
		return NotifyRoutineDone, true
	}
	return NotifyTaskDone, true
}
