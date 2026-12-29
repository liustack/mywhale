package engine_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// lostWakes gives the cards of what did not get to wake a whale.
func lostWakes(w *enginetest.World) (all []engine.Ask) {
	w.T.Helper()
	w.Settle()
	waiting, err := w.Waiting(ctx)
	w.Must(err)
	for _, a := range waiting {
		if a.Tool == engine.AskWake {
			all = append(all, a)
		}
	}
	return all
}

// noWaiting keeps the inbox from writing a doorbell down as waiting.
const noWaiting = `CREATE TRIGGER no_wake BEFORE INSERT ON engine_wake WHEN NEW.status = 'waiting' BEGIN SELECT RAISE(ABORT, 'the disk is gone'); END`

func TestADoorbellThatKeepsFailingAsksTheUser(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := startFollowed(w, id, "初稿", inAnHour)
		w.Must(execErr(w, noWaiting))
		w.Notifications()
		w.Sleep(time.Hour + 15*time.Minute)
		all := lostWakes(w)
		if len(all) != 1 || all[0].WhaleID != id || all[0].Wake == nil || all[0].Wake.TaskID != k.ID || all[0].Wake.Title != "初稿" {
			t.Fatalf("cards: %+v", all)
		}
		wakesAre(t, w, fmt.Sprintf("task %d lost unread", k.ID))
		if got := told(w); len(got) != 2 || !strings.HasPrefix(got[1], "needs_you: ") {
			t.Errorf("notifications: %q", got)
		}
		w.Logged()
		w.Must(execErr(w, `DROP TRIGGER no_wake`))
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("接着改第二版") })
		w.Must(w.Approve(ctx, all[0].ID))
		w.Sleep(time.Second)
		if got := woken(w, id); len(got) != 1 || !strings.Contains(got[0].Text, "写好了") {
			t.Errorf("woken %+v", got)
		}
		if len(lostWakes(w)) != 0 {
			t.Error("the card is still there")
		}
	})
}

func TestALostWakeCanBeLeft(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		startFollowed(w, id, "初稿", inAnHour)
		w.Must(execErr(w, noWaiting))
		w.Sleep(time.Hour + 15*time.Minute)
		all := lostWakes(w)
		if len(all) != 1 {
			t.Fatalf("cards: %+v", all)
		}
		w.Logged()
		w.Must(w.Deny(ctx, all[0].ID))
		w.Sleep(time.Hour)
		if len(woken(w, id)) != 0 || len(lostWakes(w)) != 0 {
			t.Errorf("woken %d times, cards %+v", len(woken(w, id)), lostWakes(w))
		}
		// The whale hears of it with what the user says next.
		w.Say(id, "怎么样")
		told := w.Dsh.Chat(id)
		contains(t, "the next message", told[len(told)-1].Text, "写好了")
	})
}

func TestAWakeHeldAtTheLimitGoesOnWhenTheLimitIsRaised(t *testing.T) {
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
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("接着改第二版") })
		w.Must(w.SetLimits(ctx, engine.Limits{Day: 1_000_000, Task: 1_000_000, Run: 1_000_000}))
		w.Sleep(time.Second)
		if got := woken(w, id); len(got) != 1 {
			t.Errorf("woken %d times", len(got))
		}
		wakesAre(t, w, fmt.Sprintf("task %d done", k.ID))
	})
}

// What today's limit holds up is counted on its card in Need You, a whale that
// was to go on by itself too, and raising it there lets that go on.
func TestAWakeHeldAtTheLimitIsCountedWithWhatTheLimitHolds(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		startFollowed(w, id, "初稿", func(t *enginetest.Turn) {
			t.Spend(5000, 0, 5000, window)
			t.Pause(time.Hour)
			t.Done("写好了")
		})
		w.Sleep(time.Minute)
		w.Must(w.SetLimits(ctx, engine.Limits{Day: 4000, Task: 1_000_000, Run: 1_000_000}))
		w.Sleep(time.Hour)
		if n, err := w.HeldToday(ctx); err != nil || n != 1 {
			t.Errorf("held %d: %v", n, err)
		}
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("接着改第二版") })
		if n, err := w.WidenToday(ctx, 1_000_000); err != nil || n != 1 {
			t.Errorf("went on %d: %v", n, err)
		}
		w.Sleep(time.Second)
		if got := woken(w, id); len(got) != 1 {
			t.Errorf("woken %d times", len(got))
		}
	})
}
