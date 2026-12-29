//go:build dsh

package harness_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"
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
		if regexp.MustCompile(`(者|之主|守护|之王|之母|之子|使者|卫士|向导|官|师|guardian|keeper|breaker|walker|of)\S*$`).MatchString(strings.ToLower(part)) && len([]rune(part)) >= 3 {
			out = append(out, part)
		}
	}
	return out
}
