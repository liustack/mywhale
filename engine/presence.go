package engine

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/liustack/mywhale/whale"
)

// Whether the user is with a whale, for when the inbox may begin a turn of its
// own. Only what the app sees anyway counts: which whale the user looks at
// (SetFocus), when its draft last changed (SaveDraft), and when they last said
// something to it. A turn of the user that runs or waits comes first in any
// case, see answerDoor.
const (
	// spokeLately is how long after the user said something the whale does not
	// begin by itself, so as not to break in while they read its answer.
	spokeLately = time.Minute
	// typingIdle is how long a draft has to stay as it is before the user counts
	// as no longer typing.
	typingIdle = 30 * time.Second
	// typingAtMost is how long after a doorbell came the whale waits for the user
	// to stop typing.
	typingAtMost = 10 * time.Minute
)

// drafts is when the draft of each whale last changed, and whether it is empty.
type drafts struct {
	mu   sync.Mutex
	seen map[int64]draftSeen
}

type draftSeen struct {
	at    time.Time
	empty bool
}

func (d *drafts) set(whaleID int64, at time.Time, empty bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.seen == nil {
		d.seen = map[int64]draftSeen{}
	}
	d.seen[whaleID] = draftSeen{at: at, empty: empty}
}

func (d *drafts) of(whaleID int64) draftSeen {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.seen[whaleID]
}

// SaveDraft keeps what is in the box of a whale: words and files. Empty
// forgets it.
func (e *Engine) SaveDraft(ctx context.Context, whaleID int64, d Draft) error {
	if err := e.whales.SaveDraft(ctx, whaleID, d); err != nil {
		return err
	}
	e.drafts.set(whaleID, e.now(), d.Empty())
	e.lookAtDoor(whaleID)
	return nil
}

// SetFocus says which whale the user is looking at, in a window that is in
// front. 0 is none.
func (e *Engine) SetFocus(whaleID int64) {
	if was := e.notices.focus.Swap(whaleID); was != whaleID && was != 0 {
		e.lookAtDoor(was)
	}
}

// lookAtDoor has a whale see whether it may begin a turn for its inbox now.
func (e *Engine) lookAtDoor(whaleID int64) {
	if c := e.of(who{whale: whaleID}); c != nil {
		c.post(func() {
			if c.rung {
				c.next()
			}
		})
	}
}

// notBefore is when a turn for the inbox may begin, as far as the user is
// concerned, and why not before. since is when the first of what waits came in.
func (c *conversation) notBefore(since time.Time) (time.Time, Door, error) {
	var at time.Time
	why := DoorSpoke
	m, err := c.lastUserMessage("")
	switch {
	case err == nil:
		at = m.CreatedAt.Add(spokeLately)
	case !errors.Is(err, whale.ErrMessageNotFound):
		return at, "", err
	}
	if d := c.e.drafts.of(c.whale); c.e.notices.focus.Load() == c.whale && !d.empty && !d.at.IsZero() {
		if idle := d.at.Add(typingIdle); idle.After(at) {
			at, why = idle, DoorTyping
		}
		if most := since.Add(typingAtMost); at.After(most) {
			at = most
		}
	}
	return at, why, nil
}

// doorAt has the whale look at its inbox again at a time, waiting for the user
// meanwhile.
func (c *conversation) doorAt(at time.Time, why Door) {
	c.stopDoorTimer()
	c.presence = why
	c.doorTimer = c.e.cfg.Clock.AfterFunc(at.Sub(c.e.now()), func() {
		c.post(func() {
			c.doorTimer = nil
			c.next()
		})
	})
}

func (c *conversation) stopDoorTimer() {
	if c.doorTimer != nil {
		c.doorTimer()
		c.doorTimer = nil
	}
}
