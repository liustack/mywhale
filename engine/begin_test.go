package engine_test

import (
	"slices"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

func whaleNow(w *enginetest.World, id int64) engine.Whale {
	w.T.Helper()
	all, err := w.Whales(ctx, true)
	w.Must(err)
	i := slices.IndexFunc(all, func(x engine.Whale) bool { return x.ID == id })
	if i < 0 {
		w.T.Fatalf("there is no whale %d", id)
	}
	return all[i]
}

func TestThereIsAMainWhaleFromTheStart(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		first := whaleNow(w, 1)
		if first.Name != "小鲸" || !first.Primary {
			t.Errorf("got %+v", first)
		}
		w.Say(1, "你好")
		lines(t, w, 1, "user sent: 你好", "whale done: ok")
		name := "阿蓝"
		w.Must(w.UpdateWhale(ctx, 1, engine.WhaleUpdate{Name: &name}))
		w.Restart()
		if got := names(w); got != name {
			t.Errorf("after a restart there are %s", got)
		}
	}, func(c *engine.Config) { c.FirstWhale = "小鲸" })
}

// The main whale looks after the user from the start, and what the user makes
// of it stays.
func TestTheMainWhaleLooksAfterTheUser(t *testing.T) {
	const said = "日常的事不漏，没想好放哪的事也有着落"
	enginetest.Run(t, func(w *enginetest.World) {
		if got := whaleNow(w, 1); got.Duty != said || got.DutyByUser || !got.NameByUser {
			t.Errorf("at the start %+v", got)
		}
		w.Say(1, "你好")
		contains(t, "what it knows of itself", w.Dsh.Resident(1), "> "+said, "It has no end")
		// What it is there for says nothing of a job, and would pass for one.
		w.StartTask(1, "整理发票", func(turn *enginetest.Turn) { turn.Done("好了") })
		w.Sleep(10 * time.Second)
		for _, p := range w.Dsh.Prompts() {
			lacks(t, "a prompt", p.Text, "for this goal of the user")
		}
		for _, mine := range []string{"家里的事", ""} {
			w.Must(w.UpdateWhale(ctx, 1, engine.WhaleUpdate{Duty: &mine}))
			w.Restart()
			if got := whaleNow(w, 1); got.Duty != mine || !got.DutyByUser {
				t.Errorf("the user made it %q, after a restart it is %+v", mine, got)
			}
		}
	}, func(c *engine.Config) { c.FirstWhale, c.FirstGoal = "小鲸", said })
}
