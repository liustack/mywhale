package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

var growing = &ui.Transition{Animation: theme.Quick, Height: true, Opacity: true}

// Grow 是排在一列里的一样东西出现和离开：高度从零长到位，底下的跟着让开。开着「减少动态效果」时直接在那里。
var Grow = s.Of(ui.Animate(growing), s.Enter(s.Opacity(0), s.Collapse(true)), s.Exit(s.Opacity(0), s.Collapse(true)))

// Reveal 是就地展开的那一块，全应用就这一种动法。一画出来就开着的，直接在那里。
// 和上面隔多远写在 fn 里头，写在外面的话，还没长出来就先空出一截。
func Reveal(open func() bool, fn func()) {
	ui.Show(open, func() { ui.Column().Style(s.Width(s.Fill), s.Shrink(0), Grow).Children(fn) })
}

// Opener 是组里点了就地展开的一行：箭头在图标那一列，字从 theme.Lead 起。字有几行的，箭头对着第一行。
func Opener(label string, open func() bool, do, fn func()) ui.Element {
	return RingInside(ui.ButtonBase().Label(label).OnClick(do)).Expanded(open).Style(line(theme.Row)).Children(func() {
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(theme.SM), s.Align(s.Start)).Children(func() {
			ui.Box().Style(s.Width(theme.Pt(theme.LeadBox)), s.Height(theme.Pt(theme.SizeBody*1.25)), s.Align(s.Center), s.Justify(s.Center), s.Shrink(0)).Children(func() { Chevron(open) })
			fn()
		})
	})
}

// More 是填表小窗口底下的「更多」：多半用不着的那几格收在里面，点开才有。它在最底下，表单装不下时
// 摊开的那几格多半在看不见的地方，长出来以后滚过去。一打开就摊开着的不滚。
func More(open *ui.Signal[bool], fn func()) {
	c := ui.Current()
	var in ui.Element
	first := true
	ui.Watch(open.Get, func(on, _ bool) {
		if on && !first {
			ui.OnCleanup(c.After(theme.Quick.Spring.Duration, func() { in.ScrollIntoView(ui.ScrollIntoViewOptions{Animation: &theme.Quick, NearestContainer: true}) }))
		}
		first = false
	})
	fold(open, locales.CommonMore(), func() float32 { return theme.FormLabel*theme.Ratio() + theme.MD }, theme.MD, func() {
		in = ui.Column().Style(s.Width(s.Fill), s.Gap(theme.MD))
		in.Children(fn)
	})
}

// Unfold 是一页里收着的一段，title 说清里面是什么，点开才有。
func Unfold(open *ui.Signal[bool], title string, fn func()) {
	fold(open, title, func() float32 { return theme.MD }, theme.LG, fn)
}

// Details 是小窗口里一句话底下收着的一段，多半是原因的原文。箭头和那句话的左边对齐，和 Unfold 同一个样子。
func Details(open *ui.Signal[bool], title string, fn func()) {
	fold(open, title, func() float32 { return 0 }, theme.XS, fn)
}

// Tuck 是一组底板里收着的几行字，点开才有。标题和组里的行一样高，字和标题的字对齐。
func Tuck(open *ui.Signal[bool], title string, fn func()) {
	Opener(title, open.Get, func() { open.Set(!open.Peek()) }, func() {
		ui.Text(title).Style(theme.Body, s.TextColor(theme.Secondary), s.Grow(1), s.MinWidth(0))
	})
	Reveal(open.Get, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(theme.XS), s.Padding(0, theme.MD, theme.MD, 0), s.PaddingLeft(Start(theme.Lead))).Children(fn)
	})
}

// Excerpt 是一块底（Inset）里先露头几行的一段长话，title 是它的头，点了整段放开，再点收回去。和 Opener 同一个样子。
// 收着时露 least 那么高，下边淡出去。整段本来就放得下的，没有头，只有那段话。long 是还没量出来时先猜它放不下。
// still 在变高变矮之前叫。
func Excerpt(open *ui.Signal[bool], title string, long bool, least float32, still, fn func()) {
	high := ui.NewSignal[float32](0)
	tall := ui.NewMemo(func() bool {
		if h := high.Get(); h > 0 {
			return h > least*theme.Ratio()
		}
		return long
	})
	shut := func() bool { return tall.Get() && !open.Get() }
	Inset(func() {
		ui.Show(tall.Get, func() {
			Opener(title, open.Get, func() { still(); open.Set(!open.Peek()) }, func() {
				ui.Text(title).Style(theme.Body, s.TextColor(theme.Secondary), s.Grow(1), s.MinWidth(0))
			}).Style(Inside)
		})
		lead := Start(theme.Lead) // 在 Inset 里，块自己已经让出 MD
		ui.Column().Style(s.Width(s.Fill), s.Padding(theme.MD, theme.MD, theme.MD, 0), s.PaddingLeft(func() float32 { return lead() - theme.MD }), s.Dynamic(func() s.Attr {
			if tall.Get() { // 上面有头，它自己留了空
				return s.PaddingTop(0)
			}
			return s.PaddingTop(theme.MD)
		})).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Position(s.Relative), s.Overflow(s.Clip), ui.Animate(&ui.Transition{Animation: theme.Quick, Height: true}), s.Dynamic(func() s.Attr {
				if shut() {
					return s.MaxHeight(theme.Pt(least))
				}
				return s.Of()
			})).Children(func() {
				all := ui.Column().Style(s.Width(s.Fill), s.Shrink(0)).Children(fn)
				ui.Watch(all.Size().Get, func(z, _ ui.Size) { high.Set(z.Height) })
				ui.Show(shut, func() { EdgeOn(func() float32 { return 0 }, true, func() s.Color { return theme.Inset }, 0) })
			})
		})
	})
}

func fold(open *ui.Signal[bool], title string, from func() float32, gap float32, fn func()) {
	ui.Column().Style(s.Width(s.Fill), s.Shrink(0)).Children(func() {
		ui.Row().Style(s.PaddingLeft(from)).Children(func() {
			b := ui.ButtonBase().Label(title).OnClick(func() { open.Set(!open.Peek()) }).Expanded(open)
			b.Style(s.Height(theme.Pt(theme.HeightRegular)), s.Padding(0, theme.SM, 0, theme.XS), s.Margin(0, 0, 0, -theme.XS), s.Gap(theme.XS), s.Align(s.Center), s.Radius(theme.RadiusControl),
				s.Pressed(s.Background(theme.Held)))
			b.Children(func() {
				Chevron(open.Get)
				ui.Text(title).Style(theme.Body, s.TextColor(theme.Secondary))
			})
		})
		Reveal(open.Get, func() { ui.Column().Style(s.Width(s.Fill), s.PaddingTop(gap), s.Gap(gap)).Children(fn) })
	})
}
