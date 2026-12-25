package engine_test

import (
	"slices"
	"testing"
	"time"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

func retrying(w *enginetest.World, whale int64) engine.Retry {
	all, err := w.Whales(ctx, true)
	w.Must(err)
	i := slices.IndexFunc(all, func(x engine.Whale) bool { return x.ID == whale })
	return all[i].Status.Retry
}

func TestATryThatFailsShowsUntilOneGetsThrough(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Say("写")
			t.Retry(engine.ServerError, "503", 1, 5)
			t.Pause(time.Second)
			t.Retry(engine.RateLimited, "429", 2, 5)
			t.Pause(time.Second)
			t.Say("好了")
			t.Hang()
		})
		w.Say(id, "写")
		if got := retrying(w, id); got != (engine.Retry{Problem: engine.ServerError, Attempt: 1, Max: 5}) {
			t.Errorf("after the first: %+v", got)
		}
		w.Sleep(time.Second)
		if got := retrying(w, id); got != (engine.Retry{Problem: engine.RateLimited, Attempt: 2, Max: 5}) {
			t.Errorf("after the second: %+v", got)
		}
		w.Sleep(time.Second)
		if got := retrying(w, id); got != (engine.Retry{}) {
			t.Errorf("it writes, and still shows %+v", got)
		}
		lines(t, w, id, "user sent: 写", "whale streaming: 好了")
		// Being turned away costs nothing. The other may have.
		booked(t, w, id, "turn 20000/0 1 guessed")
	})
}

func TestTriesOfATaskCountTowardsItsLimit(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Must(w.SetLimits(ctx, engine.Limits{Day: 1_000_000, Task: 50_000, Run: 50_000}))
		tries := 0
		k := w.StartTask(id, "查", func(t *enginetest.Turn) {
			for {
				tries++
				t.Retry(engine.ServerError, "503", tries, 99)
				t.Pause(time.Second)
			}
		})
		if x := w.TaskNow(k.ID); x.Retry.Attempt != 1 {
			t.Errorf("the task shows %+v", x.Retry)
		}
		w.Sleep(time.Minute)
		phase(t, w, k.ID, engine.TaskInterrupted)
		if tries != 3 {
			t.Errorf("%d tries of 20000 within 50000, want 3", tries)
		}
		contains(t, "conversation", chat(w, id), "over_limit: task")
	})
}

func TestWhatDshMakesOfADecision(t *testing.T) {
	const do = `{"command":"rm -r build"}`
	for name, c := range map[string]struct {
		play  enginetest.Scene
		allow bool
		says  string // the notice, if any
	}{
		"it goes by it": {func(t *enginetest.Turn) { t.Do("bash", do, "清"); t.Say("好") }, true, ""},
		"it does not do what was approved": {
			func(t *enginetest.Turn) { t.Defy(t.Call("bash", do), "bash", "清"); t.Say("好") }, true,
			"notice overruled: bash: rm -r build",
		},
		"it does what was refused": {
			func(t *enginetest.Turn) {
				t.Defy(t.Call("bash", do), "bash", "清")
				t.Pause(time.Second)
				t.Say("好")
			}, false,
			"notice unapproved: bash: rm -r build",
		},
	} {
		t.Run(name, func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				id := w.NewWhale("小蓝", "")
				w.Dsh.Play(id, c.play)
				w.Say(id, "清理")
				if ask := w.Waits().ID; c.allow {
					w.Must(w.Approve(ctx, ask))
				} else {
					w.Must(w.Deny(ctx, ask))
				}
				w.Sleep(time.Minute)
				got := chat(w, id)
				if c.says == "" {
					lacks(t, "conversation", got, "notice")
				} else {
					contains(t, "conversation", got, c.says)
				}
				if c.allow {
					contains(t, "conversation", got, "whale done: 好")
				} else {
					lacks(t, "it went on", got, "好")
				}
			})
		})
	}
}

// Nothing may be done that the user did not agree to, wherever the yes came
// from.
func TestATaskThatDoesNotWaitForTheUserIsStopped(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := w.StartTask(id, "清理", func(t *enginetest.Turn) {
			t.Preempt(t.Call("bash", rm), "bash", "清", true)
			t.Pause(time.Minute)
			t.Done("好了")
		})
		w.Sleep(time.Hour)
		phase(t, w, k.ID, engine.TaskInterrupted)
		contains(t, "conversation", chat(w, id), "task outcome interrupted: unapproved: bash: rm -r build")
		if all, _ := w.Waiting(ctx); len(all) != 0 {
			t.Errorf("still waiting: %+v", all)
		}
	})
}

func TestAnAskThatIsTakenBackLapses(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Preempt(t.Call("bash", rm), "bash", "清", false)
			t.Withdraw(engine.Question{ID: "a", Text: "甲？"}, engine.Question{ID: "b", Text: "乙？"})
			t.Pause(time.Second)
			t.Say("算了")
		})
		w.Say(id, "清理")
		state(t, w, id, engine.Thinking)
		if all, _ := w.Waiting(ctx); len(all) != 0 {
			t.Errorf("still waiting: %+v", all)
		}
		ms, err := w.Messages(ctx, id, 0, 50)
		w.Must(err)
		n := 0
		for _, m := range ms {
			if m.Ask != nil {
				if n++; m.Ask.Status != approval.Cancelled {
					t.Errorf("%+v is not taken back", m.Ask)
				}
			}
		}
		if n != 3 {
			t.Errorf("%d cards, want 3", n)
		}
		w.Sleep(time.Second)
		contains(t, "conversation", chat(w, id), "whale done: 算了")
	})
}

func TestAnAccountWithoutWebSearch(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Do(func(f *enginetest.Faults) { f.NoWebSearch = true })
		w.Say(id, "你好")
		lines(t, w, id, "user sent: 你好", "whale done: ok")
		if got := problems(w); !slices.Equal(got, []engine.Problem{engine.NoWebSearch}) {
			t.Errorf("health: %v", got)
		}
		starts := len(w.Dsh.Starts())
		w.Must(w.TryAgain(ctx, engine.NoWebSearch))
		w.Sleep(time.Minute)
		if n := len(w.Dsh.Starts()); n != starts {
			t.Error("dsh was started again for nothing")
		}
		w.Restart()
		w.Dsh.Do(func(f *enginetest.Faults) { f.NoWebSearch = true })
		w.Say(id, "再来")
		if got := problems(w); len(got) != 1 {
			t.Errorf("health: %v", got)
		}
		w.Dsh.Do(func(f *enginetest.Faults) { f.NoWebSearch = false })
		w.Say(id, "再来")
		if got := problems(w); len(got) != 0 {
			t.Errorf("the account has it now, health: %v", got)
		}
	})
}
