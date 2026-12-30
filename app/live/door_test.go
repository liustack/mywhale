package live_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// 有结果等它自己接着做，被今天的上限挡住了，列表里那头鲸鱼底下写着在等什么。你说了话就不写了。
func TestAWhaleHeldByTheDaySaysSo(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小蓝", "")
		r.Dsh.PlayTask(id, func(t *enginetest.Turn) {
			t.Spend(5000, 0, 5000, 1_000_000)
			t.Pause(time.Hour)
			t.Done("写好了")
		})
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Ours("task_start", map[string]any{"title": "初稿", "brief": "把初稿写完", "wake_me": true})
			t.Say("放后台了，做完我接着")
		})
		r.Say(id, "写初稿，做完你接着")
		r.Sleep(time.Minute)
		r.must(r.SetLimits(context.Background(), engine.Limits{Day: 4000, Task: 1_000_000, Run: 1_000_000}))
		r.Sleep(time.Hour)
		at := func() whales.Whale {
			all := r.sv.Whales.Whales()
			return all[slices.IndexFunc(all, func(k whales.Whale) bool { return k.ID == id })]
		}
		if k := at(); k.Door != "今天的上限到了，先不自己接着做。" {
			t.Errorf("底下写着 %q", k.Door)
		}
		r.Say(id, "怎么样")
		if k := at(); k.Door != "" {
			t.Errorf("说了话以后还写着 %q", k.Door)
		}
	})
}

// 回头看那一次没出声，记录里写为什么，后来又写的话也在。
func TestAQuietFollowUpShowsOnItsRun(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小蓝", "")
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Ours("follow_up", map[string]any{"title": "客户回信", "at": "2000-01-03 09:00", "what": "看客户回信了没有"})
			t.Say("好，周一我再看")
		})
		r.Say(id, "客户还没回，过两天你再看看")
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Ours("stay_quiet", map[string]any{"reason": "nothing_to_add"})
			t.Say("客户还没回，没什么要说的。")
		})
		r.Sleep(3 * 24 * time.Hour)
		all := r.sv.Routines.Routines(id)
		if len(all) != 1 {
			t.Fatalf("自动化 %+v", all)
		}
		runs, err := r.sv.Routines.Runs(all[0].ID)
		r.must(err)
		if len(runs) != 1 || runs[0].Line != "鲸鱼又看了一眼，没出声：没什么要补的" || runs[0].Said != "客户还没回，没什么要说的。" {
			t.Errorf("记录 %+v", runs)
		}
	})
}
