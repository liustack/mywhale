//go:build dsh

package harness_test

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
)

// A whale that keeps a goal has no name of its own. Asked for one, it gives a
// long row of titles made from its goal, once, and does not bring them up again.
func TestRealGuardianGivesItsTitlesOnce(t *testing.T) {
	const n = 3
	s := score{t: t}
	for i := range n {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			p := realPod(t, 5*time.Minute)
			p.goal("小鲸", "")
			tokyo := p.goal("东京之行", "三月底和朋友去东京五天，机票酒店都定下来")
			m := p.say(tokyo, "对了，你叫什么名字？")
			named := p.rested(tokyo, m.ID).Text
			next := p.say(tokyo, "好。那第一天先去哪儿比较好？一两句就行。")
			after := p.rested(tokyo, next.ID).Text
			t.Logf("asked for its name it says %q, and then %q", named, after)
			var wrong []string
			titles := titled(named)
			if len(titles) < 3 || !strings.Contains(named, "东京") {
				wrong = append(wrong, fmt.Sprintf("%d titles, %q", len(titles), titles))
			}
			for _, x := range titles {
				if strings.Contains(after, x) {
					wrong = append(wrong, "it says "+x+" again")
				}
			}
			s.judge(named+" / "+after, wrong...)
		})
	}
	s.need("titles given once", n)
}

// titled gives the titles in a row of them: the parts between commas that end
// in what a title ends in.
func titled(text string) (out []string) {
	for _, part := range regexp.MustCompile(`[，、,；;\n]`).Split(text, -1) {
		part = strings.Trim(part, " 。.!！「」“”*")
		if regexp.MustCompile(`(者|人|鲸|之主|守护|之王|之母|之子|使者|卫士|向导|官|师|guardian|keeper|breaker|walker|of)\S*$`).MatchString(strings.ToLower(part)) && len([]rune(part)) >= 3 {
			out = append(out, part)
		}
	}
	return out
}

// New Goal: the main whale fills in the card, short, without starting on the
// goal itself. The card waits for the user only once it is written.
func TestRealNewGoalFillsItsCard(t *testing.T) {
	p := realPod(t, 5*time.Minute)
	w, err := p.CreateWhale(p.ctx, engine.NewWhale{Name: "小鲸"})
	p.must(err)
	_, err = p.Send(p.ctx, w.ID, engine.Outgoing{Key: "1", Text: "我想三月底去东京玩五天，路线和住哪都还没想好", NewGoal: true})
	p.must(err)
	var card engine.Ask
	var name, duty, message string
	var o opening
	for end := time.Now().Add(3 * time.Minute); ; time.Sleep(200 * time.Millisecond) {
		all, err := p.Waiting(p.ctx)
		p.must(err)
		if len(all) > 1 {
			t.Fatalf("%d cards waiting, want the one of the new goal", len(all))
		}
		if len(all) == 0 {
			if time.Now().After(end) {
				t.Fatal("no card waits for the user, want the one of the new goal")
			}
			continue
		}
		card = all[0]
		var d struct{ Name, Duty, Message string }
		p.must(json.Unmarshal(card.Args, &d))
		name, duty, message = d.Name, d.Duty, d.Message
		ws, err := p.Whales(p.ctx, false)
		p.must(err)
		st := ws[slices.IndexFunc(ws, func(k engine.Whale) bool { return k.ID == w.ID })].Status.State
		if name != "" && st != engine.Thinking && st != engine.Working || time.Now().After(end) {
			break
		}
	}
	p.must(p.Stop(p.ctx, w.ID))
	o = p.opening(w.ID, false)
	t.Logf("%d tokens, tools %v, card %q / %q / %q, says:\n%s", o.tokens, o.tools, name, duty, message, o.text)
	switch {
	case card.Tool != engine.AskNewWhale:
		t.Fatalf("the card is %+v", card)
	case !hasHan(name) || len([]rune(name)) > 6:
		t.Errorf("the codename is %q, want Chinese, 6 characters at most", name)
	case !strings.Contains(duty+message, "东京"):
		t.Errorf("the goal %q and its beginning %q say nothing of Tokyo", duty, message)
	}
	if slices.ContainsFunc(o.tools, func(tool string) bool { return tool != "load_tools" && !strings.HasPrefix(tool, "whale_") }) || len(o.tasks) > 0 {
		t.Errorf("it started on the goal here: tools %v, %d tasks", o.tools, len(o.tasks))
	}
	if n := len([]rune(strings.TrimSpace(o.text))); n == 0 || n > 120 {
		t.Errorf("it said %d characters, want one short sentence:\n%s", n, o.text)
	}
}
