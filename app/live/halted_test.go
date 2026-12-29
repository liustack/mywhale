package live_test

import (
	"testing"

	"github.com/liustack/mywhale/app/pending"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/engine/enginetest"
)

func waitingOn(r *rig, whale int64) int {
	for _, k := range r.sv.Whales.Whales() {
		if k.ID == whale {
			return k.Waiting
		}
	}
	r.T.Fatalf("没有鲸鱼 %d", whale)
	return 0
}

// 应用关掉时被切断的支线，重开以后和审批一样在「需要你的」里，左栏那头鲸鱼的数也算它。
// 在那里接着做，走的是和支线那一页同一个 Board，它就从这两处退出去。
func TestACutOffThreadIsInNeedYou(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		k := r.StartTask(id, "整理", func(t *enginetest.Turn) { t.Say("在干"); t.Hang() })
		r.again(r.Restart)
		r.Settle()
		items := r.sv.Pending.Items()
		if len(items) != 1 || items[0].Task == nil || items[0].Task.ID != k.ID || items[0].Task.Phase != tasks.Interrupted ||
			items[0].Key() != (pending.Key{Task: k.ID}) || items[0].Entry != k.CardID || items[0].Whale != id {
			t.Fatalf("「需要你的」里是 %+v", items)
		}
		if items[0].Task.Summary == "" {
			t.Error("没说为什么中断")
		}
		if n := waitingOn(r, id); n != 1 {
			t.Errorf("左栏数的是 %d 件", n)
		}
		r.Dsh.PlayTask(id, func(t *enginetest.Turn) { t.Done("好了") })
		r.must(r.sv.Tasks.Continue(k.ID, 0))
		r.Settle()
		if items := r.sv.Pending.Items(); len(items) != 0 {
			t.Errorf("接着做以后还在：%+v", items)
		}
		if n := waitingOn(r, id); n != 0 {
			t.Errorf("左栏还数着 %d 件", n)
		}
	})
}

// firstAsk 是「需要你的」里头一件要你批准或回答的。停在半路的支线也在那里，不算。
func firstAsk(r *rig) pending.Item {
	r.T.Helper()
	for _, it := range r.sv.Pending.Items() {
		if it.Task == nil {
			return it
		}
	}
	r.T.Fatalf("没有要你批准或回答的：%+v", r.sv.Pending.Items())
	return pending.Item{}
}
