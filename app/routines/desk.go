package routines

import (
	"path/filepath"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// Desk 管例行任务的新建、编辑和删掉，几处界面共用一份。
type Desk struct {
	Book Book
	Now  func() time.Time
	// PickFolder 打开系统的选文件夹窗口，没选就是空的。不在真窗口里是 nil。
	PickFolder func() string
	// Made 在新建了一件以后叫。
	Made func(r Routine)
	// Usual 是没单独定过的一次最多花多少，Typical 是最近一周一件长活大约花多少，0 都是不知道。
	Usual, Typical func() int64

	open, asking *ui.Signal[bool]
	whale        int64
	now          Routine // 正在编辑或者要删的，零值是新建
	raise        bool    // 打开编辑时先把上限往上调一档
}

// NewDesk 做一个。
func NewDesk(book Book, now func() time.Time) *Desk {
	none := func() int64 { return 0 }
	return &Desk{Book: book, Now: now, Made: func(Routine) {}, Usual: none, Typical: none, open: ui.NewSignal(false), asking: ui.NewSignal(false)}
}

// New 新建一件，Edit 改一件，Raise 改一件，上限已经往上调了一档，Remove 先问一句再删。
func (d *Desk) New(whale int64) { d.start(Routine{Whale: whale}, false) }
func (d *Desk) Edit(r Routine)  { d.start(r, false) }
func (d *Desk) Raise(r Routine) { d.start(r, true) }

// Like 新建一件，先照 s 填好，你改过再建。
func (d *Desk) Like(whale int64, s Spec) { d.start(Routine{Whale: whale, Spec: s}, false) }

// EditOf 同 Edit，只知道是哪一件的时候用。已经不在了就什么都不做。
func (d *Desk) EditOf(whale, id int64) {
	if r := find(d.Book.Routines(whale), id); r.ID != 0 {
		d.Edit(r)
	}
}

func (d *Desk) start(r Routine, raise bool) {
	d.whale, d.now, d.raise = r.Whale, r, raise
	d.open.Set(true)
}

func (d *Desk) Remove(r Routine) {
	d.now = r
	d.asking.Set(true)
}

// Asking 说是不是正有一个开着。
func (d *Desk) Asking() bool { return d.open.Get() || d.asking.Get() }

// Dialogs 是这几个小窗口，挂在主窗口上。
func (d *Desk) Dialogs() {
	kit.Dialog(d.open, theme.EditorWidth, d.form)
	kit.Dialog(d.asking, theme.SheetWidth, func(panel ui.Element) {
		r := d.now
		title := "删掉「" + r.Title + "」？"
		panel.Role(ui.RoleAlertDialog).Label(title)
		kit.Aside(func() { kit.Icon("clock", theme.IconHero, theme.Secondary) }, title, func() {
			ui.Text("每次的记录会一起删掉，收不回来。正在做的那次接着做完。").Style(theme.Note, s.LineHeight(theme.LeadPassage))
		})
		kit.Choices(func() {
			kit.Button("取消", kit.Plain, func() { d.asking.Set(false) })
			kit.Button("删掉", kit.Danger, func() { d.asking.Set(false); kit.Tell("没删掉", d.Book.Delete(r.ID)) })
		})
	})
}

var rhythms = []struct {
	is   Rhythm
	name string
}{{Daily, "每天"}, {Workdays, "每个工作日"}, {Weekly, "每周"}, {Monthly, "每月"}, {Hourly, "隔几个小时"}, {Once, "只做一次"}, {OnChange, "文件夹里有变化"}}

// form 是新建和编辑的那张表。改了什么时候，后面要填的几格跟着换。
func (d *Desk) form(panel ui.Element) {
	was, fresh := d.now, d.now.ID == 0
	heading, verb := "新例行任务", "创建"
	if !fresh {
		heading, verb = "编辑「"+was.Title+"」", "存储"
	}
	panel.Label(heading)
	p := PlanOf(was.Spec.Trigger, d.Now())
	title, prompt, wrong := ui.NewSignal(was.Spec.Title), ui.NewSignal(was.Spec.Prompt), ui.NewSignal("")
	rhythm, at, days := ui.NewSignal(p.Rhythm), ui.NewSignal(p.At), ui.NewSignalFunc(p.Days, nil)
	date, every, folder, pattern := ui.NewSignal(p.Date), ui.NewSignal(p.Every), ui.NewSignal(p.Folder), ui.NewSignal(p.Pattern)
	steps := []int64{100_000, 200_000, 500_000, 1_000_000, 3_000_000, 10_000_000}
	limit, stale := ui.NewSignal(was.Spec.Limit), ui.NewSignal(was.Spec.Stale)
	if d.raise {
		for _, v := range steps {
			if v > d.limit(was.Spec.Limit) {
				limit.Set(v)
				break
			}
		}
	}
	plan := func() Plan {
		return Plan{Rhythm: rhythm.Get(), At: at.Get(), Days: days.Get(), Date: date.Get(), Every: every.Get(), Folder: folder.Get(), Pattern: pattern.Get(), Cron: p.Cron}
	}
	ready := func() bool {
		now := plan()
		return strings.TrimSpace(title.Get()) != "" && strings.TrimSpace(prompt.Get()) != "" && (now.Rhythm != Weekly || len(now.Days) > 0) && (now.Rhythm != OnChange || now.Folder != "")
	}
	save := func() {
		if !ui.Untrack(ready) {
			return
		}
		spec := Spec{Title: strings.TrimSpace(title.Peek()), Prompt: strings.TrimSpace(prompt.Peek()), Trigger: ui.Untrack(plan).Trigger(), Timezone: was.Spec.Timezone, Limit: limit.Peek(), Stale: stale.Peek()}
		if spec.Trigger.Folder != "" {
			spec.Stale = 0 // 盯文件夹的说不上错过
		}
		made, err := was, error(nil)
		if fresh {
			made, err = d.Book.Create(d.whale, spec)
		} else {
			err = d.Book.Update(was.ID, spec)
		}
		if err != nil {
			wrong.Set(err.Error())
			return
		}
		d.open.Set(false)
		if fresh {
			d.Made(made)
		}
	}
	ui.Text(heading).Style(theme.Headline, s.MaxLines(2)).Role(ui.RoleHeading)
	kit.Fields(panel, heading, func() {
		kit.Slot("名字", "", func() { kit.Field(title, "每天的日报").Label("名字").AutoFocus().Style(s.Width(s.Fill)) })
		kit.Slot("要它做的", "", func() {
			kit.Area(prompt, "到时候跟它说的话，照平时交代事情那样写", theme.AreaMiddle).Label("要它做的")
		})
		kit.Slot("什么时候", "", func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Align(s.Center), s.Wrap(true)).Children(func() {
				kit.PopUp("什么时候", func() string { return called(rhythm.Get(), p) }, func(m *ui.Menu) {
					for _, r := range rhythms {
						kit.Pick(m, r.name, rhythm.Peek() == r.is, func() { rhythm.Set(r.is) })
					}
					if p.Rhythm == Written {
						m.Separator()
						kit.Pick(m, called(Written, p), rhythm.Peek() == Written, func() { rhythm.Set(Written) })
					}
				})
				ui.DynamicOn(rhythm.Get, func(r Rhythm) { d.when(r, at, date, every) })
			})
			ui.Show(func() bool { return rhythm.Get() == Weekly }, func() { weekdays(days) })
			ui.Show(func() bool { return rhythm.Get() == OnChange }, func() { d.watched(folder, pattern) })
			ui.DynamicOn(func() string { return aside(plan(), was.Spec.Timezone) }, func(text string) {
				if text != "" {
					ui.Text(text).Style(theme.Note, s.LineHeight(theme.LeadPassage))
				}
			})
		})
		kit.Slot("一次最多", "", func() {
			kit.PopUp("一次最多", func() string { return d.Cap(limit.Get()) }, func(m *ui.Menu) {
				all := append([]int64{0}, steps...)
				if !slices.Contains(all, limit.Peek()) {
					all = append(all, limit.Peek())
					slices.Sort(all)
				}
				for _, v := range all {
					kit.Pick(m, d.Cap(v), limit.Peek() == v, func() { limit.Set(v) })
				}
			})
			ui.DynamicOn(func() string { return worth(d.limit(limit.Get()), d.Typical()) }, func(text string) {
				if text != "" {
					ui.Text(text).Style(theme.Note, s.LineHeight(theme.LeadPassage))
				}
			})
		})
		ui.Show(func() bool { return rhythm.Get() != OnChange }, func() {
			kit.Slot("错过了", "", func() {
				kit.PopUp("错过了", func() string { return Late(stale.Get()) }, func(m *ui.Menu) {
					steps := []time.Duration{0, time.Hour, 6 * time.Hour, 24 * time.Hour}
					if !slices.Contains(steps, stale.Peek()) {
						steps = append(steps, stale.Peek())
						slices.Sort(steps)
					}
					for _, v := range steps {
						kit.Pick(m, Late(v), stale.Peek() == v, func() { stale.Set(v) })
					}
				})
			})
		})
	})
	kit.Wrong(wrong)
	kit.Choices(func() {
		kit.Button("取消", kit.Plain, func() { d.open.Set(false) })
		kit.Button(verb, kit.Prominent, save).Disabled(func() bool { return !ready() })
	})
	ui.Shortcut(ui.Cmd, ui.KeyEnter, save) // 写一段话的框里回车是换行，交表用 Cmd+回车
}

func called(r Rhythm, p Plan) string {
	for _, x := range rhythms {
		if x.is == r {
			return x.name
		}
	}
	p.Rhythm = Written
	return p.Words()
}

// aside 是「什么时候」底下那句话，要你知道的才说。
func aside(p Plan, zone string) string {
	switch {
	case p.Rhythm == Monthly && p.Date > 28:
		return "没有 " + kit.Count1(p.Date) + " 号的月份不做"
	case p.Rhythm == OnChange:
		return "应用开着时才盯着，不看里面的子文件夹"
	case zone != "" && p.Rhythm != Once:
		return "照 " + zone + " 的钟点"
	}
	return ""
}

// when 是「多久一次」后面跟着的几格。
func (d *Desk) when(r Rhythm, at *ui.Signal[time.Time], date, every *ui.Signal[int]) {
	switch r {
	case Daily, Workdays, Weekly:
		kit.TimeOfDay(at)
	case Monthly:
		kit.PopUp("几号", func() string { return kit.Count1(date.Get()) + " 号" }, func(m *ui.Menu) {
			for n := 1; n <= 31; n++ {
				kit.Pick(m, kit.Count1(n)+" 号", date.Peek() == n, func() { date.Set(n) })
			}
		})
		kit.TimeOfDay(at)
	case Hourly:
		kit.PopUp("隔几个小时", func() string { return Plan{Rhythm: Hourly, Every: every.Get()}.Words() }, func(m *ui.Menu) {
			for _, n := range []int{1, 2, 3, 4, 6, 8, 12} {
				kit.Pick(m, Plan{Rhythm: Hourly, Every: n}.Words(), every.Peek() == n, func() { every.Set(n) })
			}
		})
	case Once:
		kit.DayOf(at)
		kit.TimeOfDay(at)
	}
}

// weekdays 是一周里挑哪几天，和提醒事项一样，一排七个，点亮的就做。
func weekdays(days *ui.Signal[[]int]) {
	ui.Row().Style(s.Gap(theme.XS)).Role(ui.RoleGroup).Label("周几").Children(func() {
		for _, day := range Week {
			on := func() bool { return slices.Contains(days.Get(), day.Day) }
			b := ui.ButtonBase().Label("周"+day.Name).AccessSelected(on).OnClick(func() {
				now := slices.DeleteFunc(slices.Clone(days.Peek()), func(n int) bool { return n == day.Day })
				if len(now) == len(days.Peek()) {
					now = append(now, day.Day)
				}
				days.Set(now)
			}).Style(s.Size(theme.Pt(theme.FieldHeight)), s.Radius(theme.RadiusRound), s.Align(s.Center), s.Justify(s.Center), s.Shrink(0), s.Dynamic(func() s.Attr {
				if on() {
					return s.Of(s.Background(theme.Accent), s.Pressed(s.Background(theme.Pushed)))
				}
				return s.Of(s.Background(theme.Fill), s.Pressed(s.Background(theme.Held)))
			}))
			b.Children(func() {
				ui.Text(day.Name).Style(theme.Body, s.TextColor(func() s.Color {
					if on() {
						return theme.OnAccent
					}
					return theme.Label
				}))
			})
		}
	})
}

// watched 是盯哪个文件夹、只看什么样的文件。
func (d *Desk) watched(folder, pattern *ui.Signal[string]) {
	c := ui.Current()
	ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
		ui.DynamicOn(folder.Get, func(now string) {
			if now != "" {
				kit.Icon("folder", theme.IconBar, theme.Secondary)
				ui.Text(filepath.Base(now)).Style(theme.Body, theme.OneLine, s.MinWidth(0)).TruncateMiddle().Tooltip(now)
			}
		})
		kit.SmallButton(func() string {
			if folder.Get() == "" {
				return "选文件夹…"
			}
			return "换一个…"
		}, func() {
			go func() {
				if got := d.PickFolder(); got != "" {
					c.Post(func() { folder.Set(got) })
				}
			}()
		}).Disabled(d.PickFolder == nil)
		ui.Box().Style(s.Grow(1))
		kit.Field(pattern, "全部文件，或者 *.pdf").Label("只看这样的文件").Style(s.Width(theme.FieldWidth), s.Shrink(0))
	})
}
