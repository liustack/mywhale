package tasks

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// Panel 是右侧栏里的长活：正在做的带进度，停下来的一行说结果。点一下到对话里那张卡片。
func Panel(ts *ui.Signal[[]Task], show func(id int64)) {
	kit.Section(kit.Task, "长活", func() int { return len(ts.Get()) }, func() {
		ui.For(ts, func(t Task) int64 { return t.ID }, func(t Task) {
			kit.Line(t.Title+"，"+Word(t.Phase), func() { show(t.ID) }, func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(theme.XS)).Children(func() {
					ui.Text(t.Title).Style(theme.Label, theme.OneLine)
					if t.Phase == Running {
						kit.Meter(func() float64 { return t.Progress })
					}
					ui.Row().Style(s.Gap(theme.SM)).Children(func() {
						Badge(t.Phase)
						ui.Spacer()
						ui.Text(kit.Tokens(t.Spent)).Style(theme.Caption, theme.Figures)
					})
				})
			})
		})
	})
}
