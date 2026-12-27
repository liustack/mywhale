package engine_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/whale"
)

var tells int

// tell has the user say something to a task on its own page.
func tell(w *enginetest.World, taskID int64, text string) (engine.Message, error) {
	w.T.Helper()
	tells++
	m, err := w.TellTask(context.Background(), taskID, engine.Outgoing{Key: fmt.Sprintf("tell-%d", tells), Text: text})
	w.Settle()
	return m, err
}

// said gives what the user said in a task, and how it stands.
func said(t *testing.T, w *enginetest.World, taskID int64) []string {
	t.Helper()
	all, err := w.TaskMessages(context.Background(), taskID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, m := range all {
		if m.Kind == whale.KindUser {
			out = append(out, string(m.State)+": "+m.Text)
		}
	}
	return out
}

// What the user says to a task at work reaches it in the turn it is in, and
// stays in the task's own log, not in the chat.
func TestTheUserTalksToATaskAtWork(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		heard := make(chan engine.Prompt, 1)
		k := w.StartTask(id, "整理发票", func(t *enginetest.Turn) {
			t.Say("在干")
			heard <- t.Steered()
			t.Done("好了")
		})
		if _, err := tell(w, k.ID, "先做 12 月的"); err != nil {
			t.Fatal(err)
		}
		p := <-heard
		contains(t, "what the task heard", p.Text, "先做 12 月的", "The user opened this task")
		if got := said(t, w, k.ID); len(got) != 1 || got[0] != "sent: 先做 12 月的" {
			t.Errorf("the task's log has %q", got)
		}
		lacks(t, "the chat", chat(w, id), "先做 12 月的")
		phase(t, w, k.ID, engine.TaskClaimed)
	})
}

// A task that is done wakes for what the user says, in its own session, as
// task_continue wakes it.
func TestTalkingToADoneTaskWakesIt(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := w.StartTask(id, "周报", func(t *enginetest.Turn) { t.Done("写好了") })
		k = phase(t, w, k.ID, engine.TaskClaimed)
		w.Dsh.PlayTask(id, func(t *enginetest.Turn) { t.Done("加好了") })
		if _, err := tell(w, k.ID, "末尾再加一节风险"); err != nil {
			t.Fatal(err)
		}
		got := phase(t, w, k.ID, engine.TaskClaimed)
		if got.Round != 1 || got.Summary != "加好了" {
			t.Errorf("after the second round: %+v", got)
		}
		all := w.Dsh.TaskChat(id)
		if len(all) != 2 || all[1].Session != all[0].Session {
			t.Fatalf("what the task was told: %+v", all)
		}
		contains(t, "the wake", all[1].Text, "末尾再加一节风险", "task_finish")
		lacks(t, "the wake", all[1].Text, "as the whale put it")
		if s := said(t, w, k.ID); len(s) != 1 || s[0] != "sent: 末尾再加一节风险" {
			t.Errorf("the task's log has %q", s)
		}
	})
}

// One that was cut off goes on, and hears what the user said.
func TestTalkingToAnInterruptedTaskTakesItUp(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := w.StartTask(id, "三", func(t *enginetest.Turn) { t.Fail(engine.Offline, "") })
		phase(t, w, k.ID, engine.TaskInterrupted)
		w.Dsh.PlayTask(id, func(t *enginetest.Turn) { t.Done("好了") })
		if _, err := tell(w, k.ID, "网好了，接着来"); err != nil {
			t.Fatal(err)
		}
		phase(t, w, k.ID, engine.TaskClaimed)
		var text string
		for _, p := range w.Dsh.TaskChat(id) {
			text += p.Text
		}
		contains(t, "what the task heard", text, "cut off", "网好了，接着来")
	})
}

// A task the user stopped stays stopped, and one whose folder is gone is not
// woken: the user is told, and what they said is not kept as if it went out.
func TestWhatCannotBeTalkedTo(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		stopped := w.StartTask(id, "二", long)
		w.Must(w.StopTask(ctx, stopped.ID))
		phase(t, w, stopped.ID, engine.TaskStopped)
		if _, err := tell(w, stopped.ID, "接着"); !errors.Is(err, engine.ErrTaskOver) {
			t.Errorf("a stopped task: %v", err)
		}
		mine := attached(w, id)
		gone := startIn(w, id, "整理", mine, func(t *enginetest.Turn) { t.Done("好了") })
		phase(t, w, gone.ID, engine.TaskClaimed)
		w.Must(os.RemoveAll(mine))
		if _, err := tell(w, gone.ID, "再理一遍"); !errors.Is(err, engine.ErrTaskFolderGone) {
			t.Errorf("a task whose folder is gone: %v", err)
		}
		phase(t, w, gone.ID, engine.TaskClaimed)
		if s := said(t, w, gone.ID); len(s) != 0 {
			t.Errorf("the task's log has %q", s)
		}
	})
}

// What the user said to a task that breaks off before it reads it does not
// stay as being sent: it shows as not sent, so the user can send it again.
func TestWhatATaskNeverReadIsNotSent(t *testing.T) {
	for _, c := range []struct {
		name string
		end  func(w *enginetest.World, k engine.Task, t *enginetest.Turn)
		to   engine.Phase
	}{
		{"cut off", func(_ *enginetest.World, _ engine.Task, t *enginetest.Turn) { t.Fail(engine.Offline, "") }, engine.TaskInterrupted},
		{"broken", func(_ *enginetest.World, _ engine.Task, t *enginetest.Turn) { t.Fail(engine.Broken, "坏了") }, engine.TaskInterrupted},
		{"done", func(_ *enginetest.World, _ engine.Task, t *enginetest.Turn) { t.Done("好了") }, engine.TaskClaimed},
		{"stopped", func(w *enginetest.World, k engine.Task, t *enginetest.Turn) {
			go w.StopTask(context.Background(), k.ID)
			t.Hang()
		}, engine.TaskStopped},
	} {
		t.Run(c.name, func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				id := w.NewWhale("小蓝", "")
				gate := make(chan struct{})
				var k engine.Task
				k = w.StartTask(id, "整理发票", func(t *enginetest.Turn) {
					<-gate
					c.end(w, k, t)
				})
				// The first is on its way while the second waits for it.
				w.Dsh.Do(func(f *enginetest.Faults) { f.SendLags = time.Second })
				for _, text := range []string{"先做 12 月的", "再做 11 月的"} {
					if _, err := w.TellTask(ctx, k.ID, engine.Outgoing{Key: text, Text: text}); err != nil {
						t.Fatal(err)
					}
				}
				close(gate)
				w.Sleep(5 * time.Second)
				phase(t, w, k.ID, c.to)
				for _, s := range said(t, w, k.ID) {
					if strings.HasPrefix(s, "sending") {
						t.Errorf("the task's log has %q", said(t, w, k.ID))
					}
				}
			})
		})
	}
}

// Sending again what a task never got gives it to that task, not to the chat.
func TestSendingAgainGoesToTheTask(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		gate := make(chan struct{})
		k := w.StartTask(id, "整理发票", func(t *enginetest.Turn) {
			<-gate
			t.Fail(engine.Offline, "")
		})
		w.Dsh.Do(func(f *enginetest.Faults) { f.SendLags = time.Second })
		var last engine.Message
		for _, text := range []string{"先做 12 月的", "再做 11 月的"} {
			m, err := w.TellTask(ctx, k.ID, engine.Outgoing{Key: text, Text: text})
			if err != nil {
				t.Fatal(err)
			}
			last = m
		}
		close(gate)
		w.Sleep(5 * time.Second)
		phase(t, w, k.ID, engine.TaskInterrupted)
		w.Dsh.Do(func(f *enginetest.Faults) { f.SendLags = 0 })
		heard := make(chan string, 4)
		w.Dsh.PlayTask(id, func(t *enginetest.Turn) {
			heard <- t.Prompt.Text
			t.Done("好了")
		})
		w.Must(w.Retry(ctx, last.ID))
		phase(t, w, k.ID, engine.TaskClaimed)
		var text string
		for len(heard) > 0 {
			text += <-heard
		}
		for _, p := range w.Dsh.TaskChat(id) {
			text += p.Text
		}
		contains(t, "what the task heard", text, "再做 11 月的")
		lacks(t, "the chat", chat(w, id), "再做 11 月的")
		for _, s := range said(t, w, k.ID) {
			if !strings.HasPrefix(s, "sent") {
				t.Errorf("the task's log has %q", said(t, w, k.ID))
			}
		}
	})
}
