package engine_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

func problems(w *enginetest.World) []engine.Problem {
	var out []engine.Problem
	for _, h := range w.Health() {
		out = append(out, h.Problem)
	}
	return out
}

func TestOneSickWhaleKeepsItsSession(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, other := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		w.Say(id, "你好")
		session := w.Dsh.Chat(id)[0].Session
		w.Dsh.Sicken(id, "bash is missing", false)
		w.Say(id, "干活")
		contains(t, "conversation", chat(w, id), "user sent: 干活", "notice failed: whale_broken")
		if h := w.Health(); len(h) != 1 || h[0].Problem != engine.WhaleBroken || h[0].WhaleID != id || h[0].Detail != "bash is missing" {
			t.Errorf("health: %+v", h)
		}
		w.Say(id, "在吗")
		contains(t, "conversation", chat(w, id), "user failed: 在吗")
		state(t, w, id, engine.Blocked)
		w.Say(other, "你呢")
		lines(t, w, other, "user sent: 你呢", "whale done: ok")

		w.Dsh.Heal(id)
		w.Must(w.TryAgain(ctx, engine.WhaleBroken))
		w.Sleep(time.Minute)
		p := w.Dsh.Chat(id)
		if last := p[len(p)-1]; last.Text != engine.ContinueText || last.Session != session {
			t.Errorf("after it was dealt with dsh got %+v, want it to go on in %s", last, session)
		}
		if len(w.Health()) != 0 {
			t.Errorf("health: %+v", w.Health())
		}
		w.Logged()
	})
}

func TestAWhaleSickFromTheStart(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Say(id, "你好")
		session := w.Dsh.Chat(id)[0].Session
		before := w.Lines(id)
		w.Dsh.Sicken(id, "no tools", true)
		w.Dsh.Crash()
		w.Sleep(time.Hour)
		if got := problems(w); !slices.Equal(got, []engine.Problem{engine.WhaleBroken}) {
			t.Errorf("health: %v", got)
		}
		lines(t, w, id, before...) // nobody asked for anything
		if n := len(w.Logged()); n > 5 {
			t.Errorf("tried %d times in an hour", n)
		}
		for range 5 {
			w.Say(id, "在吗")
		}
		w.Dsh.Heal(id)
		w.Must(w.TryAgain(ctx, engine.WhaleBroken))
		w.Sleep(time.Minute)
		w.Say(id, "在吗")
		p := w.Dsh.Chat(id)
		if p[len(p)-1].Session != session {
			t.Error("the session was given up")
		}
		w.Logged()
	})
}

func TestATaskOfASickWhaleCanGoOnLater(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := w.StartTask(id, "整理", func(t *enginetest.Turn) { t.Pause(time.Minute); t.Fail(engine.WhaleBroken, "bash is missing") })
		w.Sleep(2 * time.Minute)
		k = phase(t, w, k.ID, engine.TaskInterrupted)
		if !k.Resumes {
			t.Error("its session is given up")
		}
		contains(t, "conversation", chat(w, id), "task outcome interrupted: failed: whale_broken")
		w.Logged()
	})
}

func TestASessionThatDoesNotOpenIsNotLostAtOnce(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Say(id, "你好")
		session := w.Dsh.Chat(id)[0].Session
		hiccup := errors.New("timeout")
		w.Dsh.Do(func(f *enginetest.Faults) { f.Resume = []error{hiccup} })
		w.Dsh.Crash()
		w.Sleep(time.Minute)
		w.Say(id, "在吗")
		p := w.Dsh.Chat(id)
		if p[len(p)-1].Session != session {
			t.Error("the session was given up for one error")
		}
		w.Dsh.Do(func(f *enginetest.Faults) { f.Resume = []error{hiccup, hiccup, hiccup, hiccup} })
		w.Dsh.Crash()
		w.Sleep(time.Minute)
		for range 3 {
			w.Say(id, "在吗")
			w.Sleep(time.Second)
		}
		p = w.Dsh.Chat(id)
		if last := p[len(p)-1]; last.Session == session || !strings.Contains(last.Text, "在吗") {
			t.Errorf("after errors in a row it goes on with %+v, want a new session", last)
		}
		w.Logged()
	})
}

func TestTroubleAtTheOtherEndDoesNotCostTheSession(t *testing.T) {
	for _, p := range []engine.Problem{engine.RateLimited, engine.ServerError} {
		t.Run(string(p), func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				id := w.NewWhale("小蓝", "")
				fails := func(t *enginetest.Turn) { t.Fail(p, "later") }
				w.Dsh.Play(id, fails, fails, fails, fails)
				for range 5 {
					w.Say(id, "在吗")
				}
				sessions := map[string]bool{}
				for _, m := range w.Dsh.Chat(id) {
					sessions[m.Session] = true
				}
				if len(sessions) != 1 {
					t.Errorf("used %d sessions, want one: a new one does not help", len(sessions))
				}
			})
		})
	}
}

func TestAnAnswerCutOffAtTheLengthLimit(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		long := func(t *enginetest.Turn) { t.Say("第一章"); t.Settle("第一章"); t.Fail(engine.TooLong, "") }
		w.Dsh.Play(id, long, long, long, long)
		for range 4 {
			w.Say(id, "写长点")
		}
		contains(t, "conversation", chat(w, id), "whale done: 第一章\nnotice failed: too_long")
		if len(w.Health()) != 0 {
			t.Errorf("health: %+v, there is nothing to solve", w.Health())
		}
		state(t, w, id, engine.Done)
		if p := w.Dsh.Chat(id); p[0].Session != p[3].Session {
			t.Error("the session was given up")
		}
	})
}

func TestAfterAnUploadOnlyTheApplicationHelps(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Upload()
		w.Sleep(time.Hour)
		for range 2 {
			if got := problems(w); !slices.Equal(got, []engine.Problem{engine.LogUploaded}) {
				t.Errorf("health: %v", got)
			}
			w.Must(w.TryAgain(ctx, engine.LogUploaded))
			w.Sleep(time.Minute)
		}
		w.Restart()
		w.Say(id, "在吗")
		contains(t, "conversation", chat(w, id), "whale done: ok")
		w.Logged()
	})
}
