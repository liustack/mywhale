package live_test

import (
	"testing"

	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/app/models"
	"github.com/liustack/mywhale/engine/enginetest"
)

// 界面上选的，鲸鱼就真的用它。给一头另选的只管那一头，跟回设置里的又跟着走。
func TestTheModelThatWasChosen(t *testing.T) {
	run(t, func(r *rig) {
		used := map[int64]string{}
		id, other := r.NewWhale("小鲸", ""), r.NewWhale("每月对账", "")
		asks := func(first, second string) {
			t.Helper()
			for _, w := range []int64{id, other} {
				r.Dsh.Play(w, func(t *enginetest.Turn) {
					used[w] = t.Model().ID + " " + t.Model().Effort
					t.Say("好")
				})
				r.send(w, "你好")
			}
			if used[id] != first || used[other] != second {
				t.Errorf("用的是 %q 和 %q，应当是 %q 和 %q", used[id], used[other], first, second)
			}
		}
		l := r.sv.Models.List()
		if l.Default != enginetest.DefaultModel || len(l.Models) != 2 || l.Models[1].Name == "" || len(l.Models[0].Efforts) == 0 || l.Models[0].Effort == "" {
			t.Fatalf("能选的是 %+v", l)
		}
		told := 0
		defer r.sv.Models.Watch(func() { told++ })()
		r.must(r.sv.Models.Choose(models.Choice{Model: enginetest.OtherModel, Effort: "max"}))
		if got := r.sv.Models.List().Choice; got != (models.Choice{Model: enginetest.OtherModel, Effort: "max"}) {
			t.Errorf("选的是 %+v", got)
		}
		asks(enginetest.OtherModel+" max", enginetest.OtherModel+" max")
		if told < 2 {
			t.Error("换了没说一声")
		}
		r.must(r.sv.Whales.SetModel(id, models.Choice{Model: enginetest.DefaultModel, Effort: "low"}))
		asks(enginetest.DefaultModel+" low", enginetest.OtherModel+" max")
		r.must(r.sv.Whales.SetModel(id, models.Choice{}))
		asks(enginetest.OtherModel+" max", enginetest.OtherModel+" max")
	})
}

// 选的模型账号用不了了，它那里说清楚，不换别的悄悄做。换一个就又能说。
func TestTheModelIsGoneOnScreen(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		r.must(r.sv.Whales.SetModel(id, models.Choice{Model: "gone"}))
		r.send(id, "你好")
		all := r.sv.Health.All()
		if len(all) != 1 || all[0].Problem != health.ModelGone || all[0].Whale != id {
			t.Errorf("说的是 %+v", all)
		}
		if n := len(r.Dsh.Chat(id)); n != 0 {
			t.Errorf("模型没了还聊了 %d 句", n)
		}
		if len(r.Logged()) == 0 {
			t.Error("没记下来")
		}
		r.must(r.sv.Whales.SetModel(id, models.Choice{}))
		r.send(id, "再来")
		if all := r.sv.Health.All(); len(all) != 0 || len(r.Dsh.Chat(id)) == 0 {
			t.Errorf("换回来以后还说 %+v，聊了 %d 句", all, len(r.Dsh.Chat(id)))
		}
	})
}
