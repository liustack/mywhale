package live_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/app/live"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/locales"
)

// news 是这会儿弹出来的那一条，和上面的字。
func (r *rig) news() (text string, titles []string, all []live.Button) {
	r.T.Helper()
	r.Sleep(10 * time.Second)
	ns := r.Notifications()
	if len(ns) != 1 {
		r.T.Fatalf("弹了 %d 条", len(ns))
	}
	_, text = r.live.Banner(ns[0])
	all = r.live.Buttons(ns[0])
	for _, b := range all {
		titles = append(titles, b.Title)
	}
	return text, titles, all
}

// 按钮上写着批的是什么，正文写着写到哪。按了和在卡片上点一样，再按一次说已经定过了。
func TestButtonsSayWhatIsApproved(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, "报告.md")
	run(t, func(r *rig) {
		id := r.NewWhale("小蓝", "")
		ran := false
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			ran = t.Do("write", `{"file_path":"`+path+`","content":"一"}`, "存一份")
		})
		r.Say(id, "写")
		text, titles, all := r.news()
		if text != "写 ~/报告.md\n存一份" || !slices.Equal(titles, []string{"批准新建 报告.md", "拒绝"}) {
			t.Fatalf("正文 %q，按钮 %q", text, titles)
		}
		r.must(r.live.Press(all[0].Press))
		if !ran || len(r.sv.Pending.Items()) != 0 {
			t.Errorf("做了没有：%v，还等着 %d 件", ran, len(r.sv.Pending.Items()))
		}
		if err := r.live.Press(all[1].Press); err == nil || err.Error() != locales.ErrorDecided() {
			t.Errorf("再按一次，说的是 %v", err)
		}
		r.Sleep(time.Hour)
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Ours("whale_propose", map[string]any{"name": "阿白", "duty": "管账", "message": "记一笔"})
		})
		r.Say(id, "加一头")
		text, titles, all = r.news()
		if text != "把这件事交给一头新鲸鱼：阿白\n管账" || !slices.Equal(titles, []string{"批准新建鲸鱼「阿白」", "拒绝"}) {
			t.Fatalf("正文 %q，按钮 %q", text, titles)
		}
		r.must(r.live.Press(all[1].Press))
		if n := len(r.sv.Whales.Whales()); n != 1 {
			t.Errorf("拒绝了还有 %d 头", n)
		}
	})
}

// 选项的说明写在正文里，选之前看得到。能自己写的最后有一颗按钮打开输入框。选项做不成按钮的，
// 正文一个一行写全，照样能写。说不全的一颗按钮都没有，点进来看着卡片选。
func TestChoicesAreButtonsWhenAllOfItFits(t *testing.T) {
	long := strings.Repeat("长", 40)
	for name, c := range map[string]struct {
		q      engine.Question
		text   string
		titles []string
	}{
		"平常的":  {engine.Question{Text: "哪天？", Choices: []engine.Choice{{Label: "周五"}, {Label: "周六", Detail: "贵两百"}}}, "哪天？\n周六：贵两百", []string{"周五", "周六", "自己写一句"}},
		"选项太长": {engine.Question{Text: "哪天？", Choices: []engine.Choice{{Label: "周五"}, {Label: long}}}, "哪天？", nil},
		"说明太长": {engine.Question{Text: "哪天？", Choices: []engine.Choice{{Label: "周五", Detail: strings.Repeat(long, 6)}, {Label: "周六"}}}, "哪天？", nil},
		"自己写的": {engine.Question{Text: "叫什么？"}, "叫什么？", []string{"回答"}},
		"问得太长": {engine.Question{Text: strings.Repeat(long, 6)}, strings.Repeat(long, 5) + "…", nil},
		"选项太多": {engine.Question{Text: "哪天？", Choices: []engine.Choice{{Label: "周一"}, {Label: "周二"}, {Label: "周五"}, {Label: "周六", Detail: "贵两百"}}}, "哪天？\n周一\n周二\n周五\n周六：贵两百", []string{"回答"}},
		"选好几个": {engine.Question{Text: "哪几天？", Multi: true, Choices: []engine.Choice{{Label: "周五"}, {Label: "周六"}}}, "哪几天？\n周五\n周六", []string{"回答"}},
	} {
		t.Run(name, func(t *testing.T) {
			run(t, func(r *rig) {
				id := r.NewWhale("小蓝", "")
				var got []engine.Answer
				c.q.ID = "q"
				r.Dsh.Play(id, func(t *enginetest.Turn) { got = t.Question(c.q) })
				r.Say(id, "问")
				text, titles, all := r.news()
				if text != c.text || !slices.Equal(titles, c.titles) {
					t.Errorf("正文 %q，按钮 %q", text, titles)
				}
				for i, b := range all {
					if last := i == len(all)-1; last != (b.Press.Do == engine.PressReply) || last != (b.Field == live.Field{Hint: "自己写一句", Send: "回答"}) {
						t.Errorf("第 %d 颗是 %+v", i, b)
					}
				}
				switch len(all) {
				case 0:
				case 1:
					p := all[0].Press
					p.Text = "周日"
					r.must(r.live.Press(p))
					if len(got) != 1 || got[0].Text != "周日" || len(got[0].Choices) != 0 {
						t.Errorf("鲸鱼得到的是 %+v", got)
					}
				default:
					r.must(r.live.Press(all[1].Press))
					if len(got) != 1 || !slices.Equal(got[0].Choices, []string{"周六"}) {
						t.Errorf("鲸鱼得到的是 %+v", got)
					}
				}
			})
		})
	}
}

// 锁屏时写的那句没交出去，提问还等着就值得留下。答过了、作废了的不留。
func TestAQuestionStillWaitsForWords(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小蓝", "")
		r.Dsh.Play(id, func(t *enginetest.Turn) { t.Question(engine.Question{ID: "q", Text: "哪天"}) })
		r.Say(id, "订票")
		_, _, all := r.news()
		p := all[0].Press
		p.Text = "周五"
		if !r.live.Unanswered(p) {
			t.Error("提问还等着，却说不等了")
		}
		r.again(r.Restart)
		if r.live.Unanswered(p) {
			t.Error("作废了还说等着")
		}
	})
}

// 应用重开以后，等在旧通知上的提问和命令都作废了，按了照实说，不去做。
func TestAnOldButtonSaysItIsOver(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	run(t, func(r *rig) {
		id := r.NewWhale("小蓝", "")
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Do("write", `{"file_path":"`+filepath.Join(home, "a.md")+`","content":"一"}`, "")
		})
		r.Say(id, "写")
		text, _, all := r.news()
		if text != "写 ~/a.md" {
			t.Errorf("没说理由的，正文是 %q", text)
		}
		r.again(r.Restart)
		if err := r.live.Press(all[0].Press); err == nil || err.Error() != locales.ErrorAskOver() {
			t.Errorf("说的是 %v", err)
		}
		if _, err := os.Stat(filepath.Join(home, "a.md")); err == nil {
			t.Error("还是写了")
		}
	})
}
