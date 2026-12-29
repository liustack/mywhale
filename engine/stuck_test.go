package engine_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/liustack/sqlite/queue"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// ails says whether the engine tells of a problem, for a whale or for all.
func ails(w *enginetest.World, p engine.Problem, whaleID int64) bool {
	w.Settle()
	return slices.ContainsFunc(w.Health(), func(i engine.HealthItem) bool { return i.Problem == p && i.WhaleID == whaleID })
}

// ringBehind puts a doorbell into the inbox the way another process would, so
// that nothing in the engine comes to take it.
func ringBehind(w *enginetest.World, whaleID, news int64) {
	w.T.Helper()
	q, err := queue.New(ctx, w.DB, "wake", queue.Table("engine_queue"))
	w.Must(err)
	w.Must(q.Publish(ctx, fmt.Appendf(nil, `{"whale":%d,"kind":"task","ref":7,"news":%d}`, whaleID, news)))
}

// newsFor writes something the whale is to be told.
func newsFor(w *enginetest.World, whaleID int64, text string) int64 {
	w.T.Helper()
	r, err := w.DB.Exec(`INSERT INTO engine_news (whale_id, text, outside) VALUES (?, ?, 0)`, whaleID, text)
	w.Must(err)
	id, err := r.LastInsertId()
	w.Must(err)
	return id
}

func TestADoorbellNobodyTakesIsToldAfterFiveMinutes(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("看过了") })
		ringBehind(w, id, newsFor(w, id, "支线「初稿」做完了"))
		w.Sleep(4 * time.Minute)
		if ails(w, engine.InboxStuck, 0) {
			t.Fatal("told after 4 minutes")
		}
		w.Sleep(2 * time.Minute)
		if !ails(w, engine.InboxStuck, 0) {
			t.Fatalf("not told after 6 minutes: %+v", w.Health())
		}
		if len(w.Logged()) == 0 {
			t.Error("nothing was logged")
		}
		w.Must(w.TryAgain(ctx, engine.InboxStuck))
		w.Sleep(time.Second)
		wokenTimes(t, w, id, 1, "after trying again")
		w.Sleep(time.Minute)
		if ails(w, engine.InboxStuck, 0) {
			t.Error("still told once it was taken")
		}
	})
}

func TestADoorbellTakenAtOnceIsNotTold(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		startFollowed(w, id, "初稿", inAnHour)
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Pause(30 * time.Minute); t.Say("看过了") })
		w.Sleep(2 * time.Hour)
		wokenTimes(t, w, id, 1, "after the task")
		if len(w.Health()) != 0 {
			t.Errorf("health: %+v", w.Health())
		}
	})
}

// waitingRow writes down that the whale owes a turn, without telling it: what
// the inbox would leave behind if it lost track.
func waitingRow(w *enginetest.World, whaleID, news int64) {
	w.T.Helper()
	_, err := w.DB.Exec(`INSERT INTO engine_wake (message, whale_id, kind, ref, news, status, at) VALUES (?, ?, 'task', 7, ?, 'waiting', ?)`,
		1000+news, whaleID, news, w.Clock().UnixMilli())
	w.Must(err)
}

func TestAWakeThatWaitsForNothingIsAFault(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		other := w.NewWhale("阿白", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("看过了") })
		waitingRow(w, id, newsFor(w, id, "支线「初稿」做完了"))
		w.Sleep(9 * time.Minute)
		if ails(w, engine.WakeStuck, id) {
			t.Fatal("a fault after 9 minutes")
		}
		w.Sleep(2 * time.Minute)
		if !ails(w, engine.WakeStuck, id) || ails(w, engine.WakeStuck, other) {
			t.Fatalf("after 11 minutes: %+v", w.Health())
		}
		if got := w.Whale(id).Status.State; got != engine.Blocked {
			t.Errorf("the whale is %s", got)
		}
		if len(w.Logged()) == 0 {
			t.Error("nothing was logged")
		}
		w.Must(w.TryAgain(ctx, engine.WakeStuck))
		w.Sleep(time.Second)
		wokenTimes(t, w, id, 1, "after trying again")
		w.Sleep(time.Minute)
		if ails(w, engine.WakeStuck, id) {
			t.Error("still a fault once it went on")
		}
	})
}

func TestAWakeThatWaitsForTheUserIsNoFault(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		startFollowed(w, id, "初稿", func(t *enginetest.Turn) { t.Pause(time.Minute); t.Done("写好了") })
		// The user's next turn runs long, and the wake waits behind it.
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Pause(40 * time.Minute); t.Say("查完了") })
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("看过了") })
		w.Say(id, "顺便查一下上周的数")
		w.Sleep(30 * time.Minute)
		wokenTimes(t, w, id, 0, "while the user's turn runs")
		doorIs(t, w, id, engine.DoorBusy, "while the user's turn runs")
		if ails(w, engine.WakeStuck, id) {
			t.Error("a fault while it waits for the user's turn")
		}
		w.Sleep(15 * time.Minute)
		wokenTimes(t, w, id, 1, "after the user's turn")
	})
}
