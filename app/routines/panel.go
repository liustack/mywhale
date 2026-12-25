package routines

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// Panel 是右侧栏里的例行任务：什么时候做，上一次怎么样，开关就在旁边。
func Panel(rs *ui.Signal[[]Routine], book Book, now func() time.Time) {
	kit.Section(kit.Routine, "例行任务", func() int { return len(rs.Get()) }, func() {
		ui.For(rs, func(r Routine) int64 { return r.ID }, func(r Routine) {
			row := ui.Row().Style(s.Width(s.Fill), s.Gap(theme.RowInset), s.Align(s.Center), s.Padding(theme.XS+2, theme.RowInset), s.Radius(theme.RadiusRow))
			row.ContextMenu(func(m *ui.Menu) { m.Item("现在做一次").OnClick(func() { kit.Tell("没成", book.RunNow(r.ID)) }) })
			row.Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(theme.Hair)).Children(func() {
					ui.Text(r.Title).Style(theme.Label, theme.OneLine)
					ui.Text(r.When).Style(theme.Caption, theme.Figures, theme.OneLine)
					ui.Text(outcome(r, now())).Style(theme.Caption, theme.Figures, theme.OneLine)
				})
				on := ui.NewSignal(!r.Paused)
				kit.Toggle(on, r.Title, func() {
					if err := book.SetPaused(r.ID, !on.Peek()); err != nil {
						on.Set(!on.Peek())
						kit.Tell("没改成", err)
					}
				})
			})
		})
	})
}

func outcome(r Routine, now time.Time) string {
	if r.Paused {
		return "停着"
	}
	if r.Next.IsZero() {
		return r.Last
	}
	return "下次 " + kit.Day(r.Next, now) + " " + kit.Clock(r.Next)
}
