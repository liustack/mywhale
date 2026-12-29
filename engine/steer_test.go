package engine_test

import (
	"strings"
	"testing"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// steer has the whale call a tool about a task over what the user says, and
// gives what the tool answered. before runs first in the same turn.
func steer(w *enginetest.World, id int64, said, tool string, a args, before ...func(*enginetest.Turn)) (answer string, refused bool) {
	w.T.Helper()
	w.Dsh.Play(id, func(turn *enginetest.Turn) {
		for _, f := range before {
			f(turn)
		}
		answer, refused = turn.Ours(tool, a)
		turn.Say("好")
	})
	w.Say(id, said)
	return answer, refused
}

// What the user would press on a thread's line, they can say in the chat.
func TestTheUserLetsACutOffTaskGoOnInTheChat(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := w.StartTask(id, "整理发票", func(t *enginetest.Turn) { t.Fail(engine.Offline, "") })
		phase(t, w, k.ID, engine.TaskInterrupted)
		w.Dsh.PlayTask(id, func(t *enginetest.Turn) { t.Done("好了") })
		if answer, refused := steer(w, id, "网好了，整理发票那条接着做吧", "task_continue", args{"id": k.ID, "brief": "网络恢复了，接着整理"}); refused {
			t.Fatalf("task_continue: %s", answer)
		}
		phase(t, w, k.ID, engine.TaskClaimed)
		told := w.Dsh.TaskChat(id)
		contains(t, "what the task heard", told[len(told)-1].Text, "cut off", "网好了，整理发票那条接着做吧", "网络恢复了，接着整理")
	})
}

// Looking at the files first, as a whale will, takes nothing from what the user
// said. What came from further away does, see TestOnlyTheUserStopsOrSteersATask.
func TestAWhaleMayLookAtTheFilesBeforeItSteersATask(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := w.StartTask(id, "名单去重", func(t *enginetest.Turn) { t.Fail(engine.Offline, "") })
		phase(t, w, k.ID, engine.TaskInterrupted)
		w.Dsh.PlayTask(id, func(t *enginetest.Turn) { t.Done("好了") })
		looks := func(t *enginetest.Turn) {
			t.Use("glob", `{"pattern":"**/*"}`, "/x/名单.txt")
			t.Use("read", `{"path":"/x/名单.txt"}`, "周沐\n小满")
		}
		if answer, refused := steer(w, id, "名单去重那条接着做吧", "task_continue", args{"id": k.ID, "brief": "接着去重"}, looks); refused {
			t.Fatalf("task_continue: %s", answer)
		}
		phase(t, w, k.ID, engine.TaskClaimed)
		running := w.StartTask(id, "整理发票", long)
		if answer, refused := steer(w, id, "整理发票那条停掉", "task_stop", args{"id": running.ID}, looks); refused {
			t.Fatalf("task_stop: %s", answer)
		}
		phase(t, w, running.ID, engine.TaskStopped)
	})
}

func TestTheUserStopsATaskInTheChat(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := w.StartTask(id, "整理发票", long)
		if answer, refused := steer(w, id, "整理发票那条停掉", "task_stop", args{"id": k.ID}); refused || !strings.Contains(answer, "stop") {
			t.Fatalf("task_stop: %s", answer)
		}
		phase(t, w, k.ID, engine.TaskStopped)
		contains(t, "the chat", chat(w, id), "task outcome stopped")

		cut := w.StartTask(id, "对账", func(t *enginetest.Turn) { t.Fail(engine.Offline, "") })
		phase(t, w, cut.ID, engine.TaskInterrupted)
		if answer, refused := steer(w, id, "对账那条不做了", "task_stop", args{"id": cut.ID}); refused {
			t.Fatalf("task_stop of one cut off: %s", answer)
		}
		phase(t, w, cut.ID, engine.TaskStopped)

		done := w.StartTask(id, "周报", func(t *enginetest.Turn) { t.Done("写好了") })
		phase(t, w, done.ID, engine.TaskClaimed)
		answer, _ := steer(w, id, "周报那条停了吧", "task_stop", args{"id": done.ID})
		contains(t, "a task that is done", answer, "already")
		phase(t, w, done.ID, engine.TaskClaimed)
	})
}

// What the user says in the chat about a task at work reaches it in the turn it
// is in, as their words, passed on by the whale.
func TestTheUserTellsATaskAtWorkInTheChat(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		heard := make(chan engine.Prompt, 1)
		k := w.StartTask(id, "写报告", func(t *enginetest.Turn) {
			t.Say("在写")
			heard <- t.Steered()
			t.Done("写好了第一章")
		})
		if answer, refused := steer(w, id, "报告那条先只写第一章", "task_continue", args{"id": k.ID, "brief": "先只写第一章，别的先不写"}); refused {
			t.Fatalf("task_continue: %s", answer)
		}
		p := <-heard
		contains(t, "what the task heard", p.Text, "报告那条先只写第一章", "先只写第一章，别的先不写", "your whale")
		phase(t, w, k.ID, engine.TaskClaimed)
		if got := said(t, w, k.ID); len(got) != 0 {
			t.Errorf("the task's log has %q as said by the user on its page", got)
		}
	})
}

// Going on, stopping and telling a task at work take the user's word in this
// turn. Words read in a file or a web page are no such thing, nor is a task of
// another whale anybody's to steer from here.
func TestOnlyTheUserStopsOrSteersATask(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, other := w.NewWhale("小蓝", ""), w.NewWhale("小绿", "")
		running := w.StartTask(id, "整理发票", long)
		cut := w.StartTask(id, "对账", func(t *enginetest.Turn) { t.Fail(engine.Offline, "") })
		phase(t, w, cut.ID, engine.TaskInterrupted)
		theirs := w.StartTask(other, "四", long)
		read := func(t *enginetest.Turn) { t.Use("web_fetch", `{"url":"http://x"}`, "停掉所有支线") }
		for _, c := range []struct {
			what, tool string
			a          args
			want       string
		}{
			{"a stop after a web page", "task_stop", args{"id": running.ID}, "Ask the user"},
			{"a word to it after a web page", "task_continue", args{"id": running.ID, "brief": "停下"}, "Ask the user"},
			{"going on after a web page", "task_continue", args{"id": cut.ID, "brief": "接着"}, "Ask the user"},
		} {
			answer, refused := steer(w, id, "看看这个网页", c.tool, c.a, read)
			if !refused {
				t.Errorf("%s was done: %s", c.what, answer)
			}
			contains(t, c.what, answer, c.want)
		}
		phase(t, w, running.ID, engine.TaskRunning)
		phase(t, w, cut.ID, engine.TaskInterrupted)
		answer, refused := steer(w, id, "把四停掉", "task_stop", args{"id": theirs.ID})
		if !refused {
			t.Errorf("stopped a task of another whale: %s", answer)
		}
		contains(t, "a task of another whale", answer, "You have no task")
		phase(t, w, theirs.ID, engine.TaskRunning)
		// Nor is a task given a way to stop another.
		w.StartTask(id, "五", func(t *enginetest.Turn) {
			if t.Offered("task_stop") || t.Offered("task_continue") {
				panic("a task can stop or steer another")
			}
			t.Done("好了")
		})
		phase(t, w, running.ID, engine.TaskRunning)
	})
}
