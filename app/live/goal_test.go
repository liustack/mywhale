package live_test

import (
	"context"
	"testing"
	"time"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/whale"
)

// 鲸鱼说做成了、卡住了、没守住，界面上是三种卡片：标题照说法，读过外面的内容就注一行，通知说的是标题。
// 卡住的你回一句就收成「接着做了」。
func TestWhatBecomesOfAGoalIsACard(t *testing.T) {
	run(t, func(r *rig) {
		r.NewWhale("小鲸", "")
		id := r.NewWhale("发 1.4", "把 1.4 发出去")
		kind := whale.DutyEvidence
		r.must(r.UpdateWhale(context.Background(), id, engine.WhaleUpdate{DutyKind: &kind}))
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Use("bash", `{"command":"cat 说明.md"}`, "签名")
			t.Ours("goal_stuck", map[string]any{"where": "签名", "need": "另一台电脑上的证书"})
			t.Say("等你")
		}, func(t *enginetest.Turn) {
			t.Ours("goal_reached", map[string]any{"summary": "传好了"})
			t.Say("等你")
		})
		r.send(id, "签名呢")
		r.Sleep(5 * time.Second)
		items := r.sv.Pending.Items()
		if len(items) != 1 || items[0].Request == nil || items[0].Request.Stuck == nil {
			t.Fatalf("等你处理里是 %+v", items)
		}
		q := items[0].Request
		if g := q.Stuck; q.Title != "卡住了：签名" || q.Label() != q.Title || q.Answers() || g.Need != "另一台电脑上的证书" || !g.Outside || g.Goal != "把 1.4 发出去" || q.Raw != "" {
			t.Errorf("卡住的卡片是 %+v，%+v", q, g)
		}
		notes := r.Notifications()
		if title, text := r.live.Banner(notes[len(notes)-1]); title != "发 1.4" || text != q.Title {
			t.Errorf("通知是「%s」「%s」", title, text)
		}
		v := r.watch(id, 100)
		r.Sleep(time.Hour) // 同一类的通知挨得近会攒在一起
		r.send(id, "证书给你了")
		r.Sleep(time.Minute)
		if notes = r.Notifications(); len(notes) != 1 {
			t.Fatalf("通知是 %+v", notes)
		}
		if _, text := r.live.Banner(notes[0]); text != "它说做成了：把 1.4 发出去" {
			t.Errorf("说做成了的通知是「%s」", text)
		}
		var was, reached *approvals.Request
		for _, e := range v.all() {
			switch {
			case e.Request != nil && e.Request.Stuck != nil:
				was = e.Request
			case e.Request != nil && e.Request.Reached != nil:
				reached = e.Request
			}
		}
		if was == nil || was.Verdict != approvals.Lapsed {
			t.Errorf("回了一句，卡住的卡片是 %+v", was)
		}
		if reached == nil || reached.Title != "它说做成了：把 1.4 发出去" || reached.Label() != "等你定：它说做成了：把 1.4 发出去" || reached.Reached.Outside {
			t.Errorf("说做成了的卡片是 %+v", reached)
		}
	})
}
