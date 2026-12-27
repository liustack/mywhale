package connectors

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

const chrome = "https://www.google.com/chrome/"

// browsing 是浏览器那一页：没装 Chrome 怎么办，谁能用它，开了会怎样，它的工具收在「更多」里。连得怎么样和它的工具，建了才有。
func (k *Sockets) browsing() {
	// 事实和没装 Chrome 对每头鲸鱼都一样，拿头一头的看。
	of := func() Browser {
		k.beat.Heed()
		if all := k.pod(); len(all) > 0 {
			return k.rack.Browser(all[0].ID)
		}
		return Browser{}
	}
	kit.Leaf(ui.NewScrollState(), locales.SettingsBrowser(), func() {
		ui.DynamicOn(func() bool { return of().NoChrome }, func(missing bool) {
			if missing {
				c := ui.Current()
				kit.Group("", "", func() {
					kit.Fact("exclamationmark.circle", locales.BrowserNoChrome(), locales.BrowserNoChromeMore(), func() {
						ui.Row().Style(s.Gap(theme.SM)).Children(func() {
							kit.Button(locales.CommonTryAgain(), kit.Plain, func() { k.retry(ui.Untrack(k.browser)) })
							kit.Button(locales.BrowserDownload(), kit.Plain, func() { c.OpenURL(chrome) })
						})
					})
				})
				return
			}
			ui.DynamicOn(k.browser, func(id int64) {
				if id != 0 {
					k.link(id, func() string { return "" })
				}
			})
		})
		ui.DynamicOn(k.browser, func(id int64) { k.notes(id, nil) })
		ui.Show(func() bool { k.beat.Heed(); return k.rack.OldLogins() }, func() {
			kit.Group("", "", func() {
				kit.Fact("person.badge.key", locales.BrowserOld(), locales.BrowserOldMore(), func() {
					kit.Button(locales.BrowserOldTrash(), kit.Plain, func() { kit.Tell(locales.CommonFailed(), k.rack.TrashOldLogins()) })
				})
			})
		})
		kit.Group("", "", whales.Access{
			All: k.pod, On: func(whale int64) bool { k.beat.Heed(); return k.rack.Browser(whale).On },
			Set: func(whale int64, on bool) error { return k.rack.SetBrowser(whale, on) },
		}.Row)
		ui.DynamicOn(func() string { return quoted(of().Unasked) }, func(string) {
			b := ui.Untrack(of)
			kit.Group(locales.OnceOnHeading(), "", func() { facts(b) })
		})
		ui.DynamicOn(k.browser, func(id int64) {
			if id != 0 { // 它的工具，试连过才有
				usual := ui.Untrack(func() bool { return k.usual(id) })
				kit.Unfold(ui.NewSignal(!usual), locales.CommonMore(), func() { k.tools(id, true) })
			}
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
	say(len(b.Unasked) > 0, "hand.raised.slash", unasked(b.Unasked))
	say(b.StaysSigned, "person.badge.key", locales.BrowserStays())
	say(b.OwnProfile, "macwindow.on.rectangle", locales.BrowserOwn())
}

// unasked 说哪几个不问，多了只说几个。
func unasked(names []string) string {
	if len(names) > 3 {
		return locales.BrowserUnaskedCount(len(names))
	}
	return locales.BrowserUnasked(quoted(names))
}
