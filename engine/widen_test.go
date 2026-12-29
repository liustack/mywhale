package engine_test

import (
	"errors"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/routine"
)

// The user raising the limit of the day is what lets go on all that it
// stopped: the long tasks it broke off, and the routine it kept from running,
// which runs once to make up. What stopped at a limit of its own stays as it
// is, for the user to raise that one.
func TestWideningTheDayLetsWhatItStoppedGoOn(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Must(w.SetLimits(ctx, engine.Limits{Day: 1000, Task: 50, Run: 1000}))
		own := w.StartTask(id, "自己的上限", func(t *enginetest.Turn) { t.Spend(60, 0, 100, window); t.Pause(time.Second); t.Done("x") })
		w.Sleep(time.Minute)
		phase(t, w, own.ID, engine.TaskInterrupted)

		w.Must(w.SetLimits(ctx, engine.Limits{Day: 100, Task: 1000, Run: 1000}))
		late := w.StartTask(id, "后到上限", func(t *enginetest.Turn) { t.Pause(30 * time.Second); t.Spend(10, 0, 100, window); t.Done("x") })
		first := w.StartTask(id, "先到上限", func(t *enginetest.Turn) { t.Spend(50, 0, 100, window); t.Pause(time.Second); t.Done("x") })
		w.Sleep(time.Minute)
		for _, k := range []engine.Task{first, late} {
			phase(t, w, k.ID, engine.TaskInterrupted)
		}
		r := makeRoutine(w, id, daily("早报"))
		w.Sleep(10 * time.Hour)
		if all := runs(w, r.ID); len(all) != 1 || all[0].Status != routine.StatusOverCap || all[0].TaskID != 0 {
			t.Fatalf("runs: %+v", all)
		}

		if n, err := w.HeldToday(ctx); err != nil || n != 3 {
			t.Errorf("the day holds up %d, %v, want 3", n, err)
		}
		if _, err := w.WidenToday(ctx, 100); !errors.Is(err, engine.ErrLimits) {
			t.Errorf("widened to what it is: %v", err)
		}
		for range 3 {
			w.Dsh.PlayTask(id, func(t *enginetest.Turn) { t.Done("好了") })
		}
		n, err := w.WidenToday(ctx, 10_000)
		w.Must(err)
		w.Sleep(time.Minute)
		if n != 3 {
			t.Errorf("%d went on, want 3", n)
		}
		if n, err := w.HeldToday(ctx); err != nil || n != 0 {
			t.Errorf("after, the day holds up %d, %v", n, err)
		}
		for _, k := range []engine.Task{first, late} {
			phase(t, w, k.ID, engine.TaskClaimed)
		}
		phase(t, w, own.ID, engine.TaskInterrupted)
		if all := runs(w, r.ID); len(all) != 2 || all[0].TaskID == 0 || all[0].Status != routine.StatusDone {
			t.Errorf("runs after: %+v", all)
		}
		s, err := w.Settings(ctx)
		w.Must(err)
		if s.Limits != (engine.Limits{Day: 10_000, Task: 1000, Run: 1000}) {
			t.Errorf("the limits are %+v", s.Limits)
		}
	})
}

// A turn of the chat that nobody watched, cut off in the middle by the limit of
// the day, waits for it as the rest does: raising the limit lets the whale go
// on with it, by itself, told that it was cut off. Without that it does not go
// on.
func TestWideningTheDayLetsACutOffTurnOfTheChatGoOn(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Must(w.SetLimits(ctx, engine.Limits{Day: 1000, Task: 1_000_000, Run: 1_000_000}))
		startFollowed(w, id, "初稿", func(t *enginetest.Turn) { t.Pause(time.Minute); t.Done("写好了") })
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Say("先改第一段")
			t.Spend(2000, 0, 1000, window)
			t.Pause(time.Second)
			t.Use("bash", `{"command":"ls"}`, "")
		})
		w.Sleep(10 * time.Minute)
		if got := woken(w, id); len(got) != 1 {
			t.Fatalf("woken %d times", len(got))
		}
		contains(t, "the chat", chat(w, id), "notice over_limit")
		if n, err := w.HeldToday(ctx); err != nil || n != 1 {
			t.Errorf("the day holds up %d, %v, want 1", n, err)
		}
		if s := w.Whale(id).Status; s.Door != engine.DoorDay {
			t.Errorf("it waits for %q, want the day", s.Door)
		}
		w.Sleep(2 * time.Hour)
		if got := woken(w, id); len(got) != 1 {
			t.Fatalf("went on by itself %d times before the limit was raised", len(got)-1)
		}
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("第一段改完了") })
		n, err := w.WidenToday(ctx, 10_000)
		w.Must(err)
		w.Sleep(time.Minute)
		if n != 1 {
			t.Errorf("%d went on, want 1", n)
		}
		got := woken(w, id)
		if len(got) != 2 {
			t.Fatalf("woken %d times after the limit was raised", len(got))
		}
		contains(t, "what it is told", got[1].Text, "cut off", "limit of the day")
		if n, err := w.HeldToday(ctx); err != nil || n != 0 {
			t.Errorf("after, the day holds up %d, %v", n, err)
		}
	})
}
