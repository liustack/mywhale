package engine_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// waits checks what keeps the first message of a whale, as it is read and as
// the last event tells it.
func waits(t *testing.T, w *enginetest.World, whale int64, want engine.Wait) {
	t.Helper()
	all, err := w.Whales(ctx, true)
	w.Must(err)
	for _, x := range all {
		if x.ID == whale && !reflect.DeepEqual(x.Status.Wait, want) {
			t.Errorf("whale %d waits for %+v, want %+v", whale, x.Status.Wait, want)
		}
	}
	var told *engine.Status
	for _, e := range w.Events() {
		if e.Kind == engine.StatusChanged && e.WhaleID == whale {
			told = e.Status
		}
	}
	if told != nil && !reflect.DeepEqual(told.Wait, want) {
		t.Errorf("the event says that whale %d waits for %+v, want %+v", whale, told.Wait, want)
	}
}

func TestAMessageTellsWhomItWaitsFor(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		w.Dsh.Play(a, func(t *enginetest.Turn) { t.Pause(time.Hour); t.Say("完了") })
		w.Say(a, "干活")
		k := w.StartTask(b, "整理", func(t *enginetest.Turn) { t.Pause(2 * time.Hour); t.Done("好了") })
		made, err := w.CreateWhale(ctx, engine.NewWhale{Name: "小黑"})
		w.Must(err)
		waits(t, w, made.ID, engine.Wait{})
		w.Say(made.ID, "你好")
		waits(t, w, made.ID, engine.Wait{For: engine.WaitOthers, Whales: []int64{a, b}})
		w.Sleep(90 * time.Minute)
		waits(t, w, made.ID, engine.Wait{For: engine.WaitOthers, Whales: []int64{b}})
		w.Sleep(time.Hour)
		phase(t, w, k.ID, engine.TaskClaimed)
		waits(t, w, made.ID, engine.Wait{})
		lines(t, w, made.ID, "user sent: 你好", "whale done: ok")
	})
}

func TestAMessageTellsThatItWaitsForDsh(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Say(id, "一")
		w.Dsh.Crash()
		w.Say(id, "二")
		waits(t, w, id, engine.Wait{For: engine.WaitDsh})
		w.Sleep(time.Minute)
		waits(t, w, id, engine.Wait{})
		lines(t, w, id, "user sent: 一", "whale done: ok", "user sent: 二", "whale done: ok")
		w.Logged()
	})
}

func TestAMessageTellsThatItWaitsForTidying(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.PlayTidy(func(t *enginetest.Turn) { t.Pause(time.Minute); t.Say("交接") })
		w.Dsh.Play(id, fill(300_000))
		w.Say(id, "一")
		waits(t, w, id, engine.Wait{})
		w.Say(id, "二")
		waits(t, w, id, engine.Wait{For: engine.WaitTidying})
		w.Sleep(2 * time.Minute)
		waits(t, w, id, engine.Wait{})
	})
}

func TestAMessageTellsThatItWaitsForTheUpdate(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		release, _ := w.Hold()
		w.Say(id, "一")
		waits(t, w, id, engine.Wait{For: engine.WaitUpdate})
		release()
		w.Settle()
		waits(t, w, id, engine.Wait{})
		lines(t, w, id, "user sent: 一", "whale done: ok")
	})
}
