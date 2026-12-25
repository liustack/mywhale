package tasks

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// 一件长活完了以后的下一步：没做成的再做一次，没核对上的再查一遍，做成了的留着下次照做。

// foot 是卡片底下的一排按钮。
func foot(fn func()) {
	kit.Rule(theme.Lead)
	kit.Foot(fn)
}

// wanting 是没做成的原因里，要你给东西才走得下去的那些说法。原因是鲸鱼写的，它跟你说哪种话就用哪种话写，
// 所以两种都认，和界面是什么语言无关。
var wanting = []string{
	"密码", "打不开", "读不了", "损坏", "看不清", "找不到", "没找到", "没有这个文件", "缺", // i18n: 认鲸鱼写的话
	"password", "can't open", "cannot open", "couldn't open", "can't be opened", "can't read", "cannot read", "couldn't read", "can't be read",
	"unreadable", "corrupt", "damaged", "blurry", "illegible", "not found", "can't find", "cannot find", "couldn't find", "no such file", "missing",
}

// lacks 报告它是不是缺一样东西，再做一次也是白做。
func lacks(t Task) bool {
	said := strings.ReplaceAll(strings.ToLower(t.Summary), "’", "'")
	return slices.ContainsFunc(wanting, func(w string) bool { return strings.Contains(said, w) })
}

// again 是没做成的：缺东西的，把光标带到输入框，等你把东西拖进来。不缺的直接再做一次。
func again(t Task, h Hands) {
	if lacks(t) && h.Give != nil {
		foot(func() {
			kit.Button("给它一份新的…", kit.Prominent, func() { h.Give("「" + t.Title + "」照这一份再做：") })
		})
		return
	}
	once(h, "再做一次", kit.Prominent, "「"+t.Title+"」没做成，再做一次。")
}

// recheck 是它说做完了，却有东西没核对上的。
func recheck(t Task, h Hands) {
	var off []string
	for _, e := range t.Evidence {
		if !e.Verified {
			off = append(off, e.Title+"（"+e.Detail+"）")
		}
	}
	if len(off) == 0 {
		return
	}
	once(h, "让它再查一遍", kit.Plain, "「"+t.Title+"」你说做完了，可是这些没核对上："+strings.Join(off, "、")+"。再查一遍，把真做出来的交给我。")
}

// once 是替你跟它说一句的按钮，说出去了就按不了第二下。
func once(h Hands, label string, k kit.Kind, words string) {
	if h.Say == nil {
		return
	}
	said := ui.NewSignal(false)
	foot(func() {
		kit.Button(label, k, func() { said.Set(h.Say(words)) }).Disabled(said.Get)
	})
}

// keep 是核对过的：刚看到一件事做成了，最想要的是下次照做。
func keep(t Task, h Hands) {
	if h.Keep == nil || h.Repeat == nil {
		return
	}
	foot(func() {
		kit.Button("存成技能…", kit.Plain, func() { h.Keep(t) })
		kit.Button("以后定时做…", kit.Plain, func() { h.Repeat(t) })
	})
}
