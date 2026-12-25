package connectors

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/whales"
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
	return &kit.Page{Title: func() string { return "浏览器" }, Trouble: func() string { return k.sick(true) }, Body: func() {
		kit.Leaf(k.web, "浏览器", func() {
			ui.Show(func() bool { return of().NoChrome }, func() {
				c := ui.Current()
				kit.Group("", "", func() {
					kit.Fact("exclamationmark.circle", "这台电脑没装 Google Chrome", "鲸鱼的浏览器用的是它。装好以后再试一次。", func() {
						ui.Row().Style(s.Gap(theme.SM)).Children(func() {
							kit.SmallButton("再试一次", func() { k.retry(ui.Untrack(id)) })
							kit.SmallButton("去下载", func() { c.OpenURL(chrome) })
						})
					})
				})
			})
			kit.Group("开了以后", "", func() {
				ui.DynamicOn(func() string { return quoted(of().Unasked) }, func(string) { facts(ui.Untrack(of)) })
			})
			kit.Group("开给哪些鲸鱼", "", func() {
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
				ui.Show(func() bool { return !of().NoChrome }, func() { kit.Group("怎么连", needs(ui.Untrack(of)), func() { k.status(id) }) })
				k.tools(id, true)
			})
		})
	}}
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
	say(len(b.Unasked) == 0, "hand.raised", "点什么、填什么，每次先问你", "包括提交表单、发帖、下单。不想每一步都问，把下面的「打开网页」「点一下」「打字」「填表单」改成直接用。")
	say(len(b.Unasked) > 0, "hand.raised.slash", unasked(b.Unasked)+"不会先问你", "提交表单、发帖、下单也可能用到。想先看一眼的，在下面改回先问我。")
	say(b.StaysSigned, "person.badge.key", "你在它的窗口里登录过的网站，会一直登着", "它能用你的身份在那些网站上做事。不想给的，别在它的窗口里登。")
	say(b.OwnProfile, "macwindow.on.rectangle", "用的是它自己的浏览器资料", "看不到你平时那个浏览器里的登录和历史。每头鲸鱼各用各的。")
}

// unasked 说哪几个不问，多了只说几个。
func unasked(names []string) string {
	if len(names) > 3 {
		return kit.Count1(len(names)) + " 个能改东西的工具"
	}
	return quoted(names)
}

// needs 是用它之前这台电脑上要有什么。
func needs(b Browser) string {
	if !b.Downloads {
		return ""
	}
	return "第一次用要下载一点东西，这台电脑上还要有 Google Chrome 和 Node.js。"
}
