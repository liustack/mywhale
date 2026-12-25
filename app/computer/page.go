package computer

import (
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/theme"
)

// permissions 是两种权限在系统设置里叫什么，要它做什么。
var permissions = map[Permission][2]string{
	Accessibility:   {"辅助功能", "点击和打字要它"},
	ScreenRecording: {"录屏与系统录音", "看屏幕要它"},
}

// Page 是设置里的操作电脑：开了会怎样，权限给谁，开给哪些鲸鱼。
func Page(sw Switch, pod func() []whales.Whale) *kit.Page {
	at, beat := ui.NewScrollState(), kit.NewBeat()
	of := func(whale int64) Use { beat.Heed(); return sw.Computer(whale) }
	return &kit.Page{Title: func() string { return "操作电脑" }, Follow: func() { beat.Follow(sw.Watch) }, Body: func() {
		// 事实对每头鲸鱼都一样，拿头一头的看。
		any := func() Use {
			if all := pod(); len(all) > 0 {
				return of(all[0].ID)
			}
			return Use{}
		}
		kit.Leaf(at, "操作电脑", func() {
			ui.DynamicOn(func() [2]string { u := any(); return [2]string{u.Helper, u.Needs} }, func([2]string) {
				u := ui.Untrack(any)
				if !u.Supported {
					kit.Group("", "", func() {
						kit.Fact("exclamationmark.circle", "这台电脑的系统太旧，开不了", "要 macOS "+u.Needs+" 或更新的。", nil)
					})
				}
				kit.Group("开了以后", "", func() { facts(u) })
				if u.Supported {
					rights(sw, u)
				}
			})
			kit.Group("开给哪些鲸鱼", "", func() {
				whales.Sharing{
					All: pod, On: func(whale int64) bool { return of(whale).On },
					Set: sw.Set, Locked: func() bool { return !any().Supported },
					Mark: func(whale int64) kit.Mark {
						if of(whale).Pending { // 关掉也要等，换上之前它还动得了
							return kit.Mark{Text: kit.NextTalk}
						}
						return kit.Mark{}
					},
				}.View()
			})
		})
	}}
}

func facts(u Use) {
	kit.Fact("cursorarrow.click", "它看得到你的屏幕，能点、能打字", "用的是你自己的应用，和你坐在电脑前做的一样。", nil)
	if u.AsksPerApp {
		kit.Rule(theme.Lead)
		kit.Fact("questionmark.bubble", "头一次动每个应用之前，会在对话里问你", "答应的时候可以让它记住，以后就不再问。", nil)
	}
	if u.RunsCode {
		kit.Rule(theme.Lead)
		kit.Fact("hand.raised.slash", "答应了一个应用，里面的每一步都不再问", "它现写程序来操作，在 mywhale 外面单独跑。点哪里、填什么，不会再给你看。", nil)
	}
}

// rights 是系统权限。给的是另一个程序，给没给这里查不到，都照实说。
func rights(sw Switch, u Use) {
	kit.Group("要你在系统设置里给的权限", "这里查不到你给没给。没给的话它动手会失败，会在对话里告诉你。", func() {
		kit.Fact("person.badge.shield.checkmark", "给「"+u.Helper+"」，不是给 mywhale", "动手的是它，DeepSeek Harness 带的一个程序。列表里认准这个名字。", nil)
		for _, p := range u.Permissions {
			kit.Rule(theme.Lead)
			kit.Entry(theme.RowTall, func() {}, func() {
				kit.Two(func() { ui.Text(permissions[p][0]).Style(theme.Body) }, func() { ui.Text(permissions[p][1]).Style(theme.Note) })
				kit.SmallButton("去打开", func() { kit.Tell("没打开", sw.OpenSettings(p)) }).Label("去打开" + permissions[p][0])
			})
		}
	})
}
