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

// BrowserPage 是浏览器那一页：开了会怎样，开给谁，没装 Chrome 怎么办。
func (k *Sockets) BrowserPage() *kit.Page {
	id := func() int64 {
		all := k.all()
		if i := slices.IndexFunc(all, func(c Connector) bool { return c.Browser }); i >= 0 {
			return all[i].ID
		}
		return 0
	}
	// 事实和没装 Chrome 对每头鲸鱼都一样，拿头一头的看。
	of := func() Browser {
		k.beat.Heed()
		if all := k.pod(); len(all) > 0 {
			return k.rack.Browser(all[0].ID)
		}
		return Browser{}
	}
	return &kit.Page{Title: func() string { return locales.SettingsBrowser() }, Trouble: func() string { return k.sick(true) }, Body: func() {
		kit.Leaf(k.web, locales.SettingsBrowser(), func() {
			ui.Show(func() bool { return of().NoChrome }, func() {
				c := ui.Current()
				kit.Group("", "", func() {
					kit.Fact("exclamationmark.circle", locales.BrowserNoChrome(), locales.BrowserNoChromeMore(), func() {
						ui.Row().Style(s.Gap(theme.SM)).Children(func() {
							kit.SmallButton(locales.CommonTryAgain(), func() { k.retry(ui.Untrack(id)) })
							kit.SmallButton(locales.BrowserDownload(), func() { c.OpenURL(chrome) })
						})
					})
				})
			})
			kit.Group(locales.OnceOnHeading(), "", func() {
				ui.DynamicOn(func() string { return quoted(of().Unasked) }, func(string) { facts(ui.Untrack(of)) })
			})
			kit.Group(locales.ConnectorsWho(), "", func() {
				whales.Sharing{
					All: k.pod, On: func(whale int64) bool { k.beat.Heed(); return k.rack.Browser(whale).On },
					Set:  func(whale int64, on bool) error { return k.rack.SetBrowser(whale, on) },
					Mark: func(whale int64) kit.Mark { return k.mark(k.use(id(), whale)) },
				}.View()
			})
			ui.DynamicOn(id, func(id int64) {
				if id == 0 {
					return
				}
				ui.Show(func() bool { return !of().NoChrome }, func() { kit.Group(locales.ConnectorsHow(), needs(ui.Untrack(of)), func() { k.status(id) }) })
				k.tools(id, true)
			})
		})
	}}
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
