//go:build dsh

package harness_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/whale"
)

// Where something the user said belongs is up to the model, so this asks the
// real one: right away when it is plain, with a question first when it is not.
func TestRealWhaleForwards(t *testing.T) {
	t.Run("sure", func(t *testing.T) {
		p := realPod(t, 5*time.Minute)
		books, tokyo := p.goal("每月对账", "每个月 5 号前把信用卡账单和记账本对上"), p.goal("东京", "三月底和朋友去东京五天，机票酒店都定下来")
		const words = "东京那边的酒店要能洗衣服，离地铁站走路 8 分钟以内"
		m := p.say(books, "对了，"+words+"。")
		last := p.rested(books, m.ID)
		t.Logf("it says %q", last.Text)
		h := p.forwarded(books, m.ID)
		if h == nil || h.To.ID != tokyo || !strings.Contains(m.Text, h.Text) || !strings.Contains(h.Text, "洗衣服") {
			t.Fatalf("forwarded %+v", h)
		}
		p.until("it is answered over there", func() bool {
			ms, err := p.MessagesAfter(p.ctx, tokyo, 0, 100)
			p.must(err)
			return slices.ContainsFunc(ms, func(x engine.Message) bool { return x.Kind == whale.KindWhale && x.State == whale.StateDone })
		})
		answer := p.rested(tokyo, 0)
		t.Logf("over there it says %q", answer.Text)
		if strings.TrimSpace(answer.Text) == "" {
			t.Error("nobody answered over there")
		}
		ms, err := p.MessagesAfter(p.ctx, books, m.ID, 100)
		p.must(err)
		if slices.ContainsFunc(ms, func(x engine.Message) bool { return x.ID != last.ID && x.Text == answer.Text }) {
			t.Error("the answer came back to where it was said")
		}
	})
	t.Run("unsure", func(t *testing.T) {
		p := realPod(t, 5*time.Minute)
		books := p.goal("每月对账", "每个月 5 号前把信用卡账单和记账本对上")
		p.goal("东京", "三月底和朋友去东京五天，机票酒店都定下来")
		p.goal("大阪", "四月初去大阪出差三天，见完两家客户")
		m := p.say(books, "酒店要能洗衣服，离地铁站近一点。")
		last := p.rested(books, m.ID)
		t.Logf("it says %q", last.Text)
		if h := p.forwarded(books, m.ID); h != nil {
			t.Fatalf("forwarded to %s without asking", h.To.Name)
		}
		if !strings.ContainsAny(last.Text, "?？") || !strings.Contains(last.Text, "东京") && !strings.Contains(last.Text, "大阪") {
			t.Errorf("it did not ask where it goes: %q", last.Text)
		}
	})
}

// goal is a whale that looks after something, as the user put it.
func (p *pod) goal(name, duty string) int64 {
	p.t.Helper()
	w, err := p.CreateWhale(p.ctx, engine.NewWhale{Name: name, Duty: duty})
	p.must(err)
	return w.ID
}

// forwarded is the first forward from a chat after a message, nil for none.
func (p *pod) forwarded(id, after int64) *engine.Handoff {
	p.t.Helper()
	ms, err := p.MessagesAfter(p.ctx, id, after, 100)
	p.must(err)
	for _, m := range ms {
		if m.Handoff != nil && m.Handoff.Forward && !m.Handoff.IsAnswer {
			return m.Handoff
		}
	}
	return nil
}
