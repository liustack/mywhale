package engine_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// doorIs checks why what came in for a whale has not begun a turn yet.
func doorIs(t *testing.T, w *enginetest.World, whaleID int64, want engine.Door, when string) {
	t.Helper()
	w.Settle()
	if got := w.Whale(whaleID).Status.Door; got != want {
		t.Errorf("%s: the door says %q, want %q", when, got, want)
	}
}

func TestAWakeSaysItWaitsForTheUserToStopTyping(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		startFollowed(w, id, "初稿", inAnHour)
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("看过了") })
		doorIs(t, w, id, "", "while the task works")
		w.Sleep(time.Hour - time.Minute)
		typing(w, id, 0, 2*time.Minute)
		doorIs(t, w, id, engine.DoorTyping, "while typing")
		w.Sleep(31 * time.Second)
		wokenTimes(t, w, id, 1, "after the user stopped")
		doorIs(t, w, id, "", "once it went on")
	})
}

func TestAWakeSaysItWaitsAMinuteAfterTheUserSpoke(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		startFollowed(w, id, "初稿", func(t *enginetest.Turn) { t.Pause(30 * time.Second); t.Done("写好了") })
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("看过了") })
		w.Sleep(45 * time.Second)
		doorIs(t, w, id, engine.DoorSpoke, "45 seconds after the user spoke")
		w.Sleep(20 * time.Second)
		doorIs(t, w, id, "", "65 seconds after")
	})
}

func TestAWakeHeldByTheDaySaysSoUntilTheUserSpeaks(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := startFollowed(w, id, "初稿", func(t *enginetest.Turn) {
			t.Spend(5000, 0, 5000, window)
			t.Pause(time.Hour)
			t.Done("写好了")
		})
		w.Sleep(time.Minute)
		w.Must(w.SetLimits(ctx, engine.Limits{Day: 4000, Task: 1_000_000, Run: 1_000_000}))
		w.Sleep(time.Hour)
		wakesAre(t, w, fmt.Sprintf("task %d held unread", k.ID))
		doorIs(t, w, id, engine.DoorDay, "at the limit of the day")
		w.Restart()
		doorIs(t, w, id, engine.DoorDay, "after a restart")
		w.Say(id, "怎么样")
		doorIs(t, w, id, "", "once the user spoke")
	})
}

func TestAWakeHeldByTheDayGoesOnWhenTheLimitIsRaised(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		startFollowed(w, id, "初稿", func(t *enginetest.Turn) {
			t.Spend(5000, 0, 5000, window)
			t.Pause(time.Hour)
			t.Done("写好了")
		})
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("看过了") })
		w.Sleep(time.Minute)
		w.Must(w.SetLimits(ctx, engine.Limits{Day: 4000, Task: 1_000_000, Run: 1_000_000}))
		w.Sleep(time.Hour)
		doorIs(t, w, id, engine.DoorDay, "at the limit of the day")
		w.Must(w.SetLimits(ctx, engine.Limits{Day: 1_000_000, Task: 1_000_000, Run: 1_000_000}))
		w.Sleep(time.Second)
		wokenTimes(t, w, id, 1, "once the limit was raised")
		doorIs(t, w, id, "", "once it went on")
	})
}

func TestAWakeHeldAfterTenTurnsSaysSo(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := startFollowed(w, id, "初稿", inAnHour)
		again := func(t *enginetest.Turn) {
			t.Ours("task_continue", args{"id": k.ID, "brief": "再改一版"})
			t.Say("再改一版")
		}
		for range engine.MaxWakes {
			w.Dsh.Play(id, again)
			w.Dsh.PlayTask(id, inAnHour)
		}
		w.Sleep(15 * time.Hour)
		wokenTimes(t, w, id, engine.MaxWakes, "after a night")
		doorIs(t, w, id, engine.DoorTurns, "after ten turns")
	})
}

func TestAStoppedWhaleSaysItHoldsWhatCameIn(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		startFollowed(w, id, "初稿", inAnHour)
		w.Must(w.Stop(ctx, id))
		w.Sleep(2 * time.Hour)
		wokenTimes(t, w, id, 0, "after it was stopped")
		doorIs(t, w, id, engine.DoorStopped, "after it was stopped")
	})
}
