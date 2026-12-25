package engine_test

import (
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

func busy(t *enginetest.Turn) {
	t.Say("先看看")
	t.Use("bash", `{"command":"ls"}`, "a.txt")
	t.Say("再")
	t.Call("bash", `{"command":"sleep 100"}`)
	t.Hang()
}

func stopping(w *enginetest.World, id int64) (seen []bool) {
	for _, e := range w.Events() {
		if e.Kind == engine.StatusChanged && e.WhaleID == id && (len(seen) == 0 || seen[len(seen)-1] != e.Status.Stopping) {
			seen = append(seen, e.Status.Stopping)
		}
	}
	return seen
}

func TestStopEndsTheTurnAndSaysWhatWasDone(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, busy)
		w.Say(id, "干活")
		w.Events()
		w.Must(w.Stop(ctx, id))
		lines(t, w, id, "user sent: 干活", "whale done: 先看看", "tool done: bash ls = a.txt", "whale done: 再",
			"tool stopped: bash sleep 100 = Error: tool call aborted", "notice stopped (did bash: ls)")
		if got := stopping(w, id); len(got) != 2 || !got[0] || got[1] {
			t.Errorf("stopping went %v, want on and then off", got)
		}
		state(t, w, id, engine.Idle)
		if n := len(w.Dsh.Chat(id)); n != 1 {
			t.Errorf("dsh got %d messages, want nothing new after the stop", n)
		}
	})
}

// Loading tools is no step the user has to know of.
func TestLoadingToolsIsNothingDone(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Use("read", `{"file_path":"/a.txt"}`, "一")
			call := t.Call("mcp__mywhale-kit__load_tools", `{"tools":["routine_create"]}`)
			t.Pause(time.Minute)
			t.Return(call, "Loaded")
			t.Hang()
		})
		w.Say(id, "每天早上看一眼")
		state(t, w, id, engine.Thinking)
		w.Sleep(2 * time.Minute)
		w.Must(w.Stop(ctx, id))
		ls := w.Lines(id)
		if got, want := ls[len(ls)-1], "notice stopped (did read: /a.txt)"; got != want {
			t.Errorf("the chat says %q, want %q", got, want)
		}
	})
}

// A step that was refused did nothing, so it is not among what was done.
func TestWhatFailedWasNotDone(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		play := func(t *enginetest.Turn) {
			t.Use("read", `{"file_path":"/a.txt"}`, "一")
			t.Fault(t.Call("write", `{"file_path":"/b.txt","content":"二"}`), "Error: [sandbox: file access denied under workspace-write mode]")
			t.Hang()
		}
		w.Dsh.Play(id, play)
		w.Say(id, "写")
		w.Must(w.Stop(ctx, id))
		ls := w.Lines(id)
		if got, want := ls[len(ls)-1], "notice stopped (did read: /a.txt)"; got != want {
			t.Errorf("the chat says %q, want %q", got, want)
		}

		k := w.StartTask(id, "写", play)
		w.Must(w.StopTask(ctx, k.ID))
		ls = w.Lines(id)
		if got, want := ls[len(ls)-1], "task outcome stopped: stopped (did read: /a.txt)"; got != want {
			t.Errorf("the chat says %q, want %q", got, want)
		}
	})
}

func TestStopKeepsWhatWasBeingWritten(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("说到", "一半"); t.Hang() })
		w.Say(id, "讲个故事")
		w.Must(w.Stop(ctx, id))
		lines(t, w, id, "user sent: 讲个故事", "whale stopped: 说到一半", "notice stopped")
	})
}

func TestStoppedIsOnlySaidOnceTheSignalsAgree(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Do(func(f *enginetest.Faults) { f.StopLags = time.Second })
		w.Dsh.Play(id, busy)
		w.Say(id, "干活")
		w.Events()
		w.Must(w.Stop(ctx, id))
		if got := stopping(w, id); len(got) != 1 || !got[0] {
			t.Errorf("stopping went %v, want it to hold while the turn is not over", got)
		}
		lacks(t, "conversation", strings.Join(w.Lines(id), "\n"), "notice stopped")
		w.Sleep(time.Second)
		contains(t, "conversation", strings.Join(w.Lines(id), "\n"), "notice stopped")
	})
}

func TestWhatCannotBeStoppedIsNamed(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Do(func(f *enginetest.Faults) { f.StopLeaves = []string{"npm run dev"} })
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Job("npm run dev"); t.Hang() })
		w.Say(id, "起服务")
		w.Must(w.Stop(ctx, id))
		got := strings.Join(w.Lines(id), "\n")
		contains(t, "conversation", got, "notice not_stopped (left npm run dev)")
		lacks(t, "conversation", got, "notice stopped")
		state(t, w, id, engine.Working)
	})
}

func TestStopThatDoesNotComeBack(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Do(func(f *enginetest.Faults) { f.StopHangs = true })
		w.Dsh.Play(id, busy)
		w.Say(id, "干活")
		w.Must(w.Stop(ctx, id))
		w.Sleep(time.Minute)
		got := strings.Join(w.Lines(id), "\n")
		contains(t, "conversation", got, "notice not_stopped")
		lacks(t, "conversation", got, "notice stopped")
		// It can be tried again.
		w.Dsh.Do(func(f *enginetest.Faults) { f.StopHangs = false })
		w.Must(w.Stop(ctx, id))
		contains(t, "conversation", strings.Join(w.Lines(id), "\n"), "notice stopped")
	})
}

func TestStopEndsCommandsLeftRunning(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Job("npm run dev"); t.Say("起好了") })
		w.Say(id, "起服务")
		state(t, w, id, engine.Working)
		w.Must(w.Stop(ctx, id))
		contains(t, "conversation", strings.Join(w.Lines(id), "\n"), "notice stopped")
		if s := w.State(id); s == engine.Working {
			t.Error("still working after the stop")
		}
	})
}

func TestAfterAStopOnlyTheUserSetsItGoingAgain(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, busy)
		w.Say(id, "干活")
		w.Must(w.Stop(ctx, id))
		before := w.Lines(id)
		used := false
		w.Dsh.Begin(id, func(t *enginetest.Turn) {
			t.Pause(time.Second)
			t.Use("bash", `{"command":"rm x"}`, "")
			used = true
		})
		w.Sleep(time.Minute)
		if used {
			t.Error("a tool was used after the stop without a word from the user")
		}
		lines(t, w, id, before...)

		w.Say(id, "接着")
		contains(t, "conversation", strings.Join(w.Lines(id), "\n"), "whale done: ok")
	})
}

func TestStopWhileTheMessageIsOnItsWay(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Say(id, "你好")
		w.Dsh.Do(func(f *enginetest.Faults) { f.SendHangs = true })
		w.Say(id, "等等")
		w.Must(w.Stop(ctx, id))
		contains(t, "conversation", strings.Join(w.Lines(id), "\n"), "user failed: 等等", "notice stopped")
		if stops, _ := w.Dsh.Counts(); stops != 1 {
			t.Errorf("dsh was asked to stop %d times, want 1: it may have taken the message", stops)
		}
	})
}

func TestStopWithNothingGoingOn(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Say(id, "你好")
		w.Must(w.Stop(ctx, id))
		lines(t, w, id, "user sent: 你好", "whale done: ok")
	})
}

func TestStopTakesBackWhatIsNotSentYet(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Do(func(f *enginetest.Faults) { f.SendHangs = true })
		w.Say(id, "一")
		w.Say(id, "二")
		w.Dsh.Do(func(f *enginetest.Faults) { f.SendHangs = false })
		w.Must(w.Stop(ctx, id))
		w.Sleep(time.Minute)
		lines(t, w, id, "user failed: 一", "user failed: 二", "notice stopped")
		if p := w.Dsh.Chat(id); len(p) != 0 {
			t.Errorf("dsh got %d messages after the stop", len(p))
		}
	})
}

func TestATurnThatOutlivesTheStopIsNotCalledStopped(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Do(func(f *enginetest.Faults) { f.StopLags = time.Minute })
		w.Dsh.Play(id, busy)
		w.Say(id, "干活")
		w.Must(w.Stop(ctx, id))
		w.Sleep(10 * time.Second)
		lacks(t, "conversation", strings.Join(w.Lines(id), "\n"), "notice stopped")
		ms, err := w.Messages(ctx, id, 0, 1)
		w.Must(err)
		// Of the two commands only the first one is done.
		if n := ms[0].Notice; n == nil || n.Kind != engine.NoticeNotStopped || len(n.Did) != 1 || n.Did[0] != "bash: ls" {
			t.Errorf("the last line is %+v", n)
		}
		w.Sleep(time.Minute) // now it ends
		if s := w.State(id); s == engine.Working {
			t.Error("still working after its end")
		}
	})
}

func TestAStopNobodyAnswersIsNotCalledStopped(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Do(func(f *enginetest.Faults) { f.SendHangs, f.StopHangs = true, true })
		w.Say(id, "一")
		w.Must(w.Stop(ctx, id))
		w.Sleep(time.Minute)
		got := strings.Join(w.Lines(id), "\n")
		contains(t, "conversation", got, "notice not_stopped")
		lacks(t, "conversation", got, "notice stopped")
	})
}
