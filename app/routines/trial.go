package routines

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// trial 是「试运行」那一组：没试过就说它会怎么样，试完了列出本来会做什么，从这里再试、启用。编辑在页头上，删掉在页底。
func (d *Desk) trial(now func() Routine) {
	id := ui.Untrack(now).ID
	type tried struct {
		*Trial
		err string
	}
	last := kit.Follow(d.Book.Watch, func() tried {
		x, err := d.Book.Tried(id)
		if err != nil {
			return tried{err: err.Error()}
		}
		return tried{Trial: x}
	})
	kit.BlockWith(locales.RoutineTrial(), "", nil, func() {
		ui.DynamicOn(func() tried { return last.Get() }, func(x tried) {
			switch {
			case x.err != "":
				kit.Still(theme.Row, func() { said(x.err) })
				kit.Foot(func() { d.tryButton(locales.CommonTryAgain(), id) })
			case x.Trial == nil:
				kit.Still(theme.Row, func() { said(locales.RoutineTrialAbout()) })
				kit.Foot(func() { d.tryButton(locales.RoutineTry(), id) })
			case x.Status == Running:
				kit.Entry(theme.Row, func() { kit.Busy(theme.SpinSmall) }, func() {
					ui.Text(locales.RoutineTrying).Style(theme.Body, s.Grow(1), s.MinWidth(0))
				}).Role(ui.RoleStatus)
				kit.Foot(func() {
					kit.Button(locales.ChatStop(), kit.Plain, func() { kit.Tell(locales.ChatNotStopped(), d.Book.StopTrial(id, x.ID)) })
				})
			default:
				d.outcome(*x.Trial, now)
			}
		})
	})
}

func said(text string) {
	ui.Text(text).Style(theme.Body, theme.Passage, s.TextColor(theme.Secondary), s.MinWidth(0))
}

// outcome 是试完的那一次：头一句先说什么都没改，再是它说的、本来会做的、看过的。
func (d *Desk) outcome(x Trial, now func() Routine) {
	head := locales.RoutineTried()
	switch {
	case x.Slipped:
		head = locales.RoutineTrialSlipped()
	case x.Status != Done:
		head = locales.RoutineTriedShort()
	}
	parts := []string{kit.DayTime(x.At, d.Now())}
	if x.Spent > 0 {
		parts = append(parts, kit.Tokens(x.Spent))
	}
	kit.Still(theme.RowTall, func() {
		kit.Two(func() { ui.Text(head).Style(theme.Body) }, func() { kit.Plainly(strings.Join(parts, " · ")) })
	})
	ui.Column().Style(s.Width(s.Fill), s.Padding(0, theme.MD, theme.SM, theme.MD), s.Gap(theme.SM)).Children(func() {
		if x.Why != "" {
			ui.Text(x.Why).Style(theme.Body, theme.Passage)
		}
		if x.Changed {
			ui.Text(locales.RoutineTrialChanged).Style(theme.Note, s.LineHeight(theme.LeadPassage))
		}
		if x.Said != "" {
			ui.Text(x.Said).Style(theme.Body, theme.Passage).Selectable()
		}
		if x.Status == Done && len(x.Would)+len(x.Asks) == 0 {
			ui.Text(locales.RoutineTrialNone).Style(theme.Body, theme.Passage)
		}
	})
	list := func(name func(int) string, all []Deed, open bool, after string) {
		if len(all) == 0 {
			return
		}
		kit.Tuck(ui.NewSignal(open), name(len(all)), func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(theme.SM)).Children(func() {
				for _, a := range all {
					a.draw()
				}
				if after != "" {
					ui.Text(after).Style(theme.Note, s.LineHeight(theme.LeadPassage))
				}
			})
		})
	}
	commands := ""
	if slices.ContainsFunc(x.Would, func(a Deed) bool { return a.Command }) {
		commands = locales.RoutineTrialCommands()
	}
	list(locales.RoutineTrialAsks, x.Asks, true, "")
	list(locales.RoutineTrialWould, x.Would, true, commands)
	list(locales.RoutineTrialLooked, x.Looked, false, "")
	kit.Foot(func() {
		d.tryButton(locales.CommonTryAgain(), ui.Untrack(now).ID)
		ui.Show(func() bool { return now().Paused }, func() {
			kit.Button(locales.RoutineTurnOn(), kit.Prominent, func() {
				kit.Tell(locales.CommonNotChanged(), d.Book.SetPaused(ui.Untrack(now).ID, false))
			})
		})
	})
}

// draw 写一件事：做什么、对着什么，底下是要写什么、带了哪些参数。
func (a Deed) draw() {
	ui.Column().Style(s.Width(s.Fill), s.Gap(theme.Hair)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Align(s.Baseline)).Children(func() {
			if a.Do != "" {
				ui.Text(a.Do).Style(theme.Body, s.TextColor(theme.Secondary), s.Shrink(0))
			}
			as := theme.Body
			if a.Command {
				as = theme.Code
			}
			ui.Text(a.What).Style(as, s.MaxLines(3), s.Grow(1), s.MinWidth(0)).Selectable()
		})
		if a.More != "" {
			ui.Text(a.More).Style(theme.Note, s.MaxLines(4), s.LineHeight(theme.LeadPassage)).Selectable()
		}
	})
}

func (d *Desk) tryButton(name string, id int64) {
	kit.Button(name, kit.Plain, func() { d.try(id) })
}

func (d *Desk) try(id int64) { kit.Tell(locales.CommonFailed(), d.Book.Try(id)) }
