// Package browse 是鲸鱼的浏览器：它此刻在哪个网站，你接过来自己做，做完交还。
package browse

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// State 是一头鲸鱼的浏览器此刻的样子。
type State struct {
	Site string // 在哪个网站，没开着网页就空着
	Held bool   // 在你手上，它碰不到也看不见
}

// Windows 是每头鲸鱼的浏览器。
type Windows interface {
	Of(whale int64) State
	// Show 把窗口拿到前面来看，鲸鱼照样做它的。
	Show(whale int64) error
	// Take 交给你，窗口到前面来。从这一刻起鲸鱼碰不到，也看不见。
	Take(whale int64) error
	// GiveBack 还给鲸鱼，它先重新看一遍再接着做。
	GiveBack(whale int64) error
	Watch(fn func()) (stop func())
}

// Panel 是右栏里的那一组：它在哪个网站，点了看窗口，和一颗「我来」。没开着网页就不出现。
func Panel(ws Windows, whale int64) {
	at := kit.Follow(ws.Watch, func() State { return ws.Of(whale) })
	ui.Show(func() bool { return at.Get().Site != "" }, func() {
		kit.Block(locales.SettingsBrowser(), "", func() {
			kit.Still(theme.Row, func() {
				show := func() string { return locales.BrowserShow(at.Get().Site) }
				kit.RingInside(ui.ButtonBase().Label(show).Tooltip(show).OnClick(func() { kit.Tell(locales.CommonFailed(), ws.Show(whale)) })).Style(s.Direction(s.Vertical), s.Align(s.Start), s.Justify(s.Center), s.Grow(1), s.MinWidth(0)).Children(func() {
					ui.Text(func() string { return at.Get().Site }).Style(theme.Body, theme.OneLine, s.MaxWidth(s.Fill))
					ui.Show(func() bool { return at.Get().Held }, func() { kit.Plainly(locales.BrowserYours) })
				})
				word := func() string {
					if at.Get().Held {
						return locales.BrowserGiveBack()
					}
					return locales.BrowserTake()
				}
				kit.Button(word, kit.Plain, func() {
					do := ws.Take
					if ui.Untrack(at.Get).Held {
						do = ws.GiveBack
					}
					kit.Tell(locales.CommonFailed(), do(whale))
				}).Style(s.AlignSelf(s.Center))
			})
		})
	})
}
