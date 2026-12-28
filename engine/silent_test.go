package engine_test

import (
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// silent is a turn in which the model ends without a word and does nothing.
func silent(t *enginetest.Turn) { t.Think("嗯") }

// A turn the user waits for that ends without a word is asked for again once.
func TestAWhaleThatSaysNothingIsAskedAgain(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, silent, func(t *enginetest.Turn) { t.Say("在呢") })
		w.Say(id, "在吗")
		w.Sleep(time.Minute)
		lines(t, w, id, "user sent: 在吗", "whale done: 在呢")
		p := w.Dsh.Chat(id)
		if len(p) != 2 || p[1].Text != engine.SilentText {
			t.Errorf("dsh was told %d messages, the last %q, want the question again", len(p), p[len(p)-1].Text)
		}
		if h := w.Health(); len(h) != 0 {
			t.Errorf("health: %+v", h)
		}
	})
}

// Asked again and silent again, it is said in the chat, and the user can try
// again. It is asked once, not over and over.
func TestAWhaleThatSaysNothingTwiceIsToldOf(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, silent, silent, func(t *enginetest.Turn) { t.Say("接着说") })
		w.Say(id, "在吗")
		w.Sleep(time.Minute)
		lines(t, w, id, "user sent: 在吗", "notice failed: model_error: the model ended the turn without a word")
		state(t, w, id, engine.Blocked)
		if h := w.Health(); len(h) != 1 || h[0].Problem != engine.ModelError || h[0].WhaleID != id {
			t.Fatalf("health: %+v", h)
		}
		if n := len(w.Dsh.Chat(id)); n != 2 {
			t.Fatalf("dsh was told %d messages, want the user's and one more ask", n)
		}
		w.Must(w.TryAgain(ctx, engine.ModelError))
		w.Sleep(time.Minute)
		contains(t, "conversation", strings.Join(w.Lines(id), "\n"), "whale done: 接着说")
		if p := w.Dsh.Chat(id); p[len(p)-1].Text != engine.ContinueText {
			t.Errorf("dsh got %q", p[len(p)-1].Text)
		}
	})
}

// A turn that leaves something in the chat says enough, words or not. So does
// one the user does not wait for.
func TestWhatIsNotSilent(t *testing.T) {
	for name, scene := range map[string]enginetest.Scene{
		"a tool":    func(t *enginetest.Turn) { t.Use("bash", `{"command":"ls"}`, "a.md") },
		"a memory":  func(t *enginetest.Turn) { t.Ours("memory_write", args{"content": "用户爱喝茶", "kind": "fact"}) },
		"some text": func(t *enginetest.Turn) { t.Say("好") },
	} {
		t.Run(name, func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				id := w.NewWhale("小蓝", "")
				w.Dsh.Play(id, scene)
				w.Say(id, "看看")
				w.Sleep(time.Minute)
				if n := len(w.Dsh.Chat(id)); n != 1 {
					t.Errorf("dsh was told %d messages, want only the user's", n)
				}
				lacks(t, "conversation", chat(w, id), "notice failed")
				if h := w.Health(); len(h) != 0 {
					t.Errorf("health: %+v", h)
				}
			})
		})
	}
}

// A turn dsh begins by itself, as a command ends, is nobody's question.
func TestASilentTurnNobodyWaitsForIsLeftAlone(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		var end func()
		w.Dsh.Play(id, func(t *enginetest.Turn) { end = t.Job("make all"); t.Say("在编") }, silent)
		w.Say(id, "编译")
		end()
		w.Sleep(time.Minute)
		if n := len(w.Dsh.Chat(id)); n != 1 {
			t.Errorf("dsh was told %d messages, want only the user's", n)
		}
		lacks(t, "conversation", chat(w, id), "notice failed")
	})
}

// A long task that never says a word has no result to show, not even one it
// claims: it was cut short, and can be picked up.
func TestATaskThatNeverSaysAWordIsNotClaimedDone(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := w.StartTask(id, "写稿", silent, silent)
		w.Sleep(time.Minute)
		phase(t, w, k.ID, engine.TaskInterrupted)
		if n := len(w.Dsh.TaskChat(id)); n != 2 {
			t.Errorf("%d messages, want the brief and one reminder", n)
		}
		contains(t, "conversation", chat(w, id), "task outcome interrupted: failed: model_error")
	})
}
