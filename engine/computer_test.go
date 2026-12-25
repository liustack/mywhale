package engine_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

func TestTheComputerIsOffUnlessTheUserSaysSo(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, other := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		on := func(id int64) (engine.ComputerUse, bool) {
			t.Helper()
			u, err := w.Computer(ctx, id)
			w.Must(err)
			starts := w.Dsh.Starts()
			for _, p := range starts[len(starts)-1].Presets {
				if p.Name == fmt.Sprintf("whale-%d", id) {
					return u, p.Computer
				}
			}
			return u, false
		}
		if u, has := on(id); u.On || has || !u.Supported || len(u.Permissions) != 2 {
			t.Errorf("at first: %+v, dsh: %t", u, has)
		}
		w.Dsh.Play(other, func(t *enginetest.Turn) { t.Pause(time.Minute); t.Say("好") })
		w.Say(other, "忙一会")
		w.Must(w.SetComputer(ctx, id, true))
		if u, has := on(id); !u.On || !u.Pending || has {
			t.Errorf("while the other is at work: %+v, dsh: %t", u, has)
		}
		w.Sleep(2 * time.Minute)
		if u, has := on(id); !u.On || u.Pending || !has {
			t.Errorf("then: %+v, dsh: %t", u, has)
		}
		if u, has := on(other); u.On || has {
			t.Errorf("the other whale: %+v, dsh: %t", u, has)
		}
		w.Restart()
		if u, has := on(id); !u.On || !has {
			t.Errorf("after a restart: %+v, dsh: %t", u, has)
		}
		w.Must(w.SetComputer(ctx, id, false))
		w.Sleep(3 * time.Second)
		if u, has := on(id); u.On || has {
			t.Errorf("switched off: %+v, dsh: %t", u, has)
		}
	}, func(c *engine.Config) { c.MacOS = "14.2" })
}

func TestAnOldSystemHasNoComputerControl(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		if u, err := w.Computer(ctx, id); err != nil || u.Supported {
			t.Errorf("%+v, %v", u, err)
		}
		if err := w.SetComputer(ctx, id, true); err != engine.ErrOldSystem {
			t.Errorf("switched on: %v", err)
		}
	}, func(c *engine.Config) { c.MacOS = "13.6" })
}
