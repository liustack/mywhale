package computer

import (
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

// Page 是设置里的操作电脑：开了会怎样，权限给谁，开给哪些鲸鱼。
func Page(sw Switch, pod func() []whales.Whale) *kit.Page {
	at, beat := ui.NewScrollState(), kit.NewBeat()
	of := func(whale int64) Use { beat.Heed(); return sw.Computer(whale) }
	return &kit.Page{Title: locales.SettingsComputer, Follow: func() { beat.Follow(sw.Watch) }, Body: func() {
		// 事实对每头鲸鱼都一样，拿头一头的看。
		any := func() Use {
			if all := pod(); len(all) > 0 {
				return of(all[0].ID)
			}
			return Use{}
		}
		kit.Leaf(at, locales.SettingsComputer(), func() {
			ui.DynamicOn(func() [2]string { u := any(); return [2]string{u.Helper, u.Needs} }, func([2]string) {
				u := ui.Untrack(any)
				if !u.Supported {
					kit.Group("", "", func() {
						kit.Fact("exclamationmark.circle", locales.ComputerTooOld(), locales.ComputerTooOldMore(u.Needs), nil)
					})
				}
				kit.Group(locales.OnceOnHeading(), "", func() { facts(u) })
				if u.Supported {
					rights(sw, u)
				}
			})
			kit.Group(locales.ConnectorsWho(), "", func() {
				whales.Sharing{
					All: pod, On: func(whale int64) bool { return of(whale).On },
					Set: sw.Set, Locked: func() bool { return !any().Supported },
					Mark: func(whale int64) kit.Mark {
						if of(whale).Pending { // 关掉也要等，换上之前它还动得了
							return kit.Mark{Text: kit.NextTalk()}
						}
						return kit.Mark{}
					},
				}.View()
			})
		})
	}}
}

// Heaviest 是开了它最重的后果，写在开关底下。系统太旧开不了的，换成要多新。
func Heaviest(u Use) string {
	if !u.Supported {
		return locales.ComputerTooOldMore(u.Needs)
	}
	return locales.ComputerWarning()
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
				kit.SmallButton(locales.ComputerOpen(), func() { kit.Tell(locales.CommonNotOpened(), sw.OpenSettings(p)) }).Label(locales.ComputerOpenNamed(permissions[p].name()))
			})
		}
	})
}
