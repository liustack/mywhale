package engine_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/whale"
)

func done(t *enginetest.Turn) { t.Done("好了") }

func failed(t *enginetest.Turn) {
	t.Ours("task_finish", args{"task_id": t.Task(), "summary": "没网", "failed": true})
}

// away has the user come to the chat of a whale, and gives what they missed.
func away(w *enginetest.World, id int64) engine.Away {
	w.T.Helper()
	w.Settle()
	a, err := w.Seen(ctx, id)
	w.Must(err)
	return a
}

// What came is counted by its sort, below the place the user left, and only
// once.
func TestWhatCameWhileAway(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		if a := away(w, id); !a.None() || a.After != 0 {
			t.Errorf("before anything: %+v", a)
		}
		w.StartTask(id, "看着做完的", done)
		away(w, id)
		makeRoutine(w, id, daily("早报"))
		reminder := daily("喝水")
		reminder.Prompt, reminder.Remind = "", "喝水"
		makeRoutine(w, id, reminder)
		w.Dsh.PlayTask(id, func(t *enginetest.Turn) { t.Pause(time.Hour); t.Done("好了") }, failed)
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Ours("task_start", args{"title": "整理", "brief": "整理"})
			t.Ours("task_start", args{"title": "下载", "brief": "下载"})
			for _, name := range []string{"阿白", "阿黑"} {
				t.Ours("whale_propose", args{"codename": name, "duty": "管账", "message": "管账"})
			}
			t.Say("都去做了")
		})
		said := w.Say(id, "整理，下载，再说说管账的事")
		w.Dsh.PlayTask(id, done)
		w.Sleep(24 * time.Hour)
		all, err := w.Waiting(ctx)
		w.Must(err)
		_, err = w.Later(ctx, all[0].ID)
		w.Must(err)
		w.Restart()
		a := away(w, id)
		if a.After != said.ID || a.Threads.Count != 1 || a.Runs.Count != 2 || a.Failed.Count != 1 || !slices.Equal(a.Waiting, []int64{all[1].ID}) {
			t.Fatalf("a day later: %+v", a)
		}
		at := func(message int64) engine.Message {
			m, err := w.Message(ctx, message)
			w.Must(err)
			return m
		}
		if m := at(a.Threads.First); m.Outcome == nil || m.Outcome.Title != "整理" {
			t.Errorf("the first thread that got done is %+v", m)
		}
		if m := at(a.Failed.First); m.Outcome == nil || m.Outcome.Title != "下载" {
			t.Errorf("the first that did not is %+v", m)
		}
		if m := at(a.Runs.First); m.Kind != whale.KindRoutine && (m.Outcome == nil || m.Outcome.Title != "早报") {
			t.Errorf("the first run is %+v", m)
		}
		if a := away(w, id); !a.None() {
			t.Errorf("once seen: %+v", a)
		}
	})
}

// Someone who only looked into another chat was not away. And what waits in the
// log of a thread is told once like the rest.
func TestAwayTakesAWhile(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.StartTask(id, "整理", func(t *enginetest.Turn) { t.Do("bash", rm, "清一下"); t.Done("好了") })
		if a := away(w, id); len(a.Waiting) != 0 {
			t.Errorf("a moment later: %+v", a)
		}
		w.Sleep(time.Hour)
		if a := away(w, id); len(a.Waiting) != 0 {
			t.Errorf("they had seen it: %+v", a)
		}
		w.StartTask(id, "再整理", func(t *enginetest.Turn) { t.Pause(time.Minute); t.Do("bash", rm, "再清一下"); t.Done("好了") })
		away(w, id)
		w.Sleep(time.Hour)
		if a := away(w, id); len(a.Waiting) != 1 {
			t.Errorf("an hour later: %+v", a)
		}
		if a := away(w, id); len(a.Waiting) != 0 {
			t.Errorf("once seen: %+v", a)
		}
	})
}

// A thread the user stopped is no news to them, and one that was woken again
// counts by how it went at last.
func TestAwayLeavesOutWhatTheUserDid(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		stopped := w.StartTask(id, "不做了", long)
		again := w.StartTask(id, "再来一次", func(t *enginetest.Turn) { t.Fail(engine.Offline, "") })
		w.Must(w.StopTask(ctx, stopped.ID))
		w.Dsh.PlayTask(id, done)
		w.Must(w.ContinueTask(ctx, again.ID, 0))
		w.Sleep(time.Hour)
		if a := away(w, id); a.Threads.Count != 1 || a.Failed.Count != 0 {
			t.Errorf("%+v", a)
		}
	})
}

// A run that could not begin has no thread, and is told all the same.
func TestAwayTellsOfARunThatNeverBegan(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.StartTask(id, "大活", func(t *enginetest.Turn) { t.Spend(100, 0, 1, window); t.Done("好了") })
		away(w, id)
		w.Must(w.SetLimits(ctx, engine.Limits{Day: 50, Task: 1000, Run: 1000}))
		makeRoutine(w, id, daily("早报"))
		w.Sleep(10 * time.Hour)
		if a := away(w, id); a.Failed.Count != 1 || a.Runs.Count != 0 {
			t.Errorf("%+v", a)
		}
	})
}

func TestAwayOfAWhaleThatIsNotThere(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		if _, err := w.Seen(ctx, 99); !errors.Is(err, whale.ErrWhaleNotFound) {
			t.Errorf("%v", err)
		}
	})
}

// A trial is neither a run nor a thread, and has a line of its own.
func TestAwayLeavesOutTrials(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		r, err := w.DraftRoutine(ctx, id, daily("早报"))
		w.Must(err)
		w.Dsh.PlayLook(id, func(t *enginetest.Turn) { t.Say("会有一份早报") })
		try(w, r.ID)
		away(w, id)
		if x := tried(w, r.ID); x.Status != engine.RunStatus("done") {
			t.Fatalf("the trial is %+v", x)
		}
		w.Sleep(time.Hour)
		if a := away(w, id); !a.None() {
			t.Errorf("after a trial: %+v", a)
		}
	})
}
