package live_test

import (
	"testing"

	"github.com/liustack/mywhale/app/pending"
	"github.com/liustack/mywhale/engine/enginetest"
)

// 小鲸对话底下的卡片从引擎那一处来：要你定的认得出是「需要你的」里的哪一件，
// 在那里定了这里就收走，有结果了的支线看过了也收走。
func TestTheCardsComeFromTheEngine(t *testing.T) {
	run(t, func(r *rig) {
		r.NewWhale("小鲸", "")
		id := r.NewWhale("东京之行", "三月底去东京五天")
		k := r.StartTask(id, "订酒店", func(t *enginetest.Turn) { t.Done("订好了") })
		r.Dsh.Play(id, func(t *enginetest.Turn) { t.Do("bash", `{"command":"rm -r build"}`, "清掉旧的产物") })
		r.send(id, "清理一下")
		r.Settle()
		cards := r.sv.Digest.Cards()
		if len(cards) != 1 || cards[0].Whale != id || cards[0].Name != "东京之行" || len(cards[0].Waits) != 1 || len(cards[0].Done) != 1 {
			t.Fatalf("卡片是 %+v", cards)
		}
		ask := firstAsk(r)
		if w := cards[0].Waits[0]; w.Key != ask.Key() || w.Title != "清掉旧的产物" {
			t.Errorf("要你定的那件是 %+v，「需要你的」里是 %+v", w, ask.Key())
		}
		if d := cards[0].Done[0]; d.Key != (pending.Key{}) || d.Task != k.ID || d.Title != "订酒店" || d.Entry == 0 {
			t.Errorf("有结果了的是 %+v", d)
		}
		r.must(r.sv.Desk.Approve(ask.ID))
		r.Settle()
		if cards := r.sv.Digest.Cards(); len(cards) != 1 || len(cards[0].Waits) != 0 {
			t.Errorf("批准以后：%+v", cards)
		}
		r.sv.Whales.Seen(id, nil)
		r.Settle()
		if cards := r.sv.Digest.Cards(); len(cards) != 0 {
			t.Errorf("看过以后：%+v", cards)
		}
	})
}
