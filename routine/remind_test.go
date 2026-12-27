package routine_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/routine"
)

func reminder(tr routine.Trigger) routine.Spec {
	return routine.Spec{Title: "rent", Remind: "Call the landlord", Timezone: "UTC", Trigger: tr}
}

func waitFor(until time.Time) routine.Spec {
	s := watchSpec()
	s.Trigger.Once, s.Trigger.Until = true, until
	return s
}

func (e *env) get(id int64) routine.Routine {
	e.t.Helper()
	r, err := e.s.Get(e.ctx, id)
	if err != nil {
		e.t.Fatalf("Get: %v", err)
	}
	return r
}

func (e *env) alarm() time.Time {
	e.t.Helper()
	at, err := e.s.NextAt(e.ctx, e.now)
	if err != nil {
		e.t.Fatalf("NextAt: %v", err)
	}
	return at
}

func TestAReminderForOneTimeIsOverOnceItCameUp(t *testing.T) {
	e := newEnv(t)
	r := e.create(reminder(routine.Trigger{At: at(1, 10, 0)}))
	if got := e.get(r.ID); got.Remind != "Call the landlord" || got.Prompt != "" || got.Finished {
		t.Fatalf("stored %+v", got)
	}
	e.now = at(1, 10, 0)
	due := e.due(e.now)
	if len(due) != 1 || !r.Tells(due[0]) {
		t.Fatalf("due %+v", due)
	}
	if err := e.s.Finish(e.ctx, due[0].ID, routine.StatusDone, ""); err != nil {
		t.Fatal(err)
	}
	if got := e.get(r.ID); !got.Paused || !got.Finished {
		t.Fatalf("after it came up: %+v", got)
	}
	if got := e.due(at(3, 0, 0)); len(got) != 0 {
		t.Fatalf("came up again: %+v", got)
	}

	// Another time sets it going again, another name does not.
	spec := e.get(r.ID).Spec
	spec.Title = "landlord"
	if got, err := e.s.Update(e.ctx, r.ID, spec, nil); err != nil || !got.Paused || !got.Finished {
		t.Fatalf("renamed: %+v, %v", got, err)
	}
	spec.Trigger.At = at(3, 11, 0)
	if got, err := e.s.Update(e.ctx, r.ID, spec, nil); err != nil || got.Paused || got.Finished {
		t.Fatalf("at another time: %+v, %v", got, err)
	}
	if got := e.due(at(3, 11, 0)); len(got) != 1 {
		t.Fatalf("at the new time: %+v", got)
	}
}

func TestAReminderTheUserPausedStaysPaused(t *testing.T) {
	e := newEnv(t)
	r := e.create(reminder(routine.Trigger{At: at(1, 10, 0)}))
	if err := e.s.Pause(e.ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	spec := r.Spec
	spec.Trigger.At = at(1, 11, 0)
	if got, err := e.s.Update(e.ctx, r.ID, spec, nil); err != nil || !got.Paused {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestARepeatedReminderGoesOn(t *testing.T) {
	e := newEnv(t)
	r := e.create(reminder(routine.Trigger{Cron: "0 17 * * *"}))
	e.finish(e.due(at(1, 17, 0))[0].ID)
	late := e.due(at(5, 8, 0)) // closed for the times of 2, 3 and 4 March
	if len(late) != 1 || late[0].Missed != 2 || late[0].Trigger != routine.TriggerCatchUp {
		t.Fatalf("late %+v", late)
	}
	wantTime(t, late[0].DueAt, at(4, 17, 0))
	if e.get(r.ID).Paused {
		t.Error("it is over")
	}
}

func TestAReminderCannotBeRun(t *testing.T) {
	e := newEnv(t)
	r := e.create(reminder(routine.Trigger{Cron: "0 17 * * *"}))
	if _, err := e.s.RunNow(e.ctx, r.ID); !errors.Is(err, routine.ErrReminder) {
		t.Fatalf("err = %v", err)
	}
}

// The application went away after the time was recorded, and before the user was
// told. Nothing else would tell of it, so it is no run that was cut off.
func TestReconcileGivesWhatWasNotToldYet(t *testing.T) {
	e := newEnv(t)
	e.create(reminder(routine.Trigger{At: at(1, 9, 0)}))
	e.create(cronSpec("0 9 * * *"))
	w := e.create(waitFor(at(1, 9, 0)))
	due := e.due(at(1, 9, 0))
	nothing, ok, err := e.s.NothingCame(e.ctx, w.ID, inbox, at(1, 9, 0))
	if err != nil || !ok {
		t.Fatalf("NothingCame = %v, %v", ok, err)
	}
	for range 2 {
		cut, untold, err := e.s.Reconcile(e.ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(untold) != 2 || untold[0].ID != due[0].ID || untold[1].ID != nothing.ID || untold[0].Status != routine.StatusWaiting {
			t.Fatalf("untold %+v", untold)
		}
		if len(cut) > 1 || len(cut) == 1 && cut[0].ID != due[1].ID {
			t.Fatalf("cut %+v", cut)
		}
	}
}

func TestAWatchForOneTimeIsOverWithTheFirstFiles(t *testing.T) {
	e := newEnv(t)
	r := e.create(waitFor(at(1, 15, 0)))
	wantTime(t, e.alarm(), at(1, 15, 0))
	e.now = at(1, 10, 0)
	run, err := e.s.RecordEvent(e.ctx, r.ID, inbox, routine.Files{"a": "1", "b": "1"}, e.now)
	if err != nil || run.Status != routine.StatusWaiting || r.Tells(run) {
		t.Fatalf("RecordEvent = %+v, %v", run, err)
	}
	if got := e.get(r.ID); !got.Paused || !got.Finished {
		t.Fatalf("after the first files: %+v", got)
	}
	if _, err := e.s.RecordEvent(e.ctx, r.ID, inbox, routine.Files{"c": "1"}, at(1, 11, 0)); !errors.Is(err, routine.ErrPaused) {
		t.Fatalf("second time: err = %v", err)
	}
	if _, ok, err := e.s.NothingCame(e.ctx, r.ID, inbox, at(1, 15, 0)); ok || err != nil {
		t.Fatalf("told that nothing came: %v, %v", ok, err)
	}
	wantTime(t, e.alarm(), time.Time{})
}

func TestNothingCameIsRecordedOnce(t *testing.T) {
	e := newEnv(t)
	r := e.create(waitFor(at(1, 15, 0)))
	waits := func() time.Time {
		t.Helper()
		all, err := e.s.List(e.ctx, 1, e.now)
		if err != nil {
			t.Fatal(err)
		}
		return all[0].Waits
	}
	e.now = at(1, 15, 1)
	wantTime(t, waits(), at(1, 15, 0))
	wantTime(t, e.alarm(), time.Time{}) // or the alarm would ring without end
	run, ok, err := e.s.NothingCame(e.ctx, r.ID, inbox, at(1, 15, 0))
	if err != nil || !ok || !r.Tells(run) || !run.DueAt.Equal(at(1, 15, 0)) {
		t.Fatalf("NothingCame = %+v, %v, %v", run, ok, err)
	}
	if _, ok, err := e.s.NothingCame(e.ctx, r.ID, inbox, at(1, 15, 0)); ok || err != nil {
		t.Fatalf("again: %v, %v", ok, err)
	}
	if got := e.get(r.ID); !got.Finished || len(e.runs(r.ID)) != 1 {
		t.Fatalf("after: %+v", got)
	}
	// Turned on again it waits without an end, and does not tell of the old one.
	if err := e.s.Resume(e.ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	wantTime(t, waits(), time.Time{})
	if _, ok, err := e.s.NothingCame(e.ctx, r.ID, inbox, at(1, 15, 0)); ok || err != nil {
		t.Fatalf("turned on again: %v, %v", ok, err)
	}
}

// What there was before is work, goes by its folder without an end, and a time
// of one that has passed does not pause it.
func TestRoutinesFromBeforeRemindersStayAsTheyWere(t *testing.T) {
	ctx := context.Background()
	file := filepath.Join(t.TempDir(), "r.db")
	n := slices.IndexFunc(routine.Migrations, func(m db.Migration) bool { return m.ID == "routine/0005-reminders" })
	if n < 0 {
		t.Fatal("no migration for reminders")
	}
	d, err := db.Open(ctx, file, routine.Migrations[:n]...)
	if err != nil {
		t.Fatal(err)
	}
	add := func(cron string, atMS int64, folder string, paused int) {
		t.Helper()
		if _, err := d.Exec(`INSERT INTO routines (whale_id, message_id, title, prompt, timezone, cron, at_ms, watch_path, watch_pattern,
			token_cap, stale_after_ms, paused, cursor_ms, created_at, updated_at, seen)
			VALUES (1, 7, 't', 'p', 'UTC', ?, ?, ?, '', 5, 0, ?, ?, 0, 0, '')`, cron, atMS, folder, paused, start.UnixMilli()); err != nil {
			t.Fatal(err)
		}
	}
	add("0 9 * * *", 0, "", 0)
	add("", at(1, 9, 0).UnixMilli(), "", 0)
	add("", 0, "/inbox", 0)
	add("0 9 * * *", 0, "", 1)
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	if d, err = db.Open(ctx, file, routine.Migrations...); err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	e := &env{t: t, ctx: ctx, db: d, now: at(1, 9, 0)}
	e.s = routine.NewStore(d, func() time.Time { return e.now })
	due := e.due(e.now)
	if len(due) != 2 || due[0].RoutineID != 1 || due[1].RoutineID != 2 {
		t.Fatalf("due %+v", due)
	}
	for id, paused := range map[int64]bool{1: false, 2: false, 3: false, 4: true} {
		r := e.get(id)
		if r.Prompt != "p" || r.Remind != "" || r.Trigger.Once || !r.Trigger.Until.IsZero() || r.TokenCap != 5 || r.Paused != paused || r.Finished {
			t.Errorf("%d: %+v", id, r)
		}
		for _, run := range due {
			if r.Tells(run) {
				t.Errorf("%d is only told", id)
			}
		}
	}
	for i := range 2 {
		run, err := e.s.RecordEvent(ctx, 3, inbox, routine.Files{}, at(1, 10+i, 0))
		if err != nil || run.Status != routine.StatusWaiting {
			t.Fatalf("folder, time %d: %+v, %v", i, run, err)
		}
		e.finish(run.ID)
	}
}
