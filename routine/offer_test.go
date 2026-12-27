package routine_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/liustack/mywhale/routine"
)

func (e *env) offer(spec routine.Spec) routine.Offer {
	e.t.Helper()
	o, err := e.s.Offer(e.ctx, 1, spec, false)
	if err != nil {
		e.t.Fatalf("Offer: %v", err)
	}
	return o
}

func (e *env) routines(want int) {
	e.t.Helper()
	all, err := e.s.List(e.ctx, 1, e.now)
	if err != nil || len(all) != want {
		e.t.Errorf("%d routines, %v, want %d", len(all), err, want)
	}
}

// An offer is only words. Nothing comes up for it, however long it waits.
func TestAnOfferSchedulesNothing(t *testing.T) {
	e := newEnv(t)
	o := e.offer(cronSpec("0 9 * * *"))
	if o.Status != routine.OfferOpen || o.Title != "report" || o.Trigger.Cron != "0 9 * * *" || o.RoutineID != 0 {
		t.Errorf("offered %+v", o)
	}
	e.now = e.now.Add(72 * time.Hour)
	if runs, err := e.s.Due(e.ctx, e.now); err != nil || len(runs) != 0 {
		t.Errorf("due: %+v, %v", runs, err)
	}
	if at, err := e.s.NextAt(e.ctx, e.now); err != nil || !at.IsZero() {
		t.Errorf("next: %v, %v", at, err)
	}
	e.routines(0)
	if _, err := e.s.Offer(e.ctx, 1, cronSpec("0 10 * * *"), false); !errors.Is(err, routine.ErrOfferOpen) {
		t.Errorf("a second one: %v", err)
	}
}

// Taking one makes the routine the user saved, once.
func TestTakingAnOffer(t *testing.T) {
	e := newEnv(t)
	o := e.offer(cronSpec("0 9 * * *"))
	bad := cronSpec("nonsense")
	if _, err := e.s.TakeOffer(e.ctx, o.ID, bad, nil, false); !errors.Is(err, routine.ErrCron) {
		t.Errorf("a bad schedule: %v", err)
	}
	if got, err := e.s.GetOffer(e.ctx, o.ID); err != nil || got.Status != routine.OfferOpen {
		t.Errorf("after that it is %s, %v", got.Status, err)
	}
	mine := cronSpec("30 8 * * *")
	r, err := e.s.TakeOffer(e.ctx, o.ID, mine, nil, false)
	if err != nil || !reflect.DeepEqual(r.Spec, mine) || r.WhaleID != 1 {
		t.Fatalf("made %+v, %v", r, err)
	}
	if got, _ := e.s.GetOffer(e.ctx, o.ID); got.Status != routine.OfferTaken || got.RoutineID != r.ID {
		t.Errorf("the offer is %+v", got)
	}
	if _, err := e.s.TakeOffer(e.ctx, o.ID, mine, nil, false); !errors.Is(err, routine.ErrOfferClosed) {
		t.Errorf("taking it twice: %v", err)
	}
	if _, err := e.s.DeclineOffer(e.ctx, o.ID); !errors.Is(err, routine.ErrOfferClosed) {
		t.Errorf("declining what was taken: %v", err)
	}
	e.routines(1)
}

// One the user wants to try first is off until they let it run.
func TestTakingAnOfferToTryItFirst(t *testing.T) {
	e := newEnv(t)
	o := e.offer(cronSpec("0 9 * * *"))
	r, err := e.s.TakeOffer(e.ctx, o.ID, o.Spec, nil, true)
	if err != nil || !r.Paused {
		t.Fatalf("made %+v, %v", r, err)
	}
	if next, err := e.s.Next(e.ctx, r.ID, e.now); err != nil || !next.IsZero() {
		t.Errorf("it comes up at %v, %v", next, err)
	}
}

// What was turned down is not offered again, under the same name or as the
// same work at the same time.
func TestADeclinedOfferIsNotRepeated(t *testing.T) {
	e := newEnv(t)
	o := e.offer(cronSpec("0 9 * * *"))
	if got, err := e.s.DeclineOffer(e.ctx, o.ID); err != nil || got.Status != routine.OfferDeclined {
		t.Fatalf("declined: %+v, %v", got, err)
	}
	named, same, other := cronSpec("0 18 * * 5"), cronSpec("0 9 * * *"), cronSpec("0 18 * * 5")
	named.Title, named.Prompt = " Report ", "sum up the week"
	same.Title = "Morning note"
	other.Title, other.Prompt = "Friday", "sum up the week"
	for _, spec := range []routine.Spec{named, same} {
		if _, err := e.s.Offer(e.ctx, 1, spec, false); !errors.Is(err, routine.ErrOfferDeclined) {
			t.Errorf("offering %+v again: %v", spec, err)
		}
	}
	if all, err := e.s.Offers(e.ctx, 1, routine.OfferDeclined); err != nil || len(all) != 1 {
		t.Errorf("turned down: %+v, %v", all, err)
	}
	e.offer(other)
	// Another whale is another matter.
	if _, err := e.s.Offer(e.ctx, 2, named, false); err != nil {
		t.Errorf("another whale: %v", err)
	}
}

func TestAnOfferComesAgain(t *testing.T) {
	e := newEnv(t)
	once := routine.Spec{Title: "t", Prompt: "p", Timezone: "UTC", Trigger: routine.Trigger{At: e.now.Add(time.Hour)}}
	scan := routine.Spec{Title: "t", Prompt: "p", Timezone: "UTC", Trigger: routine.Trigger{Watch: routine.Watch{Path: "/in"}, Once: true}}
	for _, spec := range []routine.Spec{once, scan} {
		if _, err := e.s.Offer(e.ctx, 1, spec, false); !errors.Is(err, routine.ErrOfferOnce) {
			t.Errorf("%+v: %v", spec.Trigger, err)
		}
	}
}
