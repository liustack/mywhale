package kit

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// MenuButton 是点开一张系统菜单的按钮，分量和大小都和 Button 一样，尾巴上有上下两个箭头。
func MenuButton(label string, k Kind, build func(m *ui.Menu)) ui.Element {
	rest, held, ink := func() s.Color { return theme.Fill }, theme.Held, theme.Label
	if k == Prominent {
		rest, held, ink = Lit(), theme.Pushed, theme.OnAccent
	}
	b := ui.ButtonBase().Label(label).Menu(build).Style(
		s.Height(theme.Pt(theme.HeightRegular)), s.Padding(0, theme.SM, 0, theme.InsetRegular), s.Gap(theme.XS), s.Radius(theme.RadiusControl), s.Shrink(0),
		s.Background(rest), s.Pressed(s.Background(held)))
	b.Children(func() {
		ui.Text(label).Style(theme.Body, theme.OneLine, s.TextColor(ink))
		Icon("chevron.up.chevron.down", theme.IconTick, ink)
	})
	return b
}

// PopUp 是表单里几样挑一样的按钮，点开是系统菜单，写着现在挑的是哪样。name 是读屏念的这一格叫什么。
func PopUp(name string, now func() string, build func(m *ui.Menu)) ui.Element {
	b := ui.ButtonBase().Label(func() string { return Say(name, now()) }).Menu(build).Style(
		s.Height(theme.Pt(theme.HeightRegular)), s.Padding(0, theme.SM), s.Gap(theme.XS), s.Radius(theme.RadiusRow), s.Shrink(0), s.MaxWidth(s.Fill), s.AlignSelf(s.Start), s.Align(s.Center),
		s.Background(theme.Fill), s.Pressed(s.Background(theme.Held)))
	b.Children(func() {
		ui.Text(now).Style(theme.Body, theme.OneLine, s.MinWidth(0))
		Icon("chevron.up.chevron.down", theme.IconTick, theme.Label)
	})
	return b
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
	b := ui.ButtonBase().Label(label).Tooltip(label).OnClick(do).Style(
		s.Size(theme.HeightRegular), s.Radius(theme.RadiusControl), s.Shrink(0),
		s.Hover(s.Background(theme.Hover)), s.Pressed(s.Background(theme.Held)))
	b.Children(func() { Icon(symbol, theme.IconNote, theme.Secondary) })
	return b
}
