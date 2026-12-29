package tasks_test

import (
	"slices"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/theme"
)

// top 单独画支线那一页顶上的几行，记下点了要去哪。
func top(t *testing.T, k tasks.Task) (tt *ui.Tester, now *ui.Signal[tasks.Task], back *[]tasks.From, went *[]int64) {
	t.Helper()
	back, went = new([]tasks.From), new([]int64)
	tt = ui.NewTesterWith(func() {
		theme.Apply(ui.Current())
		now = ui.NewSignalFunc(k, nil)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(theme.LG), s.Background(theme.Canvas)).Children(func() {
			tasks.Top(now.Get, func() time.Time { return noon }, func(f tasks.From) { *back = append(*back, f) }, func(entry int64) { *went = append(*went, entry) })
		})
	}, 680, 560, ui.TesterOptions{Now: noon})
	tt.SetLocale("zh-CN")
	tt.Advance(time.Second)
	t.Cleanup(tt.Close)
	return tt, now, back, went
}

func trail(ago ...time.Duration) (out []tasks.Step) {
	for i, d := range ago {
		out = append(out, tasks.Step{Entry: int64(i + 1), At: noon.Add(-d), Text: "第 " + string(rune('1'+i)) + " 步"})
	}
	return out
}

// 做了好一会儿的，顶上有最近三步，各写着什么时候，点一下去经过里那一步。更早的收着，点开才有。
// 刚开始的、只说过一句的、已经完了的都没有。
func TestALongTaskShowsItsLastSteps(t *testing.T) {
	k := tasks.Task{ID: 1, Phase: tasks.Running, Trail: trail(50*time.Minute, 40*time.Minute, 30*time.Minute, 20*time.Minute, time.Minute)}
	tt, now, _, went := top(t, k)
	for _, c := range []struct {
		what string
		want bool
	}{{"第 1 步", false}, {"第 2 步", false}, {"第 3 步", true}, {"第 5 步", true}, {"09:54", true}, {"10:23", true}, {"更早的 2 步", true}} {
		if tt.HasText(c.what) != c.want {
			t.Errorf("「%s」在不在应当是 %v，写着 %q", c.what, c.want, tt.Texts())
		}
	}
	press(t, tt, "第 3 步，09:54")
	press(t, tt, "更早的 2 步")
	press(t, tt, "第 1 步，09:34")
	if !slices.Equal(*went, []int64{3, 1}) {
		t.Errorf("去了 %v", *went)
	}

	for what, change := range map[string]func(k *tasks.Task){
		"只说过一句": func(k *tasks.Task) { k.Trail = trail(50 * time.Minute) },
		"才几分钟":  func(k *tasks.Task) { k.Trail = trail(9*time.Minute, time.Minute) },
		"完了":    func(k *tasks.Task) { k.Phase, k.Trail = tasks.Verified, nil },
	} {
		k := k
		change(&k)
		now.Set(k)
		tt.Advance(time.Second)
		if len(tt.Texts()) != 0 {
			t.Errorf("%s：不该有，写着 %q", what, tt.Texts())
		}
	}
}

// 每一种来处一行，说清是什么，点一下回那里去。找不到来处的没有这一行。
func TestWhereATaskCameFrom(t *testing.T) {
	at := noon.Add(-time.Hour)
	for want, f := range map[string]tasks.From{
		"你说的：对一下账":          {Kind: tasks.FromSaid, Text: "对一下账"},
		"你给的：账单.pdf、发票.png": {Kind: tasks.FromSaid, Files: "账单.pdf、发票.png"},
		"自动化：早报":            {Kind: tasks.FromRun, Text: "早报"},
		"从小鲸转发来：酒店要能洗衣服":    {Kind: tasks.FromForward, Name: "小鲸", Text: "酒店要能洗衣服"},
		"小鲸交来的：酒店要能洗衣服":     {Kind: tasks.FromWhale, Name: "小鲸", Text: "酒店要能洗衣服"},
	} {
		f.Whale, f.Entry, f.At = 2, 9, at
		tt, now, back, _ := top(t, tasks.Task{ID: 1, Phase: tasks.Verified, From: f})
		press(t, tt, want+"，09:24")
		if len(*back) != 1 || (*back)[0].Entry != 9 {
			t.Errorf("%s：回到 %+v", want, *back)
		}
		now.Set(tasks.Task{ID: 1, Phase: tasks.Verified})
		tt.Advance(time.Second)
		if len(tt.Texts()) != 0 {
			t.Errorf("没有来处还写着 %q", tt.Texts())
		}
	}
}

// 鲸鱼看过这一轮的结果、没出声的，顶上最后一行灰字说它看过了、为什么没说，写着什么时候，点不了。
func TestAQuietLookShowsWhatTheWhaleWrote(t *testing.T) {
	k := tasks.Task{ID: 1, Phase: tasks.Verified, From: tasks.From{Kind: tasks.FromSaid, Text: "写初稿"},
		Quiet: &tasks.Quiet{At: noon.Add(-6 * time.Minute), Text: "鲸鱼看过结果，没出声：对得上，没什么要补的", Said: "已完成，没有需要补充的。"}}
	tt, _, _, _ := top(t, k)
	if !tt.HasText("已完成，没有需要补充的。") {
		t.Errorf("写着 %q", tt.Texts())
	}
}

func TestAQuietLookShowsLast(t *testing.T) {
	k := tasks.Task{ID: 1, Phase: tasks.Verified, From: tasks.From{Kind: tasks.FromSaid, Text: "写初稿"},
		Quiet: &tasks.Quiet{At: noon.Add(-6 * time.Minute), Text: "鲸鱼看过结果，没出声：对得上，没什么要补的"}}
	tt, now, _, _ := top(t, k)
	texts := tt.Texts()
	if len(texts) < 2 || texts[len(texts)-2] != "鲸鱼看过结果，没出声：对得上，没什么要补的" || texts[len(texts)-1] != "10:18" {
		t.Errorf("写着 %q", texts)
	}
	k.From = tasks.From{}
	now.Set(k)
	tt.Advance(time.Second)
	if !tt.HasText("鲸鱼看过结果，没出声：对得上，没什么要补的") {
		t.Errorf("没有来处时也该有，写着 %q", tt.Texts())
	}
}
