package engine_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

func settings(t *testing.T, w *enginetest.World) engine.Settings {
	t.Helper()
	s, err := w.Settings(ctx)
	w.Must(err)
	return s
}

func TestLimitsHaveDefaultsAndOutliveARestart(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		if got, want := settings(t, w).Limits, (engine.Limits{Day: 20_000_000, Task: 5_000_000, Run: 2_000_000}); got != want {
			t.Errorf("limits to begin with are %+v, want %+v", got, want)
		}
		want := engine.Limits{Day: 1000, Task: 500, Run: 300}
		w.Must(w.SetLimits(ctx, want))
		w.Restart()
		if got := settings(t, w).Limits; got != want {
			t.Errorf("limits after a restart are %+v, want %+v", got, want)
		}
	})
}

// The user sets one for the day. The others stay what they begin with, also
// when a later version begins with others.
func TestALimitThatIsNotSetStaysTheDefault(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.Must(w.SetLimits(ctx, engine.Limits{Day: 1000, Task: 500, Run: 300}))
		w.Must(w.SetLimits(ctx, engine.Limits{Day: 7000}))
		if got, want := settings(t, w).Limits, (engine.Limits{Day: 7000, Task: 5_000_000, Run: 2_000_000}); got != want {
			t.Errorf("limits are %+v, want %+v", got, want)
		}
	})
}

func TestThereIsNoRunningWithoutALimit(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		for _, l := range []engine.Limits{{Task: 1, Run: 1}, {Day: -1}, {Day: 1, Task: -1}, {Day: 1, Run: -1}} {
			if err := w.SetLimits(ctx, l); !errors.Is(err, engine.ErrLimits) {
				t.Errorf("SetLimits(%+v): %v", l, err)
			}
		}
	})
}

func TestTheDayLimitSaysWhereTheTokensWent(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Must(w.SetLimits(ctx, engine.Limits{Day: 150, Task: 100, Run: 100}))
		w.Say(id, "一")
		w.Dsh.Begin(id, func(t *enginetest.Turn) {
			t.Say("命令跑完了")
			t.Spend(90, 10, 100, window)
			t.Pause(time.Second)
			t.Spend(60, 0, 1000, window)
			t.Pause(time.Second)
			t.Use("bash", `{"command":"ls"}`, "")
		})
		w.Sleep(time.Minute)
		lacks(t, "conversation", strings.Join(w.Lines(id), "\n"), "bash")
		ms, err := w.Messages(ctx, id, 0, 1)
		w.Must(err)
		n := ms[0].Notice
		if n == nil || n.Kind != engine.NoticeOverLimit || n.Over == nil {
			t.Fatalf("the last line is %s", enginetest.Line(ms[0]))
		}
		if o := n.Over; o.Limit != engine.LimitDay || o.Cap != 150 || o.Used != 160 || len(o.On) != 1 || o.On[0].Name != "小蓝" || o.On[0].WhaleID != id || o.On[0].Tokens != 160 {
			t.Errorf("it says %+v", *o)
		}
		today, err := w.SpentToday(ctx)
		w.Must(err)
		if today.Used != 160 || today.Cap != 150 || len(today.On) != 1 {
			t.Errorf("spent today: %+v", today)
		}
	})
}

// What the application does once by itself is not done again after a restart: the
// user may have undone it since.
func TestTheFirstTimeIsOnlyOnce(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		first := func(what string) bool {
			t.Helper()
			yes, err := w.FirstTime(ctx, what)
			w.Must(err)
			return yes
		}
		if !first("a") || first("a") {
			t.Error("the first time is not the first one only")
		}
		w.Restart()
		if first("a") || !first("b") {
			t.Error("after a restart it is not known what was done")
		}
	})
}
