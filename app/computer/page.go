package computer

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// rows 是要你允许的两样，各叫什么，要它做什么。
var rows = []struct {
	permission Permission
	icon       string
	name, why  func() string
}{
	{Control, kit.SymComputer, locales.ComputerControl, locales.ComputerControlWhy},
	{Screen, kit.SymScreen, locales.ComputerScreen, locales.ComputerScreenWhy},
}

// Page 是连接器窗口里的操作电脑：一个开关，开了以后还差哪两样，和打开之前要知道的事。
// 谁能用收在「更多」里，单独关掉过哪一头，一打开就摊开着。
func Page(sw Switch, pod func() []whales.Whale) {
	beat := kit.NewBeat()
	beat.Follow(sw.Watch)
	use := func() Use { beat.Heed(); return sw.Computer() }
	access := whales.Access{
		All: pod, Everyone: func() bool { return use().Everyone }, SetEveryone: sw.SetEveryone,
		On: func(whale int64) bool { return use().Has(whale) }, Set: sw.LetWhale,
	}
	kit.Leaf(ui.NewScrollState(), locales.SettingsComputer(), func() {
		ui.DynamicOn(func() [2]bool { u := use(); return [2]bool{u.Supported, u.Usable} }, func([2]bool) {
			switch u := ui.Untrack(use); {
			case !u.Supported:
				kit.Group("", "", func() {
					kit.Fact(kit.SymTrouble, locales.ComputerTooOld(), locales.ComputerTooOldMore(u.Needs), nil)
				})
			case !u.Usable:
				kit.Group("", "", func() {
					kit.Fact(kit.SymTrouble, locales.ComputerUnusable(), locales.ComputerUnusableMore(), nil)
				})
			default:
				switches(sw, use, access)
				ui.Show(func() bool { return use().On }, func() { rights(sw, use) })
			}
		})
		trusted(sw, use)
		kit.Group(locales.OnceOnHeading(), "", facts)
		ui.Show(func() bool { u := use(); return u.Open() && u.On }, func() {
			kit.Unfold(ui.NewSignal(!ui.Untrack(access.Usual)), locales.CommonMore(), func() { kit.Group("", "", access.Row) })
		})
	})
}

// Offer 是对话里那张卡片：鲸鱼要操作这台电脑，却用不了。
func Offer(sw Switch, whale int64, open func(), goOn func() error) {
	beat := kit.NewBeat()
	beat.Follow(sw.Watch)
	kit.Lead(kit.SymComputer, locales.ComputerSwitch(), locales.OfferComputerReady(), func() kit.Lack {
		beat.Heed()
		switch u := sw.Computer(); {
		case !u.Open():
			return kit.Lack{Why: locales.ComputerUnusable(), Act: locales.NoticesLook()}
		case !u.On:
			return kit.Lack{Why: locales.OfferComputerOff(), Flip: true}
		case !u.Has(whale):
			return kit.Lack{Why: locales.OfferLeftOut(), Act: locales.NoticesLook()}
		case u.Lacks():
			return kit.Lack{Why: locales.OfferComputerBarred(), Act: locales.ComputerAllow()}
		case u.Control == Looking, u.Control == Unknown, u.Screen == Looking, u.Screen == Unknown:
			return kit.Lack{Why: locales.ComputerUnknown(), Act: locales.NoticesLook()}
		}
		return kit.Lack{}
	}, open, kit.Turn{On: func() error { return sw.Set(true) }, GoOn: goOn})
}

func switches(sw Switch, use func() Use, access whales.Access) {
	kit.Group("", "", func() {
		kit.Setting(locales.ComputerSwitch(), func() string {
			switch u := use(); {
			case u.Pending:
				return kit.NextTalk()
			case u.On && !access.Usual():
				return access.Words()
			}
			return locales.ComputerSwitchMore()
		}, func() { kit.Switch(func() bool { return use().On }, locales.ComputerSwitch(), sw.Set) })
	})
}

// rights 是要你允许的两样。给了一样，那一行自己变成「好了」，不用回来点什么。
func rights(sw Switch, use func() Use) {
	kit.NewBeat().Follow(sw.Look) // 画着这一组的时候才去问系统
	ui.DynamicOn(func() string {
		if u := use(); u.Control == All || u.Control == Looking { // 给过了就不用再吓人
			return ""
		}
		return Before(ui.Untrack(use).System)
	}, func(before string) {
		kit.Group(locales.ComputerRights(), before, func() {
			for _, r := range rows {
				right(sw, r.permission, r.icon, r.name(), r.why(), func() Grant { return use().grant(r.permission) }, func() string { return How(ui.Untrack(use).System, r.permission) })
			}
		})
	})
}

func right(sw Switch, p Permission, icon, name, why string, now func() Grant, how func() string) {
	kit.Entry(theme.RowTall, func() { kit.Icon(icon, theme.IconRow, theme.Secondary) }, func() {
		kit.Two(func() { ui.Text(name).Style(theme.Body) }, func() {
			ui.Text(func() string {
				switch now() {
				case Some:
					return locales.ComputerSome()
				case Unknown:
					return locales.ComputerUnknown()
				}
				return why
			}).Style(theme.Note, s.LineHeight(theme.LeadPassage))
		})
		ui.DynamicOn(now, func(g Grant) {
			switch g {
			case Looking:
				kit.Mark{Text: locales.ComputerLooking(), Busy: true}.Show()
			case All:
				kit.Mark{Text: locales.ComputerAllowed(), Done: true}.Show()
			default:
				kit.Button(locales.ComputerAllow(), kit.Plain, func() {
					way := how() // 界面上的东西在这里读好，旁边那个协程不碰
					kit.Away(locales.CommonNotOpened(), func() error { return sw.Allow(p, way) })
				}).Label(locales.ComputerAllowNamed(name))
			}
		})
	})
}

// trusted 是你说过「以后不问」的应用，一个一个拿得掉。开关关着也列着，再打开时它们还算数。
func trusted(sw Switch, use func() Use) {
	ui.Show(func() bool { return len(use().Apps) > 0 }, func() {
		kit.Group(locales.ComputerTrusted(), locales.ComputerTrustedMore(), func() {
			ui.For(func() []App { return use().Apps }, func(a App) int64 { return a.ID }, func(a App) {
				kit.Setting(a.Name, func() string { return "" }, func() {
					kit.TakeOut(a.Name, func() {
						if err := sw.TakeBack(a.ID); err != nil {
							kit.Tell(locales.CommonNotChanged(), err)
						}
					})
				})
			})
		})
	})
}

// facts 是打开之前要知道的几件事，后果最重的排第一。
func facts() {
	kit.Fact(kit.SymUnasked, locales.ComputerAnything(), locales.ComputerAnythingMore(), nil)
	kit.Fact(kit.SymQuestion, locales.ComputerAsks(), locales.ComputerAsksMore(), nil)
	kit.Fact(kit.SymPointer, locales.ComputerMouse(), locales.ComputerMouseMore(), nil)
	kit.Fact(kit.SymComputer, locales.ComputerSees(), locales.ComputerSeesMore(), nil)
	kit.Fact(kit.SymNever, locales.ComputerNever(), locales.ComputerNeverMore(), nil)
}
