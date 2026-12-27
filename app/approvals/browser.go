package approvals

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Yours 是浏览器里要你自己做的一步：登录、验证、付款。鲸鱼停在那里等你。
type Yours struct {
	SignIn bool   // 是要登录，按钮就写「去登录」
	Taken  bool   // 是你自己接过来的，没有「先不做」，交还就行
	What   string // 鲸鱼说的是什么事，多半空着
}

// YoursCard 画那张卡片。先把窗口拿到前面，你在那里做，回来说一声。
func YoursCard(r Request, desk Desk) {
	kit.Card(func() { yours(r, desk) }).Role(ui.RoleGroup).Label(r.Label())
}

func yours(r Request, desk Desk) {
	y := r.Yours
	went := ui.NewSignal(y.Taken)
	kit.Ask(kit.Yours, about(r), r.Title, nil)
	if y.What != "" {
		kit.Entry(theme.Row, func() {}, func() { ui.Text(y.What).Style(theme.Body, s.Grow(1), s.MinWidth(0)) })
	}
	kit.Entry(theme.Row, func() {}, func() { kit.Plainly(locales.BrowserStepHow) })
	kit.Foot(func() {
		if !y.Taken { // 你自己接过来的，交还就行，没有以后
			Later(r.ID, desk)
		}
		open, done := locales.BrowserGo(), locales.BrowserDone()
		if y.SignIn {
			open = locales.BrowserGoSignIn()
		}
		if y.Taken {
			done = locales.BrowserGiveBack()
		} else {
			kit.Button(locales.BrowserNotNow(), kit.Plain, func() { kit.Tell(locales.CommonFailed(), desk.Deny(r.ID)) })
		}
		// 醒目的那颗是下一步要点的：去之前是去，去过了是做好了。
		ui.DynamicOn(went.Get, func(been bool) {
			first, last := kit.Prominent, kit.Plain
			if been {
				first, last = kit.Plain, kit.Prominent
			}
			kit.Button(open, first, func() {
				err := desk.TakeBrowser(r.Whale)
				kit.Tell(locales.CommonFailed(), err)
				if err == nil {
					went.Set(true)
				}
			})
			kit.Button(done, last, func() { kit.Tell(locales.CommonFailed(), desk.Approve(r.ID)) })
		})
	})
}
