package spending

import (
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
)

// Widen 是放宽今天上限的那颗按钮，挑一档就放宽，因为它停下的一律接着做。今天还没到上限就没有它。
// 对话里说到了上限的那一行、「需要你的」里那张卡片用的都是它，和设置里改的是同一个数。
func Widen(p Purse, today func() Today, k kit.Kind) {
	ui.Show(func() bool { return today().Over() }, func() {
		kit.MenuButton(locales.SpendingWidenToday(), k, func(m *ui.Menu) {
			now := ui.Untrack(today)
			c := ui.Current()
			kit.RaiseItems(m, now.Limit, now.Spent, func(to int64) {
				gone, err := p.Widen(to)
				if err != nil {
					kit.Tell(locales.CommonNotChanged(), err)
					return
				}
				c.AddToast(ui.Toast{Title: locales.SpendingWidened(gone, kit.Tokens(to))})
			})
		})
	})
}

// Following 是跟着变的今天的花费。没读出来就当没到上限：设置里「花费」那一页会照实说读不出来。
func Following(p Purse) func() Today {
	return kit.Follow(p.Watch, func() Today { t, _ := p.Today(); return t }).Get
}
