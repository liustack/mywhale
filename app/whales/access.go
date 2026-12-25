package whales

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Access 是一样东西谁能用：一行一个菜单，写着此刻的实情。技能和连接器都用它。
type Access struct {
	All func() []Whale
	// Everyone 是开给所有鲸鱼，以后新来的也有，除了单独关掉的。
	Everyone    func() bool
	SetEveryone func(on bool) error
	On          func(id int64) bool
	// Set 只管这一头。拨成和 Everyone 一样，它就又跟着大家，由数据那头做。
	Set func(id int64, on bool) error
}

// Words 说谁能用。
func (a Access) Words() string {
	var on, off []Whale
	for _, k := range a.All() {
		if a.On(k.ID) {
			on = append(on, k)
		} else {
			off = append(off, k)
		}
	}
	switch everyone := a.Everyone(); {
	case everyone && len(off) == 0:
		return locales.WhaleEveryone()
	case everyone && len(off) == 1:
		return locales.AccessAllBut(off[0].Name)
	case everyone:
		return locales.AccessAllButSome(len(off))
	case len(on) == 0:
		return locales.AccessNone()
	case len(on) == 1:
		return locales.AccessOnly(on[0].Name)
	}
	return locales.AccessSome(len(on))
}

// Menu 是那个菜单按钮。
func (a Access) Menu() ui.Element {
	return kit.PopUp(locales.AccessTitle(), a.Words, func(m *ui.Menu) {
		ui.Untrack(func() bool {
			item := func(label string, on bool, set func(on bool) error) *ui.MenuItem {
				return m.Item(label).Checked(on).OnClick(func() { kit.Tell(locales.CommonNotChanged(), set(!on)) })
			}
			item(locales.AccessEveryone(), a.Everyone(), a.SetEveryone)
			m.Separator()
			for _, k := range a.All() {
				item(k.Name, a.On(k.ID), func(on bool) error { return a.Set(k.ID, on) }).Icon(MenuFace(k.Look))
			}
			return true
		})
	})
}

// Row 是详情里的那一行。
func (a Access) Row() {
	kit.Still(theme.Row, func() {
		ui.Text(locales.AccessTitle).Style(theme.Body, theme.OneLine, s.Shrink(0))
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Justify(s.End)).Children(func() { a.Menu().Style(s.AlignSelf(s.Center)) })
	})
}
