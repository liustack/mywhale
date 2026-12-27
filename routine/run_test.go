package routine_test

import (
	"errors"
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/liustack/mywhale/routine"
)

func at(day, hour, min int) time.Time { return time.Date(2027, 3, day, hour, min, 0, 0, time.UTC) }

func (e *env) due(now time.Time) []routine.Run {
	e.t.Helper()
	e.now = now
	runs, err := e.s.Due(e.ctx, now)
	if err != nil {
		e.t.Fatalf("Due: %v", err)
	}
	return runs
}

func (e *env) runs(id int64) []routine.Run {
	e.t.Helper()
	runs, err := e.s.Runs(e.ctx, id)
	if err != nil {
		e.t.Fatalf("Runs: %v", err)
	}
	return runs
}

func (e *env) manual(id int64) routine.Run {
	e.t.Helper()
	r, err := e.s.RunNow(e.ctx, id)
	if err != nil {
		e.t.Fatalf("RunNow: %v", err)
	}
	return r
}

func (e *env) finish(id int64) {
	e.t.Helper()
	if err := e.s.Start(e.ctx, id, 0); err != nil {
		e.t.Fatalf("Start: %v", err)
	}
	if err := e.s.Finish(e.ctx, id, routine.StatusDone, ""); err != nil {
		e.t.Fatalf("Finish: %v", err)
	}
}

func TestDueAtTheRightTime(t *testing.T) {
	e := newEnv(t)
	r := e.create(cronSpec("0 9 * * *"))
	if got := e.due(at(1, 8, 59)); len(got) != 0 {
		t.Fatalf("early: %+v", got)
	}
	got := e.due(at(1, 9, 0))
	if len(got) != 1 || got[0].RoutineID != r.ID || got[0].Status != routine.StatusWaiting ||
		got[0].Trigger != routine.TriggerScheduled || got[0].Missed != 0 {
		t.Fatalf("got %+v", got)
	}
	wantTime(t, got[0].DueAt, at(1, 9, 0))
	if again := e.due(at(1, 9, 0)); len(again) != 0 {
		t.Fatalf("second Due: %+v", again)
	}
}

func TestSleepingThroughThreeTimesMakesOneCatchUp(t *testing.T) {
	e := newEnv(t)
	r := e.create(cronSpec("0 9 * * *"))
	got := e.due(at(3, 14, 0))
	if len(got) != 1 || got[0].Missed != 2 || got[0].Trigger != routine.TriggerCatchUp {
		t.Fatalf("got %+v", got)
	}
	wantTime(t, got[0].DueAt, at(3, 9, 0))
	if h := e.runs(r.ID); len(h) != 1 {
		t.Fatalf("history = %+v", h)
	}
}

func TestOneLateTimeIsACatchUp(t *testing.T) {
	e := newEnv(t)
	e.create(cronSpec("0 9 * * *"))
	got := e.due(at(1, 11, 0))
	if len(got) != 1 || got[0].Trigger != routine.TriggerCatchUp || got[0].Missed != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestTooLateIsRecordedAndNotRun(t *testing.T) {
	e := newEnv(t)
	spec := cronSpec("0 9 * * *")
	spec.StaleAfter = time.Hour
	r := e.create(spec)
	if got := e.due(at(3, 10, 1)); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
	h := e.runs(r.ID)
	if len(h) != 1 || h[0].Status != routine.StatusSkippedExpired || h[0].Missed != 2 {
		t.Fatalf("history = %+v", h)
	}
	wantTime(t, h[0].DueAt, at(3, 9, 0))
	// Exactly at the limit still runs.
	if got := e.due(at(4, 10, 0)); len(got) != 1 {
		t.Fatalf("at the limit: %+v", got)
	}
}

func TestConcurrentDueMakesOneRun(t *testing.T) {
	e := newEnv(t)
	r := e.create(cronSpec("0 9 * * *"))
	e.now = at(1, 9, 0)
	var wg sync.WaitGroup
	var mu sync.Mutex
	started := 0
	for range 100 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := e.s.Due(e.ctx, at(1, 9, 0))
			if err != nil {
				t.Errorf("Due: %v", err)
			}
			mu.Lock()
			started += len(got)
			mu.Unlock()
		}()
	}
	wg.Wait()
	if h := e.runs(r.ID); started != 1 || len(h) != 1 {
		t.Fatalf("started %d, history %+v", started, h)
	}
}

func TestNoSecondRunWhileOneIsNotFinished(t *testing.T) {
	for _, running := range []bool{false, true} {
		e := newEnv(t)
		r := e.create(cronSpec("0 9 * * *"))
		first := e.due(at(1, 9, 0))
		if running {
			if err := e.s.Start(e.ctx, first[0].ID, 5); err != nil {
				t.Fatalf("Start: %v", err)
			}
		}
		if got := e.due(at(2, 9, 0)); len(got) != 0 {
			t.Fatalf("running=%v: started %+v", running, got)
		}
		h := e.runs(r.ID)
		if len(h) != 2 || h[0].Status != routine.StatusSkippedOverlap {
			t.Fatalf("running=%v: history %+v", running, h)
		}
		wantTime(t, h[0].DueAt, at(2, 9, 0))
	}
}

func TestOnceRunsOnce(t *testing.T) {
	for name, stale := range map[string]time.Duration{"run": 0, "skipped": time.Minute} {
		e := newEnv(t)
		spec := cronSpec("")
		spec.Trigger = routine.Trigger{At: at(1, 9, 0)}
		spec.StaleAfter = stale
		r := e.create(spec)
		started := e.due(at(1, 10, 0))
		if want := map[string]int{"run": 1, "skipped": 0}[name]; len(started) != want {
			t.Fatalf("%s: started %+v", name, started)
		}
		e.due(at(9, 0, 0))
		if h := e.runs(r.ID); len(h) != 1 {
			t.Fatalf("%s: history %+v", name, h)
		}
		next, err := e.s.NextAt(e.ctx, e.now)
		if err != nil || !next.IsZero() {
			t.Fatalf("%s: NextAt = %v, %v", name, next, err)
		}
		// Its title can still be edited after it is over.
		spec.Title = "renamed"
		if _, err := e.s.Update(e.ctx, r.ID, spec, nil); err != nil {
			t.Fatalf("%s: Update: %v", name, err)
		}
	}
}

func TestPausedTimesAreNotMadeUp(t *testing.T) {
	e := newEnv(t)
	r := e.create(cronSpec("0 9 * * *"))
	if err := e.s.Pause(e.ctx, r.ID); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	if got := e.due(at(5, 12, 0)); len(got) != 0 {
		t.Fatalf("paused: %+v", got)
	}
	if err := e.s.Resume(e.ctx, r.ID); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if got := e.due(at(5, 12, 0)); len(got) != 0 {
		t.Fatalf("just resumed: %+v", got)
	}
	got := e.due(at(6, 9, 0))
	if len(got) != 1 || got[0].Missed != 0 {
		t.Fatalf("after resume: %+v", got)
	}
}

func TestResumingARunningRoutineLosesNothing(t *testing.T) {
	e := newEnv(t)
	r := e.create(cronSpec("0 9 * * *"))
	e.now = at(1, 12, 0)
	if err := e.s.Resume(e.ctx, r.ID); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if got := e.due(at(1, 12, 0)); len(got) != 1 {
		t.Fatalf("got %+v", got)
	}
}

func TestClockSetBackDoesNotRepeat(t *testing.T) {
	e := newEnv(t)
	r := e.create(cronSpec("0 9 * * *"))
	e.finish(e.due(at(3, 9, 0))[0].ID)
	if got := e.due(at(2, 9, 30)); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
	wantTime(t, e.next(r.ID), at(4, 9, 0))
}

func TestRunNow(t *testing.T) {
	e := newEnv(t)
	r := e.create(cronSpec("0 9 * * *"))
	e.now = at(1, 8, 30)
	m := e.manual(r.ID)
	if m.Trigger != routine.TriggerManual || m.Status != routine.StatusWaiting {
		t.Fatalf("got %+v", m)
	}
	wantTime(t, m.DueAt, at(1, 8, 30))
	if _, err := e.s.RunNow(e.ctx, r.ID); !errors.Is(err, routine.ErrRunActive) {
		t.Fatalf("second: err = %v, want ErrRunActive", err)
	}
	wantTime(t, e.next(r.ID), at(1, 9, 0))
	e.finish(m.ID)
	if got := e.due(at(1, 9, 0)); len(got) != 1 {
		t.Fatalf("schedule after manual run: %+v", got)
	}
	if _, err := e.s.RunNow(e.ctx, 99); !errors.Is(err, routine.ErrNotFound) {
		t.Fatalf("unknown: err = %v", err)
	}
}

func TestGivingUpAndMakingUp(t *testing.T) {
	e := newEnv(t)
	r := e.create(cronSpec("0 9 * * *"))
	run := e.due(at(1, 9, 0))[0]
	if err := e.s.Start(e.ctx, run.ID, 0); err != nil {
		t.Fatal(err)
	}
	if was, err := e.s.GiveUp(e.ctx, run.ID, routine.StatusFailed, ""); err != nil || !was {
		t.Fatalf("GiveUp = %v, %v", was, err)
	}
	if got := e.runs(r.ID); len(got) != 1 || got[0].Status != routine.StatusFailed {
		t.Fatalf("got %+v", got)
	}
	if got := e.due(at(3, 9, 0)); len(got) != 0 {
		t.Fatalf("ran while turned off: %+v", got)
	}
	made, ok, err := e.s.MakeUp(e.ctx, r.ID)
	if err != nil || !ok || made.Trigger != routine.TriggerResumed || made.Status != routine.StatusWaiting {
		t.Fatalf("MakeUp = %+v, %v, %v", made, ok, err)
	}
	if again, ok, err := e.s.MakeUp(e.ctx, r.ID); err != nil || ok {
		t.Fatalf("second MakeUp = %+v, %v, %v", again, ok, err)
	}
	if got := e.runs(r.ID); len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	wantTime(t, e.next(r.ID), at(4, 9, 0))
}

var inbox = routine.Watch{Path: "/inbox"}

func watchSpec() routine.Spec {
	s := cronSpec("")
	s.Trigger = routine.Trigger{Watch: inbox}
	return s
}

func TestRecordEvent(t *testing.T) {
	e := newEnv(t)
	r := e.create(watchSpec())
	e.now = at(1, 10, 0)
	run, err := e.s.RecordEvent(e.ctx, r.ID, inbox, routine.Files{}, at(1, 9, 59))
	if err != nil || run.Trigger != routine.TriggerEvent || run.Status != routine.StatusWaiting {
		t.Fatalf("RecordEvent = %+v, %v", run, err)
	}
	wantTime(t, run.DueAt, at(1, 9, 59))
	if _, err := e.s.RecordEvent(e.ctx, r.ID, inbox, routine.Files{}, at(1, 9, 59)); !errors.Is(err, routine.ErrDuplicate) {
		t.Fatalf("same event: err = %v, want ErrDuplicate", err)
	}
	second, err := e.s.RecordEvent(e.ctx, r.ID, inbox, routine.Files{}, at(1, 10, 0))
	if err != nil || second.Status != routine.StatusSkippedOverlap {
		t.Fatalf("while waiting = %+v, %v", second, err)
	}
	if got := e.due(at(2, 0, 0)); len(got) != 0 {
		t.Fatalf("event routines never come due: %+v", got)
	}
	if err := e.s.Pause(e.ctx, r.ID); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	if _, err := e.s.RecordEvent(e.ctx, r.ID, inbox, routine.Files{}, at(2, 0, 0)); !errors.Is(err, routine.ErrPaused) {
		t.Fatalf("paused: err = %v", err)
	}
	timed := e.create(cronSpec("0 9 * * *"))
	if _, err := e.s.RecordEvent(e.ctx, timed.ID, inbox, routine.Files{}, at(2, 0, 0)); !errors.Is(err, routine.ErrNotEvent) {
		t.Fatalf("timed: err = %v", err)
	}
}

func (e *env) seen(id int64, w routine.Watch) routine.Files {
	e.t.Helper()
	files, err := e.s.Seen(e.ctx, id, w)
	if err != nil {
		e.t.Fatalf("Seen: %v", err)
	}
	return files
}

// A look that nobody took is not an empty folder: with the first, everything is
// old, with the second, everything is new.
func TestFilesOfAWatch(t *testing.T) {
	e := newEnv(t)
	if got := e.seen(e.create(watchSpec()).ID, inbox); got != nil {
		t.Errorf("nobody looked: %#v", got)
	}
	r, err := e.s.Create(e.ctx, 1, 0, watchSpec(), routine.Files{})
	if err != nil {
		t.Fatal(err)
	}
	if got := e.seen(r.ID, inbox); got == nil || len(got) != 0 {
		t.Errorf("an empty folder: %#v", got)
	}
	was := routine.Files{"三月.pdf": "1 2"}
	if err := e.s.See(e.ctx, r.ID, inbox, was); err != nil {
		t.Fatal(err)
	}

	// The same folder keeps its files, whatever comes with the change.
	spec := watchSpec()
	spec.Title = "other"
	if _, err := e.s.Update(e.ctx, r.ID, spec, routine.Files{}); err != nil {
		t.Fatal(err)
	}
	if got := e.seen(r.ID, inbox); !maps.Equal(got, was) {
		t.Errorf("after another title: %v", got)
	}
	spec.Trigger.Watch.Pattern = "*.pdf"
	if _, err := e.s.Update(e.ctx, r.ID, spec, routine.Files{"a": "1"}); err != nil {
		t.Fatal(err)
	}
	if got := e.seen(r.ID, spec.Trigger.Watch); !maps.Equal(got, routine.Files{"a": "1"}) {
		t.Errorf("after another pattern: %v", got)
	}

	// What was seen of the folder before says nothing about this one.
	_, seenErr := e.s.Seen(e.ctx, r.ID, inbox)
	_, runErr := e.s.RecordEvent(e.ctx, r.ID, inbox, was, start)
	for _, err := range []error{seenErr, runErr, e.s.See(e.ctx, r.ID, inbox, was)} {
		if !errors.Is(err, routine.ErrOtherWatch) {
			t.Errorf("err = %v, want ErrOtherWatch", err)
		}
	}
	if got := e.runs(r.ID); len(got) != 0 {
		t.Errorf("runs: %+v", got)
	}
}

// Files count as dealt with only together with the record of a run.
func TestFilesAndTheirRunAreRecordedTogether(t *testing.T) {
	e := newEnv(t)
	r, err := e.s.Create(e.ctx, 1, 0, watchSpec(), routine.Files{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.RecordEvent(e.ctx, r.ID, inbox, routine.Files{"a": "1"}, start); err != nil {
		t.Fatal(err)
	}
	if got := e.seen(r.ID, inbox); !maps.Equal(got, routine.Files{"a": "1"}) {
		t.Errorf("after a run: %v", got)
	}
	if _, err := e.s.RecordEvent(e.ctx, r.ID, inbox, routine.Files{"a": "1", "b": "1"}, start); !errors.Is(err, routine.ErrDuplicate) {
		t.Fatalf("same time: err = %v, want ErrDuplicate", err)
	}
	if got := e.seen(r.ID, inbox); len(got) != 1 {
		t.Errorf("without a record: %v", got)
	}
}

// reach puts a fresh run into the wanted status through the public interface.
func reach(e *env, status routine.Status) int64 {
	e.t.Helper()
	spec := cronSpec("0 9 * * *")
	if status == routine.StatusSkippedExpired {
		spec.StaleAfter = time.Minute
	}
	e.now = start
	r := e.create(spec)
	switch status {
	case routine.StatusSkippedExpired:
		e.due(at(1, 12, 0))
	case routine.StatusSkippedOverlap:
		e.manual(r.ID)
		e.due(at(1, 9, 0))
	default:
		id := e.manual(r.ID).ID
		var err error
		switch status {
		case routine.StatusWaiting:
		case routine.StatusRunning:
			err = e.s.Start(e.ctx, id, 0)
		case routine.StatusDone:
			e.finish(id)
		default:
			if err = e.s.Start(e.ctx, id, 0); err == nil {
				err = e.s.Finish(e.ctx, id, status, "")
			}
		}
		if err != nil {
			e.t.Fatalf("reach %s: %v", status, err)
		}
		return id
	}
	return e.runs(r.ID)[0].ID
}

func TestStatusTransitions(t *testing.T) {
	const (
		waiting = routine.StatusWaiting
		running = routine.StatusRunning
	)
	all := []routine.Status{waiting, running, routine.StatusDone, routine.StatusFailed, routine.StatusInterrupted,
		routine.StatusOverCap, routine.StatusSkippedExpired, routine.StatusSkippedOverlap}
	allowed := map[routine.Status][]routine.Status{
		waiting: {running, routine.StatusDone, routine.StatusFailed, routine.StatusInterrupted, routine.StatusOverCap},
		running: {routine.StatusDone, routine.StatusFailed, routine.StatusInterrupted, routine.StatusOverCap},
	}
	for _, from := range all {
		for _, to := range all {
			e := newEnv(t)
			id := reach(e, from)
			var err error
			if to == running {
				err = e.s.Start(e.ctx, id, 0)
			} else {
				err = e.s.Finish(e.ctx, id, to, "")
			}
			want := slices.Contains(allowed[from], to)
			if want && err != nil {
				t.Errorf("%s to %s: %v", from, to, err)
			}
			if !want && !errors.Is(err, routine.ErrTransition) {
				t.Errorf("%s to %s: err = %v, want ErrTransition", from, to, err)
			}
		}
	}
}

func TestRunKeepsWhatTheEngineReports(t *testing.T) {
	e := newEnv(t)
	r := e.create(cronSpec("0 9 * * *"))
	id := e.due(at(1, 9, 0))[0].ID
	e.now = at(1, 9, 1)
	if err := e.s.Start(e.ctx, id, 42); err != nil {
		t.Fatalf("Start: %v", err)
	}
	e.now = at(1, 9, 5)
	if err := e.s.Finish(e.ctx, id, routine.StatusDone, "report sent"); err != nil {
		t.Fatalf("Finish: %v", err)
	}
	got := e.runs(r.ID)[0]
	if got.TaskID != 42 || got.Note != "report sent" || got.Status != routine.StatusDone {
		t.Fatalf("got %+v", got)
	}
	wantTime(t, got.StartedAt, at(1, 9, 1))
	wantTime(t, got.EndedAt, at(1, 9, 5))
	if err := e.s.Start(e.ctx, 99, 0); !errors.Is(err, routine.ErrNotFound) {
		t.Fatalf("unknown run: err = %v", err)
	}
}

func TestReconcileInterruptsAndDoesNotRerun(t *testing.T) {
	e := newEnv(t)
	a := e.create(cronSpec("0 9 * * *"))
	b := e.create(cronSpec("0 9 * * *"))
	c := e.create(cronSpec("0 9 * * *"))
	runs := e.due(at(1, 9, 0))
	if err := e.s.Start(e.ctx, runs[0].ID, 0); err != nil {
		t.Fatalf("Start: %v", err)
	}
	e.finish(runs[2].ID)
	e.now = at(1, 9, 30)
	changed, untold, err := e.s.Reconcile(e.ctx)
	if err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if len(untold) != 0 || len(changed) != 2 || changed[0].RoutineID != a.ID || changed[1].RoutineID != b.ID {
		t.Fatalf("changed %+v", changed)
	}
	for _, r := range changed {
		if r.Status != routine.StatusInterrupted || !r.EndedAt.Equal(e.now) {
			t.Fatalf("changed %+v", r)
		}
	}
	if got := e.runs(c.ID)[0].Status; got != routine.StatusDone {
		t.Fatalf("finished run became %s", got)
	}
	if got := e.due(at(1, 9, 30)); len(got) != 0 {
		t.Fatalf("reran %+v", got)
	}
	if got := e.due(at(2, 9, 0)); len(got) != 3 {
		t.Fatalf("next day: %+v", got)
	}
}

func TestOldRunsArePruned(t *testing.T) {
	for _, c := range []struct {
		opts []routine.Option
		keep int
	}{{nil, 50}, {[]routine.Option{routine.KeepRuns(3)}, 3}} {
		e := newEnv(t, c.opts...)
		r := e.create(cronSpec("0 9 * * *"))
		other := e.create(watchSpec())
		if _, err := e.s.RecordEvent(e.ctx, other.ID, inbox, routine.Files{}, start); err != nil {
			t.Fatalf("RecordEvent: %v", err)
		}
		for i := range c.keep + 4 {
			e.now = start.Add(time.Duration(i) * time.Minute)
			e.finish(e.manual(r.ID).ID)
		}
		h := e.runs(r.ID)
		if len(h) != c.keep {
			t.Fatalf("kept %d, want %d", len(h), c.keep)
		}
		wantTime(t, h[0].DueAt, start.Add(time.Duration(c.keep+3)*time.Minute))
		if len(e.runs(other.ID)) != 1 {
			t.Fatal("pruned another routine's runs")
		}
	}
}

func TestPruningKeepsTheUnfinishedRun(t *testing.T) {
	e := newEnv(t, routine.KeepRuns(2))
	r := e.create(cronSpec("0 9 * * *"))
	long := e.due(at(1, 9, 0))[0]
	if err := e.s.Start(e.ctx, long.ID, 0); err != nil {
		t.Fatalf("Start: %v", err)
	}
	for day := 2; day < 8; day++ {
		e.due(at(day, 9, 0))
	}
	if err := e.s.Finish(e.ctx, long.ID, routine.StatusDone, ""); err != nil {
		t.Fatalf("Finish: %v", err)
	}
	if h := e.runs(r.ID); len(h) != 3 {
		t.Fatalf("history %+v", h)
	}
}

func TestListAndDeleteWhale(t *testing.T) {
	e := newEnv(t)
	a := e.create(cronSpec("0 9 * * *"))
	b := e.create(watchSpec())
	other, err := e.s.Create(e.ctx, 2, 0, cronSpec("0 9 * * *"), nil)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	e.finish(e.manual(a.ID).ID)
	e.now = at(1, 8, 1)
	last := e.manual(a.ID)
	e.manual(other.ID)

	list, err := e.s.List(e.ctx, 1, e.now)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 2 || list[0].ID != a.ID || list[1].ID != b.ID {
		t.Fatalf("list %+v", list)
	}
	if list[0].Last == nil || list[0].Last.ID != last.ID || list[0].Last.Status != routine.StatusWaiting {
		t.Fatalf("last = %+v", list[0].Last)
	}
	wantTime(t, list[0].Next, at(1, 9, 0))
	if list[1].Last != nil || !list[1].Next.IsZero() {
		t.Fatalf("event routine %+v", list[1])
	}

	offered := e.offer(cronSpec("0 9 * * 5"))
	tx, err := e.db.BeginTx(e.ctx, nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}
	if err := e.s.DeleteWhale(e.ctx, tx, 1); err != nil {
		t.Fatalf("DeleteWhale: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if list, _ := e.s.List(e.ctx, 1, e.now); len(list) != 0 || len(e.runs(a.ID)) != 0 {
		t.Fatalf("left %+v %+v", list, e.runs(a.ID))
	}
	if _, err := e.s.GetOffer(e.ctx, offered.ID); !errors.Is(err, routine.ErrOfferNotFound) {
		t.Errorf("its offer: %v", err)
	}
	if len(e.runs(other.ID)) != 1 {
		t.Fatal("deleted another whale's runs")
	}
	if err := e.s.Delete(e.ctx, other.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if len(e.runs(other.ID)) != 0 {
		t.Fatal("Delete left runs behind")
	}
}

func TestCheckGivesWhatIsSkippedToo(t *testing.T) {
	e := newEnv(t)
	spec := cronSpec("0 9 * * *")
	spec.StaleAfter = time.Hour
	stale := e.create(spec)
	busy := e.create(cronSpec("0 9 * * *"))
	run := e.manual(busy.ID)
	e.now = at(3, 12, 0)
	start, skipped, err := e.s.Check(e.ctx, e.now)
	if err != nil || len(start) != 0 || len(skipped) != 2 {
		t.Fatalf("start %+v, skipped %+v, %v", start, skipped, err)
	}
	if r := skipped[0]; r.RoutineID != stale.ID || r.Status != routine.StatusSkippedExpired || r.Missed != 2 || !r.DueAt.Equal(at(3, 9, 0)) {
		t.Errorf("too late: %+v", r)
	}
	if r := skipped[1]; r.RoutineID != busy.ID || r.Status != routine.StatusSkippedOverlap || r.Missed != 2 {
		t.Errorf("overlapping: %+v", r)
	}
	if start, skipped, err = e.s.Check(e.ctx, e.now); err != nil || len(start)+len(skipped) != 0 {
		t.Errorf("again: %+v %+v %v", start, skipped, err)
	}
	if got, err := e.s.Run(e.ctx, run.ID); err != nil || got.ID != run.ID || got.Trigger != routine.TriggerManual {
		t.Errorf("Run = %+v, %v", got, err)
	}
	if _, err := e.s.Run(e.ctx, 999); !errors.Is(err, routine.ErrNotFound) {
		t.Errorf("a run that is not there: %v", err)
	}
}
