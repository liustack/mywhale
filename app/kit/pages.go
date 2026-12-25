package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/theme"
)

// Pages 是设置窗口的正文，一次一页，at 是第几页。一页有多高就占多高，不压扁也不滚，high 是这会儿那一页的高，
// 窗口照它变。换页先在看不见的地方量好，再连高一起换。窗口顶到屏幕那么高还放不下，页里才滚。
func Pages(at *ui.Signal[int], label func() string, high *ui.Signal[float32], page func(i int)) {
	const none = -1
	shown, next := ui.NewSignal(at.Peek()), ui.NewSignal(none)
	ui.Watch(at.Get, func(now, _ int) {
		if now == shown.Peek() { // 还没换过去又点回来了
			now = none
		}
		next.Set(now)
	})
	// 宽不跟着窗口走：字刚变大、窗口还没跟上的那一下，字不重新折行。
	leaf := func(i int, tell func(h float32)) {
		body := ui.Column().Style(s.Width(theme.Pt(theme.SettingsWidth)), s.Shrink(0), s.Gap(theme.LG), s.Padding(theme.LG))
		body.Children(func() { page(i) })
		ui.Watch(body.Size().Get, func(now, _ ui.Size) {
			if now.Height > 0 {
				tell(now.Height)
			}
		})
	}
	ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Position(s.Relative), s.Direction(s.Vertical)).Children(func() {
		ui.DynamicOn(shown.Get, func(i int) {
			ui.ScrollView().Label(label).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() { leaf(i, high.Set) })
		})
		ui.DynamicOn(next.Get, func(i int) {
			if i == none {
				return
			}
			ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Invisible(true)).Children(func() {
				leaf(i, func(h float32) {
					shown.Set(i)
					high.Set(h)
					next.Set(none)
				})
			})
		})
	})
}
