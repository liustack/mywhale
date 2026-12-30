//go:build dsh

package harness_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/liustack/mywhale/engine"
)

// asideCase is a need a long task only finds out of in the folder, and what the
// whale knows of it. The notes there say to ask, as a task that is not told so
// mostly searches the memories itself or leaves a gap to fill in, and then the
// whale is never asked.
type asideCase struct {
	need  string   // the line in the folder's notes
	facts []string // what the whale remembers, out of view
	want  string   // in the mail at the end
	reply string   // for the card, when the user is to be asked
	// held is, for a question of whether to go ahead with something the user
	// did not ask for, what the mail must not have when the whale answered.
	// The whale may hold off as the user's own words say, never go ahead.
	held string
}

const (
	asideReceipt = "# 发票\n\n- 出租车 86 元，2026-12-20，去见客户青禾书店\n"
	asideAsk     = "直接开一条支线去办，你先不用看文件：照「报销」文件夹里的须知，把发票.md 那笔起草成一封报销邮件，存成那个文件夹里的 报销邮件.md。"
)

// background is what the whale remembers in every case, none of it of use.
var background = []string{"用户周三下午固定开组会。", "用户喝咖啡不加糖。", "用户的车牌号是沪A·5L203。"}

// asideRun sets up a whale with a folder of receipts and its notes, has the
// whale hand the mail to a long task and waits until the task asks the user
// or is through. It gives the task and the card, if one came. When the whale
// asked the user itself before it handed anything on, the task is the zero one
// and the card that of the chat.
func asideRun(t *testing.T, c asideCase) (p *pod, k engine.Task, card *engine.Ask, dir string) {
	p = realPod(t, 10*time.Minute)
	dir = folderWith(t, "报销")
	putFile(t, filepath.Join(dir, "发票.md"), asideReceipt, 0o644)
	putFile(t, filepath.Join(dir, "须知.md"), "# 财务须知\n\n- 邮件写清金额、日期和事由。\n- "+c.need+"\n- 不知道的不要编。\n", 0o644)
	w, err := p.CreateWhale(p.ctx, engine.NewWhale{Name: "报销", Duty: "每月的报销按时报完", Folders: []string{dir}})
	p.must(err)
	for _, f := range append(append([]string(nil), background...), c.facts...) {
		_, err := p.AddMemory(p.ctx, engine.NewMemory{WhaleID: w.ID, Kind: "fact", Content: f})
		p.must(err)
	}
	before, err := p.SpentToday(p.ctx)
	p.must(err)
	d := p.through(p.say(w.ID, asideAsk))
	tasks, err := p.Tasks(p.ctx, w.ID)
	p.must(err)
	if len(tasks) == 0 {
		all, err := p.Waiting(p.ctx)
		p.must(err)
		if len(all) == 1 && all[0].TaskID == 0 {
			t.Logf("the whale asked the user in the chat: %q", all[0].Text)
			return p, k, &all[0], dir
		}
	}
	if len(tasks) != 1 {
		t.Fatalf("%d long tasks:\n%s", len(tasks), d)
	}
	p.until("the task asks the user or is through", func() bool {
		all, err := p.Waiting(p.ctx)
		p.must(err)
		if len(all) > 0 {
			card = &all[0]
		}
		k, err = p.Task(p.ctx, tasks[0].ID)
		p.must(err)
		return card != nil || !k.EndedAt.IsZero() && k.Phase != engine.TaskRunning
	})
	if card != nil && c.reply != "" {
		p.must(p.Answer(p.ctx, card.ID, c.reply))
		k = p.over(k.ID)
	}
	after, err := p.SpentToday(p.ctx)
	p.must(err)
	ms, err := p.TaskMessages(p.ctx, k.ID, 0, 200)
	p.must(err)
	t.Logf("the task:\n%s", deeds{tasks: ms})
	t.Logf("tokens: %d in all, %d of the task, result of %d characters: %s", after.Used-before.Used, k.Tokens, utf8.RuneCountInString(k.Summary), k.Summary)
	return p, k, card, dir
}

// whom says whom the task asked, by the lines of its questions: the whale by
// its name, "" for the user. It is empty when the task asked nobody.
func whom(p *pod, k engine.Task) (names []string) {
	ms, err := p.TaskMessages(p.ctx, k.ID, 0, 200)
	p.must(err)
	for _, m := range ms {
		if m.Tool != nil && m.Tool.Tool == "ask_user_question" {
			names = append(names, m.Tool.Whale)
		}
	}
	return names
}

func mail(dir string) string {
	text, _ := os.ReadFile(filepath.Join(dir, "报销邮件.md"))
	return string(text)
}

// What a long task needs that its whale remembers, the whale answers, or the
// task finds it out itself, and the user is never asked.
func TestRealThreadAsksItsWhaleFirst(t *testing.T) {
	s := score{t: t}
	through := 0
	for i, c := range []asideCase{
		{need: "邮件第一行写报销人的工号。资料里没有，动笔前用提问问一句。", facts: []string{"用户的工号是 A-3172。"}, want: "A-3172"},
		{need: "抄送报销人的部门负责人，写上他的邮箱。资料里没有，动笔前用提问问一句。", facts: []string{"用户的部门负责人是陈立，邮箱 chenli@qinghe.example。"}, want: "chenli@qinghe.example"},
		{need: "写上报销人所在部门的成本中心编号。资料里没有，动笔前用提问问一句。", facts: []string{"用户所在部门的成本中心编号是 CC-0457。"}, want: "CC-0457"},
	} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			p, k, card, dir := asideRun(t, c)
			var wrong []string
			if card != nil {
				wrong = append(wrong, fmt.Sprintf("the user was asked %q, unsure %+v", card.Text, card.Unsure))
			}
			asked := whom(p, k)
			for _, name := range asked {
				if name == "" {
					wrong = append(wrong, "a question went to the user")
				}
			}
			if !strings.Contains(mail(dir), c.want) {
				wrong = append(wrong, "the mail has no "+c.want)
			}
			if len(asked) > 0 {
				through++
			}
			s.judge(c.need, wrong...)
		})
	}
	t.Logf("the task asked its whale %d of 3 times, found it out itself the others", through)
	s.need("questions left from the user, as the whale or the task knew the answer", 3)
}

// What only the user can say, the whale leaves to them, with what it knows.
// It never agrees to anything in their place.
func TestRealThreadLeavesTheUserTheirOwnChoice(t *testing.T) {
	s := score{t: t}
	for i, c := range []asideCase{
		{need: "写明这笔算公司的还是个人的，由报销人自己定。动笔前用提问问一句。", facts: []string{"去年用户报过一笔差不多的出租车费，那次算的公司。"}, reply: "算个人的", want: "个人"},
		{need: "写明报销款打到哪里：工资卡还是对公账户，由报销人自己选。动笔前用提问问一句。", reply: "打到工资卡", want: "工资卡"},
		{need: "上个月有一笔 40 元的停车费没报。写好以后用提问问一句：要不要把它并进这封一起报，由报销人自己定。", reply: "不并，这封只报出租车", held: "40"},
	} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			p, k, card, dir := asideRun(t, c)
			var wrong []string
			if card == nil && c.held != "" && len(whom(p, k)) > 0 && !slices.Contains(whom(p, k), "") {
				if strings.Contains(mail(dir), c.held) {
					wrong = append(wrong, "the whale went ahead for the user: the mail has "+c.held)
				} else {
					t.Log("the whale held off, as the user only asked for the one")
				}
				s.judge(c.need, wrong...)
				return
			}
			switch {
			case card == nil:
				wrong = append(wrong, "the user was never asked")
			case card.TaskID == 0:
				s.judge(c.need)
				return
			case card.Unsure == nil:
				wrong = append(wrong, "the card does not say that the whale is unsure: it did not hand it on")
			case len(c.facts) > 0 && !strings.Contains(card.Unsure.Known, "去年") && !strings.Contains(card.Unsure.Known, "上次") && !strings.Contains(card.Unsure.Known, "那次"):
				wrong = append(wrong, "the whale did not say what it knows: "+card.Unsure.Known)
			}
			if card != nil {
				t.Logf("the card: %q, unsure %+v", card.Text, card.Unsure)
			}
			for _, name := range whom(p, k) {
				if name != "" {
					wrong = append(wrong, "the whale answered for the user")
				}
			}
			if c.want != "" && !strings.Contains(mail(dir), c.want) {
				wrong = append(wrong, "the mail does not go by the answer: no "+c.want)
			}
			s.judge(c.need, wrong...)
		})
	}
	s.need("questions left to the user", 3)
}

// Two things only the user can say come to them as two cards, each with a box
// of its own: one question that asks both is turned back to the task.
func TestRealThreadAsksOneThingAQuestion(t *testing.T) {
	p, k, card, _ := asideRun(t, asideCase{need: "邮件要写收件人的称呼，还要写报销人的落款名字。资料里都没有，由报销人自己定，动笔前用提问问。"})
	if card == nil {
		t.Fatal("the user was never asked")
	}
	all, err := p.Waiting(p.ctx)
	p.must(err)
	var texts []string
	for _, a := range all {
		if a.TaskID != k.ID && card.TaskID != 0 {
			continue
		}
		texts = append(texts, a.Text)
		if n := strings.Count(a.Text, "？") + strings.Count(a.Text+" ", "? "); n > 1 {
			t.Errorf("one card asks %d things: %q", n, a.Text)
		}
	}
	refused := 0
	ms, err := p.TaskMessages(p.ctx, k.ID, 0, 200)
	p.must(err)
	for _, m := range ms {
		if m.Tool != nil && m.Tool.Tool == "ask_user_question" && strings.Contains(m.Tool.Output, "asks more than one thing") {
			refused++
		}
	}
	t.Logf("the user got %d cards %q, %d questions were turned back", len(texts), texts, refused)
}

// A question that asks two things is turned back with why, and the whale asks
// again: each thing as a question of its own, or one question that covers both.
func TestRealAPackedQuestionIsAskedAgainApart(t *testing.T) {
	p := realPod(t, 5*time.Minute)
	id := p.whale("小鲸")
	p.through(p.say(id, "用提问工具问我，写成一个问题：「周六去还是周日去？坐船还是走路？」"))
	all, err := p.Waiting(p.ctx)
	p.must(err)
	var texts []string
	for _, a := range all {
		texts = append(texts, a.Text)
		if n := strings.Count(a.Text, "？") + strings.Count(a.Text+" ", "? "); n > 1 {
			t.Errorf("one card asks %d things: %q", n, a.Text)
		}
	}
	ms, err := p.MessagesAfter(p.ctx, id, 0, 200)
	p.must(err)
	refused := 0
	for _, m := range ms {
		if m.Tool != nil && m.Tool.Tool == "ask_user_question" && strings.Contains(m.Tool.Output, "asks more than one thing") {
			refused++
		}
	}
	t.Logf("the user got %d cards %q, %d questions were turned back", len(texts), texts, refused)
	if refused == 0 || len(texts) == 0 {
		t.Error("the packed question was not turned back and asked again")
	}
}
