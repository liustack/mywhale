package engine_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// takes plays a call of whale_take_on and keeps the answer.
func takes(a args, answer *string, refused *bool) enginetest.Scene {
	return func(t *enginetest.Turn) {
		*answer, *refused = t.Ours("whale_take_on", a)
		t.Say("好")
	}
}

func TestAWhaleNamesItselfOnce(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小鲸", "")
		var answer string
		var refused bool
		made, _, err := w.BeginWhale(ctx, engine.Beginning{Key: "k", Text: "排一下三月底去东京的五天行程"})
		w.Must(err)
		id := made.ID
		w.Dsh.Play(id, takes(args{"name": "东京之行", "duty": "三月底去东京五天"}, &answer, &refused))
		w.Sleep(5 * time.Second)
		contains(t, "before", w.Dsh.Resident(id), "not taken anything on")
		if refused || !strings.Contains(answer, "called 东京之行 now") {
			t.Errorf("the whale was told %q", answer)
		}
		if got := whaleNow(w, id); got.Name != "东京之行" || got.Duty != "三月底去东京五天" || got.NameByUser || got.DutyByUser || got.Look != made.Look {
			t.Errorf("it is %+v now", got)
		}
		contains(t, "chat", chat(w, id), "notice matter", "whale done: 好")
		ms, err := w.Messages(ctx, id, 0, 10)
		w.Must(err)
		var line *engine.Matter
		for _, m := range ms {
			if m.Notice != nil {
				line = m.Notice.Matter
			}
		}
		if line == nil || *line != (engine.Matter{Name: "东京之行", WasName: "排一下三月底…", Duty: "三月底去东京五天"}) {
			t.Errorf("the line in the chat carries %+v", line)
		}

		// By itself only once, and with the next message it knows better.
		starts := len(w.Dsh.Starts())
		w.Dsh.Play(id, takes(args{"name": "大阪之行", "duty": "去大阪"}, &answer, &refused))
		w.Say(id, "订哪家酒店")
		if !refused || !strings.Contains(answer, "written that down before") || whaleNow(w, id).Name != "东京之行" {
			t.Errorf("a second time: refused %v, %q", refused, answer)
		}
		contains(t, "after", w.Dsh.Resident(id), "Your name is 东京之行.", "not the user's words", "> 三月底去东京五天")
		lacks(t, "after", w.Dsh.Resident(id), "not taken anything on")
		if s := sessions(w, id); s[0] != s[1] || len(tidies(t, w, id)) != 0 || len(w.Dsh.Starts()) != starts {
			t.Errorf("sessions %v, %d rounds", s, len(tidies(t, w, id)))
		}
	})
}

// A whale that says yes to another name has it.
func TestAWhaleIsRenamedWhenTheUserAsksInTheChat(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小鲸", "")
		var answer string
		var refused bool
		say := func(text string, a args) {
			t.Helper()
			w.Dsh.Play(id, takes(a, &answer, &refused))
			w.Say(id, text)
		}
		say("你好", args{"name": "阿蓝", "duty": "什么都管"})
		if !refused || !strings.Contains(answer, "main whale") {
			t.Errorf("the main whale by itself: refused %v, %q", refused, answer)
		}
		say("以后叫你阿蓝吧", args{"name": "阿蓝", "quote": "以后叫你阿蓝"})
		if got := whaleNow(w, id); refused || got.Name != "阿蓝" || !got.NameByUser || got.Duty != "" {
			t.Errorf("refused %v, %q, it is %+v", refused, answer, got)
		}
		say("嗯", args{"name": "小黑", "quote": "以后叫你小黑"})
		if !refused || !strings.Contains(answer, "None of the last messages") || whaleNow(w, id).Name != "阿蓝" {
			t.Errorf("with made up words: refused %v, %q", refused, answer)
		}
		w.Say(id, "一")
		w.Say(id, "二")
		say("三", args{"name": "阿蓝二", "quote": "以后叫你阿蓝"})
		if !refused || whaleNow(w, id).Name != "阿蓝" {
			t.Errorf("with words from long ago: refused %v, %q", refused, answer)
		}
		say("你就管发票", args{"duty": "管发票", "kind": "keep", "quote": "你就管发票"})
		if got := whaleNow(w, id); !refused || !strings.Contains(answer, "Leave out kind") || got.Duty != "" {
			t.Errorf("with a kind: refused %v, %q, it is %+v", refused, answer, got)
		}
		say("你就管发票", args{"duty": "管发票", "quote": "你就管发票"})
		if got := whaleNow(w, id); refused || got.Name != "阿蓝" || got.Duty != "管发票" || got.DutyByUser {
			t.Errorf("another duty: refused %v, %q, it is %+v", refused, answer, got)
		}
	})
}

func TestWhatTheUserSettledStays(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小鲸", "")
		var answer string
		var refused bool
		own := args{"name": "东京之行", "duty": "三月底去东京"}
		named, settled := begin(w, "a", "行程").ID, begin(w, "b", "对账").ID
		name, duty := "去玩", "每月对账"
		w.Must(w.UpdateWhale(ctx, named, engine.WhaleUpdate{Name: &name}))
		w.Must(w.UpdateWhale(ctx, settled, engine.WhaleUpdate{Duty: &duty}))
		w.Dsh.Play(named, takes(own, &answer, &refused))
		w.Say(named, "接着")
		if got := whaleNow(w, named); refused || !strings.Contains(answer, "still called 去玩") || got.Name != "去玩" || got.Duty != "三月底去东京" {
			t.Errorf("refused %v, %q, it is %+v", refused, answer, got)
		}
		w.Dsh.Play(settled, takes(own, &answer, &refused))
		w.Say(settled, "接着")
		if got := whaleNow(w, settled); !refused || !strings.Contains(answer, "The user has settled") || got.Name != "对账" || got.Duty != duty {
			t.Errorf("refused %v, %q, it is %+v", refused, answer, got)
		}
		w.Dsh.Play(named, takes(args{"name": "小鲸", "quote": "叫小鲸"}, &answer, &refused))
		w.Say(named, "叫小鲸")
		if !refused || !strings.Contains(answer, "Another whale has that name") {
			t.Errorf("a name that is taken: refused %v, %q", refused, answer)
		}
	})
}

// Until it worked, the name from the first line stays and the whale is still
// asked for a better one.
func TestAWhaleThatFailedToNameItselfDoesItLater(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小鲸", "")
		made, _, err := w.BeginWhale(ctx, engine.Beginning{Key: "k", Text: "排行程"})
		w.Must(err)
		w.Dsh.Play(made.ID, func(t *enginetest.Turn) { t.Fail(engine.Offline, "") })
		w.Sleep(5 * time.Second)
		if got := whaleNow(w, made.ID); got.Name != "排行程" {
			t.Errorf("it is %+v", got)
		}
		w.Restart()
		var answer string
		var refused bool
		w.Dsh.Play(made.ID, takes(args{"name": "东京之行", "duty": "去东京"}, &answer, &refused))
		w.Say(made.ID, "接着")
		contains(t, "what it knows of itself", w.Dsh.Resident(made.ID), "not taken anything on")
		if got := whaleNow(w, made.ID); refused || got.Name != "东京之行" {
			t.Errorf("refused %v, %q, it is %+v", refused, answer, got)
		}
	})
}

// What it looks after comes from the user, not from another whale or from a job
// it does by itself.
func TestOnlyTheUserSettlesWhatAWhaleLooksAfter(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		main := w.NewWhale("小鲸", "")
		id := begin(w, "k", "你好").ID
		var answer string
		var refused bool
		own := args{"name": "东京之行", "duty": "去东京"}
		w.Dsh.Play(id, takes(own, &answer, &refused))
		w.Dsh.Play(main, asks(id, "你来排东京的行程"))
		w.Say(main, "让它去排")
		w.Sleep(time.Minute)
		if !refused || !strings.Contains(answer, "another whale") {
			t.Errorf("asked by another whale: refused %v, %q", refused, answer)
		}
		w.StartTask(id, "后台任务", func(t *enginetest.Turn) {
			answer, refused = t.Ours("whale_take_on", args{"name": "东京之行", "duty": "去东京", "task_id": 1})
			t.Done("好")
		})
		w.Sleep(time.Minute)
		if !refused || !strings.Contains(answer, "long task") || whaleNow(w, id).Name != "你好" {
			t.Errorf("in a long task: refused %v, %q", refused, answer)
		}
	})
}

// matters gives the lines in a whale's chat that tell of what it wrote about
// itself.
func matters(w *enginetest.World, id int64) (out []engine.Message) {
	w.T.Helper()
	ms, err := w.Messages(ctx, id, 0, 50)
	w.Must(err)
	for _, m := range ms {
		if m.Notice != nil && m.Notice.Matter != nil {
			out = append(out, m)
		}
	}
	return out
}

// The user takes back from its line what a whale changed about itself. Its first
// draft has no way back: that would leave it with nothing to look after.
func TestAChangeIsTakenBackFromItsLine(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小鲸", "")
		var answer string
		var refused bool
		made, _, err := w.BeginWhale(ctx, engine.Beginning{Key: "k", Text: "排一下三月底去东京的五天行程"})
		w.Must(err)
		id := made.ID
		w.Dsh.Play(id, takes(args{"name": "东京之行", "duty": "三月底去东京五天"}, &answer, &refused))
		w.Sleep(5 * time.Second)
		w.Dsh.Play(id, takes(args{"duty": "三月底去大阪五天", "quote": "改去大阪"}, &answer, &refused))
		w.Say(id, "改去大阪吧")
		lines := matters(w, id)
		if len(lines) != 2 || lines[0].Notice.Matter.Revertible() || !lines[1].Notice.Matter.Revertible() {
			t.Fatalf("lines %+v", lines)
		}
		if err := w.RevertMatter(ctx, lines[0].ID); !errors.Is(err, engine.ErrNotMatter) {
			t.Errorf("the first draft taken back: %v", err)
		}
		w.Must(w.RevertMatter(ctx, lines[1].ID))
		w.Must(w.RevertMatter(ctx, lines[1].ID)) // a second press does nothing
		if got := whaleNow(w, id); got.Duty != "三月底去东京五天" || !got.DutyByUser || got.Name != "东京之行" {
			t.Errorf("taken back to %+v", got)
		}
		if m := matters(w, id)[1].Notice.Matter; !m.Undone {
			t.Errorf("the line says %+v", m)
		}
		contains(t, "briefing", w.Dsh.Resident(id), "> 三月底去东京五天")

		// What was changed since stays.
		w.Dsh.Play(id, takes(args{"duty": "三月底去京都五天", "quote": "改去京都"}, &answer, &refused))
		w.Say(id, "还是改去京都")
		duty := "四月去京都"
		w.Must(w.UpdateWhale(ctx, id, engine.WhaleUpdate{Duty: &duty}))
		last := matters(w, id)[2]
		if err := w.RevertMatter(ctx, last.ID); !errors.Is(err, engine.ErrMovedOn) {
			t.Errorf("a change that was changed again: %v", err)
		}
		if got := whaleNow(w, id); got.Duty != duty || matters(w, id)[2].Notice.Matter.Undone {
			t.Errorf("after it could not go back: %+v", got)
		}
		if err := w.RevertMatter(ctx, 1); !errors.Is(err, engine.ErrNotMatter) {
			t.Errorf("a message of another kind: %v", err)
		}
	})
}
