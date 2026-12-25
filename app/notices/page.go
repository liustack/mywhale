package notices

import (
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// details 是一类通知说细一点，光看名字猜得到的就没有。
var details = map[Kind]string{
	NeedsYou:    "要你批准、回答或者看一眼。不弹的话，它会一直等着",
	TaskFailed:  "停在半路或者出了错",
	RoutineDone: "到点自己跑的那些，跑完说一声",
	OverLimit:   "没你看着的时候花满了，活停在那",
}

// Page 是设置里的通知：哪几类要弹，系统没让弹的话去哪里打开。
func Page(b Bell) *kit.Page {
	at, blocked := ui.NewScrollState(), ui.NewSignal(b.Blocked())
	return &kit.Page{Title: func() string { return "通知" }, Trouble: func() string {
		if blocked.Get() {
			return "弹不出"
		}
		return ""
	}, Follow: func() {
		c := ui.Current()
		again := func() { c.Post(func() { blocked.Set(b.Blocked()) }) }
		ui.OnCleanup(b.Watch(again))
		again() // 关着的时候可能变了
	}, Body: func() {
		all := kit.Follow(b.Watch, func() map[Kind]bool {
			out := map[Kind]bool{}
			for _, k := range Kinds {
				out[k] = b.Muted(k)
			}
			return out
		})
		kit.Leaf(at, "通知", func() {
			ui.Show(blocked, func() {
				kit.Group("", "", func() {
					kit.Fact("bell.slash", "系统没让 mywhale 弹通知", "窗口不在眼前时，有事等你也不会提醒。去系统设置里允许它，弹成一次这条就收走。", func() {
						kit.SmallButton("打开系统设置", func() { kit.Tell("没打开", b.OpenSystem()) })
					})
				})
			})
			kit.Group("什么时候弹通知", "你正看着那头鲸鱼的时候不弹。", func() {
				for i, k := range Kinds {
					if i > 0 {
						kit.Rule(theme.MD)
					}
					kit.SwitchRow(Words[k], details[k], func() bool { return !all.Get()[k] }, func(on bool) error { return b.Mute(k, !on) })
				}
			})
		})
	}}
}
