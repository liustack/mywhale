package live_test

import (
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/routines"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// 连着三次没做成，「需要你的」里一张卡，照着能启用。启用以后补一次。
func TestAStoppedRoutineIsACard(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		made, err := r.sv.Routines.Create(id, routines.Spec{Title: "比价", Prompt: "比价", Trigger: routines.Trigger{Cron: "*/5 * * * *"}})
		r.must(err)
		bad := func(t *enginetest.Turn) {
			t.Ours("task_finish", map[string]any{"task_id": t.Task(), "summary": "网站要登录", "failed": true})
		}
		r.Dsh.PlayTask(id, bad, bad, bad)
		v := r.watch(id, 100)
		r.Sleep(16 * time.Minute)
		items := r.sv.Pending.Items()
		if len(items) != 1 || items[0].Request == nil || items[0].Request.Stopped == nil {
			t.Fatalf("「需要你的」里是 %+v", items)
		}
		q := items[0].Request
		if s := q.Stopped; q.Title != "「比价」已停用" || q.Label() != q.Title || q.Raw != "" || s.Routine != made.ID || s.Name != "比价" || s.Times != 3 || !strings.Contains(s.Why, "网站要登录") {
			t.Errorf("卡片是 %+v，%+v", q, s)
		}
		notes := r.Notifications()
		if title, text := r.live.Banner(notes[len(notes)-1]); notes[len(notes)-1].Kind != engine.NotifyNeedsYou || title != "小鲸" || text != q.Title {
			t.Errorf("通知是「%s」「%s」", title, text)
		}
		r.must(r.sv.Desk.Approve(q.ID))
		ran, err := r.sv.Routines.Runs(made.ID)
		if err != nil || len(ran) != 4 || ran[0].Cause != routines.Resumed || len(r.sv.Pending.Items()) != 0 {
			t.Errorf("启用以后做过 %+v，%v", ran, err)
		}
		done := false
		for _, e := range v.all() {
			done = done || e.Request != nil && e.Request.Stopped != nil && e.Request.Verdict == approvals.Approved
		}
		if !done {
			t.Errorf("对话里的卡片没有收成一行：%+v", v.all())
		}
		v.same(r, id)
	})
}
