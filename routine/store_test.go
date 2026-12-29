package routine_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/liustack/mywhale/routine"
)

func TestCreateKeepsTheDefinition(t *testing.T) {
	e := newEnv(t)
	spec := cronSpec("0 9 * * 1-5")
	spec.Timezone = "Asia/Shanghai"
	spec.TokenCap = 5000
	spec.StaleAfter = 2 * time.Hour
	made := e.create(spec)
	got, err := e.s.Get(e.ctx, made.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Spec != made.Spec || got.Spec.Trigger != spec.Trigger || got.TokenCap != 5000 ||
		got.StaleAfter != 2*time.Hour || got.WhaleID != 1 || got.MessageID != 7 || got.Paused {
		t.Fatalf("got %+v", got)
	}
	wantTime(t, got.CreatedAt, start)
	wantTime(t, got.UpdatedAt, start)
	if zone := got.CreatedAt.Location(); zone != time.Local {
		t.Errorf("times are given in %s, which shows on the user's clock as another hour", zone)
	}
}

func TestCreateKeepsOnceAndWatchTriggers(t *testing.T) {
	e := newEnv(t)
	for _, tr := range []routine.Trigger{
		{At: start.Add(time.Hour)},
		{Watch: routine.Watch{Path: "/tmp/inbox", Pattern: "*.pdf"}},
	} {
		spec := cronSpec("")
		spec.Trigger = tr
		got, err := e.s.Get(e.ctx, e.create(spec).ID)
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		if got.Trigger.Watch != tr.Watch || !got.Trigger.At.Equal(tr.At) || got.Trigger.Cron != "" {
			t.Fatalf("trigger = %+v, want %+v", got.Trigger, tr)
		}
	}
}

func TestCreateRejectsBadDefinitions(t *testing.T) {
	cases := []struct {
		name string
		edit func(*routine.Spec)
		want error
	}{
		{"no title", func(s *routine.Spec) { s.Title = "" }, routine.ErrEmpty},
		{"no prompt", func(s *routine.Spec) { s.Prompt = "" }, routine.ErrEmpty},
		{"unknown zone", func(s *routine.Spec) { s.Timezone = "Mars/Olympus" }, routine.ErrTimezone},
		{"empty zone", func(s *routine.Spec) { s.Timezone = "" }, routine.ErrTimezone},
		{"machine zone", func(s *routine.Spec) { s.Timezone = "Local" }, routine.ErrTimezone},
		{"no trigger", func(s *routine.Spec) { s.Trigger = routine.Trigger{} }, routine.ErrTrigger},
		{"two triggers", func(s *routine.Spec) { s.Trigger.At = start.Add(time.Hour) }, routine.ErrTrigger},
		{"pattern without folder", func(s *routine.Spec) { s.Trigger = routine.Trigger{Watch: routine.Watch{Pattern: "*"}} }, routine.ErrTrigger},
		{"bad pattern", func(s *routine.Spec) { s.Trigger = routine.Trigger{Watch: routine.Watch{Path: "/a", Pattern: "["}} }, routine.ErrTrigger},
		{"once in the past", func(s *routine.Spec) { s.Trigger = routine.Trigger{At: start} }, routine.ErrPast},
		{"reminder with a prompt", func(s *routine.Spec) { s.Remind = "call" }, routine.ErrReminder},
		{"reminder for a folder", func(s *routine.Spec) {
			s.Prompt, s.Remind, s.Trigger = "", "call", routine.Trigger{Watch: routine.Watch{Path: "/a"}}
		}, routine.ErrReminder},
		{"reminder with a token cap", func(s *routine.Spec) { s.Prompt, s.Remind, s.TokenCap = "", "call", 1 }, routine.ErrReminder},
		{"reminder that goes stale", func(s *routine.Spec) { s.Prompt, s.Remind, s.StaleAfter = "", "call", time.Hour }, routine.ErrReminder},
		{"follow-up by cron", func(s *routine.Spec) { s.FollowUp = true }, routine.ErrFollowUp},
		{"follow-up with a reminder", func(s *routine.Spec) {
			s.FollowUp, s.Prompt, s.Remind, s.Trigger = true, "", "call", routine.Trigger{At: start.Add(time.Hour)}
		}, routine.ErrFollowUp},
		{"follow-up with a token cap", func(s *routine.Spec) {
			s.FollowUp, s.TokenCap, s.Trigger = true, 1, routine.Trigger{At: start.Add(time.Hour)}
		}, routine.ErrFollowUp},
		{"follow-up past two weeks", func(s *routine.Spec) {
			s.FollowUp, s.Trigger = true, routine.Trigger{At: start.Add(routine.FollowUpAhead + time.Minute)}
		}, routine.ErrFar},
		{"once by the clock", func(s *routine.Spec) { s.Trigger.Once = true }, routine.ErrWatchOnly},
		{"until by the clock", func(s *routine.Spec) { s.Trigger.Until = start.Add(time.Hour) }, routine.ErrWatchOnly},
		{"until without once", func(s *routine.Spec) {
			s.Trigger = routine.Trigger{Watch: routine.Watch{Path: "/a"}, Until: start.Add(time.Hour)}
		}, routine.ErrWatchOnly},
		{"until in the past", func(s *routine.Spec) {
			s.Trigger = routine.Trigger{Watch: routine.Watch{Path: "/a"}, Once: true, Until: start}
		}, routine.ErrPast},
		{"garbage", func(s *routine.Spec) { s.Trigger.Cron = "soon" }, routine.ErrCron},
		{"six fields", func(s *routine.Spec) { s.Trigger.Cron = "0 0 9 * * *" }, routine.ErrCron},
		{"descriptor", func(s *routine.Spec) { s.Trigger.Cron = "@daily" }, routine.ErrCron},
		{"zone inside the expression", func(s *routine.Spec) { s.Trigger.Cron = "TZ=UTC 9 * * *" }, routine.ErrCron},
		{"out of range", func(s *routine.Spec) { s.Trigger.Cron = "0 24 * * *" }, routine.ErrCron},
		{"field of commas", func(s *routine.Spec) { s.Trigger.Cron = ", 9 * * *" }, routine.ErrCron},
		{"date that never comes", func(s *routine.Spec) { s.Trigger.Cron = "0 0 30 2 *" }, routine.ErrCron},
		{"every minute", func(s *routine.Spec) { s.Trigger.Cron = "* * * * *" }, routine.ErrTooOften},
		{"two close minutes", func(s *routine.Spec) { s.Trigger.Cron = "0,4 9 * * *" }, routine.ErrTooOften},
		{"close across the hour", func(s *routine.Spec) { s.Trigger.Cron = "*/8,59 * * * *" }, routine.ErrTooOften},
		{"close across midnight", func(s *routine.Spec) { s.Trigger.Cron = "1,58 0,23 * * *" }, routine.ErrTooOften},
		{"negative token cap", func(s *routine.Spec) { s.TokenCap = -1 }, routine.ErrTokenCap},
		{"negative stale limit", func(s *routine.Spec) { s.StaleAfter = -time.Hour }, routine.ErrStaleAfter},
		{"stale limit under a minute", func(s *routine.Spec) { s.StaleAfter = time.Second }, routine.ErrStaleAfter},
	}
	e := newEnv(t)
	for _, c := range cases {
		spec := cronSpec("0 9 * * *")
		c.edit(&spec)
		if _, err := e.s.Create(e.ctx, 1, 0, spec, nil); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.want)
		}
	}
}

func TestCreateAcceptsFiveMinutesAndDaysThatNeverTouch(t *testing.T) {
	e := newEnv(t)
	// The last one is close across midnight only on paper: Mondays are never next to each other.
	for _, expr := range []string{"*/5 * * * *", "0 0 29 2 *", "1,58 0,23 * * 1"} {
		e.create(cronSpec(expr))
	}
}

func TestFiftyRoutinesPerWhale(t *testing.T) {
	e := newEnv(t)
	var last routine.Routine
	for range 50 {
		last = e.create(cronSpec("0 9 * * *"))
	}
	if _, err := e.s.Create(e.ctx, 1, 0, cronSpec("0 9 * * *"), nil); !errors.Is(err, routine.ErrTooMany) {
		t.Fatalf("51st: err = %v, want ErrTooMany", err)
	}
	if _, err := e.s.Create(e.ctx, 2, 0, cronSpec("0 9 * * *"), nil); err != nil {
		t.Fatalf("another whale: %v", err)
	}
	if err := e.s.Delete(e.ctx, last.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	e.create(cronSpec("0 9 * * *"))
}

func TestMissingRoutine(t *testing.T) {
	e := newEnv(t)
	_, getErr := e.s.Get(e.ctx, 9)
	_, updErr := e.s.Update(e.ctx, 9, cronSpec("0 9 * * *"), nil)
	_, nextErr := e.s.Next(e.ctx, 9, e.now)
	for _, err := range []error{getErr, updErr, nextErr, e.s.Delete(e.ctx, 9), e.s.Pause(e.ctx, 9), e.s.Resume(e.ctx, 9)} {
		if !errors.Is(err, routine.ErrNotFound) {
			t.Errorf("err = %v, want ErrNotFound", err)
		}
	}
}

func TestNextFollowsTheRoutinesOwnZone(t *testing.T) {
	e := newEnv(t)
	spec := cronSpec("0 9 * * *")
	spec.Timezone = "Asia/Shanghai" // UTC+8, so 08:00 UTC is already 16:00 there
	wantTime(t, e.next(e.create(spec).ID), time.Date(2027, 3, 2, 1, 0, 0, 0, time.UTC))
}

func TestDayOfMonthAndDayOfWeek(t *testing.T) {
	e := newEnv(t)
	// Both restricted: either one matches, as in every cron.
	r := e.create(cronSpec("0 9 15 * fri"))
	wantTime(t, e.next(r.ID), time.Date(2027, 3, 5, 9, 0, 0, 0, time.UTC))
	e.now = time.Date(2027, 3, 12, 10, 0, 0, 0, time.UTC)
	wantTime(t, e.next(r.ID), time.Date(2027, 3, 15, 9, 0, 0, 0, time.UTC))
}

func TestPausedHasNoNextAndResumeDoesNotLookBack(t *testing.T) {
	e := newEnv(t)
	r := e.create(cronSpec("0 9 * * *"))
	if err := e.s.Pause(e.ctx, r.ID); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	wantTime(t, e.next(r.ID), time.Time{})
	at, err := e.s.NextAt(e.ctx, e.now)
	if err != nil || !at.IsZero() {
		t.Fatalf("NextAt = %v, %v, want zero", at, err)
	}
	e.now = start.Add(72 * time.Hour) // 4 March 08:00
	if err := e.s.Resume(e.ctx, r.ID); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	at, err = e.s.NextAt(e.ctx, e.now)
	if err != nil {
		t.Fatalf("NextAt: %v", err)
	}
	wantTime(t, at, time.Date(2027, 3, 4, 9, 0, 0, 0, time.UTC))
}

func TestNextAtPicksTheEarliestAndKeepsOverdueOnes(t *testing.T) {
	e := newEnv(t)
	e.create(cronSpec("0 12 * * *"))
	e.create(cronSpec("0 10 * * *"))
	spec := cronSpec("")
	spec.Trigger = routine.Trigger{Watch: routine.Watch{Path: "/a"}}
	e.create(spec)
	ten := time.Date(2027, 3, 1, 10, 0, 0, 0, time.UTC)
	for _, now := range []time.Time{start, ten.Add(time.Hour)} {
		at, err := e.s.NextAt(e.ctx, now)
		if err != nil {
			t.Fatalf("NextAt: %v", err)
		}
		wantTime(t, at, ten)
	}
}

func TestUpcomingWithin(t *testing.T) {
	e := newEnv(t)
	check := func(d time.Duration, want bool) {
		t.Helper()
		got, err := e.s.UpcomingWithin(e.ctx, e.now, d)
		if err != nil || got != want {
			t.Fatalf("UpcomingWithin(%v) = %v, %v, want %v", d, got, err, want)
		}
	}
	check(100*time.Hour, false)
	e.create(cronSpec("0 9 * * *"))
	check(59*time.Minute, false)
	check(time.Hour, true)
}

func TestUpdateStartsTheNewScheduleFromNow(t *testing.T) {
	e := newEnv(t)
	r := e.create(cronSpec("0 9 * * *"))
	e.now = start.Add(48 * time.Hour) // 3 March 08:00
	spec := cronSpec("0 7 * * *")
	spec.Title = "new title"
	got, err := e.s.Update(e.ctx, r.ID, spec, nil)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if got.Title != "new title" || got.WhaleID != 1 || got.MessageID != 7 {
		t.Fatalf("got %+v", got)
	}
	wantTime(t, got.UpdatedAt, e.now)
	wantTime(t, got.CreatedAt, start)
	at, err := e.s.NextAt(e.ctx, e.now)
	if err != nil {
		t.Fatalf("NextAt: %v", err)
	}
	wantTime(t, at, time.Date(2027, 3, 4, 7, 0, 0, 0, time.UTC))
}

func TestSpringForwardSkipsTheMissingTime(t *testing.T) {
	e := newEnv(t)
	// New York jumps from 02:00 to 03:00 on 14 March 2027.
	spec := cronSpec("30 2 * * *")
	spec.Timezone = "America/New_York"
	r := e.create(spec)
	e.now = time.Date(2027, 3, 13, 12, 0, 0, 0, time.UTC)
	wantTime(t, e.next(r.ID), time.Date(2027, 3, 15, 6, 30, 0, 0, time.UTC))
}

func TestFallBackRunsTheRepeatedTimeOnce(t *testing.T) {
	e := newEnv(t)
	// New York goes from 02:00 back to 01:00 on 7 November 2027, so 01:30 happens twice.
	spec := cronSpec("30 1 * * *")
	spec.Timezone = "America/New_York"
	r := e.create(spec)
	first := time.Date(2027, 11, 7, 5, 30, 0, 0, time.UTC)
	e.now = first.Add(-time.Hour)
	wantTime(t, e.next(r.ID), first)
	e.now = first
	wantTime(t, e.next(r.ID), time.Date(2027, 11, 8, 6, 30, 0, 0, time.UTC))
}

func TestStoppingAllUntilTheUserDecides(t *testing.T) {
	e := newEnv(t)
	on, off, other := e.create(cronSpec("0 9 * * *")), e.create(cronSpec("0 9 * * *")), e.create(cronSpec("0 9 * * *"))
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(e.s.Pause(e.ctx, off.ID))
	stopAll := func() {
		t.Helper()
		tx, err := e.db.BeginTx(e.ctx, nil)
		must(err)
		must(e.s.StopAll(e.ctx, tx, 1))
		must(tx.Commit())
	}
	want := func(stopped int, paused ...bool) {
		t.Helper()
		n, err := e.s.Stopped(e.ctx)
		must(err)
		var got []bool
		for _, r := range []routine.Routine{on, off, other} {
			now, err := e.s.Get(e.ctx, r.ID)
			must(err)
			got = append(got, now.Paused)
		}
		if n[1] != stopped || !slices.Equal(got, paused) {
			t.Fatalf("%v stopped and paused %v, want %d and %v", n, got, stopped, paused)
		}
	}
	stopAll()
	want(2, true, true, true)
	stopAll() // again changes nothing
	want(2, true, true, true)
	must(e.s.Resume(e.ctx, other.ID))
	want(1, true, true, false)
	must(e.s.Settle(e.ctx, 1, false))
	want(0, true, true, false)
	must(e.s.Resume(e.ctx, on.ID))
	stopAll()
	want(2, true, true, true)
	e.now = e.now.Add(72 * time.Hour)
	must(e.s.Settle(e.ctx, 1, true)) // not the one the user paused
	want(0, false, true, false)
	if due, err := e.s.Due(e.ctx, e.now); err != nil || len(due) != 0 {
		t.Fatalf("made up for %v, %v", due, err)
	}
}

// A whale has at most five follow-ups waiting. One that came is over and makes
// room, and an edit does not turn it into another kind.
func TestFollowUpsAreFew(t *testing.T) {
	e := newEnv(t)
	spec := routine.Spec{Title: "look", Prompt: "look again", Timezone: "UTC", FollowUp: true}
	var first routine.Routine
	for i := range routine.MaxFollowUps {
		spec.Trigger = routine.Trigger{At: start.Add(time.Duration(i+1) * time.Hour)}
		r := e.create(spec)
		if i == 0 {
			first = r
		}
	}
	spec.Trigger = routine.Trigger{At: start.Add(10 * time.Hour)}
	if _, err := e.s.Create(e.ctx, 1, 7, spec, nil); !errors.Is(err, routine.ErrFollowUps) {
		t.Fatalf("a sixth: %v", err)
	}
	if _, err := e.s.Create(e.ctx, 2, 7, spec, nil); err != nil {
		t.Errorf("another whale: %v", err)
	}
	e.now = start.Add(time.Hour + time.Minute)
	if _, err := e.s.Due(e.ctx, e.now); err != nil {
		t.Fatal(err)
	}
	got, err := e.s.Get(e.ctx, first.ID)
	if err != nil || !got.Finished || !got.FollowUp {
		t.Fatalf("after it came: %+v, %v", got, err)
	}
	if _, err := e.s.Create(e.ctx, 1, 7, spec, nil); err != nil {
		t.Errorf("once one came: %v", err)
	}
	edit := cronSpec("0 9 * * *")
	edit.Title = "look"
	if _, err := e.s.Update(e.ctx, first.ID, edit, nil); !errors.Is(err, routine.ErrFollowUp) {
		t.Errorf("made into a routine: %v", err)
	}
}
