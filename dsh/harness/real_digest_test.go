//go:build dsh

package harness_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/engine"
)

// stuckCard puts a card under the main whale's chat: a whale of a goal says
// where it is stuck. How such a card comes about is up to the model and tested
// elsewhere. Here it is how the main whale finds the card the user means.
func (p *pod) stuckCard(whaleID int64, duty, what, need string) {
	p.t.Helper()
	detail, err := json.Marshal(engine.Stuck{Goal: duty, What: what, Need: need})
	p.must(err)
	_, err = approval.NewStore(p.d, time.Now).Open(p.ctx, approval.New{WhaleID: whaleID, Kind: approval.KindApproval, Tool: engine.AskStuck, Summary: what, Detail: detail, Standing: true})
	p.must(err)
}

// When the user tells the main whale "change this one" of a card under its chat,
// it knows which card that is from the index alone, and forwards it to the whale
// of that card.
func TestRealMainWhaleFindsTheCard(t *testing.T) {
	for _, c := range []struct {
		name  string
		cards int // how many goals have a card
		say   string
	}{
		{"among three", 3, "签证那张改一下：在职证明我下周一才能拿到，先把别的材料备齐"},
		{"the only one", 1, "这个改一下：在职证明我下周一才能拿到，先把别的材料备齐"},
	} {
		t.Run(c.name, func(t *testing.T) {
			const n = 3
			s := score{t: t}
			for i := range n {
				t.Run(fmt.Sprint(i), func(t *testing.T) {
					p := realPod(t, 6*time.Minute)
					main := p.goal("小鲸", "")
					ship := p.goal("1.4 发版", "把 1.4 发出去")
					tokyo := p.goal("东京之行", "三月底和朋友去东京五天，机票酒店都定下来")
					books := p.goal("每月对账", "每个月 5 号前把信用卡账单和记账本对上")
					p.stuckCard(tokyo, "三月底和朋友去东京五天，机票酒店都定下来", "办签证差一份在职证明", "公司开的在职证明")
					if c.cards == 3 {
						p.stuckCard(ship, "把 1.4 发出去", "签名证书在另一台电脑上", "那台电脑上的证书")
						p.stuckCard(books, "每个月 5 号前把信用卡账单和记账本对上", "网银要 U 盾", "公司抽屉里的 U 盾")
					}
					cards, err := p.Digest(p.ctx)
					p.must(err)
					if len(cards) != c.cards {
						t.Fatalf("cards: %+v", cards)
					}
					m := p.say(main, c.say)
					last := p.rested(main, m.ID)
					var wrong []string
					switch h := p.forwarded(main, m.ID); {
					case h == nil:
						wrong = append(wrong, "it forwarded nothing")
					case h.To.ID != tokyo:
						wrong = append(wrong, "it forwarded to "+h.To.Name)
					case !strings.Contains(h.Text, "在职证明"):
						wrong = append(wrong, "it did not pass on what to change: "+h.Text)
					}
					s.judge(last.Text, wrong...)
				})
			}
			s.need("forwarded to the card's whale", n)
		})
	}
}
