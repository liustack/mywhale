package tasks

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Panel 是右侧栏里的长活：正在做的写做到哪，停下来的写结果。点一下到对话里那张卡片。
// 没完的全列出来，中断了等你说接不接着做的也算，完了的先只露最近一件。
func Panel(ts *ui.Signal[[]Task], now func() time.Time, show func(id int64)) {
	closed := func(t Task) bool { return t.Phase.Over() && t.Phase != Interrupted }
	order := func() []Task {
		out := slices.Clone(ts.Get())
		slices.SortStableFunc(out, func(a, b Task) int {
			switch {
			case closed(a) != closed(b):
				if closed(a) {
					return 1
				}
				return -1
			case closed(a):
				return b.Ended.Compare(a.Ended)
			}
			return 0
		})
		return out
	}
	few := func() int {
		if i := slices.IndexFunc(order(), closed); i >= 0 {
			return i + 1
		}
		return len(ts.Get())
	}
	kit.SectionWith(locales.TaskHeading(), order, func(t Task) int64 { return t.ID }, func(n int) string { return locales.TaskAll(n) }, kit.SectionMore{Few: few}, func(t Task) {
		kit.Line(kit.Say(t.Title, Word(t.Phase)), theme.RowTall, func() { show(t.ID) }, func() {
			kit.Two(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM)).Children(func() {
					ui.Text(t.Title).Style(theme.Body, theme.OneLine, s.Grow(1), s.MinWidth(0))
					at := t.Ended
					if at.IsZero() {
						at = t.Started
					}
					ui.Text(kit.When(at, now())).Style(theme.Note, theme.Figures, s.Shrink(0))
				})
			}, func() {
				line := Word(t.Phase)
				switch {
				case len(t.Left) > 0:
					line = locales.TaskWontStop()
				case t.Stopping:
					line = locales.TaskStopping()
				case t.Phase == Running && t.Doing != "":
					line = t.Doing
				}
				kit.Plainly(line).Style(theme.OneLine)
			})
		})
	})
}
