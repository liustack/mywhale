package notices

import (
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// details 是一类通知说细一点，光看名字猜得到的就没有。
var details = map[Kind]func() string{
	NeedsYou:    locales.NoticesNeedsYouDetail,
	TaskFailed:  locales.NoticesTaskFailedDetail,
	RoutineDone: locales.NoticesRoutineDoneDetail,
	OverLimit:   locales.NoticesOverLimitDetail,
}

// Page 是设置里的通知：哪几类要弹，系统没让弹的话去哪里打开。
func Page(b Bell) *kit.Page {
	at, blocked := ui.NewScrollState(), ui.NewSignal(b.Blocked())
	return &kit.Page{Title: locales.SettingsNotices, Trouble: func() string {
		if blocked.Get() {
			return locales.NoticesNotShowing()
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
		kit.Leaf(at, locales.SettingsNotices(), func() {
			ui.Show(blocked, func() {
				kit.Group("", "", func() {
					kit.Fact("bell.slash", locales.NoticesBlocked(), locales.NoticesBlockedDetail(), func() {
						kit.Button(locales.NoticesOpenSystem(), kit.Plain, func() { kit.Tell(locales.CommonNotOpened(), b.OpenSystem()) })
					})
				})
			})
			kit.Group(locales.NoticesHeading(), locales.NoticesDetail(), func() {
				for i, k := range Kinds {
					if i > 0 {
						kit.Rule(theme.MD)
					}
					detail := ""
					if say := details[k]; say != nil {
						detail = say()
					}
					kit.SwitchRow(Words[k](), detail, func() bool { return !all.Get()[k] }, func(on bool) error { return b.Mute(k, !on) })
				}
			})
		})
	}}
}
