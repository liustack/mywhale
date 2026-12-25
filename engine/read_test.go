package engine_test

import (
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

func TestAMessageStoppedUnreadIsNotCalledSent(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, busy)
		w.Say(id, "干活")
		m := w.Say(id, "对了，别删东西")
		contains(t, "before the stop", chat(w, id), "user sent: 对了，别删东西")
		w.Must(w.Stop(ctx, id))
		contains(t, "conversation", chat(w, id), "user sent: 干活", "user failed: 对了，别删东西", "notice stopped")

		w.Must(w.Retry(ctx, m.ID))
		contains(t, "conversation", chat(w, id), "user sent: 对了，别删东西", "whale done: ok")
		p := w.Dsh.Chat(id)
		contains(t, "the message", p[len(p)-1].Text, "别删东西")
	})
}

func TestAMessageLeftUnreadByAFailureGetsItsTurn(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("一"); t.Pause(time.Second); t.Fail(engine.ModelError, "bad") },
			func(t *enginetest.Turn) { t.Pause(time.Second); t.Say("看到了") })
		w.Say(id, "写")
		w.Say(id, "等等")
		w.Dsh.Do(func(f *enginetest.Faults) { f.TurnLags = 5 * time.Second })
		w.Sleep(2 * time.Second)
		// dsh is about to begin, so nothing may restart it.
		w.Must(w.UpdateWhale(ctx, id, engine.WhaleUpdate{Duty: ptr("管账")}))
		state(t, w, id, engine.Blocked)
		w.Say(id, "还有")
		w.Sleep(time.Minute)
		contains(t, "conversation", chat(w, id), "user sent: 等等", "whale done: 看到了", "user sent: 还有")
		lacks(t, "conversation", chat(w, id), "user failed")
	})
}

func TestAMessageDSHNeverGetsToIsGivenBack(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		fails := func(t *enginetest.Turn) { t.Pause(time.Second); t.Fail(engine.ModelError, "bad") }
		w.Dsh.Play(id, fails, fails)
		w.Say(id, "一")
		w.Say(id, "二")
		w.Say(id, "三")
		w.Sleep(time.Minute)
		contains(t, "conversation", chat(w, id), "user sent: 一", "user sent: 二", "user failed: 三")
		contains(t, "the log", strings.Join(w.Logged(), "\n"), "message-3 was not read")
	})
}

func TestAHalfReplyIsKeptWhenTheTurnFails(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("查到一半"); t.Fail(engine.Offline, "") })
		w.Say(id, "查")
		contains(t, "conversation", chat(w, id), "whale stopped: 查到一半")
	})
}

func TestNewsInAMessageThatWasNotReadIsToldAgain(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.StartTask(id, "整理", func(t *enginetest.Turn) { t.Pause(time.Hour); t.Done("理好了") })
		w.Dsh.Play(id, busy)
		w.Say(id, "干活")
		w.Sleep(2 * time.Hour)
		w.Say(id, "快点")
		w.Must(w.Stop(ctx, id))
		w.Say(id, "怎么样了")
		p := w.Dsh.Chat(id)
		contains(t, "the next message", p[len(p)-1].Text, "理好了", "怎么样了")
	})
}

func TestTheAnswerToARequestIsNotTheOneToTheUser(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		w.Dsh.Play(b, func(t *enginetest.Turn) { t.Say("合同在抽屉里"); t.Pause(time.Second) }, func(t *enginetest.Turn) { t.Say("今天周六") })
		w.Dsh.Play(a, func(t *enginetest.Turn) {
			t.Ours("whale_ask", args{"whale_id": b, "message": "合同在哪"})
			t.Say("问了")
		})
		w.Say(a, "找合同")
		w.Say(b, "今天星期几")
		w.Sleep(time.Minute)
		contains(t, "the chat of the one who asked", chat(w, a), "handoff done: 合同在抽屉里")
		contains(t, "the chat of the other", chat(w, b), "whale done: 今天周六")
	})
}

func TestACommandThatEndsDoesNotLetDSHRestartUnderTheTurnItWakes(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		var end func()
		w.Dsh.Play(id, func(t *enginetest.Turn) { end = t.Job("make all"); t.Say("在编") }, func(t *enginetest.Turn) { t.Say("编好了") })
		w.Say(id, "编译")
		w.Must(w.UpdateWhale(ctx, id, engine.WhaleUpdate{Folders: &[]string{t.TempDir()}}))
		before := len(w.Dsh.Starts())
		end()
		w.Sleep(time.Minute)
		contains(t, "conversation", chat(w, id), "whale done: 在编\nwhale done: 编好了")
		if n := len(w.Dsh.Starts()); n != before+1 {
			t.Errorf("dsh was started %d times more, want once, after the turn", n-before)
		}
	})
}

func TestStoppingACommandAtRestIsOneStop(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Job("npm run dev"); t.Say("起好了") })
		w.Say(id, "起服务")
		w.Must(w.Stop(ctx, id))
		if n := strings.Count(chat(w, id), "notice"); n != 1 {
			t.Errorf("%d notices for one stop:\n%s", n, chat(w, id))
		}
		if s := w.State(id); s == engine.Working {
			t.Error("still working after the stop")
		}
	})
}

func ptr[T any](v T) *T { return &v }
