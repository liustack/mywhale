package routines

import (
	"fmt"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// Panel 是右侧栏里的例行任务：做什么，多久一次，开关就在旁边。点一行看它的详情。
func (d *Desk) Panel(rs *ui.Signal[[]Routine], whale int64, show func(id int64)) {
	// 开关和上次怎么样都会自己变，不放进行里：行一重画，拨到一半的开关就跳了。
	lines := func() []Routine {
		out := slices.Clone(rs.Get())
		for i := range out {
			out[i].Paused, out[i].Next, out[i].Last, out[i].LastOK, out[i].Over = false, time.Time{}, "", false, false
		}
		return out
	}
	kit.SectionWith("例行任务", lines, func(r Routine) int64 { return r.ID }, func(n int) string { return fmt.Sprintf("全部 %d 件", n) },
		kit.SectionMore{Add: func() { d.New(whale) }, AddName: "新例行任务", Empty: "让它到点自己做一件事…"}, func(r Routine) {
			now := func() Routine { return find(rs.Get(), r.ID) }
			ui.Box().Style(s.Width(s.Fill), s.Position(s.Relative)).Children(func() {
				kit.Line(r.Title+"，"+r.When, theme.RowTall, func() { show(r.ID) }, func() {
					kit.Two(func() { ui.Text(r.Title).Style(theme.Body, theme.OneLine) }, func() {
						ui.DynamicOn(func() string { return bad(now(), d.Now()) }, func(why string) {
							if why == "" {
								ui.Text(r.When).Style(theme.Note, theme.OneLine)
								return
							}
							ui.Row().Style(s.Width(s.Fill), s.Gap(theme.XS), s.Align(s.Center)).Children(func() {
								kit.Icon("exclamationmark.circle.fill", theme.IconNote, theme.Bad)
								ui.Text(why).Style(theme.Note, theme.Figures, s.MaxLines(2), s.MinWidth(0))
							})
						})
					})
				}).Style(s.Padding(theme.SM, theme.ToggleWidth+2*theme.MD, theme.SM, theme.MD)).Description(func() string { return bad(now(), d.Now()) }).ContextMenu(func(m *ui.Menu) { d.menu(m, r) })
				ui.Row().Style(s.Position(s.Absolute), s.Right(theme.MD), s.Top(0), s.Bottom(0), s.Align(s.Center)).Children(func() { d.toggle(now) })
			})
		})
}

func find(rs []Routine, id int64) Routine {
	if i := slices.IndexFunc(rs, func(r Routine) bool { return r.ID == id }); i >= 0 {
		return rs[i]
	}
	return Routine{}
}

// bad 是上一次没做成的原因，和下次什么时候再做。做成了就是空的。
func bad(r Routine, now time.Time) string {
	why := r.Last
	switch {
	case r.LastOK:
		return ""
	case r.Over:
		why = "上次到上限停了"
	}
	if r.Paused || r.Next.IsZero() {
		return why
	}
	return why + "，" + kit.Day(r.Next, now) + " " + kit.Clock(r.Next) + " 再做"
}

// toggle 是一件例行任务的开关，拨了就生效。
func (d *Desk) toggle(now func() Routine) {
	r := ui.Untrack(now)
	on := kit.Mirror(func() bool { return !now().Paused })
	kit.Toggle(on, r.Title, func() {
		if err := d.Book.SetPaused(r.ID, !on.Peek()); err != nil {
			on.Set(!on.Peek())
			kit.Tell("没改成", err)
		}
	})
}

func (d *Desk) menu(m *ui.Menu, r Routine) {
	m.Item("现在做一次").Icon(kit.MenuIcon("play")).OnClick(func() { d.run(r.ID) })
	m.Item("编辑…").Icon(kit.MenuIcon("pencil")).OnClick(func() { d.Edit(r) })
	m.Separator()
	m.Item("删掉例行任务…").Icon(kit.MenuIcon("trash")).Danger().OnClick(func() { d.Remove(r) })
}

func (d *Desk) run(id int64) { kit.Tell("没成", d.Book.RunNow(id)) }
