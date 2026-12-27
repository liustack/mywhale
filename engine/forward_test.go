package engine_test

import (
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine/enginetest"
)

func forwards(whaleID int64, words string) enginetest.Scene {
	return func(t *enginetest.Turn) {
		if answer, refused := t.Ours("whale_ask", args{"whale_id": whaleID, "message": words, "forward": true}); refused {
			t.Say("没转成：" + answer)
			return
		}
		t.Say("转过去了")
	}
}

// linesOf counts the lines of a chat that hold s.
func linesOf(w *enginetest.World, id int64, s string) (n int) {
	for _, l := range w.Lines(id) {
		if strings.Contains(l, s) {
			n++
		}
	}
	return n
}

// What the user said in the wrong place goes over in their words, and is
// answered over there.
func TestAWhaleForwardsWhatTheUserSaid(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "管账")
		const words = "上个月房租交了 3200"
		w.Dsh.Play(a, forwards(b, words))
		w.Dsh.Play(b, func(t *enginetest.Turn) { t.Pause(time.Minute); t.Say("记进三月的账了") })
		w.Say(a, "对了，"+words+"，帮我记一下")
		w.Sleep(5 * time.Minute)

		told := w.Dsh.Chat(b)
		if len(told) != 1 {
			t.Fatalf("the other one was told %d times", len(told))
		}
		contains(t, "what it is told", told[0].Text, "小蓝", "> "+words, "the user")
		lacks(t, "what it is told", told[0].Text, "not from the user", "goes back to it")
		contains(t, "the one it was said to", chat(w, a), "forward done: "+words, "whale done: 转过去了")
		contains(t, "the one it belongs to", chat(w, b), "forward done: "+words, "whale done: 记进三月的账了")
		if n := linesOf(w, a, "forward"); n != 1 {
			t.Errorf("%d lines of it where it was said, want one:\n%s", n, chat(w, a))
		}
		if n := linesOf(w, b, "forward"); n != 1 {
			t.Errorf("%d lines of it where it went, want one:\n%s", n, chat(w, b))
		}
		lacks(t, "the one it was said to", chat(w, a), "记进三月的账了")
		if n := len(w.Dsh.Chat(a)); n != 1 {
			t.Errorf("the one it was said to was told %d times, want only the user's message", n)
		}
		ms, err := w.Messages(ctx, b, 0, 100)
		w.Must(err)
		if h := ms[0].Handoff; h == nil || !h.Forward || h.From.ID != a || h.To.ID != b || h.Text != words {
			t.Errorf("handoff %+v", h)
		}
	})
}

// Whatever the whale makes of it, only words the user said go over.
func TestOnlyTheUsersWordsAreForwarded(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "管账")
		w.Dsh.Play(a, forwards(b, "用户说房租是三千二"))
		w.Say(a, "上个月房租交了 3200")
		w.Sleep(time.Minute)
		contains(t, "the one it was said to", chat(w, a), "没转成", "exactly")
		if n := len(w.Dsh.Chat(b)); n != 0 {
			t.Errorf("the other one was told %d times", n)
		}
		lacks(t, "the one it belongs to", chat(w, b), "forward")
	})
}

func TestALongTaskForwardsNothing(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "管账")
		var answer string
		w.StartTask(a, "记账", func(t *enginetest.Turn) {
			answer, _ = t.Ours("whale_ask", args{"whale_id": b, "message": "记账", "forward": true, "task_id": t.Task()})
			t.Done("好了")
		})
		w.Sleep(time.Hour)
		contains(t, "the task", answer, "long task")
		if n := len(w.Dsh.Chat(b)); n != 0 {
			t.Errorf("the other one was told %d times", n)
		}
	})
}

// A whale that is not sure asks first. Words of the user from before the
// question still go over once they say yes.
func TestAWhaleForwardsOnceTheUserSaysYes(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := w.NewWhale("小蓝", ""), w.NewWhale("东京", "三月底去东京五天")
		const words = "酒店要能洗衣服"
		w.Dsh.Play(a, says("转到东京那里吗？"), forwards(b, words))
		w.Dsh.Play(b, says("记下了，按这个挑"))
		w.Say(a, words)
		w.Sleep(time.Minute)
		if n := len(w.Dsh.Chat(b)); n != 0 {
			t.Fatalf("it went over before the user said yes")
		}
		w.Say(a, "转吧")
		w.Sleep(5 * time.Minute)
		contains(t, "the one it belongs to", chat(w, b), "forward done: "+words, "whale done: 记下了，按这个挑")
		contains(t, "the one it was said to", chat(w, a), "whale done: 转到东京那里吗？", "forward done: "+words)
	})
}

// With nobody to answer over there, the whale it was said to hears of it, and
// the line says so in both chats. There is no line more.
func TestAForwardThatComesToNothing(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "管账")
		w.Dsh.Play(b, long)
		w.Say(b, "干活")
		w.Must(w.Stop(ctx, b))
		w.Dsh.Play(a, forwards(b, "房租交了"), says("阿白停着，我先记下"))
		w.Say(a, "房租交了")
		w.Sleep(5 * time.Minute)
		contains(t, "the one it was said to", chat(w, a), "forward failed: 房租交了", "whale done: 阿白停着，我先记下")
		if n := linesOf(w, a, "forward"); n != 1 {
			t.Errorf("%d lines of it where it was said, want one:\n%s", n, chat(w, a))
		}
		p := w.Dsh.Chat(a)
		if len(p) != 2 || !strings.Contains(p[1].Text, "阿白") || !strings.Contains(p[1].Text, "房租交了") {
			t.Errorf("told %+v", p)
		}
	})
}
