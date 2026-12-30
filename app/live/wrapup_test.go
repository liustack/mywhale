package live_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/liustack/mywhale/app/routines"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

func TestArchivingAWhale(t *testing.T) {
	run(t, func(r *rig) {
		main, id := r.NewWhale("小鲸", ""), r.NewWhale("东京之行", "")
		r.send(id, "排行程")
		_, err := r.sv.Routines.Create(id, routines.Spec{Title: "机票", Prompt: "看一眼机票", Trigger: routines.Trigger{Cron: "0 9 * * *"}})
		r.must(err)
		r.Settle()
		p := r.sv.Whales
		want := func(what, pod, away string, stopped int) {
			t.Helper()
			r.Settle()
			all := p.Whales()
			at := all[slices.IndexFunc(all, func(k whales.Whale) bool { return k.ID == id })]
			if a, b := names(whales.Here(all)), names(whales.Away(all)); a != pod || b != away || at.Stopped != stopped {
				t.Errorf("%s：左栏是 %q，归档的是 %q，停着 %d 个", what, a, b, at.Stopped)
			}
		}
		if err := p.Archive(main, false); err == nil || err.Error() != "「小鲸」不能归档。" {
			t.Errorf("归档主鲸鱼：%v", err)
		}
		want("一开始", "小鲸 东京之行", "", 0)
		told := 0
		defer p.Watch(func() { told++ })()
		r.must(p.Archive(id, false))
		want("归档", "小鲸", "东京之行", 1)
		if all := r.sv.Routines.Routines(id); len(all) != 1 || !all[0].Paused {
			t.Errorf("自动化是 %+v", all)
		}
		if n := len(r.sv.Conversations.Entries(id, 0, 50)); n == 0 {
			t.Error("归档以后看不到对话了")
		}
		r.send(id, "再看看酒店")
		want("回来", "小鲸 东京之行", "", 1)
		was := told
		r.must(p.Settle(id, true))
		want("接着", "小鲸 东京之行", "", 0)
		if told == was {
			t.Error("问过了没有通知")
		}
		if all := r.sv.Routines.Routines(id); all[0].Paused {
			t.Error("自动化没有接着")
		}
		r.must(p.Archive(id, false))
		r.must(p.Unarchive(id))
		want("放回来", "小鲸 东京之行", "", 1)
		r.Sleep(time.Second)
	})
}

// 手上有事的不收，错误里是什么事、能不能先停掉。先停掉再收，支线就停了。
func TestStoppingAWhaleToArchiveIt(t *testing.T) {
	run(t, func(r *rig) {
		r.NewWhale("小鲸", "")
		id := r.NewWhale("东京之行", "")
		k := r.StartTask(id, "比价", func(t *enginetest.Turn) { t.Say("在比"); t.Hang() })
		r.Settle()
		var held *whales.HeldBack
		if err := r.sv.Whales.Archive(id, false); !errors.As(err, &held) || held.Why != "有支线在做" || !held.Stoppable {
			t.Fatalf("归档在做事的：%v", err)
		}
		r.must(r.sv.Whales.StopAndArchive(id, false))
		r.Settle()
		if all := r.sv.Whales.Whales(); !all[slices.IndexFunc(all, func(k whales.Whale) bool { return k.ID == id })].Archived {
			t.Error("没收起来")
		}
		if got := r.TaskNow(k.ID).Phase; got != engine.TaskStopped {
			t.Errorf("支线是 %s", got)
		}
	})
}
