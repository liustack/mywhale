package routines

import (
	"cmp"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Panel 是右侧栏里的例行任务：做什么，多久一次，停用了的写着。点一行看它的详情，开关在那里，右键也停得了。
func (d *Desk) Panel(rs *ui.Signal[[]Routine], whale int64, show func(id int64)) {
	// 停没停用和上次怎么样都会自己变，不放进行里：行不重画，键盘停在上面的不会丢。
	lines := func() []Routine {
		out := slices.Clone(rs.Get())
		for i := range out {
			out[i].Paused, out[i].Next, out[i].Last, out[i].LastOK, out[i].Over = false, time.Time{}, "", false, false
		}
		return out
	}
	kit.SectionWith(locales.RoutineHeading(), lines, func(r Routine) int64 { return r.ID }, func(n int) string { return locales.RoutineAll(n) },
		kit.SectionMore{Add: func() { d.New(whale) }, AddName: locales.RoutineAdd(), Empty: locales.RoutineEmpty()}, func(r Routine) {
			now := func() Routine { return find(rs.Get(), r.ID) }
			off := func() bool { return now().Paused }
			kit.Line(locales.RoutineLabel(r.Title, r.When), theme.RowTall, func() { show(r.ID) }, func() {
				kit.Two(func() { ui.Text(r.Title).Style(theme.Body, theme.OneLine) }, func() {
					ui.DynamicOn(func() string { return bad(now(), d.Now()) }, func(why string) {
						kit.Plainly(cmp.Or(why, r.When))
					})
				})
				ui.Show(off, func() { kit.Plainly(locales.RoutinePaused()).Style(theme.OneLine, s.Shrink(0)) })
				kit.Arrow()
			}).Description(func() string {
				why := bad(now(), d.Now())
				switch {
				case !off():
					return why
				case why == "":
					return locales.RoutinePaused()
				}
				return kit.Say(locales.RoutinePaused(), why)
			}).ContextMenu(func(m *ui.Menu) { d.menu(m, ui.Untrack(now)) })
		})
}

func find(rs []Routine, id int64) Routine {
	if i := slices.IndexFunc(rs, func(r Routine) bool { return r.ID == id }); i >= 0 {
		return rs[i]
	}
	return Routine{}
}

// why 是上一次没做成的原因，做成了就是空的。
func why(r Routine) string {
	switch {
	case r.LastOK:
		return ""
	case r.Over:
		return locales.RoutineOverAgain()
	}
	return r.Last
}

// bad 是上一次没做成的原因，和下次什么时候再做，右栏里一行说完。详情里下一次有自己的一行，只写 why。
func bad(r Routine, now time.Time) string {
	why := why(r)
	if why == "" || r.Paused || r.Next.IsZero() {
		return why
	}
	return locales.RoutineBadNext(why, kit.DayTime(r.Next, now))
}

// toggle 是一件例行任务的开关，拨了就生效。
func (d *Desk) toggle(now func() Routine) {
	r := ui.Untrack(now)
	on := kit.Mirror(func() bool { return !now().Paused })
	kit.Toggle(on, r.Title, func() {
		if err := d.Book.SetPaused(r.ID, !on.Peek()); err != nil {
			on.Set(!on.Peek())
			kit.Tell(locales.CommonNotChanged(), err)
		}
	})
}

func (d *Desk) menu(m *ui.Menu, r Routine) {
	if r.Spec.Remind == "" && !r.Spec.FollowUp {
		m.Item(locales.RoutineRunNow()).Icon(kit.MenuIcon(kit.SymRun)).OnClick(func() { d.run(r.ID) })
	}
	turn := locales.RoutineTurnOff()
	if r.Paused {
		turn = locales.RoutineTurnOn()
	}
	m.Item(turn).Icon(kit.MenuIcon(kit.SymPower)).OnClick(func() { kit.Tell(locales.CommonNotChanged(), d.Book.SetPaused(r.ID, !r.Paused)) })
	m.Item(locales.CommonEdit()).Icon(kit.MenuIcon(kit.SymEdit)).OnClick(func() { d.Edit(r) })
	m.Separator()
	m.Item(locales.MenuDelete()).Icon(kit.MenuIcon(kit.SymDelete)).Danger().OnClick(func() { d.Remove(r) })
}

func (d *Desk) run(id int64) { kit.Tell(locales.CommonFailed(), d.Book.RunNow(id)) }
