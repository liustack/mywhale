package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/theme"
)

// MenuButton 是点开一张系统菜单的按钮，分量和 Button 一样，尾巴上有上下两个箭头。
func MenuButton(label string, k Kind, build func(m *ui.Menu)) ui.Element {
	rest, held, ink := func() s.Color { return theme.Fill }, theme.Held, theme.Label
	if k == Prominent {
		rest, held, ink = Lit(), theme.Pushed, theme.OnAccent
	}
	b := ui.ButtonBase().Label(label).Menu(build).Style(
		s.Height(theme.Pt(theme.Control)), s.Padding(0, theme.SM, 0, theme.ButtonInset), s.Gap(theme.XS), s.Radius(theme.RadiusRound), s.Shrink(0),
		s.Background(rest), s.Pressed(s.Background(held)))
	b.Children(func() {
		ui.Text(label).Style(theme.Body, theme.OneLine, s.TextColor(ink))
		Icon("chevron.up.chevron.down", theme.IconTick, ink)
	})
	return b
}

// QuietIcon 是内容旁边的小图标按钮：小一号，灰的，不和内容抢。
func QuietIcon(symbol, label string, do func()) ui.Element {
	b := ui.ButtonBase().Label(label).Tooltip(label).OnClick(do).Style(
		s.Size(theme.ControlSmall), s.Radius(theme.RadiusControl), s.Shrink(0),
		s.Hover(s.Background(theme.Hover)), s.Pressed(s.Background(theme.Held)))
	b.Children(func() { Icon(symbol, theme.IconNote, theme.Secondary) })
	return b
}
