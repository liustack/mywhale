// Package browse 是鲸鱼的浏览器：它此刻在哪个网站，你接过来自己做，做完交还。
package browse

import (
	"image"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Doing 是它在网页上的这一刻在做哪一类事。
type Doing string

const (
	Opening   Doing = "open"
	Reading   Doing = "read"
	Clicking  Doing = "click"
	Typing    Doing = "type"
	Picking   Doing = "pick"
	Keying    Doing = "key"
	Answering Doing = "answer"
	Waiting   Doing = "wait"
)

// doings 是每一类事还没做成和做成了各怎么说。
var doings = map[Doing][2]func() string{
	Opening: {locales.BrowserOpening, locales.BrowserOpened}, Reading: {locales.BrowserReading, locales.BrowserReading},
	Clicking: {locales.BrowserClickingBare, locales.BrowserClickedBare}, Typing: {locales.BrowserTyping, locales.BrowserTyped},
	Picking: {locales.BrowserPicking, locales.BrowserPicked}, Keying: {locales.BrowserKeying, locales.BrowserKeyed},
	Answering: {locales.BrowserAnswering, locales.BrowserAnswered}, Waiting: {locales.BrowserWaiting, locales.BrowserWaiting},
}

// State 是一头鲸鱼的浏览器此刻的样子。
type State struct {
	Site    string // 在哪个网站，没开着网页就空着
	Held    bool   // 在你手上，它碰不到也看不见
	Working bool   // 它正在用
	Doing   Doing  // 空着就是说不上来
	Words   string // 要点的那颗按钮上写着什么
	Done    bool   // Doing 做成了
	Changes int64  // 网页可能变过几次
}

// Line 是胶囊和左栏里的那一句，没在用就空着。
func (a State) Line() string {
	if !a.busy() {
		return ""
	}
	return locales.BrowserUsing(a.Site)
}

func (a State) busy() bool { return a.Working && !a.Held && a.Site != "" }

// step 是网站底下的那一句：它在做哪一步，说不上来就空着。
func (a State) step() string {
	say, ok := doings[a.Doing]
	switch {
	case !a.busy() || !ok:
		return ""
	case a.Doing == Clicking && a.Words != "" && a.Done:
		return locales.BrowserClicked(a.Words)
	case a.Doing == Clicking && a.Words != "":
		return locales.BrowserClicking(a.Words)
	case a.Done:
		return say[1]()
	}
	return say[0]()
}

// Windows 是每头鲸鱼的浏览器。
type Windows interface {
	Of(whale int64) State
	// View 是网页此刻的样子，叫一次拍一张，要等一会儿。窗口看不看得见都行。
	// 登录和付款的页、在你手上的时候、它没在用的时候是 nil。
	View(whale int64) (image.Image, error)
	// Show 把窗口拿到前面来看，鲸鱼照样做它的。
	Show(whale int64) error
	// Take 交给你，窗口到前面来。从这一刻起鲸鱼碰不到，也看不见。
	Take(whale int64) error
	// GiveBack 还给鲸鱼，它先重新看一遍再接着做。
	GiveBack(whale int64) error
	Watch(fn func()) (stop func())
}

// every 是右栏里的画面隔多久换一张。鲸鱼每动一下另外换一次。
const every = 3 * time.Second

// Panel 是右栏里的那一组：它在哪个网站，这一步在做什么，网页的画面，点了看窗口，和一颗「我来」。没开着网页就不出现。
// showing 是这一组此刻看不看得见，看不见就不拍。
func Panel(ws Windows, whale int64, showing func() bool) {
	at := kit.Follow(ws.Watch, func() State { return ws.Of(whale) })
	page := watch(ws, whale, at.Get, showing)
	show := func() { kit.Tell(locales.CommonFailed(), ws.Show(whale)) }
	window := func() string { return locales.BrowserShow(at.Get().Site) }
	two := func() bool { return at.Get().Held || at.Get().step() != "" }
	ui.Show(func() bool { return at.Get().Site != "" }, func() {
		kit.Block(locales.SettingsBrowser(), "", func() {
			kit.Still(theme.Row, func() {
				kit.RingInside(ui.ButtonBase().Label(window).Tooltip(window).OnClick(show)).Style(s.Direction(s.Vertical), s.Align(s.Start), s.Justify(s.Center), s.Grow(1), s.MinWidth(0), s.Gap(theme.Hair)).Children(func() {
					ui.Text(func() string { return at.Get().Site }).Style(theme.Body, theme.OneLine, s.MaxWidth(s.Fill))
					ui.Show(func() bool { return at.Get().Held }, func() { kit.Plainly(locales.BrowserYours) }, func() {
						ui.Show(func() bool { return at.Get().step() != "" }, func() {
							ui.Text(func() string { return at.Get().step() }).Style(theme.Note, theme.OneLine, s.MaxWidth(s.Fill))
						})
					})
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
			}).Style(kit.TallWhen(two))
			page.Draw(func() string { return locales.BrowserPicture(at.Get().Site) }, window, show)
		})
	})
}

// watch 是网页的画面：看得见、鲸鱼又在用的时候，它动一下拍一张，不动也隔一会儿拍一张。别的时候一张都不拍，也不留。
func watch(ws Windows, whale int64, at func() State, showing func() bool) *kit.Glance {
	page, c := kit.NewGlance(), ui.Current()
	type turn struct {
		site    string // 空着就是不拍
		changes int64
	}
	again, failed := func() {}, false // again 收回排着的下一张
	var look func()
	look = func() {
		page.Fetch(func() (image.Image, error) { return ws.View(whale) }, func(err error) {
			if err != nil && failed {
				page.Clear() // 一次没拍成多半是网页正在换，两次就说不准原来那张还对不对了
			}
			failed = err != nil
			again = c.After(every, look)
		})
	}
	turned := func(now, was turn) {
		again()
		if now.site != was.site { // 换了网站，旧的画面不留着
			page.Clear()
			failed = false
		}
		if now.site != "" {
			look()
		}
	}
	now := func() turn {
		if s := at(); s.busy() && showing() {
			return turn{s.Site, s.Changes}
		}
		return turn{}
	}
	turned(ui.Untrack(now), turn{})
	ui.Watch(now, turned)
	ui.OnCleanup(func() { again() })
	return page
}
