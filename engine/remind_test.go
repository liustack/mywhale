package engine_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/memory"
	"github.com/liustack/mywhale/routine"
)

// The clock of these tests starts at midnight on 1 January 2000.
func on(day, hour, minute int) time.Time {
	return time.Date(2000, 1, day, hour, minute, 0, 0, time.UTC)
}

func reminder(t engine.RoutineTrigger) engine.RoutineSpec {
	return engine.RoutineSpec{Title: "房东", Remind: "给房东打电话", Trigger: t}
}

func waiting(dir string, until time.Time) engine.RoutineSpec {
	s := watching(dir)
	s.Title, s.Trigger.Once, s.Trigger.Until = "等合同", true, until
	return s
}

// wantLines checks how many lines of the chat have each text.
func wantLines(t *testing.T, w *enginetest.World, id int64, when string, want map[string]int) {
	t.Helper()
	w.Settle()
	for text, n := range want {
		if got := strings.Count(chat(w, id), text); got != n {
			t.Errorf("%s: %q is there %d times, want %d:\n%s", when, text, got, n, chat(w, id))
		}
	}
}

// Nobody works on a reminder and nothing is spent, so the limit of the day has
// no say in it.
func TestAReminderComesThoughNothingIsLeftToSpend(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.StartTask(id, "大活", func(t *enginetest.Turn) { t.Spend(100, 0, 1, window) })
		w.Must(w.SetLimits(ctx, engine.Limits{Day: 50, Task: 1000, Run: 1000}))
		before, err := w.SpentToday(ctx)
		w.Must(err)
		tasks, err := w.Tasks(ctx, id)
		w.Must(err)
		prompts := len(w.Dsh.Prompts())
		wantTold(t, w, "大活")

		r := makeRoutine(w, id, reminder(engine.RoutineTrigger{At: on(1, 10, 0)}))
		w.Sleep(9 * time.Hour)
		wantLines(t, w, id, "before its time", map[string]int{"reminder ": 0})
		w.Sleep(time.Hour)
		wantLines(t, w, id, "at its time", map[string]int{"reminder 01-01 10:00: 给房东打电话": 1, "over_cap": 0})
		wantTold(t, w, "reminder: 小蓝: 房东 给房东打电话")

		all := runs(w, r.ID)
		if len(all) != 1 || all[0].Status != routine.StatusDone || all[0].TaskID != 0 || all[0].Tokens != 0 || all[0].Remind != "给房东打电话" {
			t.Errorf("runs: %+v", all)
		}
		after, err := w.SpentToday(ctx)
		w.Must(err)
		now, err := w.Tasks(ctx, id)
		w.Must(err)
		if after.Used != before.Used || len(now) != len(tasks) || len(w.Dsh.Prompts()) != prompts {
			t.Errorf("spent %d and %d, %d and %d tasks, dsh was told %d and %d times", before.Used, after.Used, len(tasks), len(now), prompts, len(w.Dsh.Prompts()))
		}
	})
}

func TestAReminderForOneTimeDoesNotComeAgain(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		makeRoutine(w, id, reminder(engine.RoutineTrigger{At: on(1, 10, 0)}))
		w.Sleep(10*time.Hour + time.Minute)
		w.Woke()
		w.Restart()
		w.Sleep(48 * time.Hour)
		wantLines(t, w, id, "two days later", map[string]int{"reminder 01-01 10:00": 1})
		list, err := w.Routines(ctx, id)
		w.Must(err)
		if len(list) != 1 || !list[0].Paused || !list[0].Finished || !list[0].Next.IsZero() {
			t.Errorf("it is still on: %+v", list)
		}
	})
}

// What came due while the application was closed is told once, with the time it
// was for.
func TestRemindersThatWereMissedAreMadeUp(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		makeRoutine(w, id, reminder(engine.RoutineTrigger{At: on(1, 10, 0)}))
		daily := reminder(engine.RoutineTrigger{Cron: "0 17 * * *"})
		daily.Title, daily.Remind = "周报", "交周报"
		makeRoutine(w, id, daily)
		told(w)
		w.Must(w.Close())
		w.Pretend(3*24*time.Hour + 18*time.Hour)
		w.Reopen()
		want := map[string]int{
			"reminder ": 2, "reminder 01-01 10:00: 给房东打电话 (late, missed 0)": 1, "reminder 01-04 17:00: 交周报 (late, missed 3)": 1,
		}
		wantLines(t, w, id, "opened again", want)
		wantTold(t, w, "房东 给房东打电话|周报 交周报")
		w.Restart()
		w.Restart()
		wantLines(t, w, id, "after two restarts", want)
		wantTold(t, w)
	})
}

// The time is on record before the user is told. When the application goes away
// in between, the next start tells of it, and does not when the line is there.
func TestAReminderIsNotLostBetweenItsRecordAndItsLine(t *testing.T) {
	for name, trigger := range map[string]string{
		"before the line": `CREATE TRIGGER broken BEFORE INSERT ON messages WHEN new.kind = 'routine' BEGIN SELECT RAISE(ABORT, 'power cut'); END`,
		"after the line":  `CREATE TRIGGER broken BEFORE UPDATE ON routine_runs WHEN new.status = 'done' BEGIN SELECT RAISE(ABORT, 'power cut'); END`,
	} {
		t.Run(name, func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				id := w.NewWhale("小蓝", "")
				r := makeRoutine(w, id, reminder(engine.RoutineTrigger{At: on(1, 10, 0)}))
				_, err := w.DB.Exec(trigger)
				w.Must(err)
				w.Sleep(10*time.Hour + time.Minute)
				contains(t, "log", strings.Join(w.Logged(), "\n"), "power cut")
				_, err = w.DB.Exec(`DROP TRIGGER broken`)
				w.Must(err)
				for range 2 {
					w.Kill()
					wantLines(t, w, id, "after a restart", map[string]int{"reminder 01-01 10:00: 给房东打电话": 1})
					if all := runs(w, r.ID); len(all) != 1 || all[0].Status != routine.StatusDone {
						t.Errorf("runs: %+v", all)
					}
				}
				w.Say(id, "打过了")
				if n := strings.Count(w.Dsh.Chat(id)[0].Text, "> 给房东打电话"); n != 1 {
					t.Errorf("the whale is told %d times", n)
				}
			})
		})
	}
}

// The user may answer a reminder with nothing but "done". The whale hears of
// it with that message: not before, not twice, and without a turn of its own.
func TestTheWhaleKnowsWhatTheUserWasRemindedOf(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, dir := w.NewWhale("小蓝", ""), t.TempDir()
		makeRoutine(w, id, reminder(engine.RoutineTrigger{At: on(1, 10, 0)}))
		daily := reminder(engine.RoutineTrigger{Cron: "0 11 * * *"})
		daily.Title, daily.Remind = "药", "吃药"
		makeRoutine(w, id, daily)
		makeRoutine(w, id, waiting(dir, on(1, 15, 0)))
		say := func(text string) string {
			t.Helper()
			w.Say(id, text)
			all := w.Dsh.Chat(id)
			return all[len(all)-1].Text
		}
		w.Sleep(9 * time.Hour)
		lacks(t, "before its time", say("早"), "reminded", "房东")
		n := len(w.Dsh.Prompts())
		w.Sleep(6*time.Hour + time.Minute)
		if len(w.Dsh.Prompts()) != n {
			t.Errorf("%d turns for it alone", len(w.Dsh.Prompts())-n)
		}
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Ours("memory_write", remember("爱喝茶", "我爱喝茶", nil)) })
		contains(t, "after three of them", say("打过了，我爱喝茶"), "打过了", "It is Sat 2000-01-01 15:01 now.",
			"- Sat 2000-01-01 10:00: the app reminded the user of the words below. That was routine #1, \"房东\". It was for one time and is over.\n> 给房东打电话",
			"- Sat 2000-01-01 11:00: the app reminded the user of the words below. That was routine #2, \"药\". It repeats, and only its last time is told here.\n> 吃药",
			"- Sat 2000-01-01 15:00: the app told the user that no new file had come to "+dir+" by then. That was routine #3, \"等合同\", and it is over.")
		if m := memories(t, w, id)[0]; m.Origin != memory.FromUser {
			t.Errorf("what the user says after a reminder counts as from %s", m.Origin)
		}
		lacks(t, "the message after", say("好"), "reminded", "Since your last turn")

		// A week nobody speaks to it, partly with the application closed.
		w.Sleep(2 * 24 * time.Hour)
		w.Must(w.Close())
		w.Pretend(5 * 24 * time.Hour)
		w.Reopen()
		w.Settle()
		w.Must(w.ClearHead(ctx, id))
		w.Settle()
		w.Restart()
		got := say("吃了")
		contains(t, "a new session", got, "context was renewed", "- Sat 2000-01-08 11:00: the app reminded the user of the words below. That came late, once the app was open and the computer awake again. Times before it that were missed as well: 4.")
		if n := strings.Count(got, "> 吃药"); n != 1 {
			t.Errorf("a daily one is told %d times:\n%s", n, got)
		}
	})
}

func TestAReminderIsNotMutedWithWhatRoutinesDid(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Must(w.Mute(ctx, engine.NotifyRoutineDone, true))
		makeRoutine(w, id, reminder(engine.RoutineTrigger{At: on(1, 10, 0)}))
		w.Sleep(10 * time.Hour)
		wantTold(t, w, "给房东打电话")
	})
}

func TestAWhaleSetsUpAndChangesAReminder(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, dir := w.NewWhale("小蓝", ""), t.TempDir()
		call := func(tool string, in args, refuse bool, want string) {
			t.Helper()
			if answer, refused := whaleTool(w, id, nil, tool, in); refused != refuse || !strings.Contains(answer, want) {
				t.Errorf("%s %v: %v %s", tool, in, refused, answer)
			}
		}
		now := func(n int64) engine.Routine {
			t.Helper()
			list, err := w.Routines(ctx, id)
			w.Must(err)
			for _, r := range list {
				if r.ID == n {
					return r
				}
			}
			t.Fatalf("no routine %d in %+v", n, list)
			return engine.Routine{}
		}
		call("routine_create", args{"title": "房东", "remind": "给房东打电话", "at": "2000-01-01 10:00"}, false, "when the app is next opened")
		call("routine_run_now", args{"id": 1}, true, "nothing to run")
		call("routine_update", args{"id": 1, "token_limit": 100}, true, "A reminder goes by cron or at")
		call("routine_update", args{"id": 1, "watch_folder": dir}, true, "A reminder goes by cron or at")
		w.Sleep(10 * time.Hour)
		call("routine_list", args{}, false, "done. Reminds the user: 给房东打电话")
		// Another time for one that has come up is not lost with it being over.
		call("routine_update", args{"id": 1, "at": "2000-01-01 13:00"}, false, "Next run Sat 2000-01-01 13:00")
		w.Sleep(4 * time.Hour)
		wantLines(t, w, id, "at the other time", map[string]int{"reminder 01-01 13:00": 1})

		call("routine_create", args{"title": "周报", "prompt": "写周报", "cron": "0 17 * * 5", "token_limit": 100, "skip_after_minutes": 60}, false, "#2")
		call("routine_update", args{"id": 2, "remind": "交周报"}, false, "Next run")
		if r := now(2); r.Remind != "交周报" || r.Prompt != "" || r.TokenCap != 0 || r.StaleAfter != 0 {
			t.Errorf("a reminder: %+v", r)
		}
		call("routine_update", args{"id": 2, "prompt": "写周报"}, false, "Next run")
		if r := now(2); r.Remind != "" || r.Prompt != "写周报" {
			t.Errorf("work again: %+v", r)
		}
		call("routine_create", args{"title": "合同", "prompt": "看金额", "watch_folder": dir, "watch_until": "2000-01-03 15:00"}, false, "#3")
		if r := now(3); !r.Trigger.Once || !r.Trigger.Until.Equal(on(3, 15, 0)) {
			t.Errorf("a watch with an end: %+v", r.Trigger)
		}
	})
}

func TestAWatchForOneTimeRunsOnce(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, dir := w.NewWhale("小蓝", ""), t.TempDir()
		r := makeRoutine(w, id, waiting(dir, on(1, 15, 0)))
		w.Sleep(time.Hour)
		put(w, dir, "a.pdf", "b.pdf")
		wantRuns(w, r.ID, "two files at once", 1)
		contains(t, "what it is told", w.Dsh.TaskChat(id)[0].Text, "a.pdf, b.pdf.")
		put(w, dir, "c.pdf")
		wantRuns(w, r.ID, "one more file", 1)
		w.Restart()
		put(w, dir, "d.pdf")
		w.Sleep(24 * time.Hour)
		wantRuns(w, r.ID, "after a restart and its last hour", 1)
		wantLines(t, w, id, "a day later", map[string]int{"nothing came": 0})
		list, err := w.Routines(ctx, id)
		w.Must(err)
		if !list[0].Paused || !list[0].Finished {
			t.Errorf("it is still on: %+v", list[0])
		}
	})
}

func TestNothingCameIsToldOnce(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, dir := w.NewWhale("小蓝", ""), t.TempDir()
		put(w, dir, "before.pdf")
		w.StartTask(id, "大活", func(t *enginetest.Turn) { t.Spend(100, 0, 1, window) })
		w.Must(w.SetLimits(ctx, engine.Limits{Day: 50, Task: 1000, Run: 1000}))
		wantTold(t, w, "大活")
		makeRoutine(w, id, waiting(dir, on(1, 15, 0)))
		w.Sleep(14*time.Hour + 58*time.Minute)
		wantLines(t, w, id, "before the last hour", map[string]int{"nothing came": 0})
		w.Sleep(2 * time.Minute)
		want := map[string]int{"nothing came by 01-01 15:00": 1, "over_cap": 0}
		wantLines(t, w, id, "after it", want)
		wantTold(t, w, "reminder: 小蓝: 等合同")
		put(w, dir, "late.pdf")
		w.Restart()
		w.Sleep(48 * time.Hour)
		wantLines(t, w, id, "two days later", want)
		if n := len(w.Dsh.TaskChat(id)); n != 0 {
			t.Errorf("%d runs of the model", n)
		}
	})
}

// A file takes two looks to count as whole. One that came just before the time
// is up is there all the same.
func TestAFileAtTheLastMomentIsNotToldAsMissing(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, dir := w.NewWhale("小蓝", ""), t.TempDir()
		r := makeRoutine(w, id, waiting(dir, on(1, 15, 0)))
		w.Sleep(time.Until(on(1, 15, 0)) - time.Second)
		put(w, dir, "a.pdf")
		wantRuns(w, r.ID, "a file one second before", 1)
		wantLines(t, w, id, "a minute later", map[string]int{"nothing came": 0})
	})
}

func TestTheLastHourOfAWatchPassesWhileClosed(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, empty, dir := w.NewWhale("小蓝", ""), t.TempDir(), t.TempDir()
		a := makeRoutine(w, id, waiting(empty, on(1, 15, 0)))
		b := makeRoutine(w, id, waiting(dir, on(1, 15, 0)))
		w.Must(w.Close())
		put(w, dir, "a.pdf")
		w.Pretend(20 * time.Hour)
		w.Reopen()
		w.Sleep(time.Minute)
		for _, x := range []struct {
			r     engine.Routine
			cause engine.RunCause
		}{{a, routine.TriggerNothing}, {b, routine.TriggerEvent}} {
			if all := runs(w, x.r.ID); len(all) != 1 || all[0].Cause != x.cause {
				t.Errorf("want one run as %s: %+v", x.cause, all)
			}
		}
		w.Restart()
		w.Sleep(time.Minute)
		wantLines(t, w, id, "after another restart", map[string]int{"nothing came by 01-01 15:00": 1})
	})
}

func TestAReminderIsNotRunByHand(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		r := makeRoutine(w, id, reminder(engine.RoutineTrigger{Cron: "0 9 * * *"}))
		if _, err := w.RunRoutine(ctx, r.ID); !errors.Is(err, routine.ErrReminder) {
			t.Errorf("err = %v", err)
		}
	})
}
