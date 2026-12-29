package engine_test

import (
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// setFollowUp has the whale set a follow-up in a turn of the user.
func setFollowUp(w *enginetest.World, whaleID int64, at string) {
	w.T.Helper()
	w.Dsh.Play(whaleID, func(t *enginetest.Turn) {
		if answer, refused := t.Ours("follow_up", args{"title": "客户回信", "at": at, "what": "看客户回信了没有，回了就照他说的改报价"}); refused {
			w.T.Errorf("follow_up: %s", answer)
		}
		t.Say("好，周一我再看")
	})
	w.Say(whaleID, "客户还没回，过两天你再看看")
}

func TestAFollowUpWakesTheWhaleWhenItIsDue(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		setFollowUp(w, id, "2000-01-03 09:00")
		all, err := w.Routines(ctx, id)
		w.Must(err)
		if len(all) != 1 || !all[0].FollowUp || all[0].Next.IsZero() || all[0].Prompt != "看客户回信了没有，回了就照他说的改报价" {
			t.Fatalf("routines: %+v", all)
		}
		w.Notifications()
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("客户回了，我改好了报价") })
		w.Sleep(2*24*time.Hour + 8*time.Hour)
		if got := woken(w, id); len(got) != 0 {
			t.Fatalf("woken %d times before it was due", len(got))
		}
		w.Sleep(2 * time.Hour)
		got := woken(w, id)
		if len(got) != 1 {
			t.Fatalf("woken %d times", len(got))
		}
		contains(t, "the wake", got[0].Text, "看客户回信了没有")
		if tasks, err := w.Tasks(ctx, id); err != nil || len(tasks) != 0 {
			t.Errorf("tasks: %d, %v", len(tasks), err)
		}
		if n := w.Notifications(); len(n) != 0 {
			t.Errorf("notified of %+v", n)
		}
		all, err = w.Routines(ctx, id)
		w.Must(err)
		if len(all) != 1 || !all[0].Finished || !all[0].Next.IsZero() {
			t.Errorf("after it came: %+v", all)
		}
	})
}

func TestADeletedFollowUpDoesNotCome(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		setFollowUp(w, id, "2000-01-03 09:00")
		all, err := w.Routines(ctx, id)
		w.Must(err)
		w.Must(w.DeleteRoutine(ctx, all[0].ID))
		w.Sleep(4 * 24 * time.Hour)
		if got := woken(w, id); len(got) != 0 {
			t.Errorf("woken %d times", len(got))
		}
	})
}

func TestAFollowUpMissedWhileClosedComesOnceAfter(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		setFollowUp(w, id, "2000-01-03 09:00")
		w.Close()
		w.Pretend(5 * 24 * time.Hour)
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("看过了") })
		w.Reopen()
		w.Sleep(time.Minute)
		got := woken(w, id)
		if len(got) != 1 {
			t.Fatalf("woken %d times", len(got))
		}
		contains(t, "the wake", got[0].Text, "看客户回信了没有")
		w.Sleep(24 * time.Hour)
		if got := woken(w, id); len(got) != 1 {
			t.Errorf("woken %d times", len(got))
		}
	})
}

func TestAFollowUpOverTheLimitWaitsForTheUser(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		setFollowUp(w, id, "2000-01-01 09:00")
		w.StartTask(id, "周报", func(t *enginetest.Turn) { t.Spend(5000, 0, 5000, window); t.Done("写好了") })
		w.Sleep(time.Minute)
		w.Must(w.SetLimits(ctx, engine.Limits{Day: 4000, Task: 1_000_000, Run: 1_000_000}))
		w.Sleep(10 * time.Hour)
		if got := woken(w, id); len(got) != 0 {
			t.Errorf("woken %d times", len(got))
		}
		if !strings.Contains(strings.Join(wakes(w), "\n"), "later") || !strings.Contains(strings.Join(wakes(w), "\n"), "held") {
			t.Errorf("the inbox has %q", wakes(w))
		}
	})
}

func TestAFollowUpIsForLaterAndForFew(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			for i, c := range []struct {
				at      string
				refused bool
			}{
				{"2000-01-20 09:00", true}, // over two weeks
				{"2000-01-02 09:00", false}, {"2000-01-03 09:00", false}, {"2000-01-04 09:00", false},
				{"2000-01-05 09:00", false}, {"2000-01-06 09:00", false},
				{"2000-01-07 09:00", true}, // a sixth
			} {
				if answer, refused := t.Ours("follow_up", args{"title": "看看", "at": c.at, "what": "看看"}); refused != c.refused {
					w.T.Errorf("%d at %s: refused %v: %s", i, c.at, refused, answer)
				}
			}
			t.Say("好")
		})
		w.Say(id, "这些你都记着回头看")
	})
}

func TestAWokenWhaleMaySetAFollowUpAndNothingElse(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		startFollowed(w, id, "初稿", inAnHour)
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			if answer, refused := t.Ours("follow_up", args{"title": "回头看", "at": "2000-01-02 09:00", "what": "看初稿有没有人评论"}); refused {
				w.T.Errorf("follow_up: %s", answer)
			}
			if _, refused := t.Ours("routine_create", args{"title": "周报", "prompt": "写", "cron": "0 9 * * 5"}); !refused {
				w.T.Error("a routine was made in a wake")
			}
			t.Ours("stay_quiet", args{"reason": "nothing_to_add"})
		})
		w.Sleep(time.Hour + time.Minute)
		all, err := w.Routines(ctx, id)
		w.Must(err)
		if len(all) != 1 || !all[0].FollowUp {
			t.Errorf("routines: %+v", all)
		}
	})
}

func TestAFollowUpIsNotForATask(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.StartTask(id, "周报", func(t *enginetest.Turn) {
			if _, refused := t.Ours("follow_up", args{"title": "回头看", "at": "2000-01-02 09:00", "what": "看看"}); !refused {
				w.T.Error("a long task set a follow-up")
			}
			t.Done("写好了")
		})
		w.Sleep(time.Minute)
	})
}

// A follow-up has no task page: what the whale kept quiet about goes with the
// run of the follow-up instead.
func TestAQuietFollowUpShowsWithItsRun(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		setFollowUp(w, id, "2000-01-03 09:00")
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			if answer, refused := t.Ours("stay_quiet", args{"reason": "nothing_to_add"}); refused {
				w.T.Errorf("refused: %s", answer)
			}
			t.Say("客户还没回，没什么要说的。")
		})
		was := len(w.Lines(id))
		w.Sleep(3 * 24 * time.Hour)
		if lines := w.Lines(id); len(lines) != was {
			t.Errorf("the chat got:\n%s", strings.Join(lines[was:], "\n"))
		}
		all, err := w.Routines(ctx, id)
		w.Must(err)
		runs, err := w.RoutineRuns(ctx, all[0].ID)
		w.Must(err)
		if len(runs) != 1 || runs[0].Quiet == nil {
			t.Fatalf("runs: %+v", runs)
		}
		if q := runs[0].Quiet; q.Why != engine.QuietNothingToAdd || q.Said != "客户还没回，没什么要说的。" || q.At.IsZero() {
			t.Errorf("the run shows %+v", q)
		}
	})
}

func TestAFollowUpTheWhaleSpokeOfHasNoQuiet(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		setFollowUp(w, id, "2000-01-03 09:00")
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("客户回了，我改好了报价") })
		w.Sleep(3 * 24 * time.Hour)
		all, err := w.Routines(ctx, id)
		w.Must(err)
		runs, err := w.RoutineRuns(ctx, all[0].ID)
		w.Must(err)
		if len(runs) != 1 || runs[0].Quiet != nil {
			t.Errorf("runs: %+v", runs)
		}
	})
}
