package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// More 是填表小窗口底下的「更多」：多半用不着的那几格收在里面，点开才有。
func More(open *ui.Signal[bool], fn func()) {
	fold(open, locales.CommonMore(), func() float32 { return theme.FormLabel*theme.Ratio() + theme.MD }, theme.MD, fn)
}

// Unfold 是一页里收着的一段，title 说清里面是什么，点开才有。
func Unfold(open *ui.Signal[bool], title string, fn func()) {
	fold(open, title, func() float32 { return theme.MD }, theme.LG, fn)
}

// Tuck 是一组底板里收着的几行字，点开才有。和 Unfold 一样的标题，字紧跟着它，
// 左右和底下照组里的行让开底板的边。
func Tuck(open *ui.Signal[bool], title string, fn func()) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(0, 0, theme.SM, 0), s.Shrink(0)).Children(func() {
		fold(open, title, func() float32 { return theme.MD }, theme.XS, func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(theme.XS), s.Padding(0, theme.MD)).Children(fn)
		})
	})
}

func fold(open *ui.Signal[bool], title string, from func() float32, gap float32, fn func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(gap), s.Shrink(0)).Children(func() {
		ui.Row().Style(s.PaddingLeft(from)).Children(func() {
			b := ui.ButtonBase().Label(title).OnClick(func() { open.Set(!open.Peek()) }).Expanded(open)
			b.Style(s.Height(theme.Pt(theme.HeightRegular)), s.Padding(0, theme.SM, 0, theme.XS), s.Margin(0, 0, 0, -theme.XS), s.Gap(theme.XS), s.Align(s.Center), s.Radius(theme.RadiusControl),
				s.Hover(s.Background(theme.Hover)), s.Pressed(s.Background(theme.Held)))
			b.Children(func() {
				Chevron(open.Get)
				ui.Text(title).Style(theme.Body, s.TextColor(theme.Secondary))
			})
		})
		ui.Show(open, fn)
	})
}
