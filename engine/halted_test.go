package engine_test

import (
	"slices"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// halted gives the numbers of the threads that wait for the user to say
// whether they go on, or to stop them once more.
func halted(w *enginetest.World) []int64 {
	w.T.Helper()
	all, err := w.Halted(ctx)
	w.Must(err)
	var out []int64
	for _, k := range all {
		out = append(out, k.ID)
	}
	return out
}

// A thread that was cut off waits for the user as an approval does: it is
// listed with what waits, counts on its whale, and is gone from both once they
// decide. A restart tells nobody: the ones it cut off are there to go through.
func TestACutOffThreadWaitsForTheUser(t *testing.T) {
	for name, again := range map[string]func(*enginetest.World){"quit": (*enginetest.World).Restart, "power cut": (*enginetest.World).Kill} {
		t.Run(name, func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				id := w.NewWhale("小蓝", "")
				goOn := w.StartTask(id, "整理", long)
				giveUp := w.StartTask(id, "下载", long)
				w.Notifications()
				again(w)
				w.Settle()
				if got := halted(w); !slices.Equal(got, []int64{goOn.ID, giveUp.ID}) {
					t.Fatalf("waiting: %v", got)
				}
				all, err := w.Halted(ctx)
				w.Must(err)
				if all[0].Why == nil || all[0].UpdatedAt.IsZero() {
					t.Errorf("it does not say how it was left, or since when: %+v", all[0])
				}
				if n := w.Whale(id).Waiting; n != 2 {
					t.Errorf("the whale has %d things waiting", n)
				}
				wantTold(t, w)
				w.Dsh.PlayTask(id, done)
				w.Must(w.ContinueTask(ctx, goOn.ID, 0))
				w.Must(w.StopTask(ctx, giveUp.ID))
				w.Settle()
				if got := halted(w); len(got) != 0 {
					t.Errorf("still waiting: %v", got)
				}
				if n := w.Whale(id).Waiting; n != 0 {
					t.Errorf("the whale has %d things waiting", n)
				}
			})
		})
	}
}

// One that would not stop waits to be stopped once more, until it ends.
func TestAThreadThatWouldNotStopWaitsForTheUser(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		var end func()
		k := w.StartTask(id, "搬文件", func(t *enginetest.Turn) { end = t.Job("rsync"); t.Hang() })
		w.Dsh.Do(func(f *enginetest.Faults) { f.StopLeaves = []string{"rsync"} })
		w.Must(w.StopTask(ctx, k.ID))
		w.Sleep(time.Minute)
		if got := halted(w); !slices.Equal(got, []int64{k.ID}) {
			t.Fatalf("waiting: %v", got)
		}
		if n := w.Whale(id).Waiting; n != 1 {
			t.Errorf("the whale has %d things waiting", n)
		}
		end()
		w.Sleep(time.Minute)
		phase(t, w, k.ID, engine.TaskStopped)
		if got := halted(w); len(got) != 0 {
			t.Errorf("still waiting: %v", got)
		}
	})
}

// One that is cut off while the app runs is told as something that waits, but
// not when it went on before the notification was due.
func TestACutOffThreadIsToldAsWaiting(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := w.StartTask(id, "下载", func(t *enginetest.Turn) { t.Fail(engine.Offline, "") })
		wantTold(t, w, "needs_you: 小蓝: 下载")
		w.Sleep(time.Hour)
		w.Dsh.PlayTask(id, func(t *enginetest.Turn) { t.Fail(engine.Offline, "") }, done)
		w.Must(w.ContinueTask(ctx, k.ID, 0))
		w.Must(w.ContinueTask(ctx, k.ID, 0))
		wantTold(t, w, "task_done: 小蓝: 下载")
	})
}

// While the user was away, a thread that was cut off is among what waits for
// them, not among what did not get done.
func TestAwayCountsACutOffThreadAsWaiting(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		away(w, id)
		k := w.StartTask(id, "下载", func(t *enginetest.Turn) { t.Fail(engine.Offline, "") })
		w.Sleep(time.Hour)
		a := away(w, id)
		if a.Failed.Count != 0 || !slices.Equal(a.Halted, []int64{k.ID}) || a.None() {
			t.Errorf("%+v", a)
		}
	})
}
