package engine_test

import (
	"testing"
	"time"

	"github.com/liustack/mywhale/engine/enginetest"
)

func TestTheComputerStaysAwakeForWork(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		awake := func(when string, want bool) {
			t.Helper()
			w.Settle()
			if got := w.Awake(); got != want {
				t.Errorf("%s: awake %v, want %v", when, got, want)
			}
		}
		awake("at rest", false)
		k := w.StartTask(id, "整理", func(t *enginetest.Turn) { t.Do("bash", rm, ""); t.Pause(time.Hour); t.Done("好") })
		awake("while the user is asked", false)
		w.Must(w.Approve(ctx, w.Waits().ID))
		awake("at work", true)
		w.Must(w.StopTask(ctx, k.ID))
		awake("stopped", false)
		makeRoutine(w, id, daily("早报")) // it is shortly after midnight
		awake("nine hours before", false)
		w.Sleep(8*time.Hour + time.Minute)
		awake("an hour before", true)
		w.Sleep(2 * time.Hour)
		awake("after it", false)
		w.StartTask(id, "再来", long)
		awake("at work", true)
		w.Must(w.Close())
		if w.Awake() {
			t.Error("it is kept awake after the engine closed")
		}
		w.Reopen()
	})
}
