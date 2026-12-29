package live_test

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// 你不在时出的事照种类数，头一件就是对话里的那一条，等你定的和「需要你的」里的是同一件。只说一次。
func TestWhatWasMissedIsToldOnce(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v := r.watch(id, 100)
		r.StartTask(id, "整理", func(t *enginetest.Turn) { t.Pause(time.Minute); t.Done("好了") })
		r.StartTask(id, "清理", func(t *enginetest.Turn) {
			t.Pause(time.Minute)
			t.Do("bash", `{"command":"rm -rf old"}`, reason+"清一下")
			t.Done("好了")
		})
		seen := func() (got []whales.Missed) {
			r.sv.Whales.Seen(id, func(m whales.Missed) { got = append(got, m) })
			r.Settle()
			return got
		}
		if got := seen(); len(got) != 0 {
			t.Errorf("刚说完话就说错过了 %+v", got)
		}
		r.Sleep(time.Hour)
		got := seen()
		if len(got) != 1 || got[0].Threads.Count != 1 || got[0].Runs.Count+got[0].Failed.Count != 0 {
			t.Fatalf("错过的是 %+v", got)
		}
		i := slices.IndexFunc(v.all(), func(e chat.Entry) bool { return e.ID == got[0].Threads.First })
		if i < 0 || v.all()[i].Notice != chat.NoticeInfo || v.all()[i].Text != "「整理」它说做完了：好了" {
			t.Errorf("头一件不是对话里的那一条：%+v", v.all())
		}
		if items := r.sv.Pending.Items(); len(items) != 1 || !slices.Equal(got[0].Waiting, []int64{items[0].ID}) {
			t.Errorf("等你定的是 %v，「需要你的」里是 %+v", got[0].Waiting, items)
		}
		if got := seen(); len(got) != 0 {
			t.Errorf("又说了一次：%+v", got)
		}
	})
}

// 窗口比引擎先起来，那时看的先攒着，起来以后照样说错过了什么。
func TestWhatWasMissedIsToldOnceTheEngineIsUp(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		r.StartTask(id, "整理", func(t *enginetest.Turn) { t.Pause(time.Minute); t.Done("好了") })
		r.Sleep(time.Hour)
		r.live.Close()
		r.must(r.Engine.Close())
		var tools http.Handler
		r.Dsh = enginetest.NewHarness(r.T, enginetest.NewDisk(), func() http.Handler { return tools })
		eng, err := engine.New(engine.Config{DB: r.DB, Harness: r.Dsh, Dir: r.Dir, Log: func(error) {}, Secrets: r.Keys,
			Serve: func(http.Handler) (string, func() error, error) {
				return "http://tools.test/mcp", func() error { return nil }, nil
			}})
		r.must(err)
		r.Engine = eng
		r.attach()
		var got []whales.Missed
		r.sv.Whales.Seen(id, func(m whales.Missed) { got = append(got, m) })
		r.sv.Whales.Seen(id, nil)
		if len(got) != 0 {
			t.Errorf("引擎没起就说了 %+v", got)
		}
		r.must(r.live.Start(context.Background()))
		if len(got) != 1 || got[0].Threads.Count != 1 {
			t.Errorf("起来以后说的是 %+v", got)
		}
	})
}

// 真的窗口：退到后面一阵子，回来时那一行在你离开的地方，点了去那一件。切走再回来就没了。
func TestWindowSaysWhatWasMissed(t *testing.T) {
	window(t, func(d *desk) {
		id := d.main()
		d.StartTask(id, "整理", func(t *enginetest.Turn) { t.Pause(time.Minute); t.Done("好了") })
		d.pass(time.Second)
		d.ui.SetWindowActive(false)
		d.pass(time.Hour)
		d.hides("你不在时")
		d.ui.SetWindowActive(true)
		d.pass(time.Second)
		d.shows("你不在时")
		d.press("1 条支线有结果了")
		d.shows("「整理」它说做完了：好了")
		d.reopen(d.Restart)
		d.hides("你不在时")

		// 应用关着时出的事，打开就看得到。
		_, err := d.CreateRoutine(context.Background(), id, engine.RoutineSpec{Title: "喝水", Remind: "喝水", Trigger: engine.RoutineTrigger{Cron: "0 9 * * *"}})
		d.must(err)
		d.saved = d.win.Now()
		d.ui.Close()
		d.Sleep(24 * time.Hour)
		d.again(d.Restart)
		d.open()
		d.shows("自动化跑了 1 次")
	})
}
