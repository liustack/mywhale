package connectors

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

const chrome = "https://www.google.com/chrome/"

// browsing 是浏览器那一页，和操作电脑那一页一个样子：一个开关，开了以后连得怎么样，和打开之前要知道的事。
// 谁能用和它的工具收在「更多」里，有哪一样不是默认的样子，一打开就摊开着。
func (k *Sockets) browsing() {
	// 事实对每头鲸鱼都一样，拿头一头的看。
	of := func() Browser {
		k.beat.Heed()
		if all := k.pod(); len(all) > 0 {
			return k.rack.Browser(all[0].ID)
		}
		return Browser{}
	}
	access := whales.Access{
		All: k.pod, Everyone: func() bool { c, _ := k.find(k.browser()); return c.Everyone }, SetEveryone: k.rack.SetBrowser,
		On:  func(whale int64) bool { return k.use(k.browser(), whale).State != Off },
		Set: func(whale int64, on bool) error { return k.rack.SetForWhale(ui.Untrack(k.browser), whale, on) },
	}
	// 从前是一头一头开的，有一头能用就算开着，关了才是真的都关了。
	on := func() bool {
		return access.Everyone() || slices.ContainsFunc(k.pod(), func(w whales.Whale) bool { return access.On(w.ID) })
	}
	kit.Leaf(ui.NewScrollState(), locales.SettingsBrowser(), func() {
		kit.Group("", "", func() {
			kit.Setting(locales.BrowserSwitch(), func() string {
				switch {
				case len(k.in(k.browser(), Waiting)()) > 0:
					return kit.NextTalk()
				case on() && !access.Usual():
					return access.Words()
				}
				return locales.ComputerSwitchMore()
			}, func() { kit.Switch(on, locales.BrowserSwitch(), k.rack.SetBrowser) })
		})
		ui.Show(on, func() {
			ui.DynamicOn(func() bool { return of().NoChrome }, func(missing bool) {
				if missing {
					k.noChrome()
					return
				}
				id := ui.Untrack(k.browser)
				k.link(id, func() string { return "" })
				k.notes(id, true)
			})
		})
		ui.Show(func() bool { k.beat.Heed(); return k.rack.OldLogins() }, func() {
			kit.Group("", "", func() {
				kit.Fact("person.badge.key", locales.BrowserOld(), locales.BrowserOldMore(), func() {
					kit.Button(locales.BrowserOldTrash(), kit.Plain, func() { kit.Tell(locales.CommonFailed(), k.rack.TrashOldLogins()) })
				})
			})
		})
		ui.DynamicOn(func() string { return browserTools.quoted(of().Unasked) }, func(string) {
			b := ui.Untrack(of)
			kit.Group(locales.OnceOnHeading(), "", func() { facts(b) })
		})
		ui.Show(on, func() {
			id := ui.Untrack(k.browser)
			usual := ui.Untrack(func() bool { return access.Usual() && k.usual(id) })
			kit.Unfold(ui.NewSignal(!usual), locales.CommonMore(), func() {
				kit.Group("", "", access.Row)
				k.tools(id)
			})
		})
	})
}

// noChrome 是哪个浏览器都没装，装好再试。
func (k *Sockets) noChrome() {
	c := ui.Current()
	kit.Group("", "", func() {
		kit.Fact("exclamationmark.circle", locales.BrowserNoChrome(), locales.BrowserNoChromeMore(), func() {
			ui.Row().Style(s.Gap(theme.SM)).Children(func() {
				kit.Button(locales.CommonTryAgain(), kit.Plain, func() { k.retry(ui.Untrack(k.browser)) })
				kit.Button(locales.BrowserDownload(), kit.Plain, func() { c.OpenURL(chrome) })
			})
		})
	})
}

// facts 是打开之前要知道的几件事，一件一句。
func facts(b Browser) {
	first := true
	say := func(on bool, icon, what string) {
		if !on {
			return
		}
		if !first {
			kit.Rule(theme.Lead)
		}
		first = false
		kit.Fact(icon, what, "", nil)
	}
	say(len(b.Unasked) == 0, "hand.raised", locales.BrowserDetailAsk())
	say(len(b.Unasked) > 0, "hand.raised.slash", unasked(b.Unasked, browserTools))
	say(b.StaysSigned, "person.badge.key", locales.BrowserStays())
	say(b.OwnProfile, "macwindow.on.rectangle", locales.BrowserOwn())
}

// unasked 说哪几个不问，多了只说几个。
func unasked(names []string, called named) string {
	if len(names) > 3 {
		return locales.BrowserUnaskedCount(len(names))
	}
	return locales.BrowserUnasked(called.quoted(names))
}
