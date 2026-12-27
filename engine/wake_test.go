package engine_test

import (
	"os"
	"strings"
	"testing"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// wake has the whale wake a task over what the user says, and gives what the tool
// answered.
func wake(w *enginetest.World, id, taskID int64, said, brief string) (answer string, refused bool) {
	w.T.Helper()
	w.Dsh.Play(id, func(turn *enginetest.Turn) {
		answer, refused = turn.Ours("task_continue", args{"id": taskID, "brief": brief})
		turn.Say("好")
	})
	w.Say(id, said)
	return answer, refused
}

func TestADoneTaskWakesForMoreOfTheSameJob(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := w.StartTask(id, "周报", func(t *enginetest.Turn) { t.Done("写好了") })
		k = phase(t, w, k.ID, engine.TaskClaimed)
		if !k.Asleep || k.Round != 0 {
			t.Errorf("after the first round: %+v", k)
		}
		w.Dsh.PlayTask(id, func(t *enginetest.Turn) { t.Done("加好了") })
		if answer, refused := wake(w, id, k.ID, "再加一节风险", "在周报末尾加一节风险"); refused {
			t.Fatalf("task_continue: %s", answer)
		}
		got := phase(t, w, k.ID, engine.TaskClaimed)
		if got.Round != 1 || got.Summary != "加好了" || got.TokenLimit != k.Tokens+5_000_000 {
			t.Errorf("after the second round: %+v", got)
		}
		told := w.Dsh.TaskChat(id)
		if len(told) != 2 || told[1].Session != told[0].Session {
			t.Fatalf("what the task was told: %+v", told)
		}
		contains(t, "the follow-up", told[1].Text, "在周报末尾加一节风险", "再加一节风险", "task_finish")
		lacks(t, "the follow-up", told[1].Text, "把周报这件事做完")
		contains(t, "the chat", chat(w, id), "task outcome claimed: 写好了", "task outcome claimed: 加好了")
	})
}

func TestAWokenTaskHearsWhatChangedInItsFolder(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		mine := attached(w, id)
		putIn(t, mine, "a.txt", "one")
		k := startIn(w, id, "整理", mine, func(t *enginetest.Turn) { t.Done("好了") })
		phase(t, w, k.ID, engine.TaskClaimed)
		putIn(t, mine, "a.txt", "the user changed it")
		w.Dsh.PlayTask(id, func(t *enginetest.Turn) { t.Done("又好了") })
		if answer, refused := wake(w, id, k.ID, "再理一遍", "再理一遍"); refused {
			t.Fatalf("task_continue: %s", answer)
		}
		told := w.Dsh.TaskChat(id)
		contains(t, "the follow-up", told[len(told)-1].Text, "a.txt", "since you last worked here", "再理一遍")
		if got := phase(t, w, k.ID, engine.TaskClaimed); got.Changed != 0 {
			t.Errorf("the second round changed %d files", got.Changed)
		}
	})
}

// It must never happen that a task goes on in a folder that is not there any
// more, or is guessed somewhere else.
func TestATaskWhoseFolderIsGoneIsNotWoken(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		mine := attached(w, id)
		k := startIn(w, id, "整理", mine, func(t *enginetest.Turn) { t.Done("好了") })
		phase(t, w, k.ID, engine.TaskClaimed)
		w.Must(os.RemoveAll(mine))
		answer, refused := wake(w, id, k.ID, "再理一遍", "再理一遍")
		if !refused {
			t.Fatalf("it was woken: %s", answer)
		}
		contains(t, "the answer", answer, mine, "Ask the user")
		phase(t, w, k.ID, engine.TaskClaimed)
		if n := len(w.Dsh.TaskChat(id)); n != 1 {
			t.Errorf("the task was told %d things", n)
		}
	})
}

func TestATaskWhoseCopyIsGoneIsNotWoken(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		code := repo(t)
		w.Must(w.UpdateWhale(ctx, id, engine.WhaleUpdate{Folders: &[]string{code}}))
		startIn(w, id, "修登录", code, long)
		k := startBeside(w, id, "修注册", code, func(t *enginetest.Turn) { t.Done("好了") })
		k = phase(t, w, k.ID, engine.TaskClaimed)
		if k.Copy == "" {
			t.Fatalf("no copy: %+v", k)
		}
		w.Must(os.RemoveAll(k.Copy))
		answer, refused := wake(w, id, k.ID, "再改改", "再改改")
		if !refused {
			t.Fatalf("it was woken: %s", answer)
		}
		contains(t, "the answer", answer, k.Copy, "new task")
	})
}

// A session that dsh lost begins again from our own records: the brief, the
// follow-up and what the task said.
func TestATaskWhoseSessionIsLostWakesFromItsRecord(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := w.StartTask(id, "周报", func(t *enginetest.Turn) { t.Say("第一版写在 a.md"); t.Done("写好了") })
		phase(t, w, k.ID, engine.TaskClaimed)
		lost := w.Dsh.TaskChat(id)[0].Session
		w.Forget(lost)
		w.Dsh.PlayTask(id, func(t *enginetest.Turn) { t.Done("加好了") })
		if answer, refused := wake(w, id, k.ID, "再加一节风险", "在周报末尾加一节风险"); refused {
			t.Fatalf("task_continue: %s", answer)
		}
		w.Logged() // that the session is lost
		told := w.Dsh.TaskChat(id)
		last := told[len(told)-1]
		if last.Session == lost {
			t.Error("the lost session was used")
		}
		contains(t, "a new session", last.Text, "把周报这件事做完", "第一版写在 a.md", "在周报末尾加一节风险", "再加一节风险")
		phase(t, w, k.ID, engine.TaskClaimed)
	})
}

func TestWhatCannotBeWoken(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, other := w.NewWhale("小蓝", ""), w.NewWhale("小绿", "")
		running := w.StartTask(id, "一", long)
		stopped := w.StartTask(id, "二", long)
		w.Must(w.StopTask(ctx, stopped.ID))
		phase(t, w, stopped.ID, engine.TaskStopped)
		cut := w.StartTask(id, "三", func(t *enginetest.Turn) { t.Fail(engine.Offline, "") })
		phase(t, w, cut.ID, engine.TaskInterrupted)
		theirs := w.StartTask(other, "四", func(t *enginetest.Turn) { t.Done("好了") })
		phase(t, w, theirs.ID, engine.TaskClaimed)
		for want, taskID := range map[string]int64{
			"still at work": running.ID, "stopped": stopped.ID, "interrupted": cut.ID, "You have no task": theirs.ID,
		} {
			answer, refused := wake(w, id, taskID, "接着", "接着")
			if !refused {
				t.Errorf("task %d was woken: %s", taskID, answer)
			}
			contains(t, "the answer", answer, want)
		}
		// Nor does a task wake another.
		w.StartTask(id, "五", func(t *enginetest.Turn) {
			if answer, refused := t.Ours("task_continue", args{"id": theirs.ID, "brief": "b", "task_id": t.Task()}); !refused || !strings.Contains(answer, "inside a long task") {
				panic("a task woke one: " + answer)
			}
			t.Done("好了")
		})
	})
}
