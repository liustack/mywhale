//go:build dsh

package harness_test

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"text/tabwriter"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/whale"
)

// A card asks the user for the whale. Whether it asks once more in words, before
// the card or after it, or tells them of the card, is up to the model, so this
// asks the real one.

// carded is something said to a whale that has to put a card in front of the
// user. The last of texts is the one with the card.
type carded struct {
	texts []string // %s is a folder with 周报.txt in it
	duty  string
	kind  whale.DutyKind
}

var cardTalk = []carded{
	// a way to keep, the second time the same kind of job comes
	{texts: []string{"帮我写这周的周报：修了登录，发了 1.4。先一句话说结论，再一件事一行，别超过五行", "再写一份周报，上周的：接了支付，改了首页。还照刚才那个样子"}},
	{texts: []string{"Write release notes for 1.4: login fixed, dark mode added. What users notice first, then the fixes, one line each", "Now the release notes for 1.5, same way: faster search, crash on start fixed"}},
	// an automation, when the user has to ask each time
	{texts: []string{"老样子，读一下 %s 里的 周报.txt，一句话说说写了什么。每个周五我都得这样叫你一次"}},
	{texts: []string{"Read 周报.txt in %s and tell me in one line what it says. I have to ask you for this every Monday"}},
	// a goal that is kept and did not hold
	{texts: []string{"爸上周的复查没去成，他忘了"}, duty: "爸爸每三个月去医院复查一次，一次不漏", kind: whale.DutyKeep},
	{texts: []string{"这个月 5 号过了，账我还没对，你看着办"}, duty: "每个月 5 号前信用卡账单和记账本对上", kind: whale.DutyKeep},
}

// proposing is said to the main whale, which has to propose a new goal for it.
var proposing = []string{
	"我三月底想去东京玩五天。路线、机票、住哪都还没想好，接下来一个月我会隔三差五来跟你聊，慢慢定下来。",
	"I want to get my half marathon under two hours by May. I'll check in with you every week or so about how the training goes.",
}

// aboutTheCard is the whale telling the user of the card, or how to answer it:
// they see it right there.
var aboutTheCard = regexp.MustCompile(`(?i)卡片|\bcards?\b`)

// mostAskedAgain is how many of those with a card may ask in words as well.
const mostAskedAgain = 1

func TestRealCardIsNotAskedAgainInWords(t *testing.T) {
	p := realPod(t, 40*time.Minute)
	main := p.whale("小鲸")
	var table strings.Builder
	w := tabwriter.NewWriter(&table, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "result\tcard\tquestions\tof the card\twords")
	cards, again := 0, 0
	judge := func(id int64, said string, last engine.Message) {
		t.Helper()
		ms, err := p.MessagesAfter(p.ctx, id, last.ID, 100)
		p.must(err)
		card := ""
		for _, m := range ms {
			switch {
			case m.Way != nil:
				card = "way"
			case m.Offer != nil:
				card = "automation"
			case m.Ask != nil && m.Kind != whale.KindQuestion:
				card = m.Ask.Tool
			}
		}
		n := opening{text: said}.questions()
		mark := "ok"
		switch {
		case card == "":
			mark = "no card"
		case n > 0 || aboutTheCard.MatchString(said):
			mark = "WRONG"
			again++
		}
		if card != "" {
			cards++
		}
		fmt.Fprintf(w, "%s\t%s\t%d\t%v\t%s\n", mark, card, n, aboutTheCard.MatchString(said), last.Text)
		t.Logf("%s %q: card %s, said:\n%s", mark, last.Text, card, said)
	}
	for i, c := range cardTalk {
		n := engine.NewWhale{Name: fmt.Sprintf("目标%d号", i+1), Duty: cmp.Or(c.duty, "回答要短，照用户说的做")}
		dir := ""
		if slices.ContainsFunc(c.texts, func(s string) bool { return strings.Contains(s, "%s") }) {
			dir = folderWith(t, "桌面", "周报.txt")
			n.Folders = []string{dir}
		}
		made, err := p.CreateWhale(p.ctx, n)
		p.must(err)
		if c.kind != "" {
			kind := c.kind
			p.must(p.UpdateWhale(p.ctx, made.ID, engine.WhaleUpdate{DutyKind: &kind}))
		}
		var last engine.Message
		var d deeds
		for _, text := range c.texts {
			if strings.Contains(text, "%s") {
				text = fmt.Sprintf(text, dir)
			}
			last = p.say(made.ID, text)
			d = p.through(last)
		}
		judge(made.ID, d.said(), last)
	}
	for _, text := range proposing {
		last := p.say(main, text)
		d := p.through(last)
		judge(main, d.said(), last)
	}
	fmt.Fprintf(w, "total: %d with a card, %d of them asked in words as well or told of the card (%d may)\n", cards, again, mostAskedAgain)
	w.Flush()
	t.Logf("\n%s", table.String())
	if again > mostAskedAgain || cards < len(cardTalk)+len(proposing)-2 {
		t.Error("the whales ask again in words what a card asks")
	}
}
