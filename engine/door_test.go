package engine_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// startFollowed has the whale hand out a task that it goes on from by itself.
func startFollowed(w *enginetest.World, whaleID int64, title string, scenes ...enginetest.Scene) engine.Task {
	w.T.Helper()
	w.Dsh.PlayTask(whaleID, scenes...)
	w.Dsh.Play(whaleID, func(t *enginetest.Turn) {
		if answer, refused := t.Ours("task_start", args{"title": title, "brief": "把" + title + "做完", "wake_me": true}); refused {
			w.T.Errorf("task_start: %s", answer)
		}
		t.Say("放后台了，做完我接着")
	})
	w.Say(whaleID, title+"，做完你接着")
	all, err := w.Tasks(ctx, whaleID)
	if err != nil || len(all) == 0 {
		w.T.Fatalf("no long task was started: %v", err)
	}
	return all[0]
}

// woken gives what the app told the whale by itself to wake it.
func woken(w *enginetest.World, whaleID int64) []engine.Prompt {
	var out []engine.Prompt
	for _, p := range w.Dsh.Chat(whaleID) {
		if strings.HasPrefix(p.RequestID, "wake-") {
			out = append(out, p)
		}
	}
	return out
}

func inAnHour(t *enginetest.Turn) { t.Pause(time.Hour); t.Done("写好了") }

func TestAWhaleGoesOnByItselfFromATaskItFollows(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := startFollowed(w, id, "初稿", func(t *enginetest.Turn) {
			t.Pause(time.Hour)
			t.Spend(100, 10, 110, window)
			t.Done("写好了")
		})
		before, err := w.SpentToday(ctx)
		w.Must(err)
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Spend(1000, 50, 1050, window)
			t.Say("初稿好了，接着改第二版")
		})
		w.Sleep(time.Hour)
		got := woken(w, id)
		if len(got) != 1 {
			t.Fatalf("woken %d times", len(got))
		}
		contains(t, "what wakes it", got[0].Text, fmt.Sprintf("long task #%d", k.ID), "写好了", "stay_quiet")
		contains(t, "the chat", chat(w, id), "whale done: 初稿好了，接着改第二版")
		wakesAre(t, w, fmt.Sprintf("task %d done", k.ID))
		after, err := w.SpentToday(ctx)
		w.Must(err)
		if spent := after.Used - before.Used; spent != 1050+110 {
			t.Errorf("with nobody watching %d more was spent, want the task and the turn", spent)
		}
		// It heard of the task with that turn, and not again.
		w.Say(id, "怎么样")
		told := w.Dsh.Chat(id)
		lacks(t, "the next message", told[len(told)-1].Text, "写好了")
	})
}

func TestATaskNobodyFollowsWaitsForTheUser(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.StartTask(id, "周报", inAnHour)
		w.Sleep(2 * time.Hour)
		if got := woken(w, id); len(got) != 0 {
			t.Errorf("woken %d times", len(got))
		}
		wakesAre(t, w)
	})
}

func TestOnlyTheChatFollowsATask(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.StartTask(id, "大活", func(t *enginetest.Turn) {
			if answer, refused := t.Ours("task_start", args{"task_id": t.Task(), "title": "小活", "brief": "b", "wake_me": true}); !refused {
				t.Say("got " + answer)
			}
			t.Done("好")
		})
		w.Sleep(time.Hour)
		if all, err := w.Tasks(ctx, id); err != nil || len(all) != 1 {
			t.Errorf("tasks: %d, %v", len(all), err)
		}
	})
}

func TestAWhaleIsNotWokenPastTheLimitOfTheDay(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := startFollowed(w, id, "初稿", func(t *enginetest.Turn) {
			t.Spend(5000, 0, 5000, window)
			t.Pause(time.Hour)
			t.Done("写好了")
		})
		w.Sleep(time.Minute)
		w.Notifications()
		w.Must(w.SetLimits(ctx, engine.Limits{Day: 4000, Task: 1_000_000, Run: 1_000_000}))
		w.Sleep(time.Hour)
		if got := woken(w, id); len(got) != 0 {
			t.Errorf("woken %d times", len(got))
		}
		wakesAre(t, w, fmt.Sprintf("task %d held unread", k.ID))
		contains(t, "the chat", chat(w, id), "notice wake_held")
		if n := w.Notifications(); len(n) != 2 || !slices.ContainsFunc(n, func(n engine.Notification) bool { return n.Kind == engine.NotifyOverLimit }) {
			t.Errorf("notified of %+v", n)
		}
		// The user hears of it with what they say next.
		w.Say(id, "怎么样")
		told := w.Dsh.Chat(id)
		contains(t, "the next message", told[len(told)-1].Text, "写好了")
		wakesAre(t, w, fmt.Sprintf("task %d joined", k.ID))
	})
}

func TestAWakeWaitsForTheTurnOfTheUserAndComesOnce(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		a := startFollowed(w, id, "甲", inAnHour)
		b := startFollowed(w, id, "乙", inAnHour)
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Pause(3 * time.Hour); t.Say("想好了") })
		w.Say(id, "慢慢想")
		w.Sleep(2 * time.Hour)
		if got := woken(w, id); len(got) != 0 {
			t.Errorf("woken %d times in the middle of a turn of the user", len(got))
		}
		w.Sleep(2 * time.Hour)
		got := woken(w, id)
		if len(got) != 1 {
			t.Fatalf("woken %d times, want once for both", len(got))
		}
		contains(t, "what wakes it", got[0].Text, fmt.Sprintf("long task #%d", a.ID), fmt.Sprintf("long task #%d", b.ID))
		wakesAre(t, w, fmt.Sprintf("task %d done", a.ID), fmt.Sprintf("task %d done", b.ID))
	})
}

func TestWhatTheUserSaysTakesTheNewsAlong(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := startFollowed(w, id, "初稿", inAnHour)
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Pause(2 * time.Hour); t.Say("想好了") })
		w.Say(id, "慢慢想")
		w.Sleep(90 * time.Minute)
		w.Say(id, "再加一句")
		w.Sleep(time.Hour)
		if got := woken(w, id); len(got) != 0 {
			t.Errorf("woken %d times", len(got))
		}
		wakesAre(t, w, fmt.Sprintf("task %d joined", k.ID))
	})
}

func TestWhatRingsInATurnItBeganWakesItAfter(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		a := startFollowed(w, id, "甲", inAnHour)
		b := startFollowed(w, id, "乙", func(t *enginetest.Turn) { t.Pause(90 * time.Minute); t.Done("也好了") })
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Pause(time.Hour); t.Say("看过甲") }, func(t *enginetest.Turn) { t.Say("看过乙") })
		w.Sleep(4 * time.Hour)
		got := woken(w, id)
		if len(got) != 2 {
			t.Fatalf("woken %d times", len(got))
		}
		contains(t, "the first", got[0].Text, fmt.Sprintf("long task #%d", a.ID))
		contains(t, "the second", got[1].Text, fmt.Sprintf("long task #%d", b.ID))
	})
}

func TestAWakeThatWasNotReadIsNotSentAgain(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := startFollowed(w, id, "初稿", inAnHour)
		w.Dsh.Do(func(f *enginetest.Faults) { f.TurnLags = 2 * time.Hour })
		w.Sleep(time.Hour + time.Minute)
		if got := woken(w, id); len(got) != 1 {
			t.Fatalf("woken %d times", len(got))
		}
		w.Kill()
		w.Sleep(time.Hour)
		if got := woken(w, id); len(got) != 0 {
			t.Errorf("woken %d times after the crash", len(got))
		}
		w.Restart()
		wakesAre(t, w, fmt.Sprintf("task %d lost unread", k.ID))
		if all := lostWakes(w); len(all) != 1 || all[0].Wake == nil || all[0].Wake.TaskID != k.ID {
			t.Errorf("cards: %+v", all)
		}
		w.Logged()
	})
}

func TestAWokenWhaleThatSaysNothingIsAskedAgain(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		startFollowed(w, id, "初稿", inAnHour)
		w.Dsh.Play(id, func(t *enginetest.Turn) {}, func(t *enginetest.Turn) {})
		w.Sleep(2 * time.Hour)
		told := w.Dsh.Chat(id)
		if last := told[len(told)-1]; last.Text != engine.SilentDoorText {
			t.Errorf("asked at last %q", last.Text)
		}
		contains(t, "the chat", chat(w, id), "notice failed: model_error")
		w.Logged()
	})
}

func TestAWokenWhaleMayStayQuiet(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := startFollowed(w, id, "初稿", inAnHour)
		var answer string
		var refused bool
		w.Dsh.Play(id, func(t *enginetest.Turn) { answer, refused = t.Ours("stay_quiet", args{"reason": "nothing_to_add"}) })
		was := len(w.Lines(id))
		w.Sleep(2 * time.Hour)
		if refused {
			t.Fatalf("refused: %s", answer)
		}
		if lines := w.Lines(id); len(lines) != was+1 {
			t.Errorf("the chat got more than the line of the task:\n%s", strings.Join(lines[was:], "\n"))
		}
		wakesAre(t, w, fmt.Sprintf("task %d done quiet nothing_to_add", k.ID))
		got := w.TaskNow(k.ID)
		if len(got.Quiet) != 1 || got.Quiet[0].Why != engine.QuietNothingToAdd {
			t.Errorf("the task shows %+v", got.Quiet)
		}
		if n := w.Notifications(); len(n) != 1 {
			t.Errorf("notified of %+v", n)
		}
	})
}

// A model ends a turn with words even when it has nothing to say. What it
// writes once it chose to keep quiet goes with the trace on the task page.
func TestWordsAfterQuietGoWithTheTrace(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := startFollowed(w, id, "初稿", inAnHour)
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Say("看了一眼。")
			if answer, refused := t.Ours("stay_quiet", args{"reason": "nothing_to_add"}); refused {
				w.T.Errorf("refused: %s", answer)
			}
			t.Say("已完成，没有需要补充的。")
		})
		was := len(w.Lines(id))
		w.Sleep(2 * time.Hour)
		lines := w.Lines(id)
		if len(lines) != was+2 || !strings.Contains(lines[was+1], "看了一眼。") {
			t.Errorf("the chat has:\n%s", strings.Join(lines[was:], "\n"))
		}
		got := w.TaskNow(k.ID)
		if len(got.Quiet) != 1 || got.Quiet[0].Said != "已完成，没有需要补充的。" {
			t.Errorf("the task shows %+v", got.Quiet)
		}
		if n := w.Notifications(); len(n) != 1 {
			t.Errorf("notified of %+v", n)
		}
	})
}

func TestQuietIsOnlyForAWake(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		var answer string
		var refused bool
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			answer, refused = t.Ours("stay_quiet", args{"reason": "nothing_to_add"})
			t.Say("好")
		})
		w.Say(id, "嗯")
		if !refused {
			t.Errorf("a turn of the user may be quiet: %s", answer)
		}
	})
}

func TestAWokenWhaleHoldsOnlyForWhatIsThere(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		startFollowed(w, id, "甲", inAnHour)
		startFollowed(w, id, "乙", func(t *enginetest.Turn) { t.Pause(3 * time.Hour); t.Done("好") })
		var holds, alone []string
		w.Dsh.Play(id,
			func(t *enginetest.Turn) {
				answer, refused := t.Ours("stay_quiet", args{"reason": "holding"})
				holds = append(holds, fmt.Sprint(refused, answer))
			},
			func(t *enginetest.Turn) {
				answer, refused := t.Ours("stay_quiet", args{"reason": "holding"})
				alone = append(alone, fmt.Sprint(refused, answer))
				t.Say("都好了")
			})
		w.Sleep(5 * time.Hour)
		if len(holds) != 1 || !strings.HasPrefix(holds[0], "false") {
			t.Errorf("while another task it follows is at work: %v", holds)
		}
		if len(alone) != 1 || !strings.HasPrefix(alone[0], "true") {
			t.Errorf("with nothing to wait for: %v", alone)
		}
	})
}

func TestAWhaleGoesOnByItselfTenTimesAtMost(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := startFollowed(w, id, "初稿", inAnHour)
		again := func(t *enginetest.Turn) {
			t.Ours("task_continue", args{"id": k.ID, "brief": "再改一版"})
			t.Say("再改一版")
		}
		for range 12 {
			w.Dsh.Play(id, again)
		}
		for range 12 {
			w.Dsh.PlayTask(id, inAnHour)
		}
		w.Sleep(15 * time.Hour)
		if got := woken(w, id); len(got) != 10 {
			t.Errorf("woken %d times", len(got))
		}
		contains(t, "the chat", chat(w, id), "notice wake_held")
		w.Say(id, "接着改")
		w.Sleep(3 * time.Hour)
		if got := woken(w, id); len(got) != 12 {
			t.Errorf("after the user spoke, woken %d times in all", len(got))
		}
	})
}
