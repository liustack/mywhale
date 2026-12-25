package routines

import (
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// Panel 是右侧栏里的例行任务：做什么，多久一次，开关就在旁边。
func Panel(rs *ui.Signal[[]Routine], book Book) {
	// 开关和下一次是什么时候都会自己变，不放进行里：行一重画，拨到一半的开关就跳了。
	lines := func() []Routine {
		out := slices.Clone(rs.Get())
		for i := range out {
			out[i].Paused, out[i].Next, out[i].Last, out[i].LastOK = false, time.Time{}, "", false
		}
		return out
	}
	paused := func(id int64) bool {
		return slices.ContainsFunc(rs.Get(), func(r Routine) bool { return r.ID == id && r.Paused })
	}
	kit.Section("例行任务", lines, func(r Routine) int64 { return r.ID }, func(n int) string { return fmt.Sprintf("全部 %d 件", n) }, func(r Routine) {
		kit.Still(theme.RowTall, func() {
			kit.Two(func() { ui.Text(r.Title).Style(theme.Body, theme.OneLine) }, func() { ui.Text(r.When).Style(theme.Note, theme.OneLine) })
			on := kit.Mirror(func() bool { return !paused(r.ID) })
			kit.Toggle(on, r.Title, func() {
				if err := book.SetPaused(r.ID, !on.Peek()); err != nil {
					on.Set(!on.Peek())
					kit.Tell("没改成", err)
				}
			})
		}).ContextMenu(func(m *ui.Menu) {
			m.Item("现在做一次").Icon(kit.MenuIcon("play")).OnClick(func() { kit.Tell("没成", book.RunNow(r.ID)) })
		})
	})
}
