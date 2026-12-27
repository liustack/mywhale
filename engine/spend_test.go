package engine_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// books gives the steps on record of a whale, the estimated ones marked.
func books(t *testing.T, w *enginetest.World, whale int64) (out []string) {
	t.Helper()
	rows, err := w.DB.Query(`SELECT kind, input, cached, output, estimated FROM spend WHERE whale_id = ? ORDER BY id`, whale)
	w.Must(err)
	defer rows.Close()
	for rows.Next() {
		var kind string
		var in, cached, got int64
		var guess bool
		w.Must(rows.Scan(&kind, &in, &cached, &got, &guess))
		s := fmt.Sprintf("%s %d/%d %d", kind, in, cached, got)
		if guess {
			s += " guessed"
		}
		out = append(out, s)
	}
	w.Must(rows.Err())
	return out
}

func booked(t *testing.T, w *enginetest.World, whale int64, want ...string) {
	t.Helper()
	if got := books(t, w, whale); !slices.Equal(got, want) {
		t.Errorf("on record\n%q, want\n%q", got, want)
	}
}

// dsh gives no bill for a call that was cut off. What it may have cost is in
// the books all the same, or a limit would be passed without anybody noticing.
func TestACallThatWasCutOffIsGuessed(t *testing.T) {
	step := func(t *enginetest.Turn) {
		t.Say("先看")
		t.Bill(engine.Used{Input: 40_000, Cached: 30_000, Output: 100, Context: 40_100, Window: window})
		t.Use("read", `{"file_path":"a"}`, "")
	}
	const first = "turn 40000/30000 100"
	for name, c := range map[string]struct {
		play enginetest.Scene
		end  func(w *enginetest.World, id int64)
		want []string
	}{
		"stopped while it wrote": {
			func(t *enginetest.Turn) { step(t); t.Say("写到一半"); t.Hang() },
			func(w *enginetest.World, id int64) { w.Must(w.Stop(ctx, id)) },
			[]string{first, "turn 40100/0 4 guessed"},
		},
		"stopped before anything of it": {
			func(t *enginetest.Turn) { step(t); t.Hang() },
			func(w *enginetest.World, id int64) { w.Must(w.Stop(ctx, id)) },
			[]string{first, "turn 40100/0 0 guessed"},
		},
		"stopped in the first one": {
			func(t *enginetest.Turn) { t.Think("想想"); t.Hang() },
			func(w *enginetest.World, id int64) { w.Must(w.Stop(ctx, id)) },
			[]string{"turn 20000/0 2 guessed"},
		},
		"stopped while a tool ran": {
			func(t *enginetest.Turn) {
				t.Bill(engine.Used{Input: 40_000, Output: 100, Context: 40_100, Window: window})
				t.Call("bash", `{"command":"make"}`)
				t.Hang()
			},
			func(w *enginetest.World, id int64) { w.Must(w.Stop(ctx, id)) },
			[]string{"turn 40000/0 100"},
		},
		"stopped once it was told more": {
			func(t *enginetest.Turn) {
				t.Say("先看")
				t.Bill(engine.Used{Input: 40_000, Output: 100, Context: 40_100, Window: window})
				t.Steered()
				t.Hang()
			},
			func(w *enginetest.World, id int64) { w.Say(id, "还有"); w.Must(w.Stop(ctx, id)) },
			[]string{"turn 40000/0 100", "turn 40100/0 0 guessed"},
		},
		"failed": {
			func(t *enginetest.Turn) { step(t); t.Say("写"); t.Fail(engine.ServerError, "") }, nil,
			[]string{first, "turn 40100/0 1 guessed"},
		},
		"the network went in the middle": {
			func(t *enginetest.Turn) { step(t); t.Say("写"); t.Fail(engine.Offline, "") }, nil,
			[]string{first, "turn 40100/0 1 guessed"},
		},
		"the network was gone": {func(t *enginetest.Turn) { step(t); t.Fail(engine.Offline, "") }, nil, []string{first}},
		"turned away":          {func(t *enginetest.Turn) { step(t); t.Fail(engine.RateLimited, "") }, nil, []string{first}},
		"not paid for":         {func(t *enginetest.Turn) { step(t); t.Fail(engine.OutOfCredit, "") }, nil, []string{first}},
		"not signed in":        {func(t *enginetest.Turn) { step(t); t.Fail(engine.SignedOut, "") }, nil, []string{first}},
		"it ended well":        {step, nil, []string{first}},
		"dsh fell over": {
			func(t *enginetest.Turn) { step(t); t.Say("写"); t.Hang() },
			func(w *enginetest.World, id int64) { w.Dsh.Crash(); w.Sleep(time.Minute) },
			[]string{first, "turn 40100/0 1 guessed"},
		},
		"the application was closed": {
			func(t *enginetest.Turn) { step(t); t.Say("写"); t.Hang() },
			func(w *enginetest.World, id int64) { w.Restart() },
			[]string{first, "turn 40100/0 1 guessed"},
		},
		"the power went": {
			func(t *enginetest.Turn) { step(t); t.Say("写"); t.Hang() },
			func(w *enginetest.World, id int64) { w.Sleep(time.Minute); w.Kill() },
			[]string{first, "turn 40100/0 1 guessed"},
		},
		"the power went during a tool": {
			func(t *enginetest.Turn) {
				t.Bill(engine.Used{Input: 40_000, Output: 100, Context: 40_100, Window: window})
				t.Call("bash", `{"command":"make"}`)
				t.Hang()
			},
			func(w *enginetest.World, id int64) { w.Sleep(time.Minute); w.Kill() },
			[]string{"turn 40000/0 100"},
		},
		"a compaction failed": {
			func(t *enginetest.Turn) { step(t); t.FailToCompact() }, nil,
			[]string{first, "compaction 40100/0 0 guessed"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				id := w.NewWhale("小蓝", "")
				w.Dsh.Play(id, c.play)
				w.Say(id, "看看")
				if c.end != nil {
					c.end(w, id)
				}
				booked(t, w, id, c.want...)
				w.Logged()
			})
		})
	}
}

// The limit of a task holds over a power cut as well.
func TestATaskPaysForTheCallThePowerCut(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := w.StartTask(id, "查资料", func(t *enginetest.Turn) {
			t.Bill(engine.Used{Input: 40_000, Output: 100, Context: 40_100, Window: window})
			t.Use("read", `{"file_path":"a"}`, "")
			t.Say("写")
			t.Hang()
		})
		w.Sleep(time.Minute)
		w.Kill()
		if k := w.TaskNow(k.ID); k.Tokens != 80_201 || k.Guessed != 40_101 {
			t.Errorf("used %d, of which %d are a guess", k.Tokens, k.Guessed)
		}
	})
}

// Nobody watches a run of a routine, by whatever end, and its run and its task
// pay for it. Booked as watched, it would slip past the limit of the day.
func TestARunPaysForTheCallThePowerCut(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		r := makeRoutine(w, id, daily("早报"))
		w.Dsh.PlayTask(id, func(t *enginetest.Turn) {
			t.Bill(engine.Used{Input: 40_000, Output: 100, Context: 40_100, Window: window})
			t.Use("read", `{"file_path":"a"}`, "")
			t.Say("写")
			t.Hang()
		})
		w.Sleep(9*time.Hour + time.Minute)
		w.Kill()
		if all := runs(w, r.ID); len(all) != 1 || all[0].Tokens != 80_201 {
			t.Errorf("runs: %+v", all)
		} else if k := w.TaskNow(all[0].TaskID); k.Tokens != 80_201 || k.Guessed != 40_101 {
			t.Errorf("the task used %d, of which %d are a guess", k.Tokens, k.Guessed)
		}
		today, err := w.SpentToday(ctx)
		w.Must(err)
		if today.Used != 80_201 || today.Guessed != 40_101 {
			t.Errorf("with nobody watching: %+v", today)
		}
	})
}

// A turn in the chat that the user did not set off counts as unwatched, the
// call a power cut took from it as well.
func TestATurnNobodyAskedForPaysForTheCallThePowerCut(t *testing.T) {
	cut := func(t *enginetest.Turn) { t.Say("写"); t.Hang() }
	for name, c := range map[string]struct {
		begin func(w *enginetest.World, id int64)
		want  int64
	}{
		"another whale asked": {func(w *enginetest.World, id int64) {
			from := w.NewWhale("阿白", "")
			w.Dsh.Play(from, asks(id, "上月花了多少"))
			w.Dsh.Play(id, cut)
			w.Say(from, "问问小蓝")
		}, 20_001},
		"a command ended": {func(w *enginetest.World, id int64) {
			var end func()
			w.Dsh.Play(id, func(t *enginetest.Turn) { end = t.Job("make all"); t.Say("在编") }, cut)
			w.Say(id, "编译")
			end()
		}, 20_001},
		"the user stepped in": {func(w *enginetest.World, id int64) {
			var end func()
			w.Dsh.Play(id, func(t *enginetest.Turn) { end = t.Job("make all"); t.Say("在编") },
				func(t *enginetest.Turn) { t.Steered(); cut(t) })
			w.Say(id, "编译")
			end()
			w.Sleep(time.Second)
			w.Say(id, "还有")
		}, 0},
		"the user asked": {func(w *enginetest.World, id int64) {
			w.Dsh.Play(id, cut)
			w.Say(id, "写")
		}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				id := w.NewWhale("小蓝", "")
				c.begin(w, id)
				w.Sleep(time.Minute)
				w.Kill()
				today, err := w.SpentToday(ctx)
				w.Must(err)
				if today.Used != c.want {
					t.Errorf("%d tokens counted as unwatched, want %d: %q", today.Used, c.want, books(t, w, id))
				}
			})
		})
	}
}

func TestWhatIsGuessedCountsAndIsSaid(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Must(w.SetLimits(ctx, engine.Limits{Day: 1_000_000, Task: 50_000, Run: 50_000}))
		k := w.StartTask(id, "查资料", func(t *enginetest.Turn) {
			t.Bill(engine.Used{Input: 20_000, Output: 1000, Context: 21_000, Window: window})
			t.Use("read", `{"file_path":"a"}`, "")
			t.Fail(engine.ServerError, "")
		})
		k = phase(t, w, k.ID, engine.TaskInterrupted)
		if k.Tokens != 42_000 || k.Guessed != 21_000 {
			t.Errorf("used %d, of which %d are a guess", k.Tokens, k.Guessed)
		}
		today, err := w.SpentToday(ctx)
		w.Must(err)
		if today.Used != 42_000 || today.Guessed != 21_000 {
			t.Errorf("today: %+v", today)
		}
		w.Dsh.PlayTask(id, func(t *enginetest.Turn) {
			t.Say("再来")
			t.Bill(engine.Used{Input: 8_000, Context: 8_000, Window: window})
			t.Hang()
		})
		w.Must(w.ContinueTask(ctx, k.ID, 0))
		phase(t, w, k.ID, engine.TaskInterrupted)
		contains(t, "conversation", chat(w, id), "over_limit: task 50000 of 50000, work  50000, guessed 21000")
	})
}

// A task that a run began and that was woken afterwards works for whoever woke
// it. What a power cut then takes is not the run's.
func TestAWokenTaskDoesNotChargeTheRunForThePowerCut(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		r := makeRoutine(w, id, daily("早报"))
		w.Dsh.PlayTask(id, func(t *enginetest.Turn) {
			t.Bill(engine.Used{Input: 40_000, Output: 100, Context: 40_100, Window: window})
			t.Done("写好了")
		})
		w.Sleep(9*time.Hour + time.Minute)
		before := runs(w, r.ID)
		if len(before) != 1 || before[0].Tokens == 0 {
			t.Fatalf("runs: %+v", before)
		}
		k := phase(t, w, before[0].TaskID, engine.TaskClaimed)

		w.Dsh.PlayTask(id, func(t *enginetest.Turn) { t.Say("写"); t.Hang() })
		if answer, refused := wake(w, id, k.ID, "再加一节风险", "在早报末尾加一节风险"); refused {
			t.Fatalf("task_continue: %s", answer)
		}
		w.Sleep(time.Minute)
		w.Kill()
		if after := runs(w, r.ID); after[0].Tokens != before[0].Tokens {
			t.Errorf("the run used %d, was %d before the task was woken", after[0].Tokens, before[0].Tokens)
		}
		if got := w.TaskNow(k.ID); got.Guessed == 0 {
			t.Errorf("the call that was cut off is not on the task: %+v", got)
		}
		w.Logged()
	})
}
