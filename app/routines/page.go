package routines

import (
	"cmp"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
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
// look 打开做那一次的长活，said 去你要它做的那句话。top 是上面被盖住多高。
func (d *Desk) Page(whale, id int64, top func() float32, look func(task int64), said func(entry int64)) {
	now := d.follow(whale, id)
	type history struct {
		runs []Run
		err  error
	}
	past := kit.Follow(d.Book.Watch, func() history { r, err := d.Book.Runs(id); return history{r, err} })
	busy := func() bool {
		return slices.ContainsFunc(past.Get().runs, func(r Run) bool { return r.Status == Running || r.Status == Waiting })
	}
	ui.ScrollView().ScrollPadding(func() (float32, float32) { return top(), 0 }).Label("例行任务").Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Gap(theme.LG), s.Dynamic(func() s.Attr {
		return s.Padding(top()+theme.SM, theme.PanelInset, theme.LG, theme.PanelInset)
	})).Children(func() {
		kit.Panel(func() {
			kit.Still(theme.Row, func() {
				ui.Text(func() string { return now().When }).Style(theme.Body, theme.Figures, s.MaxLines(2), s.Grow(1), s.MinWidth(0))
				d.toggle(now)
			})
			ui.DynamicOn(func() string { return bad(now(), d.Now()) }, func(why string) {
				if why == "" {
					return
				}
				kit.Rule(theme.MD)
				kit.Still(theme.Row, func() {
					kit.Icon("exclamationmark.circle.fill", theme.IconBar, theme.Bad)
					ui.Text(why).Style(theme.Body, theme.Figures, s.MaxLines(3), s.Grow(1), s.MinWidth(0))
				})
			})
			kit.Rule(theme.MD)
			kit.Still(theme.Row, func() { fact("下一次", func() string { return next(now(), d.Now()) }) })
			kit.Rule(theme.MD)
			kit.Still(theme.Row, func() {
				fact("一次最多", func() string { limit, _ := d.most(now().Spec.Limit); return limit })
				ui.Show(func() bool { _, usual := d.most(now().Spec.Limit); return usual }, func() {
					ui.Text("照设置里的").Style(theme.Note, theme.OneLine, s.Shrink(0))
				})
			})
			ui.Show(func() bool { return now().Spec.Trigger.Folder == "" }, func() {
				kit.Rule(theme.MD)
				kit.Still(theme.Row, func() { fact("电脑睡着错过了", func() string { return Late(now().Spec.Stale) }) })
			})
			kit.Rule(theme.MD)
			kit.Foot(func() {
				kit.Button("现在做一次", kit.Plain, func() { d.run(id) }).Disabled(busy)
				ui.Show(func() bool { return now().Over }, func() { // 不放宽，下次多半还停在这里
					kit.Button("调高上限…", kit.Prominent, func() { d.Raise(ui.Untrack(now)) })
				})
			})
		})
		kit.GroupWith("要它做的", "", nil, func() {
			ui.Text(func() string { return now().Spec.Prompt }).Style(theme.Body, theme.Passage, s.Width(s.Fill), s.Padding(theme.SM, theme.MD)).Selectable()
			ui.Show(func() bool { return now().Entry != 0 }, func() {
				kit.Rule(theme.MD)
				kit.Line("看原话", theme.Row, func() { said(ui.Untrack(now).Entry) }, func() {
					ui.Text("看原话").Style(theme.Body, theme.OneLine, s.Grow(1))
					kit.Icon("chevron.right", theme.IconTick, theme.Tertiary)
				})
			})
		})
		kit.GroupWith("做过的", "", nil, func() {
			ui.DynamicOn(func() string { // 一次都没有，或者读不出来
				switch h := past.Get(); {
				case h.err != nil:
					return "没读出来：" + h.err.Error()
				case len(h.runs) == 0:
					return "还没做过"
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
				}
				ui.For(ui.NewMemoFunc(func() []row {
					var out []row
					for i, r := range past.Get().runs {
						out = append(out, row{r, i == 0})
					}
					return out
				}, nil), func(r row) int64 { return r.ID }, func(r row) {
					ui.Column().Style(s.Width(s.Fill)).Children(func() {
						if !r.first {
							kit.Rule(theme.Lead)
						}
						once(r.Run, d.Now(), d.limit(now().Spec.Limit), look)
					})
				})
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
			kit.Button("删掉例行任务…", kit.Danger, func() { d.Remove(ui.Untrack(now)) })
		})
	})
}

func fact(name string, now func() string) {
	ui.Text(name).Style(theme.Body, theme.OneLine, s.Shrink(0))
	ui.Text(now).Style(theme.Body, theme.Figures, theme.OneLine, s.Grow(1), s.MinWidth(0), s.TextAlign(s.End), s.TextColor(theme.Secondary))
}

// next 是下一次什么时候，没有下一次就说为什么。
func next(r Routine, now time.Time) string {
	switch {
	case r.Paused:
		return "停着"
	case r.Spec.Trigger.Folder != "":
		return "文件一变就做"
	case r.Next.IsZero():
		return "没有了"
	}
	return kit.Day(r.Next, now) + " " + kit.Clock(r.Next)
}

// most 是一次最多花多少，usual 说这个数是不是设置里的。设置里的读不出来就只说照它的。
func (d *Desk) most(limit int64) (words string, usual bool) {
	if limit != 0 {
		return kit.Tokens(limit), false
	}
	if n := d.Usual(); n > 0 {
		return kit.Tokens(n), true
	}
	return "照设置里的", false
}

// Cap 是一次最多花多少的说法，Late 是错过了怎么办的说法。
func (d *Desk) Cap(limit int64) string {
	words, usual := d.most(limit)
	if usual {
		return "照设置里的，" + words
	}
	return words
}

// limit 是真正管用的那个上限，0 是不知道。
func (d *Desk) limit(own int64) int64 { return cmp.Or(own, d.Usual()) }

// worth 把一个上限换算成看得懂的：照最近一周，够做几件长活。算不出来就是空的。
func worth(limit, typical int64) string {
	switch {
	case limit <= 0 || typical <= 0:
		return ""
	case limit < typical:
		return "照最近一周，一件长活大约要 " + kit.Tokens(typical) + "，这些多半不够"
	}
	return "照最近一周，大约够做 " + kit.Count1(int(limit/typical)) + " 件长活"
}

func Late(stale time.Duration) string {
	switch {
	case stale == 0:
		return "醒来补一次"
	case stale%(24*time.Hour) == 0:
		return kit.Count1(int(stale/(24*time.Hour))) + " 天以内补一次"
	}
	return kit.Span(stale) + "以内补一次"
}

// once 是做过的一次：怎么样，什么时候，多久。没做成的、没做的都照实说，快花到上限的也说。
func once(r Run, now time.Time, limit int64, look func(task int64)) {
	lead := func() {
		switch r.Status {
		case Running:
			kit.Pulse(theme.IconNote.Size, theme.Accent)
		case Waiting:
			kit.Icon("clock", theme.IconBar, theme.Secondary)
		case Failed, Interrupted, OverLimit:
			kit.Icon("exclamationmark.circle.fill", theme.IconBar, theme.Bad)
		case Expired, Overlapped:
			kit.Icon("minus.circle", theme.IconBar, theme.Secondary)
		default:
			kit.Icon("checkmark", theme.IconBar, theme.Secondary)
		}
	}
	line, under := cmp.Or(r.Line, word(r.Status)), brief(r, now, limit)
	body := func() {
		kit.Two(func() { ui.Text(line).Style(theme.Body, s.MaxLines(3)) }, func() { ui.Text(under).Style(theme.Note, theme.Figures, s.MaxLines(2)) })
	}
	if r.Task == 0 {
		kit.Entry(theme.RowTall, lead, body).Role(ui.RoleGroup).Label(line + "，" + under)
		return
	}
	kit.EntryButton(theme.RowTall, line+"，"+under, func() { look(r.Task) }, lead, func() {
		body()
		kit.Icon("chevron.right", theme.IconTick, theme.Tertiary)
	})
}

func word(st Status) string {
	switch st {
	case Waiting:
		return "在排队"
	case Running:
		return "正在做"
	case Failed:
		return "没做成"
	case Interrupted:
		return "中断了"
	case OverLimit:
		return "花到上限，停了"
	case Expired:
		return "错过太久，没有补"
	case Overlapped:
		return "上一次还没做完，这次跳过了"
	}
	return "做完了"
}

func brief(r Run, now time.Time, limit int64) string {
	at := r.Started
	if at.IsZero() {
		at = r.Due
	}
	parts := []string{kit.Day(at, now) + " " + kit.Clock(at)}
	if !r.Started.IsZero() && !r.Ended.IsZero() {
		parts = append(parts, kit.Span(r.Ended.Sub(r.Started)))
	}
	if used := kit.Used(r.Spent, limit); used != "" && r.Status != OverLimit {
		parts = append(parts, used)
	}
	if why := map[Cause]string{CatchUp: "补的", Manual: "你点的", Changed: "文件变了"}[r.Cause]; why != "" {
		parts = append(parts, why)
	}
	return strings.Join(parts, " · ")
}
