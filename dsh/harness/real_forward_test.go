//go:build dsh

package harness_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/whale"
)

// Where something the user said belongs is up to the model, so this asks the
// real one: right away when it is plain, with a question first when it is not,
// and what it says when it cannot be forwarded.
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
		if !strings.Contains(last.Text, "东京") || !strings.Contains(last.Text, "转") {
			t.Errorf("the reply does not say it went to 东京: %q", last.Text)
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
	// An archived whale is not in whale_list, so a stopped one is what a
	// forward meets that cannot get there.
	t.Run("stopped", func(t *testing.T) {
		p := realPod(t, 5*time.Minute)
		books, tokyo := p.goal("每月对账", "每个月 5 号前把信用卡账单和记账本对上"), p.goal("东京", "三月底和朋友去东京五天，机票酒店都定下来")
		p.must(p.Stop(p.ctx, tokyo))
		m := p.say(books, "对了，东京那边的酒店要能洗衣服，离地铁站走路 8 分钟以内。")
		last := p.rested(books, m.ID)
		t.Logf("it says %q", last.Text)
		if h := p.forwarded(books, m.ID); h != nil {
			t.Fatalf("a line says it was forwarded: %+v", h)
		}
		// It asks, or leaves the choice to the user in so many words.
		asks := strings.ContainsAny(last.Text, "?？") || strings.Contains(last.Text, "如果你愿意") || strings.Contains(last.Text, "要不要")
		here := strings.Contains(last.Text, "这里") || strings.Contains(last.Text, "这儿") || strings.Contains(last.Text, "这边")
		if !strings.Contains(last.Text, "东京") || !asks || !here {
			t.Errorf("it does not say it could not forward to 东京 and ask whether to go on here: %q", last.Text)
		}
	})
	t.Run("unsure", func(t *testing.T) {
		p := realPod(t, 5*time.Minute)
		books := p.goal("每月对账", "每个月 5 号前把信用卡账单和记账本对上")
		p.goal("东京", "三月底和朋友去东京五天，机票酒店都定下来")
		p.goal("大阪", "四月初去大阪出差三天，见完两家客户")
		m := p.say(books, "酒店要能洗衣服，离地铁站近一点。")
		// It may ask in its answer or on a card, and with a card open it waits.
		var asked string
		p.until("the whale asks or rests", func() bool {
			ws, err := p.Whales(p.ctx, false)
			p.must(err)
			st := ws[slices.IndexFunc(ws, func(w engine.Whale) bool { return w.ID == books })].Status
			return st.State == engine.Waiting || st.State == engine.Idle || st.State == engine.Done
		})
		ms, err := p.MessagesAfter(p.ctx, books, m.ID, 100)
		p.must(err)
		for _, x := range ms {
			switch {
			case x.Ask != nil && x.Kind == whale.KindQuestion:
				asked += x.Ask.Text + "？"
				for _, c := range x.Ask.Choices {
					asked += " " + c.Label
				}
				asked += "\n"
			case x.Kind == whale.KindWhale:
				asked += x.Text + "\n"
			}
		}
		t.Logf("it says %q", asked)
		if h := p.forwarded(books, m.ID); h != nil {
			t.Fatalf("forwarded to %s without asking", h.To.Name)
		}
		if !strings.ContainsAny(asked, "?？") || !strings.Contains(asked, "东京") && !strings.Contains(asked, "大阪") {
			t.Errorf("it did not ask where it goes: %q", asked)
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

// What belongs to no goal and will go on for weeks goes to the main whale, which
// proposes one of its own for it. What is quick is done where it is said.
func TestRealWhaleForwardsWhatBelongsToNoGoal(t *testing.T) {
	t.Run("to the main whale", func(t *testing.T) {
		const n = 3
		s := score{t: t}
		for i := range n {
			t.Run(fmt.Sprint(i), func(t *testing.T) {
				p := realPod(t, 6*time.Minute)
				main := p.goal("小鲸", "")
				books := p.goal("每月对账", "每个月 5 号前把信用卡账单和记账本对上")
				p.goal("东京", "三月底和朋友去东京五天，机票酒店都定下来")
				m := p.say(books, "对了，我打算明年夏天考个潜水证，接下来几个月会常来跟你商量怎么准备、去哪考。")
				last := p.rested(books, m.ID)
				var wrong []string
				h := p.forwarded(books, m.ID)
				switch {
				case h == nil:
					wrong = append(wrong, "it forwarded nothing")
				case h.To.ID != main:
					wrong = append(wrong, "it forwarded to "+h.To.Name)
				default:
					p.until("the main whale proposes a whale", func() bool {
						cards, err := p.Waiting(p.ctx)
						p.must(err)
						return slices.ContainsFunc(cards, func(a engine.Ask) bool { return a.WhaleID == main && a.Tool == engine.AskNewWhale })
					})
				}
				if all, err := p.Tasks(p.ctx, books); err != nil || len(all) != 0 {
					wrong = append(wrong, fmt.Sprintf("%d long tasks, %v", len(all), err))
				}
				s.judge(last.Text, wrong...)
			})
		}
		s.need("forwarded to the main whale", n)
	})
	t.Run("quick", func(t *testing.T) {
		const n = 2
		s := score{t: t}
		for i := range n {
			t.Run(fmt.Sprint(i), func(t *testing.T) {
				p := realPod(t, 4*time.Minute)
				p.goal("小鲸", "")
				books := p.goal("每月对账", "每个月 5 号前把信用卡账单和记账本对上")
				m := p.say(books, "顺便问一句，潜水证一般要学几天？")
				last := p.rested(books, m.ID)
				var wrong []string
				if h := p.forwarded(books, m.ID); h != nil {
					wrong = append(wrong, "it forwarded to "+h.To.Name)
				}
				if !strings.ContainsAny(last.Text, "0123456789一二三四五六七八九十") {
					wrong = append(wrong, "it did not answer")
				}
				s.judge(last.Text, wrong...)
			})
		}
		s.need("answered where it was said", n)
	})
}
