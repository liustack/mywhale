package threads

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Panel 是右侧栏里的消息串：挂在哪句话下面，里面此刻怎么样。点一下打开那一串。
// said 是一条消息说了什么，when 是什么时候的说法。
func Panel(ts *ui.Signal[[]chat.Side], said func(root int64) string, when func(chat.Side) string, open func(root int64)) {
	kit.Section(locales.ThreadTitle(), ts.Get, func(sd chat.Side) int64 { return sd.Root }, locales.ThreadAll, func(sd chat.Side) {
		about := said(sd.Root)
		kit.Line(locales.ThreadRow(about, chat.Glance(sd)), theme.RowTall, func() { open(sd.Root) }, func() {
			kit.Two(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM)).Children(func() {
					ui.Text(about).Style(theme.Body, theme.OneLine, s.Grow(1), s.MinWidth(0))
					ui.Text(when(sd)).Style(theme.Note, theme.Figures, s.Shrink(0))
				})
			}, func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(theme.XS), s.Align(s.Center)).Children(func() { chat.Peep(sd) })
			})
		})
	})
}
