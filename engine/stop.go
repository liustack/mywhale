package engine

import (
	"context"
	"slices"

	"github.com/liustack/mywhale/tools/toolname"
)

// stopping is a stop under way.
type stopping struct {
	silent   bool // not asked for by the user
	asked    bool // Stop has been called
	returned bool // and has come back
	left     []string
	err      error
	waiting  bool // for signals that are behind
	waited   bool
	ended    []*turn
}

// Stop ends what a whale is doing: its turn, the commands it left running, and
// messages not sent yet. Its long tasks go on, see StopTask. It returns at once. Status.Stopping
// holds until everything is confirmed to have ended, and a notice then says
// what was done before, or what could not be ended.
func (e *Engine) Stop(ctx context.Context, whaleID int64) error {
	c, err := e.conversation(whaleID)
	if err != nil {
		return err
	}
	return c.call(ctx, func() error {
		c.stop()
		c.publish()
		return nil
	})
}

func (c *conversation) stop() {
	c.withdraw()
	c.quiet = true
	c.leaveAsides()
	if c.atRest() && c.waking == nil && c.sending == nil && len(c.jobs) == 0 {
		return
	}
	if c.stopping == nil {
		c.halt(&stopping{silent: c.round != nil})
	}
}

func (c *conversation) halt(s *stopping) {
	c.stopping = s
	c.cancelAsks()
	c.refuseComputer()
	if c.calling != nil {
		// The message may have got through all the same, so dsh is asked to
		// stop once the call is back.
		c.calling()
		return
	}
	c.askStop()
}

func (c *conversation) askStop() {
	s := c.stopping
	s.asked = true
	if c.session == nil {
		c.endStop(s)
		return
	}
	id := c.session.SessionID
	ctx, cancel := c.e.timeout(c.e.cfg.StopTimeout)
	c.e.spawn(func() {
		left, err := c.e.cfg.Harness.Stop(ctx, id)
		cancel()
		c.post(func() {
			if c.stopping != s {
				return
			}
			s.returned, s.left, s.err = true, left, err
			c.settleStop()
		})
	})
}

// settleStop ends the stop if there is proof that everything has ended: dsh
// says so, and its signals agree.
func (c *conversation) settleStop() {
	s := c.stopping
	if s == nil || !s.returned {
		return
	}
	if s.err == nil && len(s.left) == 0 && !s.waited && (c.turn != nil || len(c.jobs) > 0 || c.unreadLeft()) {
		if !s.waiting {
			s.waiting = true
			c.e.cfg.Clock.AfterFunc(c.e.cfg.StopGrace, func() {
				c.post(func() {
					s.waited = true
					if c.stopping == s {
						c.settleStop()
					}
				})
			})
		}
		return
	}
	c.endStop(s)
}

func (c *conversation) unreadLeft() bool {
	return slices.ContainsFunc(c.unread, func(u *unread) bool { return !u.adrift })
}

// giveBack ends the wait for the whale to read what dsh has.
func (c *conversation) giveBack() {
	all := c.unread
	c.unread = nil
	for _, u := range all {
		c.undelivered(u.outgoing)
	}
}

// letDrift stops counting on dsh for the messages it has.
func (c *conversation) letDrift() {
	for _, u := range c.unread {
		u.adrift = true
	}
}

func (c *conversation) endStop(s *stopping) {
	defer c.publish()
	c.stopping = nil
	c.awaiting = ""
	c.wokeUp()
	if s.err == nil {
		// Stop throws them away. Had dsh not said so, this errs on the safe
		// side: the user can send them again.
		c.giveBack()
	}
	c.letDrift()
	if c.turn != nil {
		c.closeGates(c.turn) // it could not be stopped, and goes on
	}
	left := slices.Concat(s.left, c.jobNames())
	slices.Sort(left)
	left = slices.Compact(left)
	if c.work != nil {
		c.workStopped(s, left)
		c.next()
		return
	}
	ended := s.ended
	if c.turn != nil {
		ended = append(ended, c.turn)
	}
	var did []string
	for _, t := range ended {
		for _, k := range t.order {
			if k.done && !k.failed && !toolname.Loads(k.tool) {
				did = append(did, k.String())
			}
		}
	}
	switch {
	case len(left) > 0 || c.turn != nil || s.err != nil:
		n := Notice{Kind: NoticeNotStopped, Did: did, Left: left, Apps: touched(ended)}
		if s.err != nil {
			n.Detail = s.err.Error()
		}
		c.notice(n, "")
	case !s.silent:
		c.notice(Notice{Kind: NoticeStopped, Did: did, Apps: touched(ended)}, "")
	}
	if c.round != nil && c.turn == nil {
		c.endRound(false)
	}
	c.next()
}
