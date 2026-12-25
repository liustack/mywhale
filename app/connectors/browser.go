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

// browsing 是浏览器那一页：没装 Chrome 怎么办，谁开着它，开了会怎样。连得怎么样和它的工具，建了才有。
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
		whales.Holders(func() []string {
			return whales.Names(k.pod(), func(whale int64) bool { k.beat.Heed(); return k.rack.Browser(whale).On })
		}, func() []string { return k.in(k.browser(), Waiting)() })
		ui.DynamicOn(func() string { b := of(); return quoted(b.Unasked) + needs(b) }, func(string) {
			b := ui.Untrack(of)
			kit.Group(locales.OnceOnHeading(), needs(b), func() { facts(b) })
		})
		ui.DynamicOn(k.browser, func(id int64) {
			if id != 0 {
				k.tools(id, true)
			}
		})
	})
}

// Heaviest 是开了浏览器最重的后果，写在开关底下。
func Heaviest(b Browser) string {
	if len(b.Unasked) > 0 {
		return locales.BrowserUnasked(unasked(b.Unasked))
	}
	return locales.BrowserDetailAsk()
}

// facts 是打开之前要知道的几件事。
func facts(b Browser) {
	first := true
	say := func(on bool, icon, title, detail string) {
		if !on {
			return
		}
		if !first {
			kit.Rule(theme.Lead)
		}
		first = false
		kit.Fact(icon, title, detail, nil)
	}
	say(len(b.Unasked) == 0, "hand.raised", locales.BrowserDetailAsk(), locales.BrowserDetailAskMore())
	say(len(b.Unasked) > 0, "hand.raised.slash", locales.BrowserUnasked(unasked(b.Unasked)), locales.BrowserUnaskedMore())
	say(b.StaysSigned, "person.badge.key", locales.BrowserStays(), locales.BrowserStaysMore())
	say(b.OwnProfile, "macwindow.on.rectangle", locales.BrowserOwn(), locales.BrowserOwnMore())
}

// unasked 说哪几个不问，多了只说几个。
func unasked(names []string) string {
	if len(names) > 3 {
		return locales.BrowserUnaskedCount(len(names))
	}
	return quoted(names)
}

// needs 是用它之前这台电脑上要有什么。
func needs(b Browser) string {
	if !b.Downloads {
		return ""
	}
	return locales.BrowserNeeds()
}
