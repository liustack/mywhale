package engine_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/routine"
)

func daily(title string) engine.RoutineSpec {
	return engine.RoutineSpec{Title: title, Prompt: "写" + title, Trigger: engine.RoutineTrigger{Cron: "0 9 * * *"}}
}

func makeRoutine(w *enginetest.World, whaleID int64, spec engine.RoutineSpec) engine.Routine {
	w.T.Helper()
	r, err := w.CreateRoutine(ctx, whaleID, spec)
	w.Must(err)
	return r
}

func runs(w *enginetest.World, id int64) []engine.Run {
	w.T.Helper()
	w.Settle()
	all, err := w.RoutineRuns(ctx, id)
	w.Must(err)
	return all
}

func TestARoutineRunsAtItsTime(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		r := makeRoutine(w, id, daily("早报"))
		if want := time.Date(2000, 1, 1, 9, 0, 0, 0, time.UTC); !r.Next.Equal(want) || r.Timezone != "UTC" {
			t.Errorf("next at %s in %s, want %s", r.Next, r.Timezone, want)
		}
		w.Dsh.PlayTask(id, func(t *enginetest.Turn) {
			t.Spend(10, 0, 10, window)
			t.Done("写好了", evidence{"kind": "file", "path": write(t, "a", "")})
		})
		w.Sleep(8 * time.Hour)
		if n := len(runs(w, r.ID)); n != 0 {
			t.Errorf("%d runs before its time", n)
		}
		w.Sleep(2 * time.Hour)
		all := runs(w, r.ID)
		if len(all) != 1 || all[0].Status != routine.StatusDone || all[0].Tokens != 10 || all[0].TaskID == 0 {
			t.Fatalf("runs: %+v", all)
		}
		contains(t, "conversation", chat(w, id), "routine done: 早报", "task outcome verified: 写好了")
		contains(t, "what it is told", w.Dsh.TaskChat(id)[0].Text, "写早报", "routine")
		k := w.TaskNow(all[0].TaskID)
		if k.TokenLimit != 2_000_000 || k.Origin.RunID != all[0].ID || k.Origin.RoutineID != r.ID {
			t.Errorf("task %+v", k)
		}
		w.Sleep(24 * time.Hour)
		if n := len(runs(w, r.ID)); n != 2 {
			t.Errorf("%d runs after two days", n)
		}
	})
}

// It must never happen that a routine runs twice for one time.
func TestARoutineRunsOnceForOneTime(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		r := makeRoutine(w, id, daily("早报"))
		w.Sleep(9*time.Hour - 2*time.Second)
		for range 3 {
			w.Sleep(time.Second)
			go w.Woke()
			w.Woke()
			w.Restart()
			w.Woke()
			w.Kill()
			w.Woke()
			w.Sleep(time.Minute)
		}
		if n, told := len(runs(w, r.ID)), len(w.Dsh.TaskChat(id)); n != 1 || told != 0 {
			t.Errorf("%d runs, and the last dsh was told %d times", n, told)
		}
		if n := strings.Count(chat(w, id), "routine "); n != 1 {
			t.Errorf("%d cards:\n%s", n, chat(w, id))
		}
	})
}

func TestTimesSleptThroughAreMadeUpOnce(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		r := makeRoutine(w, id, daily("早报"))
		stale := daily("开会提醒")
		stale.StaleAfter = time.Hour
		s := makeRoutine(w, id, stale)
		w.Pretend(3*24*time.Hour + 12*time.Hour) // the clock jumps, no timer goes off
		w.Woke()
		w.Sleep(time.Minute)
		all := runs(w, r.ID)
		if len(all) != 1 || all[0].Missed != 3 || all[0].Cause != routine.TriggerCatchUp || !all[0].DueAt.Equal(time.Date(2000, 1, 4, 9, 0, 0, 0, time.UTC)) {
			t.Errorf("made up: %+v", all)
		}
		if all := runs(w, s.ID); len(all) != 1 || all[0].Status != routine.StatusSkippedExpired || all[0].TaskID != 0 {
			t.Errorf("too late: %+v", all)
		}
		contains(t, "conversation", chat(w, id), "早报 (missed 3)", "routine skipped_expired: 开会提醒 (missed 3)")
	})
}

func TestATimeSkippedForARunThatGoesOnIsTold(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		hourly := daily("巡检")
		hourly.Trigger.Cron = "0 * * * *"
		r := makeRoutine(w, id, hourly)
		w.Dsh.PlayTask(id, func(t *enginetest.Turn) { t.Pause(150 * time.Minute); t.Done("好了") },
			func(t *enginetest.Turn) { t.Pause(90 * time.Minute); t.Done("好了") })
		w.Sleep(3*time.Hour + 45*time.Minute)
		if all := runs(w, r.ID); len(all) != 3 || all[0].Status != routine.StatusSkippedOverlap {
			t.Fatalf("runs: %+v", all)
		}
		const first = "routine skipped_overlap: 巡检 due 01-01 02:00"
		contains(t, "conversation", chat(w, id), first)
		if strings.Contains(chat(w, id), "01-01 03:00") {
			t.Errorf("one run in the way is told of more than once:\n%s", chat(w, id))
		}
		w.Sleep(90 * time.Minute) // the next one starts at 4 and is in the way at 5
		contains(t, "conversation", chat(w, id), first, "routine skipped_overlap: 巡检 due 01-01 05:00")
	})
}

func TestPausingAndRunningByHand(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		r := makeRoutine(w, id, daily("早报"))
		w.Must(w.PauseRoutine(ctx, r.ID, true))
		w.Sleep(48 * time.Hour)
		if n := len(runs(w, r.ID)); n != 0 {
			t.Errorf("%d runs while paused", n)
		}
		run, err := w.RunRoutine(ctx, r.ID)
		w.Must(err)
		if all := runs(w, r.ID); len(all) != 1 || all[0].ID != run.ID || all[0].Cause != routine.TriggerManual || all[0].Status != routine.StatusDone {
			t.Errorf("by hand: %+v", all)
		}
		w.Must(w.PauseRoutine(ctx, r.ID, false))
		w.Sleep(24 * time.Hour)
		if n := len(runs(w, r.ID)); n != 2 {
			t.Errorf("%d runs after it was resumed", n)
		}
		w.Must(w.DeleteRoutine(ctx, r.ID))
		w.Sleep(24 * time.Hour)
		contains(t, "the cards stay", chat(w, id), "routine done: 早报")
		if list, err := w.Routines(ctx, id); err != nil || len(list) != 0 {
			t.Errorf("routines: %+v %v", list, err)
		}
	})
}

func TestARunThatEndsBadly(t *testing.T) {
	for name, c := range map[string]struct {
		scene enginetest.Scene
		want  engine.RunStatus
	}{
		"over its limit": {func(t *enginetest.Turn) { t.Spend(60, 0, 1, window); t.Pause(time.Second); t.Done("x") }, routine.StatusOverCap},
		"failed": {func(t *enginetest.Turn) {
			t.Ours("task_finish", args{"task_id": t.Task(), "summary": "没网", "failed": true})
		}, routine.StatusFailed},
		"an error": {func(t *enginetest.Turn) { t.Fail(engine.Offline, "") }, routine.StatusInterrupted},
	} {
		t.Run(name, func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				id := w.NewWhale("小蓝", "")
				spec := daily("早报")
				spec.TokenCap = 50
				r := makeRoutine(w, id, spec)
				w.Dsh.PlayTask(id, c.scene)
				w.Sleep(10 * time.Hour)
				all := runs(w, r.ID)
				if len(all) != 1 || all[0].Status != c.want || all[0].Outcome == nil {
					t.Errorf("runs: %+v", all)
				}
			})
		})
	}
}

func TestARunThatFindsNothingLeftToSpend(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.StartTask(id, "大活", func(t *enginetest.Turn) { t.Spend(100, 0, 1, window) })
		w.Must(w.SetLimits(ctx, engine.Limits{Day: 50, Task: 1000, Run: 1000}))
		r := makeRoutine(w, id, daily("早报"))
		w.Sleep(10 * time.Hour)
		if all := runs(w, r.ID); len(all) != 1 || all[0].Status != routine.StatusOverCap || all[0].TaskID != 0 {
			t.Errorf("runs: %+v", all)
		}
		contains(t, "conversation", chat(w, id), "routine over_cap: 早报 [outcome interrupted: over_limit: day")
	})
}

func TestARunCutOffByARestartIsNotRunAgain(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		r := makeRoutine(w, id, daily("早报"))
		w.Dsh.PlayTask(id, long)
		w.Sleep(9*time.Hour + time.Minute)
		if all := runs(w, r.ID); all[0].Status != routine.StatusRunning {
			t.Fatalf("runs: %+v", all)
		}
		w.Kill()
		w.Sleep(time.Minute)
		if all := runs(w, r.ID); len(all) != 1 || all[0].Status != routine.StatusInterrupted {
			t.Errorf("runs: %+v", all)
		}
		contains(t, "conversation", chat(w, id), "routine interrupted: 早报")
	})
}

func TestARoutineOfTheWhaleItself(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, other := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		theirs := makeRoutine(w, other, daily("别人的"))
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			call := func(tool string, in args, want string, refuse bool) {
				answer, refused := turn.Ours(tool, in)
				if refused != refuse || !strings.Contains(answer, want) {
					t.Errorf("%s %v: %v %s", tool, in, refused, answer)
				}
			}
			call("routine_create", args{"title": "早报", "prompt": "写", "cron": "0 9 * * *"}, "#2", false)
			call("routine_create", args{"title": "太勤", "prompt": "写", "cron": "* * * * *"}, "5 minutes", true)
			call("routine_create", args{"title": "太贵", "prompt": "写", "cron": "0 9 * * *", "token_limit": 3_000_000}, "2000000", true)
			call("routine_list", args{}, "早报", false)
			call("routine_update", args{"id": 2, "title": "晨报", "cron": "0 8 * * *"}, "08:00", false)
			call("routine_update", args{"id": 2, "paused": true}, "paused", false)
			call("routine_update", args{"id": theirs.ID, "paused": true}, "no routine", true)
			call("routine_delete", args{"id": theirs.ID}, "no routine", true)
			call("routine_run_now", args{"id": 2}, "#2", false)
			call("routine_delete", args{"id": 2}, "Deleted", false)
		})
		said := w.Say(id, "每天九点写早报")
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			turn.Ours("routine_create", args{"title": "周报", "prompt": "写", "cron": "0 9 * * 5"})
		})
		w.Say(id, "还有周报")
		list, err := w.Routines(ctx, id)
		w.Must(err)
		if len(list) != 1 || list[0].Title != "周报" || list[0].MessageID <= said.ID {
			t.Errorf("routines: %+v", list)
		}
	})
}

// A routine runs and spends with nobody watching. So it takes a turn that the
// user set off, and not one that dsh began or another whale.
func TestOnlyATurnOfTheUserChangesRoutines(t *testing.T) {
	try := func(got *[]bool) enginetest.Scene {
		return func(t *enginetest.Turn) {
			for _, c := range []struct {
				tool string
				with args
			}{
				{"routine_create", args{"title": "x", "prompt": "y", "cron": "0 9 * * *"}}, {"routine_update", args{"id": 1, "title": "z"}},
				{"routine_run_now", args{"id": 1}}, {"routine_delete", args{"id": 1}},
			} {
				_, refused := t.Ours(c.tool, c.with)
				*got = append(*got, refused)
			}
		}
	}
	refused := func(t *testing.T, w *enginetest.World, id int64, got []bool) {
		t.Helper()
		if !slices.Equal(got, []bool{true, true, true, true}) {
			t.Errorf("refused: %v, want all four", got)
		}
		all, err := w.Routines(ctx, id)
		w.Must(err)
		if len(all) != 1 || all[0].Title != "早报" || len(runs(w, all[0].ID)) != 0 {
			t.Errorf("routines: %+v", all)
		}
	}
	for name, set := range map[string]func(w *enginetest.World, id int64, scene enginetest.Scene){
		"a command ended": func(w *enginetest.World, id int64, scene enginetest.Scene) {
			var end func()
			w.Dsh.Play(id, func(t *enginetest.Turn) { end = t.Job("sleep 9") }, scene)
			w.Say(id, "跑着")
			end()
		},
		"dsh began it": func(w *enginetest.World, id int64, scene enginetest.Scene) {
			w.Say(id, "你好")
			w.Dsh.Begin(id, scene)
		},
		"another whale answered": func(w *enginetest.World, id int64, scene enginetest.Scene) {
			w.Dsh.Play(id, asks(w.NewWhale("阿白", ""), "上月花了多少"), scene)
			w.Say(id, "问问阿白")
		},
	} {
		t.Run(name, func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				id := w.NewWhale("小蓝", "")
				makeRoutine(w, id, daily("早报"))
				var got []bool
				set(w, id, try(&got))
				w.Sleep(time.Minute)
				refused(t, w, id, got)
			})
		})
	}
	t.Run("the user speaks up in it", func(t *testing.T) {
		enginetest.Run(t, func(w *enginetest.World) {
			id := w.NewWhale("小蓝", "")
			w.Say(id, "你好")
			w.Dsh.Begin(id, func(turn *enginetest.Turn) {
				turn.Steered()
				if answer, refused := turn.Ours("routine_create", args{"title": "x", "prompt": "y", "cron": "0 9 * * *"}); refused {
					t.Errorf("refused: %s", answer)
				}
			})
			w.Say(id, "每天九点写早报")
			w.Sleep(time.Minute)
		})
	})
	t.Run("the user agreed to a folder for it", func(t *testing.T) {
		enginetest.Run(t, func(w *enginetest.World) {
			id := w.NewWhale("小蓝", "")
			dir := t.TempDir()
			made := false
			w.Dsh.Play(id, func(turn *enginetest.Turn) { turn.Ours("folder_request", args{"path": dir, "reason": "看着它"}) },
				func(turn *enginetest.Turn) {
					answer, refused := turn.Ours("routine_create", args{"title": "x", "prompt": "y", "cron": "0 9 * * *"})
					if made = !refused; refused {
						t.Errorf("refused: %s", answer)
					}
				})
			w.Say(id, "看着那个文件夹")
			w.Must(w.Approve(ctx, w.Waits().ID))
			w.Sleep(time.Minute)
			if !made {
				t.Error("it did not go on")
			}
		})
	})
}

func TestATaskSetsUpNoRoutines(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.StartTask(id, "一", func(turn *enginetest.Turn) {
			if _, refused := turn.Ours("routine_create", args{"title": "早报", "prompt": "写", "cron": "0 9 * * *"}); !refused {
				t.Error("nobody asked for it, and nobody watched")
			}
		})
	})
}

func TestAFolderSetsARoutineOff(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		dir := t.TempDir()
		put := func(name, text string) {
			w.Must(os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644))
		}
		put("old.pdf", "x")
		r := makeRoutine(w, id, engine.RoutineSpec{Title: "归档", Prompt: "归档新文件", Trigger: engine.RoutineTrigger{Watch: engine.Watch{Path: dir, Pattern: "*.pdf"}}})
		w.Sleep(time.Hour)
		put("a.txt", "x")
		w.Sleep(time.Hour)
		if n := len(runs(w, r.ID)); n != 0 {
			t.Errorf("%d runs with nothing new", n)
		}
		put("a.pdf", "x")
		w.Sleep(time.Minute)
		all := runs(w, r.ID)
		if len(all) != 1 || all[0].Cause != routine.TriggerEvent {
			t.Fatalf("runs: %+v", all)
		}
		contains(t, "what it is told", w.Dsh.TaskChat(id)[0].Text, "a.pdf")
		w.Sleep(time.Hour)
		if n := len(runs(w, r.ID)); n != 1 {
			t.Errorf("%d runs for one file", n)
		}
	})
}

func TestARoutineThatFeedsItselfIsHeldBack(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		dir, n := t.TempDir(), 0
		w.Must(w.UpdateWhale(ctx, id, engine.WhaleUpdate{Folders: &[]string{dir}}))
		more := func(t *enginetest.Turn) {
			n++
			if err := os.WriteFile(filepath.Join(dir, strings.Repeat("x", n)), nil, 0o644); err != nil {
				panic(err)
			}
			t.Done("又一个")
		}
		w.Dsh.PlayTask(id, more, more)
		r := makeRoutine(w, id, engine.RoutineSpec{Title: "归档", Prompt: "归档", Trigger: engine.RoutineTrigger{Watch: engine.Watch{Path: dir}}})
		w.Sleep(time.Minute)
		w.Must(os.WriteFile(filepath.Join(dir, "a"), nil, 0o644))
		w.Sleep(time.Hour)
		if got := len(runs(w, r.ID)); got != 2 {
			t.Errorf("%d runs, want the one and one for what came meanwhile", got)
		}
		contains(t, "conversation", chat(w, id), "归档")
		contains(t, "conversation", chat(w, id), "notice watch_loop")
		// The user is not locked out by that.
		w.Must(os.WriteFile(filepath.Join(dir, "b"), nil, 0o644))
		w.Sleep(time.Minute)
		if got := len(runs(w, r.ID)); got != 3 {
			t.Errorf("%d runs after another file of the user", got)
		}
	})
}

func TestAFolderThatIsGoneIsTold(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		dir := filepath.Join(t.TempDir(), "in")
		w.Must(os.Mkdir(dir, 0o755))
		makeRoutine(w, id, engine.RoutineSpec{Title: "归档", Prompt: "归档", Trigger: engine.RoutineTrigger{Watch: engine.Watch{Path: dir}}})
		w.Sleep(time.Minute)
		w.Must(os.Remove(dir))
		w.Sleep(time.Hour)
		if n := strings.Count(chat(w, id), "notice watch_lost"); n != 1 {
			t.Errorf("told %d times", n)
		}
	})
}

func TestARoutineNeedsAFolderThatIsThere(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		if _, err := w.CreateRoutine(ctx, id, engine.RoutineSpec{Title: "归档", Prompt: "归档", Trigger: engine.RoutineTrigger{Watch: engine.Watch{Path: "/no/such"}}}); err == nil {
			t.Error("watching nothing")
		}
	})
}
