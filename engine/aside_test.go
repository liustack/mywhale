package engine_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// asides are the messages a whale was given for what its long tasks asked.
func asides(w *enginetest.World) (out []engine.Prompt) {
	for _, p := range w.Dsh.Prompts() {
		if strings.HasPrefix(p.RequestID, engine.AsidePrefix) {
			out = append(out, p)
		}
	}
	return out
}

// pick asks which of two, as a long task does.
func pick(t *enginetest.Turn, text string) []engine.Answer {
	return t.Question(engine.Question{ID: "q", Text: text, Choices: []engine.Choice{{Label: "新模板"}, {Label: "旧模板"}}})
}

// A thread asks its whale first. What the whale can answer, the user hears
// nothing of: no card, and not a word in the chat.
func TestAThreadAsksItsWhaleFirst(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.PlayAside(id, func(t *enginetest.Turn) {
			if !strings.Contains(t.Prompt.Text, "用新模板还是旧模板") || !strings.Contains(t.Prompt.Text, "旧模板") {
				w.T.Errorf("the whale is asked %q", t.Prompt.Text)
			}
			t.Spend(1000, 50, 2000, 100_000)
			if answer, refused := t.Ours("task_answer", args{"answer": "新模板，今年起都用新的"}); refused {
				w.T.Errorf("task_answer: %s", answer)
			}
		})
		var got []engine.Answer
		k := w.StartTask(id, "报销", func(t *enginetest.Turn) {
			got = pick(t, "用新模板还是旧模板")
			t.Done("报好了")
		})
		k = phase(t, w, k.ID, engine.TaskClaimed)
		if len(got) != 1 || !strings.Contains(got[0].Text, "新模板，今年起都用新的") || !strings.Contains(got[0].Text, "小蓝") || len(got[0].Choices) != 0 {
			t.Errorf("the task got %+v", got)
		}
		if all, err := w.Waiting(ctx); err != nil || len(all) != 0 {
			t.Errorf("waiting: %+v %v", all, err)
		}
		if text := chat(w, id); strings.Contains(text, "新模板") {
			t.Errorf("the chat shows the aside:\n%s", text)
		}
		ms, err := w.TaskMessages(ctx, k.ID, 0, 100)
		w.Must(err)
		if !slices.ContainsFunc(ms, func(m engine.Message) bool {
			return m.Tool != nil && m.Tool.Tool == "ask_user_question" && m.Tool.Whale == "小蓝"
		}) {
			t.Errorf("the thread does not say whom it asked:\n%s", strings.Join(w.TaskLines(k.ID), "\n"))
		}
		if k.Tokens < 1050 {
			t.Errorf("the task is billed %d tokens, the aside is not among them", k.Tokens)
		}
	})
}

// What only the user can say, the whale hands on: the card says that it is not
// sure either, and what it knows.
func TestWhatOnlyTheUserKnowsGoesToTheUser(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.PlayAside(id, func(t *enginetest.Turn) {
			t.Ours("task_answer", args{"known": "去年报过一笔差不多的，算的公司", "for_user": true})
		})
		var got []engine.Answer
		k := w.StartTask(id, "报销", func(t *enginetest.Turn) {
			got = t.Question(engine.Question{ID: "q", Text: "这笔要不要报"})
			t.Done("定了")
		})
		phase(t, w, k.ID, engine.TaskAwaitingAnswer)
		a := w.Waits()
		if a.Text != "这笔要不要报" || a.Unsure == nil || *a.Unsure != (engine.Unsure{Whale: "小蓝", Known: "去年报过一笔差不多的，算的公司"}) {
			t.Errorf("the card: %+v %+v", a, a.Unsure)
		}
		w.Must(w.Answer(ctx, a.ID, "要报"))
		phase(t, w, k.ID, engine.TaskClaimed)
		if len(got) != 1 || got[0].Text != "要报" {
			t.Errorf("the task got %+v", got)
		}
		ms, err := w.TaskMessages(ctx, k.ID, 0, 100)
		w.Must(err)
		if slices.ContainsFunc(ms, func(m engine.Message) bool { return m.Tool != nil && m.Tool.Whale != "" }) {
			t.Error("the thread says that its whale answered")
		}
	})
}

// A whale that ends the aside without task_answer has answered nothing: the
// user is asked, and the card does not claim what the whale thinks.
func TestAnAsideWithoutAnAnswerAsksTheUser(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.PlayAside(id, func(t *enginetest.Turn) {
			// It cannot agree to anything for the user meanwhile.
			if t.Do("bash", `{"command":"rm -rf old"}`, "清掉旧的") {
				w.T.Error("the whale had something approved in the aside")
			}
			t.Say("新模板吧")
		})
		k := w.StartTask(id, "报销", func(t *enginetest.Turn) {
			pick(t, "用新模板还是旧模板")
			t.Done("好了")
		})
		phase(t, w, k.ID, engine.TaskAwaitingAnswer)
		if a := w.Waits(); a.Unsure != nil || a.Text != "用新模板还是旧模板" {
			t.Errorf("the card: %+v", a)
		}
	})
}

// A whale the user stopped answers nothing until they speak to it again, so
// the user is asked at once.
func TestAStoppedWhaleLeavesTheQuestionToTheUser(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		stopped := make(chan struct{})
		k := w.StartTask(id, "报销", func(t *enginetest.Turn) {
			<-stopped
			pick(t, "用新模板还是旧模板")
			t.Done("好了")
		})
		w.Must(w.Stop(ctx, id))
		w.Settle()
		close(stopped)
		phase(t, w, k.ID, engine.TaskAwaitingAnswer)
		if a := w.Waits(); a.Unsure != nil {
			t.Errorf("the card: %+v", a)
		}
		if n := len(asides(w)); n != 0 {
			t.Errorf("a stopped whale was asked %d times", n)
		}
	})
}

// A whale that is stuck, with the user's last message cut off, is not asked
// either.
func TestAStuckWhaleLeavesTheQuestionToTheUser(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		stuck := make(chan struct{})
		k := w.StartTask(id, "报销", func(t *enginetest.Turn) {
			<-stuck
			pick(t, "用新模板还是旧模板")
			t.Done("好了")
		})
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("我先"); t.Fail(engine.ServerError, "500") })
		w.Say(id, "再看看")
		state(t, w, id, engine.Blocked)
		close(stuck)
		phase(t, w, k.ID, engine.TaskAwaitingAnswer)
		if n := len(asides(w)); n != 0 {
			t.Errorf("a stuck whale was asked %d times", n)
		}
	})
}

// While the user types to the whale, the aside waits for them to stop, and
// not for long: then the user is asked.
func TestAnAsideWaitsForTheUserToStopTyping(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.PlayAside(id, func(t *enginetest.Turn) { t.Ours("task_answer", args{"answer": "新模板"}) })
		go1 := make(chan struct{})
		k := w.StartTask(id, "报销", func(t *enginetest.Turn) {
			<-go1
			pick(t, "用新模板还是旧模板")
			t.Done("好了")
		})
		w.SetFocus(id)
		w.Must(w.SaveDraft(ctx, id, engine.Draft{Text: "我在"}))
		close(go1)
		w.Sleep(10 * time.Second)
		if n := len(asides(w)); n != 0 {
			t.Fatal("the whale was asked while the user typed")
		}
		w.Sleep(25 * time.Second)
		if n := len(asides(w)); n != 1 {
			t.Fatalf("the whale was asked %d times once the user stopped typing", n)
		}
		phase(t, w, k.ID, engine.TaskClaimed)
	})
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		go1 := make(chan struct{})
		k := w.StartTask(id, "报销", func(t *enginetest.Turn) {
			<-go1
			pick(t, "用新模板还是旧模板")
			t.Done("好了")
		})
		w.SetFocus(id)
		close(go1)
		for i := range 8 {
			w.Must(w.SaveDraft(ctx, id, engine.Draft{Text: strings.Repeat("字", i+1)}))
			w.Sleep(20 * time.Second)
		}
		phase(t, w, k.ID, engine.TaskAwaitingAnswer)
		if a := w.Waits(); a.Unsure != nil {
			t.Errorf("the card: %+v", a)
		}
		if n := len(asides(w)); n != 0 {
			t.Errorf("the whale was asked %d times", n)
		}
	})
}

// A whale at work on something else for long leaves the question to the user.
func TestABusyWhaleLeavesTheQuestionToTheUser(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		go1 := make(chan struct{})
		k := w.StartTask(id, "报销", func(t *enginetest.Turn) {
			<-go1
			pick(t, "用新模板还是旧模板")
			t.Done("好了")
		})
		w.Dsh.Play(id, long)
		w.Say(id, "写个长的")
		close(go1)
		w.Sleep(time.Minute)
		if all, err := w.Waiting(ctx); err != nil || len(all) != 0 {
			t.Fatalf("the user was asked at once: %+v %v", all, err)
		}
		w.Sleep(2 * time.Minute)
		phase(t, w, k.ID, engine.TaskAwaitingAnswer)
		if n := len(asides(w)); n != 0 {
			t.Errorf("the whale was asked %d times", n)
		}
		w.Must(w.Stop(ctx, id))
	})
}

// What the user says while the whale answers a thread is not part of that
// turn, which they do not see: it gets a turn of its own after it.
func TestTheUserIsNotHeardInAnAside(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		in, out := make(chan struct{}), make(chan struct{})
		w.Dsh.PlayAside(id, func(t *enginetest.Turn) {
			close(in)
			<-out
			t.Ours("task_answer", args{"answer": "新模板"})
		})
		k := w.StartTask(id, "报销", func(t *enginetest.Turn) {
			pick(t, "用新模板还是旧模板")
			t.Done("好了")
		})
		<-in
		var heard string
		w.Dsh.Play(id, func(t *enginetest.Turn) { heard = t.Prompt.Text; t.Say("收到") })
		_, err := w.Send(ctx, id, engine.Outgoing{Key: "during", Text: "顺便问一下"})
		w.Must(err)
		w.Sleep(time.Second)
		close(out)
		phase(t, w, k.ID, engine.TaskClaimed)
		if !strings.Contains(heard, "顺便问一下") || strings.Contains(heard, "旧模板") {
			t.Errorf("the next turn heard %q", heard)
		}
		if text := chat(w, id); !strings.Contains(text, "收到") {
			t.Errorf("the user got no answer:\n%s", text)
		}
	})
}
