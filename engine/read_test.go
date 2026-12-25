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

// Whatever dsh says of it, what the whale has not read when it was stopped does
// not count as sent.
func TestAMessageThrownAwayWithoutAWord(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, busy)
		w.Dsh.Do(func(f *enginetest.Faults) { f.DropsMute = true })
		w.Say(id, "干活")
		w.Say(id, "对了，别删东西")
		w.Must(w.Stop(ctx, id))
		w.Sleep(time.Minute)
		contains(t, "conversation", chat(w, id), "user failed: 对了，别删东西")
	})
}

// Nobody can tell whether dsh has it, so it is left to the user.
func TestAMessageOnItsWayWhenDshFallsOver(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Say(id, "一")
		w.Dsh.Do(func(f *enginetest.Faults) { f.SendHangs = true })
		m := w.Say(id, "二")
		w.Dsh.Do(func(f *enginetest.Faults) { f.SendHangs = false })
		w.Dsh.Crash()
		w.Sleep(time.Minute)
		unsure := "notice unsure: 刚才断了，不清楚上面那句送到没有。点「重试」再发一次"
		lines(t, w, id, "user sent: 一", "whale done: ok", "user failed: 二", unsure)
		w.Must(w.Retry(ctx, m.ID))
		lines(t, w, id, "user sent: 一", "whale done: ok", "user sent: 二", unsure, "whale done: ok")
		w.Logged()
	})
}

func TestAMessageTakenRightBeforeDshFallsOver(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Say(id, "一")
		w.Dsh.Do(func(f *enginetest.Faults) { f.SendLags, f.TurnLags = 2*time.Second, time.Minute })
		m := w.Say(id, "二")
		w.Dsh.Crash()
		w.Sleep(time.Minute)
		unsure := "notice unsure: 刚才断了，不清楚上面那句送到没有。点「重试」再发一次"
		lines(t, w, id, "user sent: 一", "whale done: ok", "user failed: 二", unsure)
		w.Dsh.Do(func(f *enginetest.Faults) { *f = enginetest.Faults{} })
		w.Must(w.Retry(ctx, m.ID))
		lines(t, w, id, "user sent: 一", "whale done: ok", "user sent: 二", unsure, "whale done: ok")
		w.Logged()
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

func TestSessionsAreClosedWhenNobodyNeedsThem(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Say(id, "你好")
		w.Must(w.ClearHead(ctx, id))
		w.Say(id, "重新来")
		k := w.StartTask(id, "整理", func(t *enginetest.Turn) { t.Pause(time.Minute); t.Done("好了") })
		if n := len(w.Dsh.Open()); n != 2 {
			t.Errorf("%d sessions open with a task at work, want 2", n)
		}
		w.Sleep(time.Hour)
		phase(t, w, k.ID, engine.TaskClaimed)
		p := w.Dsh.Chat(id)
		if open := w.Dsh.Open(); len(open) != 1 || open[0] != p[len(p)-1].Session {
			t.Errorf("open: %v, want the one of the chat", open)
		}
		other := w.NewWhale("阿白", "")
		w.Say(other, "你好")
		w.Must(w.DeleteWhale(ctx, other))
		if n := len(w.Dsh.Open()); n > 1 {
			t.Errorf("%d sessions open after the whale is gone", n)
		}
	})
}

// The end of a command is only told in the session that began it.
func TestASessionIsNotReplacedUnderACommand(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		var end func()
		w.Dsh.Play(id, func(t *enginetest.Turn) { end = t.Job("make all"); t.Say("在编") })
		w.Say(id, "编译")
		w.Must(w.ClearHead(ctx, id))
		w.Say(id, "在吗")
		state(t, w, id, engine.Working)
		end()
		w.Sleep(time.Minute)
		if s := w.State(id); s == engine.Working {
			t.Error("it still shows a command that has ended")
		}
		w.Say(id, "现在呢")
		p := w.Dsh.Chat(id)
		if p[1].Session != p[0].Session || p[2].Session == p[0].Session {
			t.Errorf("sessions %s, %s, %s, want the new one once the command is over", p[0].Session, p[1].Session, p[2].Session)
		}
	})
}
