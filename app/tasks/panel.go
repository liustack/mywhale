package tasks

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// Panel 是右侧栏里的长活：正在做的写做到哪，停下来的写结果。点一下到对话里那张卡片。
func Panel(ts *ui.Signal[[]Task], show func(id int64)) {
	kit.Section("长活", ts.Get, func(t Task) int64 { return t.ID }, func(n int) string { return fmt.Sprintf("全部 %d 件", n) }, func(t Task) {
		kit.Line(t.Title+"，"+Word(t.Phase), theme.RowTall, func() { show(t.ID) }, func() {
			kit.Two(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM)).Children(func() {
					ui.Text(t.Title).Style(theme.Body, theme.OneLine, s.Grow(1), s.MinWidth(0))
					if t.Phase != Running {
						ui.Text(kit.Tokens(t.Spent)).Style(theme.Body, theme.Figures, s.TextColor(theme.Secondary), s.Shrink(0))
					}
				})
			}, func() {
				icon, ink := Mark(t.Phase)
				word := Word(t.Phase)
				if len(t.Left) > 0 {
					icon, ink, word = "exclamationmark.circle.fill", theme.Bad, "停不掉，还在跑"
				} else if t.Phase == Running {
					line := t.Doing
					if t.Stopping {
						line = "正在停"
					} else if line == "" {
						line = Word(t.Phase)
					}
					ui.Text(line).Style(theme.Note, theme.OneLine)
					return
				}
				ui.Row().Style(s.Gap(theme.XS), s.Align(s.Center)).Children(func() {
					kit.Icon(icon, theme.IconNote, ink)
					ui.Text(word).Style(theme.Note, theme.OneLine)
				})
			})
		})
	})
}
