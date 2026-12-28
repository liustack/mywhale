package engine_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/routine"
)

func often(title string) engine.RoutineSpec {
	r := daily(title)
	r.Trigger.Cron = "*/5 * * * *"
	return r
}

func good(t *enginetest.Turn) { t.Done("好了") }

func bad(t *enginetest.Turn) {
	t.Ours("task_finish", args{"task_id": t.Task(), "summary": "网站要登录", "failed": true})
}

func trouble(p engine.Problem) enginetest.Scene {
	return func(t *enginetest.Turn) { t.Fail(p, "") }
}

// stopped gives the cards of routines that were turned off.
func stopped(w *enginetest.World) (all []engine.Ask) {
	w.T.Helper()
	w.Settle()
	waiting, err := w.Waiting(ctx)
	w.Must(err)
	for _, a := range waiting {
		if a.Routine != nil {
			all = append(all, a)
		}
	}
	return all
}

func isOn(w *enginetest.World, whaleID, id int64) bool {
	w.T.Helper()
	all, err := w.Routines(ctx, whaleID)
	w.Must(err)
	i := slices.IndexFunc(all, func(r engine.Routine) bool { return r.ID == id })
	return !all[i].Paused
}

// givenUp has a routine fail until it is turned off.
func givenUp(w *enginetest.World) (whaleID int64, r engine.Routine, a engine.Ask) {
	w.T.Helper()
	whaleID = w.NewWhale("小蓝", "")
	r = makeRoutine(w, whaleID, often("比价"))
	w.Dsh.PlayTask(whaleID, bad, bad, bad)
	w.Sleep(16 * time.Minute)
	all := stopped(w)
	if len(all) != 1 || len(runs(w, r.ID)) != 3 || isOn(w, whaleID, r.ID) {
		w.T.Fatalf("not turned off after three failures: cards %+v, runs %+v", all, runs(w, r.ID))
	}
	return whaleID, r, all[0]
}

func TestARoutineThatFailsThreeTimesIsTurnedOff(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, r, a := givenUp(w)
		w.Sleep(24 * time.Hour)
		if n := len(runs(w, r.ID)); n != 3 {
			t.Errorf("%d runs, want no fourth", n)
		}
		s := a.Routine
		if a.Tool != engine.AskRoutine || a.WhaleID != id || a.TaskID != 0 || s.ID != r.ID || s.Title != "比价" || s.Times != 3 || s.Last.Summary != "网站要登录" ||
			!s.Since.Equal(time.Date(2000, 1, 1, 0, 5, 0, 0, time.UTC)) {
			t.Errorf("the card says %+v", s)
		}
		// Once for the first failure, nothing for the second, and the card.
		if got := told(w); len(got) != 2 || !strings.HasPrefix(got[0], "task_failed: ") || !strings.HasPrefix(got[1], "needs_you: ") {
			t.Errorf("notifications: %q", got)
		}
		w.Restart()
		if all := stopped(w); len(all) != 1 || all[0].ID != a.ID || strings.Count(chat(w, id), "approval ") != 1 {
			t.Errorf("cards after a restart: %+v", all)
		}
	})
}

func TestWhatDoesNotTurnARoutineOff(t *testing.T) {
	for name, scenes := range map[string][]enginetest.Scene{
		"one that went well in between": {bad, bad, good, bad, bad, good},
		"no network":                    {trouble(engine.Offline), trouble(engine.Offline), trouble(engine.Offline), trouble(engine.Offline)},
		"too many requests":             {trouble(engine.RateLimited), trouble(engine.RateLimited), trouble(engine.RateLimited)},
		"the servers":                   {trouble(engine.ServerError), trouble(engine.ServerError), trouble(engine.ServerError)},
		"no network among failures":     {bad, trouble(engine.Offline), bad, trouble(engine.Offline), good},
	} {
		t.Run(name, func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				id := w.NewWhale("小蓝", "")
				r := makeRoutine(w, id, often("比价"))
				w.Dsh.PlayTask(id, scenes...)
				w.Sleep(time.Hour + time.Minute)
				if n := len(runs(w, r.ID)); n != 12 || !isOn(w, id, r.ID) || len(stopped(w)) != 0 {
					t.Errorf("%d runs in an hour, on: %v, cards %+v", n, isOn(w, id, r.ID), stopped(w))
				}
			})
		})
	}
}

// What waiting helps with is not told outside the window, however often.
func TestTroubleThatPassesIsNotTold(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		makeRoutine(w, id, often("比价"))
		w.Dsh.PlayTask(id, trouble(engine.Offline), trouble(engine.ServerError))
		w.Sleep(11 * time.Minute)
		wantTold(t, w)
	})
}

func TestAFailureCountsWithNoNetworkInBetween(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		r := makeRoutine(w, id, often("比价"))
		w.Dsh.PlayTask(id, bad, trouble(engine.Offline), bad, bad)
		w.Sleep(time.Hour)
		if all := stopped(w); len(all) != 1 || all[0].Routine.Times != 3 || len(runs(w, r.ID)) != 4 {
			t.Errorf("cards %+v after %d runs", all, len(runs(w, r.ID)))
		}
	})
}

// However it is turned on again, it makes up for what it missed once.
func TestTurningItOnAgainRunsItOnce(t *testing.T) {
	for name, on := range map[string]func(w *enginetest.World, r engine.Routine, a engine.Ask) error{
		"on the card": func(w *enginetest.World, _ engine.Routine, a engine.Ask) error { return w.Approve(ctx, a.ID) },
		"on its page": func(w *enginetest.World, r engine.Routine, _ engine.Ask) error {
			return w.PauseRoutine(ctx, r.ID, false)
		},
		"after it was denied": func(w *enginetest.World, r engine.Routine, a engine.Ask) error {
			w.Must(w.Deny(ctx, a.ID))
			w.Sleep(time.Hour)
			if n := len(runs(w, r.ID)); n != 3 || isOn(w, r.WhaleID, r.ID) {
				w.T.Errorf("%d runs after a no", n)
			}
			return w.PauseRoutine(ctx, r.ID, false)
		},
	} {
		t.Run(name, func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				id, r, a := givenUp(w)
				w.Sleep(3*time.Hour + 2*time.Minute)
				w.Must(on(w, r, a))
				w.Sleep(time.Second)
				w.Must(w.PauseRoutine(ctx, r.ID, false)) // nothing more to turn on
				if err := w.Approve(ctx, a.ID); err == nil {
					t.Error("the card can be allowed twice")
				}
				w.Sleep(time.Second)
				all := runs(w, r.ID)
				if len(all) != 4 || all[0].Cause != routine.TriggerResumed || all[0].Status != routine.StatusDone || !isOn(w, id, r.ID) || len(stopped(w)) != 0 {
					t.Fatalf("runs right after: %+v, cards %+v", all, stopped(w))
				}
				contains(t, "what it is told", w.Dsh.TaskChat(id)[3].Text, "makes up for")
				w.Sleep(5 * time.Minute)
				if n := len(runs(w, r.ID)); n != 5 {
					t.Errorf("%d runs, want it back on its schedule", n)
				}
			})
		})
	}
}

func TestTheCountStartsAnewOnceItIsOnAgain(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, r, a := givenUp(w)
		w.Dsh.PlayTask(id, bad, bad, bad)
		w.Must(w.Approve(ctx, a.ID))
		w.Sleep(7 * time.Minute)
		if n := len(runs(w, r.ID)); n != 5 || !isOn(w, id, r.ID) {
			t.Fatalf("%d runs, on: %v, want it to go on after two more failures", n, isOn(w, id, r.ID))
		}
		w.Sleep(time.Hour)
		if all := stopped(w); len(runs(w, r.ID)) != 6 || len(all) != 1 || all[0].Routine.Times != 3 {
			t.Errorf("%d runs, cards %+v", len(runs(w, r.ID)), all)
		}
	})
}

func TestTheCardGoesWithTheRoutine(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		_, r, a := givenUp(w)
		w.Must(w.DeleteRoutine(ctx, r.ID))
		if m, err := w.Message(ctx, a.MessageID); err != nil || len(stopped(w)) != 0 || m.Ask.Status != approval.Cancelled {
			t.Errorf("the card is %+v, %v", m.Ask, err)
		}
	})
}

// The trigger is the user who deletes the routine at the very moment its last run
// is written down.
func TestARoutineDeletedAsItsRunEndsLeavesNothing(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		makeRoutine(w, id, often("比价"))
		_, err := w.DB.Exec(`CREATE TRIGGER deleted AFTER INSERT ON approval BEGIN DELETE FROM routines; END`)
		w.Must(err)
		w.Dsh.PlayTask(id, bad, bad, bad)
		w.Sleep(16 * time.Minute)
		if all, err := w.Routines(ctx, id); err != nil || len(all) != 0 || len(stopped(w)) != 0 {
			t.Errorf("routines %+v, %v, cards %+v, want neither", all, err, stopped(w))
		}
		if n := strings.Count(chat(w, id), "task outcome failed"); n != 3 {
			t.Errorf("%d failures told, want 3:\n%s", n, chat(w, id))
		}
	})
}

// The application can go away after the card was made and before the routine was
// turned off. Then the routine is on, and there must be no card that says
// otherwise.
func TestACardOfARoutineThatIsOnIsDropped(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		_, r, _ := givenUp(w)
		w.Close()
		if _, err := w.DB.Exec(fmt.Sprintf(`UPDATE routines SET paused = 0 WHERE id = %d`, r.ID)); err != nil {
			t.Fatal(err)
		}
		w.Reopen()
		if all := stopped(w); len(all) != 0 {
			t.Errorf("cards: %+v", all)
		}
	})
}
