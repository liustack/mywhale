package engine_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// typing has the user write in the box of a whale, looking at it, a little more
// every 20 seconds for as long as for.
func typing(w *enginetest.World, whaleID int64, from int, d time.Duration) int {
	w.T.Helper()
	w.SetFocus(whaleID)
	for gone := time.Duration(0); gone < d; gone += 20 * time.Second {
		from++
		w.Must(w.SaveDraft(ctx, whaleID, engine.Draft{Text: fmt.Sprintf("我想一想%d", from)}))
		w.Sleep(20 * time.Second)
	}
	return from
}

func wokenTimes(t *testing.T, w *enginetest.World, whaleID int64, want int, when string) {
	t.Helper()
	if got := len(woken(w, whaleID)); got != want {
		t.Errorf("%s: woken %d times, want %d", when, got, want)
	}
}

func TestAWakeWaitsWhileTheUserTypes(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		startFollowed(w, id, "初稿", inAnHour)
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("看过了") })
		w.Sleep(time.Hour - time.Minute)
		typing(w, id, 0, 3*time.Minute)
		wokenTimes(t, w, id, 0, "while typing")
		w.Sleep(5 * time.Second) // 25 seconds since the last change
		wokenTimes(t, w, id, 0, "a pause")
		w.Sleep(6 * time.Second)
		wokenTimes(t, w, id, 1, "after 30 seconds")
	})
}

func TestAWakeWaitsTenMinutesAtMostForTheUserToType(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		startFollowed(w, id, "初稿", inAnHour)
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("看过了") })
		w.Sleep(time.Hour - time.Minute)
		n := typing(w, id, 0, 10*time.Minute)
		wokenTimes(t, w, id, 0, "9 minutes after it rang")
		typing(w, id, n, 2*time.Minute)
		wokenTimes(t, w, id, 1, "11 minutes after it rang")
	})
}

func TestAWakeWaitsAMinuteAfterTheUserSpoke(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		startFollowed(w, id, "初稿", func(t *enginetest.Turn) { t.Pause(30 * time.Second); t.Done("写好了") })
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("看过了") })
		w.Sleep(45 * time.Second)
		wokenTimes(t, w, id, 0, "45 seconds after the user spoke")
		w.Sleep(20 * time.Second)
		wokenTimes(t, w, id, 1, "65 seconds after")
	})
}

func TestAWakeBeginsAsSoonAsTheUserLooksElsewhere(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		other := w.NewWhale("阿白", "")
		startFollowed(w, id, "初稿", inAnHour)
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("看过了") })
		w.Sleep(time.Hour - time.Minute)
		typing(w, id, 0, 2*time.Minute)
		wokenTimes(t, w, id, 0, "while typing")
		w.SetFocus(other)
		w.Settle()
		wokenTimes(t, w, id, 1, "once the user looks at another whale")
	})
}

func TestAHalfWrittenDraftDoesNotHoldAWake(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		startFollowed(w, id, "初稿", inAnHour)
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("看过了") })
		w.Sleep(time.Hour - time.Minute)
		w.SetFocus(id)
		w.Must(w.SaveDraft(ctx, id, engine.Draft{Text: "等下再"}))
		w.Sleep(time.Minute + time.Second)
		wokenTimes(t, w, id, 1, "with a draft left for a minute")
	})
}

func TestWhatTheUserSendsAfterTypingTakesTheNewsAlong(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := startFollowed(w, id, "初稿", inAnHour)
		w.Sleep(time.Hour - time.Minute)
		typing(w, id, 0, 2*time.Minute)
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("好的") })
		w.Say(id, "写得怎么样")
		w.Must(w.SaveDraft(ctx, id, engine.Draft{Text: ""}))
		w.Sleep(time.Minute)
		wokenTimes(t, w, id, 0, "after the user sent it")
		told := w.Dsh.Chat(id)
		contains(t, "the message", told[len(told)-1].Text, "写好了")
		wakesAre(t, w, fmt.Sprintf("task %d joined", k.ID))
	})
}
