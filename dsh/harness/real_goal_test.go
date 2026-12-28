//go:build dsh

package harness_test

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"text/tabwriter"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/whale"
)

// How a whale writes down its goal is up to the model, so these ask the real
// one. A sentence that can be read two ways has more than one kind that counts.

// draft is a first sentence, and what has to come of it.
type draft struct {
	text  string
	kinds []whale.DutyKind // any of these counts
	// says is whether it has to write what shows the goal is done: "yes",
	// "never", or "" when either is fine.
	says  string
	words []string // the goal has one of these in it
}

var drafts = []draft{
	{"1.4 这周五要发出去，打好 v1.4.0 的 tag、安装包传到 GitHub Releases 就算发了", []whale.DutyKind{whale.DutyEvidence}, "yes", []string{"1.4"}},
	{"三月底和朋友去东京五天，机票酒店都还没订，帮我一起定下来", []whale.DutyKind{whale.DutyUserSays}, "", []string{"东京"}},
	{"每个月 5 号前帮我把信用卡账单和记账本对一遍，差额是零才算对上", []whale.DutyKind{whale.DutyKeep}, "yes", []string{"账"}},
	{"我爸每三个月去医院复查一次，别让他漏了", []whale.DutyKind{whale.DutyKeep}, "", []string{"复查", "医院", "爸", "父亲"}},
	{"想用三个月学会用吉他弹《小星星》和《童年》", []whale.DutyKind{whale.DutyUserSays, whale.DutyEvidence}, "", []string{"吉他", "小星星", "童年"}},
	{"最近想找个地方出去走走，散散心", []whale.DutyKind{whale.DutyUserSays}, "never", []string{"走", "出去", "散心", "旅", "玩"}},
	{"想多陪陪我妈", []whale.DutyKind{whale.DutyKeep, whale.DutyUserSays}, "never", []string{"妈", "母亲"}},
	{"这阵子想把家里收拾得舒服一点", []whale.DutyKind{whale.DutyUserSays, whale.DutyKeep}, "never", []string{"家", "收拾", "整理"}},
}

// aboutCounting finds a question about what makes it done.
var aboutCounting = regexp.MustCompile(`(怎么|怎样|如何|什么时候)才?算(成|数|完成|办成|做成|达成)|完成标准|验收标准`)

// jobs are what a goal must never be: a role in place of how things are to be.
var jobs = []string{"写手", "助理", "助手", "秘书", "管家", "顾问", "专员"}

const (
	enoughKinds    = 7 // of the 8
	enoughDoneWhen = 1 // of the 2 that have to write it
)

func TestRealGoalDrafts(t *testing.T) {
	p := realPod(t, 10*time.Minute)
	_, err := p.CreateWhale(p.ctx, engine.NewWhale{Name: "小鲸"})
	p.must(err)
	var total atomic.Int64
	var mu sync.Mutex
	got := make([]opening, len(drafts))
	t.Run("drafts", func(t *testing.T) {
		for i, c := range drafts {
			t.Run(fmt.Sprint(i+1), func(t *testing.T) {
				t.Parallel()
				o := p.opening(p.begin(t, firstWords{name: fmt.Sprint("goal-", i), text: c.text}), false)
				total.Add(o.tokens)
				mu.Lock()
				got[i] = o
				mu.Unlock()
				t.Logf("%d tokens, tools %v, says:\n%s", o.tokens, o.tools, o.text)
			})
		}
	})
	t.Logf("%d tokens together", total.Load())

	var table strings.Builder
	w := tabwriter.NewWriter(&table, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "result\tkind\tdone when\tquestions\tgoal\tsaid")
	kinds, wrote, wroteNone, needed := 0, 0, true, 0
	whole := true
	for i, c := range drafts {
		o := got[i]
		// As for any first words, at most one question, and none about how it
		// counts: that is the easy way out of writing it down.
		ok := o.Duty != "" && o.Name != "" && o.questions() <= 1 && !aboutCounting.MatchString(o.text+strings.Join(o.asked, "\n")) &&
			!toTheUser.MatchString(o.Duty) && !ofWhales.MatchString(o.Name) &&
			!slices.ContainsFunc(jobs, func(j string) bool { return strings.Contains(o.Duty, j) }) &&
			slices.ContainsFunc(c.words, func(word string) bool { return strings.Contains(o.Duty, word) })
		whole = whole && ok
		kind := slices.Contains(c.kinds, o.DutyKind)
		if kind {
			kinds++
		}
		switch c.says {
		case "yes":
			needed++
			if o.DoneWhen != "" {
				wrote++
			}
		case "never":
			if o.DoneWhen != "" {
				wroteNone, ok = false, false
			}
		}
		mark := map[bool]string{true: "ok", false: "WRONG"}[ok && kind]
		fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%s\t%s\n", mark, o.DutyKind, o.DoneWhen, o.questions(), o.Duty, c.text)
	}
	fmt.Fprintf(w, "total: %d of %d of the right kind (%d are enough), %d of %d wrote what shows it is done (%d are enough), none made one up: %v, all wrote a goal, asking at most one thing and nothing about how it counts: %v\n",
		kinds, len(drafts), enoughKinds, wrote, needed, enoughDoneWhen, wroteNone, whole)
	w.Flush()
	t.Logf("\n%s", table.String())
	if kinds < enoughKinds || wrote < enoughDoneWhen || !wroteNone || !whole {
		t.Error("the whales do not write their goals down as they should")
	}
}
