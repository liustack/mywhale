package routine_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/liustack/mywhale/routine"
)

func (e *env) try(id int64) routine.Trial {
	e.t.Helper()
	x, err := e.s.StartTrial(e.ctx, id)
	if err != nil {
		e.t.Fatalf("StartTrial: %v", err)
	}
	return x
}

func (e *env) over(id int64) {
	e.t.Helper()
	if _, err := e.s.EndTrial(e.ctx, id, routine.StatusDone, ""); err != nil {
		e.t.Fatalf("EndTrial: %v", err)
	}
}

// Trying a routine out must leave its schedule and its history as they were.
func TestATrialIsNoRun(t *testing.T) {
	e := newEnv(t)
	r := e.create(cronSpec("0 9 * * *"))
	next := e.next(r.ID)
	x := e.try(r.ID)
	if x.Title != "report" || x.Prompt != "write the report" || x.WhaleID != r.WhaleID || x.Status != routine.StatusRunning || !x.StartedAt.Equal(start) {
		t.Errorf("trial %+v", x)
	}
	check := func(when string) {
		t.Helper()
		if got := e.runs(r.ID); len(got) != 0 {
			t.Errorf("%s: runs %+v", when, got)
		}
		all, err := e.s.List(e.ctx, r.WhaleID, e.now)
		if err != nil || len(all) != 1 || all[0].Last != nil || !all[0].Next.Equal(next) {
			t.Errorf("%s: %+v, %v", when, all, err)
		}
	}
	check("under way")
	// Its time comes meanwhile, and nothing is in the way.
	if got := e.due(at(1, 9, 0)); len(got) != 1 || got[0].Status != routine.StatusWaiting {
		t.Errorf("due while it is tried: %+v", got)
	}
	e.over(x.ID)
	if got := e.runs(r.ID); len(got) != 1 {
		t.Errorf("runs afterwards: %+v", got)
	}
}

// One that is made to be tried first must not run before the user lets it.
func TestADraftIsOff(t *testing.T) {
	e := newEnv(t)
	r, err := e.s.Draft(e.ctx, 1, 0, cronSpec("0 9 * * *"), nil)
	if err != nil || !r.Paused || r.Finished {
		t.Fatalf("Draft: %+v, %v", r, err)
	}
	if got := e.due(at(1, 9, 0)); len(got) != 0 {
		t.Errorf("it runs: %+v", got)
	}
	e.over(e.try(r.ID).ID)
	if err := e.s.Resume(e.ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	if got := e.due(at(1, 9, 1)); len(got) != 0 {
		t.Errorf("a time from before it was on is made up: %+v", got)
	}
	if got := e.due(at(2, 9, 0)); len(got) != 1 {
		t.Errorf("once it is on: %+v", got)
	}
}

func TestTheStepsOfATrial(t *testing.T) {
	e := newEnv(t)
	r := e.create(cronSpec("0 9 * * *"))
	step := routine.Step{Tool: "trash_put", Args: `{"paths":["/a"]}`, Asks: true}
	if err := e.s.Hold(e.ctx, 1, step); !errors.Is(err, routine.ErrNoTrial) {
		t.Errorf("a step of nothing: %v", err)
	}
	x := e.try(r.ID)
	if err := e.s.DoTrial(e.ctx, x.ID, 12); err != nil {
		t.Fatal(err)
	}
	other := routine.Step{Tool: "would_do", Args: `{}`, About: `{"what":1}`}
	for _, s := range []routine.Step{step, other} {
		if err := e.s.Hold(e.ctx, 1, s); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.s.Hold(e.ctx, 2, step); !errors.Is(err, routine.ErrNoTrial) {
		t.Errorf("a step of another whale: %v", err)
	}
	if _, err := e.s.StartTrial(e.ctx, r.ID); !errors.Is(err, routine.ErrTrialActive) {
		t.Errorf("a second one at the same time: %v", err)
	}
	if open, err := e.s.OpenTrials(e.ctx); err != nil || len(open) != 1 || open[0].ID != x.ID {
		t.Errorf("open: %+v, %v", open, err)
	}
	if _, err := e.s.EndTrial(e.ctx, x.ID, routine.StatusRunning, ""); !errors.Is(err, routine.ErrTransition) {
		t.Errorf("ended as running: %v", err)
	}
	e.now = e.now.Add(time.Minute)
	got, err := e.s.EndTrial(e.ctx, x.ID, routine.StatusOverCap, "note")
	if err != nil || got.Status != routine.StatusOverCap || got.Note != "note" || got.TaskID != 12 || !got.EndedAt.Equal(e.now) ||
		!slices.Equal(got.Steps, []routine.Step{step, other}) {
		t.Errorf("ended: %+v, %v", got, err)
	}
	if _, err := e.s.EndTrial(e.ctx, x.ID, routine.StatusDone, ""); !errors.Is(err, routine.ErrTransition) {
		t.Errorf("ended twice: %v", err)
	}
	last, ok, err := e.s.LastTrial(e.ctx, r.ID)
	if err != nil || !ok || last.ID != x.ID || len(last.Steps) != 2 {
		t.Errorf("last: %+v, %v, %v", last, ok, err)
	}
	if err := e.s.Hold(e.ctx, 1, step); !errors.Is(err, routine.ErrNoTrial) {
		t.Errorf("a step after the end: %v", err)
	}
}

func TestTrialsGoWithTheirRoutine(t *testing.T) {
	e := newEnv(t)
	r := e.create(cronSpec("0 9 * * *"))
	var first int64
	for i := range 7 {
		x := e.try(r.ID)
		if i == 0 {
			first = x.ID
		}
		if err := e.s.Hold(e.ctx, 1, routine.Step{Tool: fmt.Sprint(i)}); err != nil {
			t.Fatal(err)
		}
		e.over(x.ID)
	}
	if _, err := e.s.Trial(e.ctx, first); !errors.Is(err, routine.ErrNotFound) {
		t.Errorf("all of them are kept: %v", err)
	}
	if err := e.s.Delete(e.ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := e.db.QueryRow(`SELECT (SELECT count(*) FROM routine_trials) + (SELECT count(*) FROM routine_trial_steps)`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d rows are left, %v", n, err)
	}
	if _, ok, err := e.s.LastTrial(e.ctx, r.ID); ok || err != nil {
		t.Errorf("a trial of nothing: %v, %v", ok, err)
	}
	bell := cronSpec("0 9 * * *")
	bell.Prompt, bell.Remind = "", "喝水"
	if _, err := e.s.StartTrial(e.ctx, e.create(bell).ID); !errors.Is(err, routine.ErrReminder) {
		t.Errorf("a reminder: %v", err)
	}
}
