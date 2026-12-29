package kit

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// MenuButton 是点开一张系统菜单的按钮，样子和 PopUp 一样，尾巴上有上下两个箭头。
func MenuButton(label string, k Kind, build func(m *ui.Menu)) ui.Element {
	rest, held, ink := func() s.Color { return theme.Fill }, theme.Held, theme.Label
	if k == Prominent {
		rest, held, ink = Lit(), theme.Pushed, theme.OnAccent
	}
	b := ui.ButtonBase().Label(label).Menu(build).Style(dropping(), s.Background(rest), s.Pressed(s.Background(held)))
	return b.Children(func() { droppedBy(func() string { return label }, ink) })
}

// PopUp 是表单里几样挑一样的按钮，点开是系统菜单，写着现在挑的是哪样。name 是读屏念的这一格叫什么。
func PopUp(name string, now func() string, build func(m *ui.Menu)) ui.Element {
	b := ui.ButtonBase().Label(func() string { return Say(name, now()) }).Menu(build).Style(dropping(),
		s.MaxWidth(s.Fill), s.AlignSelf(s.Start), s.Background(theme.Fill), s.Pressed(s.Background(theme.Held)))
	return b.Children(func() { droppedBy(now, theme.Label) })
}

// dropping 是点开一张菜单的按钮的样子，和常规的按钮一样高一样圆，尾巴上的箭头离边近一点。
func dropping() s.Attr {
	return s.Of(s.Height(theme.Pt(theme.HeightRegular)), s.Padding(0, theme.SM, 0, theme.InsetRegular), s.Gap(theme.XS), s.Radius(theme.RadiusControl), s.Shrink(0), s.Align(s.Center))
}

func droppedBy(words func() string, ink s.Color) {
	ui.Text(words).Style(theme.Body, theme.OneLine, s.MinWidth(0), s.TextColor(ink))
	Icon(SymPick, theme.IconTick, ink)
}

// Pick 是 PopUp 菜单里的一项，挑中的打勾。
func Pick(m *ui.Menu, label string, on bool, do func()) *ui.MenuItem {
	return m.Item(label).Radio(on).OnClick(do)
}

// TimeOfDay 和 DayOf 是填几点、哪一天的格子，和 Field 一样高一样圆。
func TimeOfDay(at *ui.Signal[time.Time]) ui.Element {
	return dated(ui.TimeInput(at)).Label(locales.FieldTime)
}
func DayOf(at *ui.Signal[time.Time]) ui.Element {
	return dated(ui.DateInput(at)).Label(locales.FieldDate)
}

func dated(el ui.Element) ui.Element {
	return el.Style(s.Height(theme.Pt(theme.HeightRegular)), s.MinHeight(0), s.Padding(0, theme.SM), s.Radius(theme.RadiusControl), s.Background(theme.Well), theme.Body, theme.Figures)
}

// QuietIcon 是内容旁边的小图标按钮：小一号，灰的，不和内容抢。
func QuietIcon(symbol, label string, do func()) ui.Element {
	return quietly(ui.ButtonBase().Label(label).Tooltip(label).OnClick(do), symbol)
}

// QuietMore 是行尾一颗灰的「更多」，样子和 QuietIcon 一样。点开的菜单就是这一行的右键菜单，
// 一行能做的几件事收在这里，窄了也不挤。label 是读屏念的名字，带上是哪一行。
func QuietMore(label string, build func(m *ui.Menu)) ui.Element {
	return quietly(ui.ButtonBase().Label(label).Tooltip(locales.CommonMore()).Menu(build), SymActions)
}

func quietly(b ui.Element, symbol string) ui.Element {
	b.Style(s.Size(theme.Pt(theme.HeightRegular)), s.Radius(theme.RadiusControl), s.Shrink(0),
		s.Hover(s.Background(theme.Hover)), s.Pressed(s.Background(theme.Held)))
	b.Children(func() { Icon(symbol, theme.IconNote, theme.Secondary) })
	return b
}

// TakeOut 是行尾那颗灰的减号：把 name 从这一组里拿走，东西还在。提示和读屏都说「移除」加它的名字，
// 名字会变的给一个函数。
func TakeOut[N string | func() string](name N, do func()) ui.Element {
	if now, ok := any(name).(func() string); ok {
		say := func() string { return locales.CommonRemoveNamed(now()) }
		return QuietIcon(SymRemove, "", do).Label(say).Tooltip(say)
	}
	return QuietIcon(SymRemove, locales.CommonRemoveNamed(any(name).(string)), do)
}
