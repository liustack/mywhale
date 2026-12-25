package live_test

import (
	"testing"
	"time"

	"github.com/liustack/mywhale/app/routines"
)

func TestWrappingUpAWhale(t *testing.T) {
	run(t, func(r *rig) {
		main, id := r.NewWhale("小鲸", ""), r.NewWhale("东京之行", "")
		r.send(id, "排行程")
		_, err := r.sv.Routines.Create(id, routines.Spec{Title: "机票", Prompt: "看一眼机票", Trigger: routines.Trigger{Cron: "0 9 * * *"}})
		r.must(err)
		r.Settle()
		want := func(what, pod, wrapped string, stopped int) {
			t.Helper()
			r.Settle()
			if a, b, n := names(r.sv.Whales.Whales()), names(r.live.WrappedUp()), r.live.StoppedRoutines(id); a != pod || b != wrapped || n != stopped {
				t.Errorf("%s：左栏是 %q，收工的是 %q，停着 %d 件", what, a, b, n)
			}
		}
		if err := r.live.WrapUp(main); err == nil || err.Error() != "主鲸鱼不能收工" {
			t.Errorf("主鲸鱼收工：%v", err)
		}
		want("一开始", "小鲸 东京之行", "", 0)
		told := 0
		defer r.sv.Whales.Watch(func() { told++ })()
		r.must(r.live.WrapUp(id))
		want("收工", "小鲸", "东京之行", 1)
		if all := r.sv.Routines.Routines(id); len(all) != 1 || !all[0].Paused {
			t.Errorf("例行任务是 %+v", all)
		}
		if n := len(r.sv.Conversations.Entries(id, 0, 50)); n == 0 {
			t.Error("收工以后看不到对话了")
		}
		r.send(id, "再看看酒店")
		want("回来", "小鲸 东京之行", "", 1)
		was := told
		r.must(r.live.SettleRoutines(id, true))
		want("接着", "小鲸 东京之行", "", 0)
		if told == was {
			t.Error("问过了没有通知")
		}
		if all := r.sv.Routines.Routines(id); all[0].Paused {
			t.Error("例行任务没有接着")
		}
		r.Sleep(time.Second)
	})
}
