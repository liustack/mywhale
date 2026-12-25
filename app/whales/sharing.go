package whales

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Sharing 是一样东西开给哪些鲸鱼：技能、连接器、浏览器、操作电脑都用它。
type Sharing struct {
	All func() []Whale
	// Everyone 是开给所有鲸鱼，以后新来的也有。没有这一说的就是 nil。
	Everyone    func() bool
	SetEveryone func(on bool) error
	On          func(id int64) bool
	// Set 只管这一头。拨成和 Everyone 一样，它就又跟着大家，由数据那头做。
	Set  func(id int64, on bool) error
	Mark func(id int64) kit.Mark // 它那里此刻的样子，好好的就是空的
	// Locked 报告这会儿开不了，开关都灰着。没有这一说的就是 nil。
	Locked func() bool
}

// View 画一组行，一头一行，放在 kit.Group 里。
func (g Sharing) View() {
	if g.Everyone != nil {
		kit.Entry(theme.RowTall, func() { kit.Icon(kit.Whale, theme.IconBar, theme.Label) }, func() {
			kit.Two(func() { ui.Text(locales.WhaleEveryone()).Style(theme.Body) }, func() {
				ui.Text(locales.WhaleEveryoneDetail()).Style(theme.Note, theme.OneLine)
			})
			kit.Switch(g.Everyone, locales.WhaleEveryone(), g.SetEveryone)
		})
		kit.Rule(theme.Lead)
	}
	find := func(id int64) Whale { return find(g.All(), id) }
	kit.Rows(func() []int64 {
		all := g.All()
		out := make([]int64, len(all))
		for i, k := range all {
			out[i] = k.ID
		}
		return out
	}, theme.Lead, func(id int64) {
		k := ui.Untrack(func() Whale { return find(id) })
		on := func() bool { return g.On(id) }
		mark := func() kit.Mark { return g.Mark(id) }
		// 状态写在开关左边，原因写在底下另起一行：拨一下，开关自己不能动。
		kit.Entry(theme.Row, func() { Still(k.Look, k.Name, func() State { return Idle }, theme.FaceText) }, func() {
			ui.Text(func() string { return find(id).Name }).Style(theme.Body, theme.OneLine, s.Grow(1), s.MinWidth(0))
			kit.Marked(mark)
			t := kit.Switch(on, k.Name, func(now bool) error { return g.Set(id, now) })
			if g.Locked != nil {
				t.Disabled(g.Locked)
			}
		})
		kit.Explained(theme.Lead, mark)
	})
}
