package engine

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/liustack/mywhale/memory"
	"github.com/liustack/mywhale/spend"
)

// Why a round of tidying up is done. They are stored.
const (
	tidyFull      = "full"      // the context is filling up, compaction follows
	tidyRenew     = "renew"     // a new session follows
	tidyAftermath = "compacted" // dsh compacted before we did
)

// Why a session is replaced. They are stored.
const (
	renewPersona = "persona changed"
	renewLost    = "could not be resumed"
	renewErrors  = "errors in a row"
	renewUser    = "the user asked"
	renewAge     = "too old"
)

// round is a turn of tidying up: the whale saves what matters and writes a
// note to itself. The user sees it in Tidies and not in the conversation.
type round struct {
	id      int64
	cause   string
	request string
	text    string // the reply so far, which is the note
	noTimer func()
}

// checkSession sees whether the session at hand is still the right one. It is
// only called at rest.
func (c *conversation) checkSession() {
	s := c.session
	if s == nil || c.renew != "" {
		return
	}
	switch {
	case s.persona != fingerprint(c.pass.preset.Persona):
		c.renew = renewPersona
	case c.e.now().Sub(s.StartedAt) >= c.e.cfg.SessionAge:
		c.renew = renewAge
	}
}

// watchAge looks again when the session gets too old.
func (c *conversation) watchAge() {
	c.ageTimer()
	c.ageTimer = c.e.cfg.Clock.AfterFunc(c.session.StartedAt.Add(c.e.cfg.SessionAge).Sub(c.e.now()), func() { c.post(c.next) })
}

// roundDue says why to tidy up now, if there is a reason. A new session has to
// come before the next message, the rest can wait for a pause.
func (c *conversation) roundDue() string {
	switch {
	case c.renew != "":
		return tidyRenew
	case len(c.outbox) > 0:
		return ""
	case c.full:
		return tidyFull
	case c.aftermath:
		return tidyAftermath
	}
	return ""
}

// filled looks at how full the session is after a step.
func (c *conversation) filled(used, window int64) {
	limit := min(int64(float64(window)*c.e.cfg.ContextShare), c.e.cfg.ContextTokens)
	if c.compacted {
		// What compaction cannot shrink must not have it done over and over.
		c.compacted, c.fullAt = false, 0
		if used >= limit {
			c.fullAt = used + limit/4
		}
	}
	c.full = window > 0 && used >= max(limit, c.fullAt)
}

func (c *conversation) startRound(cause string) {
	ctx := c.e.ctx
	r := &round{cause: cause, noTimer: func() {}}
	c.round = r
	p, _, err := c.e.store.progress(ctx, c.whale)
	if err != nil {
		c.check(err)
		c.endRound(false)
		c.next()
		return
	}
	note := cause
	if cause == tidyRenew {
		note = c.renew
	}
	batch, batchID, err := c.e.memories.NewBatch(ctx, c.whale, "tidy", map[string]string{
		tidyFull: "compaction", tidyRenew: "new session: " + note, tidyAftermath: "compaction by dsh",
	}[cause])
	if err == nil {
		r.id, err = c.e.store.startTidy(ctx, c.whale, note, batchID, p.shown, c.e.now())
	}
	if err != nil {
		c.check(err)
		c.endRound(false)
		c.next()
		return
	}
	spent, err := c.e.spending.UnattendedDay(ctx, c.e.now(), c.e.cfg.Location)
	c.check(err)
	if ok, _ := spend.Check(spend.Limits{UnattendedDay: c.e.cfg.UnwatchedPerDay}, spend.Totals{UnattendedDay: spent}); !ok {
		c.closeRound(tidySkipped)
		c.next()
		return
	}
	c.e.batches.Store(c.whale, batch)
	r.request = fmt.Sprintf("tidy-%d", r.id)
	c.awaiting = r.request
	r.noTimer = c.e.cfg.Clock.AfterFunc(c.e.cfg.TidyTimeout, func() {
		c.post(func() {
			if c.round == r && c.stopping == nil {
				c.halt(&stopping{silent: true})
			}
		})
	})
	prompt := Prompt{Session: c.session.SessionID, RequestID: r.request, Mode: Queue, Text: TidyText}
	c.harness(c.e.cfg.SendTimeout, func(ctx context.Context) error {
		return c.e.cfg.Harness.Send(ctx, prompt)
	}, func(err error) {
		if err == nil || c.round != r || c.turn != nil {
			return
		}
		c.e.log(fmt.Errorf("engine: whale %d: tidy up: %w", c.whale, err))
		c.awaiting = ""
		if c.stopping == nil {
			c.endRound(false)
		}
	})
}

// endRound takes what a round brought and goes on with what it was for.
func (c *conversation) endRound(ok bool) {
	outcome := tidyFailed
	if ok {
		outcome = tidyDone
	}
	c.closeRound(outcome)
}

func (c *conversation) closeRound(outcome string) {
	r := c.round
	c.round = nil
	r.noTimer()
	c.e.batches.Delete(c.whale)
	handoff := ""
	if outcome == tidyDone {
		handoff = strings.TrimSpace(r.text)
	}
	if r.id != 0 {
		c.check(c.e.store.endTidy(c.e.ctx, r.id, c.whale, outcome, handoff, c.e.now()))
	}
	switch r.cause {
	case tidyRenew:
		// Failed or not: what was said and what is open is in our records.
		c.endSession(c.renew, handoff)
	case tidyAftermath:
		c.aftermath = false
	case tidyFull:
		c.full = false
		if outcome == tidyFailed {
			// Better to try once more after the next turn than to compact
			// away what was not saved. dsh compacts by itself in the end.
			if c.tidyFails++; c.tidyFails < 2 {
				return
			}
		}
		c.tidyFails = 0
		c.compact()
	}
}

func (c *conversation) compact() {
	if c.pass.gen != c.attached || c.session == nil {
		return
	}
	c.compacting = true
	id := c.session.SessionID
	ctx, cancel := c.e.timeout(c.e.cfg.CompactTimeout)
	c.e.spawn(func() {
		err := c.e.cfg.Harness.Compact(ctx, id)
		cancel()
		c.post(func() {
			c.compacting = false
			c.compacted = true
			if err != nil {
				c.e.log(fmt.Errorf("engine: whale %d: compact: %w", c.whale, err))
			} else {
				c.renewed()
			}
			c.next()
		})
	})
}

// renewed notes that the session lost its context, so that the next message
// makes up for it.
func (c *conversation) renewed() {
	if c.session != nil && !c.session.renewed {
		c.session.renewed = true
		c.check(c.e.store.setRenewed(c.e.ctx, c.session.ID, true))
	}
}

// endSession leaves the session. The next message opens a new one.
func (c *conversation) endSession(reason, handoff string) {
	c.check(c.e.whales.EndSegment(c.e.ctx, c.session.ID, reason, handoff))
	c.e.sessions.close(c.session.SessionID)
	c.session, c.attached = nil, 0
	c.renew, c.full, c.fullAt, c.compacted, c.aftermath = "", false, 0, false, false
	c.errors, c.tidyFails, c.toldPersona = 0, 0, ""
	c.ageTimer()
}

// ClearHead gives the whale a fresh start when it has lost the thread. The
// conversation and the memories stay.
func (e *Engine) ClearHead(ctx context.Context, whaleID int64) error {
	c, err := e.conversation(whaleID)
	if err != nil {
		return err
	}
	return c.call(ctx, func() error {
		if c.session != nil {
			c.renew = renewUser
		}
		c.post(c.next)
		return nil
	})
}

// Tidy is the record of a round of tidying up.
type Tidy struct {
	ID      int64
	WhaleID int64
	At      time.Time
	Cause   string // "full", "compacted", or why a new session was needed
	Outcome string // "running", "done", "failed" or "skipped"
	Handoff string
	Changes []MemoryChange
}

// Tidies lists the rounds of tidying up, which the conversation does not show,
// the newest first.
func (e *Engine) Tidies(ctx context.Context, whaleID int64, limit int) ([]Tidy, error) {
	rows, err := e.store.tidies(ctx, whaleID, limit)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	since := int64(math.MaxInt64)
	for _, r := range rows {
		since = min(since, r.after)
	}
	all, _, err := e.memories.ChangesSince(ctx, whaleID, since)
	if err != nil {
		return nil, err
	}
	changes := map[int64][]MemoryChange{}
	for _, ch := range all {
		changes[ch.BatchID] = append(changes[ch.BatchID], changeOf(ch))
	}
	out := make([]Tidy, len(rows))
	for i, r := range rows {
		out[i] = Tidy{ID: r.id, WhaleID: whaleID, At: r.startedAt, Cause: r.cause, Outcome: r.outcome, Handoff: r.handoff, Changes: changes[r.batch]}
	}
	return out, nil
}

// UndoTidy takes back everything a round changed, or nothing if some of it was
// changed again since.
func (e *Engine) UndoTidy(ctx context.Context, whaleID, tidyID int64) error {
	rows, err := e.store.tidies(ctx, whaleID, math.MaxInt32)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if r.id != tidyID {
			continue
		}
		if _, err := e.memories.Undo(ctx, r.batch); err != nil {
			return err
		}
		e.memoriesChanged(true, whaleID)
		e.memoriesChanged(false, whaleID)
		return nil
	}
	return memory.ErrNotFound
}
