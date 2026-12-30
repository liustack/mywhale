package live_test

import (
	"slices"
	"testing"
	"time"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/engine/enginetest"
)

// 你要它改代号、改目标，对话里各有一行，点一下就地改。
func TestAWhaleSaysThatItChangedItsGoal(t *testing.T) {
	run(t, func(r *rig) {
		r.NewWhale("小鲸", "")
		id := r.NewWhale("东京之行", "三月底去东京五天")
		take := func(a map[string]any) enginetest.Scene {
			return func(t *enginetest.Turn) { t.Ours("whale_take_on", a) }
		}
		r.Dsh.Play(id, take(map[string]any{"codename": "去玩", "quote": "叫去玩"}), take(map[string]any{"duty": "去大阪", "quote": "改去大阪"}))
		r.send(id, "叫去玩")
		r.send(id, "改去大阪")
		var got []string
		for _, e := range r.sv.Conversations.Entries(id, 0, 50) {
			if e.Kind == chat.Notice {
				if e.Matter == nil {
					t.Errorf("%s 那一行就地改不了", e.Text)
				}
				got = append(got, e.Text+"/"+e.Detail)
			}
		}
		if want := []string{"代号改成「去玩」/", "目标：去大阪/"}; !slices.Equal(got, want) {
			t.Errorf("对话里写着 %q", got)
		}
		if w := r.sv.Whales.Whales()[1]; w.Name != "去玩" || w.Duty != "去大阪" {
			t.Errorf("列表里是 %+v", w)
		}
	})
}

// 按「新目标」说的一句，卡片当场就在对话里，空着，还没轮到你，「需要你的」里没有它。鲸鱼写上以后，
// 「需要你的」和对话里的都是写上的样子，你再改，两处都跟着改。
func TestTheCardOfANewGoalFillsIn(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Pause(time.Second)
			t.Ours("whale_propose", map[string]any{"codename": "东京", "duty": "去东京", "message": "去东京"})
		})
		r.must(r.sv.Conversations.Send(id, chat.Draft{Text: "我想去东京", NewGoal: true}))
		goal := func() (approvals.Goal, approvals.Goal) {
			items := r.sv.Pending.Items()
			var said *approvals.Request
			for _, e := range r.sv.Conversations.Entries(id, 0, 20) {
				if e.Request != nil {
					said = e.Request
				}
			}
			if len(items) != 1 || items[0].Request.Goal == nil || said == nil || said.Goal == nil {
				t.Fatalf("「需要你的」里是 %+v，对话里是 %+v", items, said)
			}
			return *items[0].Request.Goal, *said.Goal
		}
		var first *approvals.Request
		for _, e := range r.sv.Conversations.Entries(id, 0, 20) {
			if e.Request != nil {
				first = e.Request
			}
		}
		if items := r.sv.Pending.Items(); first == nil || first.Goal == nil || !first.Goal.Blank || first.Verdict != approvals.Pending || len(items) != 0 {
			t.Errorf("一开始对话里的卡片是 %+v，「需要你的」里是 %+v", first, items)
		}
		r.Sleep(5 * time.Second)
		if tray, chat := goal(); tray != chat || tray.Codename != "东京" || tray.Goal != "去东京" || tray.Blank {
			t.Errorf("写上以后卡片是 %+v 和 %+v", tray, chat)
		}
		r.must(r.sv.Desk.AmendProposal(r.sv.Pending.Items()[0].ID, "东京之行", "三月底去东京"))
		r.Sleep(time.Second)
		if tray, chat := goal(); tray != chat || tray.Codename != "东京之行" || tray.Goal != "三月底去东京" {
			t.Errorf("你改了以后卡片是 %+v 和 %+v", tray, chat)
		}
	})
}
