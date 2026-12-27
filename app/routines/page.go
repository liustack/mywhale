package routines

import (
	"cmp"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// follow 是一件例行任务最新的样子。删掉以后它那一页还要滑走，给最后的样子。
func (d *Desk) follow(whale, id int64) func() Routine {
	rs := kit.Follow(d.Book.Watch, func() []Routine { return d.Book.Routines(whale) })
	var last Routine
	return ui.NewMemoFunc(func() Routine {
		if r := find(rs.Get(), id); r.ID != 0 {
			last = r
		}
		return last
	}, nil).Get
}

// Name 是一件例行任务叫什么，写在它那一页的头上。只能在视图里叫。
func (d *Desk) Name(whale, id int64) func() string {
	now := d.follow(whale, id)
	return func() string { return now().Title }
}

// Page 是一件例行任务的详情：什么时候做，要它做什么，每次做得怎么样。
// look 打开做那一次的后台任务，said 去你要它做的那句话。top 是上面被盖住多高。
func (d *Desk) Page(whale, id int64, top func() float32, look func(task int64), said func(entry int64)) {
	now := d.follow(whale, id)
	type history struct {
		runs []Run
		err  error
	}
	past := kit.Follow(d.Book.Watch, func() history { r, err := d.Book.Runs(id); return history{r, err} })
	work := func() bool { return now().Spec.Remind == "" } // 不是提醒
	busy := func() bool {
		return slices.ContainsFunc(past.Get().runs, func(r Run) bool { return r.Status == Running || r.Status == Waiting })
	}
	ui.ScrollView().ScrollPadding(func() (float32, float32) { return top(), 0 }).Label(locales.RoutineHeading).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Gap(theme.LG), s.Dynamic(func() s.Attr {
		return s.Padding(top()+theme.SM, theme.PanelInset, theme.LG, theme.PanelInset)
	})).ScrollbarInsets(s.Pad(top(), 0, 0, 0)).Children(func() {
		kit.Panel(func() {
			kit.Still(theme.Row, func() {
				ui.Text(func() string { return now().When }).Style(theme.Body, theme.Figures, s.MaxLines(2), s.Grow(1), s.MinWidth(0))
				d.toggle(now)
			})
			ui.DynamicOn(func() string { return why(now()) }, func(why string) {
				if why == "" {
					return
				}
				kit.Still(theme.Row, func() {
					ui.Text(why).Style(theme.Body, theme.Figures, s.MaxLines(3), s.Grow(1), s.MinWidth(0))
				})
			})
			// 名字一列靠右，值紧挨着它，和日历的日程详情一样靠对齐分开，不画线。
			ui.Column().Style(s.Width(s.Fill), s.Padding(theme.XS, theme.MD, theme.SM, theme.MD), s.Gap(theme.SM)).Children(func() {
				fact(locales.RoutineNext, func() string { return next(now(), d.Now()) }, nil)
				ui.Show(work, func() {
					fact(locales.RoutineMost, func() string { limit, _ := d.most(now().Spec.Limit); return limit }, func() {
						ui.Show(func() bool { _, usual := d.most(now().Spec.Limit); return usual }, func() {
							ui.Text(locales.RoutineAsSet).Style(theme.Note, theme.OneLine, s.Shrink(0))
						})
					})
				})
				ui.Show(func() bool { return now().Spec.Trigger.Folder == "" }, func() {
					fact(locales.RoutineMissed, func() string { return Late(now().Spec.Stale) }, nil)
				})
			})
			ui.Show(work, func() {
				kit.Foot(func() {
					kit.Button(locales.RoutineRunNow(), kit.Plain, func() { d.run(id) }).Disabled(busy)
					ui.Show(func() bool { return now().Over }, func() { // 不放宽，下次多半还停在这里
						kit.Button(locales.RoutineRaise(), kit.Prominent, func() { d.Raise(ui.Untrack(now)) })
					})
				})
			})
		})
		kit.BlockWith(what(ui.Untrack(now).Spec), "", nil, func() {
			ui.Text(func() string { return cmp.Or(now().Spec.Remind, now().Spec.Prompt) }).Style(theme.Body, theme.Passage, s.Width(s.Fill), s.Padding(theme.SM, theme.MD)).Selectable()
			ui.Show(func() bool { return now().Entry != 0 }, func() {
				kit.Line(locales.CommonSeeOriginal(), theme.Row, func() { said(ui.Untrack(now).Entry) }, func() {
					ui.Text(locales.CommonSeeOriginal).Style(theme.Body, theme.OneLine, s.Grow(1))
					kit.Arrow()
				})
			})
		})
		ui.Show(work, func() { d.trial(now) })
		kit.BlockWith(locales.RoutinePast(), "", nil, func() {
			ui.DynamicOn(func() string { // 一次都没有，或者读不出来
				switch h := past.Get(); {
				case h.err != nil:
					return locales.RoutinePastUnreadable(h.err.Error())
				case len(h.runs) == 0:
					return locales.RoutinePastNone()
				}
				return ""
			}, func(none string) {
				if none != "" {
					kit.Still(theme.Row, func() { ui.Text(none).Style(theme.Body, s.TextColor(theme.Secondary), s.MinWidth(0)) })
					return
				}
				type row struct {
					Run
					first bool
					limit int64
				}
				ui.For(ui.NewMemoFunc(func() []row {
					var out []row
					limit := d.limit(now().Spec.Limit)
					for i, r := range past.Get().runs {
						out = append(out, row{r, i == 0, limit})
					}
					return out
				}, nil), func(r row) int64 { return r.ID }, func(r row) {
					once(r.Run, d.Now(), r.limit, look) // 每一次自带时间和结果，靠行高分开
				})
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
			kit.Button(locales.RoutineDelete(), kit.Plain, func() { d.Remove(ui.Untrack(now)) })
		})
	})
}

// what 是那段话上面的标题：要它做的，或者提醒。
func what(sp Spec) string {
	if sp.Remind != "" {
		return locales.RoutineReminder()
	}
	return locales.RoutinePrompt()
}

func fact(name, now func() string, more func()) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Align(s.Baseline)).Children(func() {
		ui.Text(name).Style(theme.Body, theme.OneLine, s.Width(theme.Pt(theme.FormLabel)), s.Shrink(0), s.TextAlign(s.End), s.TextColor(theme.Secondary))
		ui.Text(now).Style(theme.Body, theme.Figures, s.MaxLines(2), s.MinWidth(0))
		if more != nil {
			more()
		}
	})
}

// next 是下一次什么时候，没有下一次就说为什么。
func next(r Routine, now time.Time) string {
	switch {
	case r.Paused:
		return locales.RoutinePaused()
	case r.Spec.Trigger.Folder != "":
		return locales.RoutineOnChange()
	case r.Next.IsZero():
		return locales.RoutineNever()
	}
	return kit.DayTime(r.Next, now)
}

// most 是一次最多花多少，usual 说这个数是不是设置里的。设置里的读不出来就只说照它的。
func (d *Desk) most(limit int64) (words string, usual bool) {
	if limit != 0 {
		return kit.Tokens(limit), false
	}
	if n := d.Usual(); n > 0 {
		return kit.Tokens(n), true
	}
	return locales.RoutineAsSet(), false
}

// Cap 是一次最多花多少的说法，Late 是错过了怎么办的说法。
func (d *Desk) Cap(limit int64) string {
	words, usual := d.most(limit)
	if usual {
		return locales.RoutineAsSetWith(words)
	}
	return words
}

// limit 是真正管用的那个上限，0 是不知道。
func (d *Desk) limit(own int64) int64 { return cmp.Or(own, d.Usual()) }

// worth 把一个上限换算成看得懂的：照最近一周，够做几个后台任务。算不出来就是空的。
func worth(limit, typical int64) string {
	switch {
	case limit <= 0 || typical <= 0:
		return ""
	case limit < typical:
		return locales.RoutineTooLittle(kit.Tokens(typical))
	}
	return locales.RoutineEnough(int(limit / typical))
}

func Late(stale time.Duration) string {
	switch {
	case stale == 0:
		return locales.RoutineLateWake()
	case stale%(24*time.Hour) == 0:
		return locales.RoutineLateDays(int(stale / (24 * time.Hour)))
	}
	return locales.RoutineLateSpan(kit.Span(stale))
}

// once 是做过的一次：怎么样，什么时候，多久。没做成的、没做的都照实写，不带图标，快花到上限的也说。
func once(r Run, now time.Time, limit int64, look func(task int64)) {
	line, under := cmp.Or(r.Line, word(r.Status)), brief(r, now, limit)
	body := func() {
		kit.Two(func() { ui.Text(line).Style(theme.Body, s.MaxLines(3)) }, func() { kit.Plainly(under) })
		if r.Status == Running {
			kit.Busy(theme.SpinSmall)
		}
	}
	if r.Task == 0 {
		kit.Still(theme.RowTall, body).Role(ui.RoleGroup).Label(kit.Say(line, under))
		return
	}
	kit.Line(kit.Say(line, under), theme.RowTall, func() { look(r.Task) }, func() {
		body()
		kit.Arrow()
	})
}

func word(st Status) string {
	switch st {
	case Waiting:
		return locales.RunWaiting()
	case Running:
		return locales.RunWorking()
	case Failed:
		return locales.RunFailed()
	case Interrupted:
		return locales.RunCutOff()
	case OverLimit:
		return locales.RunOverLimit()
	case Expired:
		return locales.RunExpired()
	case Overlapped:
		return locales.RunOverlapped()
	}
	return locales.RunDone()
}

// causes 是这一次为什么不是照常到点做的。
var causes = map[Cause]func() string{CatchUp: locales.RunWhyMissed, Manual: locales.RunWhyYou, Changed: locales.RunWhyChange, Resumed: locales.RunWhyResumed}

func brief(r Run, now time.Time, limit int64) string {
	at := r.Started
	if at.IsZero() {
		at = r.Due
	}
	parts := []string{kit.DayTime(at, now)}
	if took := r.Ended.Sub(r.Started); !r.Started.IsZero() && took >= time.Second { // 提醒一下就说完了
		parts = append(parts, kit.Span(took))
	}
	if used := kit.Used(r.Spent, limit); used != "" && r.Status != OverLimit {
		parts = append(parts, used)
	}
	if why := causes[r.Cause]; why != nil {
		parts = append(parts, why())
	}
	return strings.Join(parts, " · ")
}
