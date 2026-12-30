package engine_test

import (
	"errors"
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

// A thread that was cut off can be put off as a card can. Nothing is decided:
// it stays cut off, is still listed, counts on its whale as put off, and comes
// back in the morning, told of once more. It can be decided while put off.
func TestACutOffThreadCanBePutOff(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := w.StartTask(id, "下载", func(t *enginetest.Turn) { t.Fail(engine.Offline, "") })
		other := w.StartTask(id, "整理", func(t *enginetest.Turn) { t.Fail(engine.Offline, "") })
		w.Sleep(time.Minute)
		w.Notifications()
		until, err := w.PutOffTask(ctx, k.ID)
		w.Must(err)
		if in := until.Sub(w.Clock()); until.Hour() != 9 || in < 4*time.Hour || in > 28*time.Hour {
			t.Errorf("it comes back %s, in %s", until, in)
		}
		if got := phase(t, w, k.ID, engine.TaskInterrupted); !got.Later.Equal(until) {
			t.Errorf("put off: %+v", got.Later)
		}
		if got := halted(w); !slices.Equal(got, []int64{k.ID, other.ID}) {
			t.Errorf("waiting: %v", got)
		}
		if n := w.Whale(id); n.Waiting != 1 || n.PutOff != 1 {
			t.Errorf("the whale: %d waiting, %d put off", n.Waiting, n.PutOff)
		}
		if a := away(w, id); slices.Contains(a.Halted, k.ID) {
			t.Errorf("away counts the one put off: %+v", a)
		}
		if _, err := w.PutOffTask(ctx, 99); err == nil {
			t.Error("put off one that is not there")
		}
		w.Sleep(until.Sub(w.Clock()) - time.Minute)
		if len(w.Notifications()) != 0 || w.TaskNow(k.ID).Later.IsZero() {
			t.Error("back before its time")
		}
		w.Sleep(time.Minute)
		wantTold(t, w, "needs_you: 小蓝: 下载")
		if got := phase(t, w, k.ID, engine.TaskInterrupted); !got.Later.IsZero() {
			t.Errorf("still put off: %v", got.Later)
		}
		if n := w.Whale(id); n.Waiting != 2 || n.PutOff != 0 {
			t.Errorf("the whale: %d waiting, %d put off", n.Waiting, n.PutOff)
		}

		_, err = w.PutOffTask(ctx, other.ID)
		w.Must(err)
		w.Restart()
		w.Settle()
		if got := w.TaskNow(other.ID); got.Later.IsZero() {
			t.Error("a restart took back putting it off")
		}
		w.Must(w.TakeUpTask(ctx, other.ID))
		if got := w.TaskNow(other.ID); !got.Later.IsZero() {
			t.Errorf("taken up: %v", got.Later)
		}
		_, err = w.PutOffTask(ctx, other.ID)
		w.Must(err)
		w.Dsh.PlayTask(id, done)
		w.Must(w.ContinueTask(ctx, other.ID, 0))
		w.Settle()
		if got := w.TaskNow(other.ID); !got.Later.IsZero() || got.Phase == engine.TaskInterrupted {
			t.Errorf("went on: %s, put off until %v", got.Phase, got.Later)
		}
		if _, err := w.PutOffTask(ctx, other.ID); !errors.Is(err, engine.ErrTaskOver) {
			t.Errorf("putting off one that went on: %v", err)
		}
	})
}

// One that would not stop can be put off as one cut off can. Nothing is
// decided: what runs runs on, it is still listed, counts as put off, and comes
// back in the morning. Once what ran has ended it is stopped, and put off no
// more.
func TestAThreadThatWouldNotStopCanBePutOff(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		var end func()
		k := w.StartTask(id, "搬文件", func(t *enginetest.Turn) { end = t.Job("rsync"); t.Hang() })
		w.Dsh.Do(func(f *enginetest.Faults) { f.StopLeaves = []string{"rsync"} })
		w.Must(w.StopTask(ctx, k.ID))
		w.Sleep(time.Minute)
		w.Notifications()
		until, err := w.PutOffTask(ctx, k.ID)
		w.Must(err)
		if got := w.TaskNow(k.ID); !got.Later.Equal(until) || len(got.Left) != 1 {
			t.Errorf("put off until %v, left %v", got.Later, got.Left)
		}
		if got := halted(w); !slices.Equal(got, []int64{k.ID}) {
			t.Errorf("waiting: %v", got)
		}
		if n := w.Whale(id); n.Waiting != 0 || n.PutOff != 1 {
			t.Errorf("the whale: %d waiting, %d put off", n.Waiting, n.PutOff)
		}
		w.Must(w.TakeUpTask(ctx, k.ID))
		if got := w.TaskNow(k.ID); !got.Later.IsZero() {
			t.Errorf("taken up: %v", got.Later)
		}
		until, err = w.PutOffTask(ctx, k.ID)
		w.Must(err)
		w.Sleep(until.Sub(w.Clock()) + time.Minute)
		if got := w.TaskNow(k.ID); !got.Later.IsZero() || len(got.Left) != 1 {
			t.Errorf("not back in the morning: put off until %v, left %v", got.Later, got.Left)
		}
		if n := w.Whale(id); n.Waiting != 1 || n.PutOff != 0 {
			t.Errorf("the whale: %d waiting, %d put off", n.Waiting, n.PutOff)
		}
		_, err = w.PutOffTask(ctx, k.ID)
		w.Must(err)
		end()
		w.Sleep(time.Minute)
		if got := phase(t, w, k.ID, engine.TaskStopped); !got.Later.IsZero() {
			t.Errorf("stopped, and still put off until %v", got.Later)
		}
		if got := halted(w); len(got) != 0 {
			t.Errorf("still waiting: %v", got)
		}
	})
}
