package routine

import (
	"fmt"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

const (
	minInterval = 5 * time.Minute
	// star is the bit robfig sets on a field written as "*".
	star = uint64(1) << 63
	// idleDays is how long a search goes without a matching day before it
	// gives up. 29 February can be eight years apart (2096 to 2104).
	idleDays = 9 * 366
)

// expr is a parsed five-field cron expression. robfig/cron only reads the
// fields. Which instants they name is decided here, see each.
type expr struct{ s *cron.SpecSchedule }

func parseExpr(text string) (expr, error) {
	// robfig also takes descriptors and a TZ= prefix. A routine has its own zone.
	if len(strings.Fields(text)) != 5 || strings.ContainsAny(text, "=@") {
		return expr{}, fmt.Errorf("%w: %q is not five fields", ErrCron, text)
	}
	s, err := cron.ParseStandard(text)
	if err != nil {
		return expr{}, fmt.Errorf("%w: %v", ErrCron, err)
	}
	return expr{s.(*cron.SpecSchedule)}, nil
}

// matchDay reports whether day (noon UTC standing for a calendar date) is one
// the expression names. As in every cron, restricting both day of month and
// day of week means either.
func (x expr) matchDay(day time.Time) bool {
	if x.s.Month&(1<<uint(day.Month())) == 0 {
		return false
	}
	dom := x.s.Dom&(1<<uint(day.Day())) != 0
	dow := x.s.Dow&(1<<uint(day.Weekday())) != 0
	if x.s.Dom&star != 0 || x.s.Dow&star != 0 {
		return dom && dow
	}
	return dom || dow
}

// minutes lists the minutes of a day the expression names, ascending.
func (x expr) minutes() []int {
	var out []int
	for h := range 24 {
		if x.s.Hour&(1<<uint(h)) == 0 {
			continue
		}
		for m := range 60 {
			if x.s.Minute&(1<<uint(m)) != 0 {
				out = append(out, h*60+m)
			}
		}
	}
	return out
}

// check rejects expressions that never fire or fire more often than allowed.
func (x expr) check() error {
	mins := x.minutes()
	// The parser accepts a field of bare commas, which names nothing.
	if len(mins) == 0 {
		return fmt.Errorf("%w: it names no time of day", ErrCron)
	}
	for i := 1; i < len(mins); i++ {
		if time.Duration(mins[i]-mins[i-1])*time.Minute < minInterval {
			return ErrTooOften
		}
	}
	// The last time of one day and the first of the next only matter if two
	// matching days can be neighbours.
	overnight := time.Duration(mins[0]+24*60-mins[len(mins)-1]) * time.Minute
	day := time.Date(2000, 1, 1, 12, 0, 0, 0, time.UTC)
	var matched, previous bool
	for range idleDays {
		m := x.matchDay(day)
		if m && previous && overnight < minInterval {
			return ErrTooOften
		}
		matched, previous = matched || m, m
		day = day.AddDate(0, 0, 1)
	}
	if !matched {
		return fmt.Errorf("%w: it names no date that exists", ErrCron)
	}
	return nil
}

// each calls yield for every instant after `after`, in order, until yield
// returns false.
//
// It walks calendar dates and wall clock times in loc, so daylight saving
// falls out of one rule (see instant): a time the clock jumps over is not run,
// and a time the clock shows twice is run the first time only.
func (x expr) each(after time.Time, loc *time.Location, yield func(time.Time) bool) {
	mins := x.minutes()
	y, mo, d := after.In(loc).Date()
	day := time.Date(y, mo, d-1, 12, 0, 0, 0, time.UTC)
	for idle := 0; idle < idleDays; idle, day = idle+1, day.AddDate(0, 0, 1) {
		if !x.matchDay(day) {
			continue
		}
		idle = 0
		for _, m := range mins {
			t, ok := instant(day, m, loc)
			if ok && t.After(after) && !yield(t) {
				return
			}
		}
	}
}

// next is the first instant after `after`.
func (x expr) next(after time.Time, loc *time.Location) (out time.Time) {
	x.each(after, loc, func(t time.Time) bool {
		out = t
		return false
	})
	return out
}

// instant is the earliest moment at which clocks in loc show minute m of day.
// It reports false if they never do. time.Date does not promise which moment
// it picks around a transition, so both offsets in force nearby are tried.
func instant(day time.Time, m int, loc *time.Location) (time.Time, bool) {
	y, mo, d := day.Date()
	wall := time.Date(y, mo, d, 0, m, 0, 0, time.UTC)
	var best time.Time
	for _, near := range [2]time.Duration{-24 * time.Hour, 24 * time.Hour} {
		_, offset := wall.Add(near).In(loc).Zone()
		t := wall.Add(-time.Duration(offset) * time.Second).In(loc)
		ty, tmo, td := t.Date()
		if ty == y && tmo == mo && td == d && t.Hour()*60+t.Minute() == m && (best.IsZero() || t.Before(best)) {
			best = t
		}
	}
	return best, !best.IsZero()
}
