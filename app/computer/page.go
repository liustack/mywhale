package computer

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// permissions 是两种权限在系统设置里叫什么，要它做什么。
var permissions = map[Permission]struct{ name, why func() string }{
	Accessibility:   {locales.ComputerAccessibility, locales.ComputerAccessibilityWhy},
	ScreenRecording: {locales.ComputerScreen, locales.ComputerScreenWhy},
}

// Page 是连接器窗口里的操作电脑：谁能用它，开了会怎样，权限给谁。
func Page(sw Switch, pod func() []whales.Whale) {
	beat := kit.NewBeat()
	beat.Follow(sw.Watch)
	of := func(whale int64) Use { beat.Heed(); return sw.Computer(whale) }
	// 事实对每头鲸鱼都一样，拿头一头的看。
	any := func() Use {
		if all := pod(); len(all) > 0 {
			return of(all[0].ID)
		}
		return Use{}
	}
	kit.Leaf(ui.NewScrollState(), locales.SettingsComputer(), func() {
		ui.Show(func() bool { return !any().Supported }, func() {
			kit.Group("", "", func() {
				kit.Fact("exclamationmark.circle", locales.ComputerTooOld(), locales.ComputerTooOldMore(ui.Untrack(any).Needs), nil)
			})
		})
		pending := func() []string { return whales.Names(pod(), func(id int64) bool { return of(id).Pending }) }
		ui.Show(func() bool { return len(pending()) > 0 }, func() {
			kit.Group("", "", func() {
				kit.Still(theme.Row, func() {
					ui.Text(func() string { return kit.Named(locales.AccessNextTalk, kit.List(pending()...)) }).Style(theme.Body, s.MinWidth(0))
				})
			})
		})
		kit.Group("", "", whales.Access{
			All: pod, On: func(id int64) bool { return of(id).On }, Set: sw.Set,
			Locked: func() bool { return !any().Supported },
		}.Row)
		ui.DynamicOn(func() [2]string { u := any(); return [2]string{u.Helper, u.Needs} }, func([2]string) {
			u := ui.Untrack(any)
			kit.Group(locales.OnceOnHeading(), "", func() { facts(u) })
			if u.Supported {
				rights(sw, u)
			}
		})
	})
}

// facts 是打开之前要知道的几件事，后果最重的排第一。
func facts(u Use) {
	if u.RunsCode {
		kit.Fact("hand.raised.slash", locales.ComputerAnything(), locales.ComputerAnythingMore(), nil)
		kit.Rule(theme.Lead)
	}
	if u.AsksPerApp {
		kit.Fact("questionmark.bubble", locales.ComputerAsks(), locales.ComputerAsksMore(), nil)
		kit.Rule(theme.Lead)
	}
	kit.Fact("cursorarrow.click", locales.ComputerSees(), locales.ComputerSeesMore(), nil)
}

// rights 是系统权限。给的是另一个程序，给没给这里查不到，都照实说。
func rights(sw Switch, u Use) {
	kit.Group(locales.ComputerRights(), locales.ComputerRightsDetail(), func() {
		kit.Fact("person.badge.shield.checkmark", locales.ComputerHelper(u.Helper), locales.ComputerHelperMore(), nil)
		for _, p := range u.Permissions {
			kit.Rule(theme.Lead)
			kit.Entry(theme.RowTall, func() {}, func() {
				kit.Two(func() { ui.Text(permissions[p].name()).Style(theme.Body) }, func() { ui.Text(permissions[p].why()).Style(theme.Note) })
				kit.Button(locales.CommonOpenSettings(), kit.Plain, func() { kit.Tell(locales.CommonNotOpened(), sw.OpenSettings(p)) }).Label(locales.ComputerOpenNamed(permissions[p].name()))
			})
		}
	})
}
