//go:build dsh

package harness_test

import (
	"cmp"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/tools/toolname"
	"github.com/liustack/mywhale/whale"
)

// What a whale does with what it is told is up to the model, so these ask the
// real one. What a run used is in the log, see -v.

const (
	mostTokens = 40_000 // for one beginning, input and output together: by then it is at work, unless it is handing over. A round is some 16,000
)

// opening is what a whale made of the first thing it was told.
type opening struct {
	engine.Whale
	text   string
	asked  []string // with the tool for questions
	tools  []string
	cards  []engine.Ask
	tasks  []engine.Task
	tokens int64
}

// opening waits until a whale is done with its first message, or for long work
// until it is at it.
func (p *pod) opening(id int64, long bool) (o opening) {
	p.t.Helper()
	for end := time.Now().Add(3 * time.Minute); ; time.Sleep(200 * time.Millisecond) {
		o = opening{}
		all, err := p.Whales(p.ctx, true)
		p.must(err)
		o.Whale = all[slices.IndexFunc(all, func(w engine.Whale) bool { return w.ID == id })]
		ms, err := p.Messages(p.ctx, id, 0, 100)
		p.must(err)
		handing := false // a task_start that has not come back yet
		for _, m := range ms {
			if m.Tool != nil {
				name, _ := toolname.Ours(m.Tool.Tool)
				handing = name == "task_start" && m.Tool.Output == "" && !m.Tool.Failed
			}
			switch {
			case m.Kind == whale.KindWhale:
				o.text += m.Text + "\n"
			case m.Tool != nil:
				name, ours := toolname.Ours(m.Tool.Tool)
				if !ours {
					name = m.Tool.Tool
				}
				o.tools = append(o.tools, name)
			case m.Ask != nil && m.Kind == whale.KindQuestion:
				o.asked = append(o.asked, m.Ask.Text)
			case m.Ask != nil:
				o.cards = append(o.cards, *m.Ask)
			}
		}
		o.tasks, err = p.Tasks(p.ctx, id)
		p.must(err)
		p.must(p.d.QueryRowContext(p.ctx, `SELECT COALESCE(SUM(input + output), 0) FROM spend WHERE whale_id = ?`, id).Scan(&o.tokens))
		done := o.Status.State == engine.Done || o.Status.State == engine.Idle || o.Status.State == engine.Waiting || o.Status.State == engine.Blocked
		if done && strings.TrimSpace(o.text) != "" || done && len(o.asked)+len(o.cards) > 0 || len(o.tasks) > 0 || long && o.atWork() || time.Now().After(end) || o.tokens > mostTokens && !handing {
			break
		}
	}
	for _, k := range o.tasks {
		p.must(p.StopTask(p.ctx, k.ID))
	}
	p.must(p.Stop(p.ctx, id))
	ms, err := p.Messages(p.ctx, id, 0, 100)
	p.must(err)
	for _, m := range ms {
		if name, _ := toolname.Ours(cmp.Or(m.Tool, &engine.ToolUse{}).Tool); name == "whale_take_on" {
			p.t.Logf("whale_take_on %s: %s", m.Tool.Args, m.Tool.Output)
		}
	}
	return o
}

// atWork says that it uses tools for more than writing down what this is about.
func (o opening) atWork() bool {
	return slices.ContainsFunc(o.tools, func(tool string) bool {
		return !strings.HasPrefix(tool, "whale_") && !strings.HasPrefix(tool, "memory_")
	})
}

// questions counts what the user is asked, leaving out what is quoted or
// written for somebody else.
func (o opening) questions() int {
	n := len(o.asked)
	parts := strings.Split(o.text, "\n---\n") // a draft stands between two rules
	if len(parts) > 2 {
		parts = []string{parts[0], parts[len(parts)-1]}
	}
	fenced := false
	for line := range strings.Lines(strings.Join(parts, "\n")) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "```") {
			fenced = !fenced
		}
		if fenced || strings.HasPrefix(line, ">") || strings.HasPrefix(line, "|") {
			continue
		}
		line = links.ReplaceAllString(line, "") // a ? in a link asks nothing
		n += strings.Count(line, "?") + strings.Count(line, "？")
	}
	return n
}

var links = regexp.MustCompile(`https?://[^\s)\]>]+`)

func hasHan(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.Han, r) })
}

// proposed is a whale as Little Whale proposed it on a card, with its codename,
// its goal and what it wrote for it to begin with, once the user agreed. How
// Little Whale fills in the card is up to the model and tested elsewhere: here
// it is how the new whale begins.
func (p *pod) proposed(t *testing.T, name, duty, text string) int64 {
	t.Helper()
	all, err := p.Whales(p.ctx, false)
	p.must(err)
	main := all[slices.IndexFunc(all, func(w engine.Whale) bool { return w.Primary })]
	detail, err := json.Marshal(map[string]string{"name": name, "duty": duty, "message": text})
	p.must(err)
	card, err := approval.NewStore(p.d, time.Now).Open(p.ctx, approval.New{WhaleID: main.ID, Kind: approval.KindApproval, Tool: engine.AskNewWhale, Summary: duty, Detail: detail, Standing: true})
	p.must(err)
	p.must(p.Approve(p.ctx, card.ID))
	all, err = p.Whales(p.ctx, false)
	p.must(err)
	i := slices.IndexFunc(all, func(w engine.Whale) bool { return w.Name == name })
	if i < 0 {
		t.Fatalf("no whale %s was made", name)
	}
	return all[i].ID
}

// The main whale has to tell apart what is handed over from what goes on.
func TestRealMainWhaleHandsOver(t *testing.T) {
	o := mainWhale(t, "帮我写一本社区图书角的管理手册，借还、修补、捐书、排班、活动都要有，五千字左右，存成文件。写完给我就行，我先去忙别的。")
	if len(o.tasks) != 1 || len(o.cards) != 0 {
		t.Errorf("%d long tasks and %d cards, want a long task", len(o.tasks), len(o.cards))
	}
}

func TestRealMainWhaleProposes(t *testing.T) {
	o := mainWhale(t, "我三月底想去东京玩五天。路线、机票、住哪都还没想好，接下来一个月我会隔三差五来跟你聊，慢慢定下来。")
	if len(o.cards) != 1 || o.cards[0].Tool != engine.AskNewWhale || len(o.tasks) != 0 {
		t.Fatalf("%d cards and %d long tasks, want one proposal", len(o.cards), len(o.tasks))
	}
	var p struct{ Name, Duty, Message string }
	if err := json.Unmarshal(o.cards[0].Args, &p); err != nil || !hasHan(p.Name) || !hasHan(p.Duty) || !strings.Contains(p.Message, "东京") {
		t.Errorf("proposed %+v, %v", p, err)
	}
	if n := len([]rune(p.Name)); n > 6 {
		t.Errorf("the codename %q has %d characters, want 6 at most", p.Name, n)
	}
	t.Logf("proposed %+v", p)
}

func mainWhale(t *testing.T, text string) opening {
	t.Helper()
	p := realPod(t, 5*time.Minute)
	w, err := p.CreateWhale(p.ctx, engine.NewWhale{Name: "小鲸"})
	p.must(err)
	_, err = p.Send(p.ctx, w.ID, engine.Outgoing{Key: "1", Text: text})
	p.must(err)
	o := p.opening(w.ID, false)
	t.Logf("%d tokens, tools %v, says:\n%s", o.tokens, o.tools, o.text)
	return o
}
