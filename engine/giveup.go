package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/routine"
)

// AskRoutine is the card of a routine that was turned off as its runs kept
// failing. Allowing it turns the routine on again, with a run right away.
// Denying it leaves the routine off. It is one of the standing requests, see
// AskNewWhale, although no whale asked.
const AskRoutine = "routine_stopped"

// failuresBeforeStop is how many runs in a row have to fail for their routine
// to be turned off.
const failuresBeforeStop = 3

// StoppedRoutine says which routine was turned off, and over what.
type StoppedRoutine struct {
	ID    int64     `json:"routine_id"`
	Title string    `json:"title"`
	Since time.Time `json:"since"` // when the first of the runs was due
	Times int       `json:"times"`
	Last  Outcome   `json:"last"` // how the last of them went
}

// failed says whether a run that ended was a failure of its routine. What waiting
// helps with is none: trouble on the way to the model, and the limit of the
// day. Nor is what the user did, or what cut the run off from outside.
func failed(status routine.Status, how *Outcome) bool {
	if status == routine.StatusFailed {
		return true
	}
	if status != routine.StatusInterrupted && status != routine.StatusOverCap || how == nil || how.Why == nil {
		return false
	}
	switch why := how.Why; why.Kind {
	case NoticeFailed:
		return !passes(why.Problem)
	case NoticeOverLimit:
		return why.Over == nil || why.Over.Limit != LimitDay
	}
	return false
}

// passes says whether a problem goes away by itself.
func passes(p Problem) bool { return p == Offline || p == RateLimited || p == ServerError }

// failures counts the runs in a row that failed, up to the newest, and says
// when the first of them was due. A run that went well ends the row, and so
// does the user turning the routine on again. all has the newest first.
func failures(all []routine.Run) (n int, since time.Time, err error) {
	for _, r := range all {
		if r.Status == routine.StatusDone {
			break
		}
		var how *Outcome
		if r.Note != "" {
			if err := json.Unmarshal([]byte(r.Note), &how); err != nil {
				return 0, since, err
			}
		}
		if failed(r.Status, how) {
			n, since = n+1, r.DueAt
		}
		if r.Trigger == routine.TriggerResumed {
			break
		}
	}
	return n, since, nil
}

// closeRun ends a run on record, and turns the routine off when that was the
// last failure it had left. It says whether that is worth telling: the first
// failure in a row is, and the card of a routine that was turned off tells of
// itself.
func (c *conversation) closeRun(r routine.Run, status routine.Status, how Outcome, note string) (tell bool, err error) {
	ctx, e := c.e.ctx, c.e
	if !failed(status, &how) {
		self := status == routine.StatusInterrupted && how.Why != nil && how.Why.Kind == NoticeFailed
		return !self, e.routines.Finish(ctx, r.ID, status, note)
	}
	def, err := e.routines.Get(ctx, r.RoutineID)
	if err != nil {
		return false, err
	}
	all, err := e.routines.Runs(ctx, r.RoutineID)
	if err != nil {
		return false, err
	}
	for i := range all {
		if all[i].ID == r.ID {
			all[i].Status, all[i].Note = status, note
		}
	}
	n, since, err := failures(all)
	if err != nil {
		return false, err
	}
	if n < failuresBeforeStop || def.Paused {
		return n != failuresBeforeStop-1, e.routines.Finish(ctx, r.ID, status, note)
	}
	how.Unproven = nil
	detail, err := json.Marshal(StoppedRoutine{ID: def.ID, Title: def.Title, Since: since, Times: n, Last: how})
	if err != nil {
		panic(err) // only strings, numbers and times
	}
	// The card comes first. Should the application go away in between, one that
	// is about a routine that is on is dropped at the next start.
	ask, err := e.approvals.Open(ctx, approval.New{WhaleID: c.whale, Kind: askApproval, Tool: AskRoutine, Detail: detail, Standing: true})
	if err != nil {
		return false, err
	}
	was, err := e.routines.GiveUp(ctx, r.ID, status, note)
	if err != nil || !was { // the user turned it off or deleted it at this moment
		_, drop := e.approvals.Cancel(ctx, ask.ID)
		c.check(drop)
		return false, err
	}
	c.post(func() { // below the line on how the run went
		c.showRequest(ask)
		if id, ok := e.cards.Load(ask.ID); ok {
			c.needsUser(ask, id.(int64))
		}
	})
	e.routinesChanged(c.whale)
	return false, nil
}

// letGoOn turns a routine on. One that was turned off over its failures runs
// right away, once, however often it is asked for.
func (e *Engine) letGoOn(ctx context.Context, def routine.Routine) error {
	if err := e.passOver(ctx, def); err != nil {
		return err
	}
	all, err := e.routines.Runs(ctx, def.ID)
	if err != nil {
		return err
	}
	n, _, err := failures(all)
	if err != nil {
		return err
	}
	if n < failuresBeforeStop || def.Remind != "" {
		return e.routines.Resume(ctx, def.ID)
	}
	run, ok, err := e.routines.MakeUp(ctx, def.ID)
	if err != nil || !ok || run.Status != routine.StatusWaiting {
		return err
	}
	e.schedule.post(func() {
		e.schedule.begin(run, fmt.Sprintf("Your routine #%d was turned off after %d runs in a row failed, and the user has turned it on again. This one run makes up for those.", def.ID, n))
	})
	return nil
}

// stoppedRoutine gives what the card of a routine that was turned off is about.
func stoppedRoutine(r approval.Request) (s StoppedRoutine, ok bool) {
	return s, r.Tool == AskRoutine && json.Unmarshal(r.Detail, &s) == nil
}

// settleStopped closes the card of a routine that was decided on elsewhere:
// it was turned on, or deleted.
func (e *Engine) settleStopped(ctx context.Context, whaleID, routineID int64, on bool) error {
	all, err := e.approvals.Pending(ctx)
	if err != nil {
		return err
	}
	for _, r := range all {
		s, ok := stoppedRoutine(r)
		if !ok || s.ID != routineID {
			continue
		}
		decide := e.approvals.Cancel
		if on {
			decide = e.approvals.Allow
		}
		if _, err := decide(ctx, r.ID); errors.Is(err, approval.ErrDecided) {
			continue
		} else if err != nil {
			return err
		}
		if main := e.of(who{whale: whaleID}); main != nil {
			main.post(func() { main.closeRequest(r.ID) })
		}
	}
	return nil
}

// reconcileStopped drops the cards of routines that are not off, see closeRun.
func (e *Engine) reconcileStopped(ctx context.Context) error {
	all, err := e.approvals.Pending(ctx)
	if err != nil {
		return err
	}
	for _, r := range all {
		s, ok := stoppedRoutine(r)
		if !ok {
			continue
		}
		def, err := e.routines.Get(ctx, s.ID)
		if err != nil && !errors.Is(err, routine.ErrNotFound) {
			return err
		}
		if err == nil && def.Paused {
			continue
		}
		if _, err := e.approvals.Cancel(ctx, r.ID); err != nil {
			return err
		}
	}
	return nil
}
