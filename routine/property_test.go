package routine_test

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/liustack/mywhale/routine"
)

// TestRandomSchedulesAndWakeTimes checks the schedule against a brute force
// that looks at every real minute, across zones with awkward daylight saving.
func TestRandomSchedulesAndWakeTimes(t *testing.T) {
	type schedule struct {
		expr  string
		match func(time.Time) bool
	}
	schedules := []schedule{
		{"*/5 * * * *", func(w time.Time) bool { return w.Minute()%5 == 0 }},
		{"30 * * * *", func(w time.Time) bool { return w.Minute() == 30 }},
		{"15 0,1,2,3 * * *", func(w time.Time) bool { return w.Minute() == 15 && w.Hour() < 4 }},
		{"0 2 * * *", func(w time.Time) bool { return w.Minute() == 0 && w.Hour() == 2 }},
		{"45 23 * * sun", func(w time.Time) bool { return w.Minute() == 45 && w.Hour() == 23 && w.Weekday() == time.Sunday }},
	}
	// Each start is shortly before a clock change.
	zones := map[string]time.Time{
		"America/New_York":    time.Date(2027, 3, 13, 0, 0, 0, 0, time.UTC),
		"Europe/London":       time.Date(2027, 10, 30, 0, 0, 0, 0, time.UTC),
		"Australia/Lord_Howe": time.Date(2027, 4, 2, 0, 0, 0, 0, time.UTC), // shifts by 30 minutes
		"America/Santiago":    time.Date(2027, 9, 4, 0, 0, 0, 0, time.UTC), // shifts at midnight
		"Asia/Shanghai":       time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	names := make([]string, 0, len(zones))
	for n := range zones {
		names = append(names, n)
	}
	slices.Sort(names)

	for seed := range uint64(60) {
		rnd := rand.New(rand.NewPCG(seed, 1))
		zone := names[rnd.IntN(len(names))]
		sch := schedules[rnd.IntN(len(schedules))]
		loc, err := time.LoadLocation(zone)
		if err != nil {
			t.Fatal(err)
		}
		e := newEnv(t, routine.KeepRuns(10000))
		e.now = zones[zone]
		spec := cronSpec(sch.expr)
		spec.Timezone = zone
		if rnd.IntN(2) == 0 {
			spec.StaleAfter = time.Duration(1+rnd.IntN(300)) * time.Minute
		}
		r := e.create(spec)

		created, now := e.now, e.now
		for range 30 {
			// Mostly short naps, sometimes days, sometimes no time at all.
			switch rnd.IntN(10) {
			case 0:
			case 1:
				now = now.Add(time.Duration(rnd.IntN(4*24*60)) * time.Minute)
			default:
				now = now.Add(time.Duration(rnd.IntN(90*60)) * time.Second)
			}
			started := e.due(now)
			if len(started) > 1 {
				t.Fatalf("seed %d: %d runs from one Due", seed, len(started))
			}
			if len(started) == 1 && rnd.IntN(3) > 0 {
				e.finish(started[0].ID)
			}
		}

		var want []time.Time
		seen := map[string]bool{}
		// Start a day early so a wall time first shown before the routine existed counts as used.
		for m := created.Add(-24 * time.Hour); !m.After(now); m = m.Add(time.Minute) {
			w := m.In(loc)
			key := w.Format("2006-01-02 15:04")
			if !seen[key] && sch.match(w) && m.After(created) {
				want = append(want, m)
			}
			seen[key] = true
		}

		runs := e.runs(r.ID)
		slices.Reverse(runs) // oldest first
		covered := 0
		var last time.Time
		for _, run := range runs {
			if !run.DueAt.After(last) {
				t.Fatalf("seed %d %s %q: due %v after %v", seed, zone, sch.expr, run.DueAt, last)
			}
			last = run.DueAt
			// Each record stands for its own time and the ones it missed.
			covered += run.Missed + 1
			if covered > len(want) || !want[covered-1].Equal(run.DueAt) {
				t.Fatalf("seed %d %s %q: run at %v (missed %d) does not match the clock", seed, zone, sch.expr, run.DueAt, run.Missed)
			}
		}
		if covered != len(want) {
			t.Fatalf("seed %d %s %q: %d times accounted for, clock shows %d", seed, zone, sch.expr, covered, len(want))
		}
	}
}
