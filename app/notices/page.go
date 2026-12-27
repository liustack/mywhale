package notices

import (
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// details 是一类通知说细一点，光看名字猜得到的就没有。
var details = map[Kind]func() string{NeedsYou: locales.NoticesNeedsYouDetail, RoutineDone: locales.NoticesRoutineDoneDetail}

// Group 是设置里的一组：哪几类要弹。系统没让弹的时候，最上面多一行，说去哪里打开。
func Group(b Bell) {
	type now struct {
		blocked bool
		muted   map[Kind]bool
	}
	have := kit.Follow(b.Watch, func() now {
		n := now{b.Blocked(), map[Kind]bool{}}
		for _, k := range Kinds {
			n.muted[k] = b.Muted(k)
		}
		return n
	})
	kit.Group(locales.NoticesHeading(), locales.NoticesDetail(), func() {
		ui.Show(func() bool { return have.Get().blocked }, func() {
			kit.Setting(locales.NoticesBlocked(), locales.NoticesBlockedDetail, func() {
				kit.Button(locales.CommonOpenSettings(), kit.Plain, func() { kit.Tell(locales.CommonNotOpened(), b.OpenSystem()) })
			})
			kit.Rule(theme.MD)
		})
		for i, k := range Kinds {
			if i > 0 {
				kit.Rule(theme.MD)
			}
			detail := ""
			if say := details[k]; say != nil {
				detail = say()
			}
			kit.SwitchRow(Words[k](), detail, func() bool { return !have.Get().muted[k] }, func(on bool) error { return b.Mute(k, !on) })
		}
	})
}
