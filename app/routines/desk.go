package routines

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Desk 管例行任务的新建、编辑和删掉，几处界面共用一份。
type Desk struct {
	Book Book
	Now  func() time.Time
	// PickFolder 打开系统的选文件夹窗口，没选就是空的。不在真窗口里是 nil。
	PickFolder func() string
	// Made 在新建了一件，或者从表单里试一件以后叫，去看它那一页。
	Made func(r Routine)
	// Usual 是没单独定过的一次最多花多少，Typical 是最近一周一个后台任务大约花多少，0 都是不知道。
	Usual, Typical func() int64

	open, asking *ui.Signal[bool]
	whale        int64
	now          Routine // 正在编辑或者要删的，零值是新建
	raise        bool    // 打开编辑时先把上限往上调一档
	offer        int64   // 新建的这一件是照哪条建议来的，0 是你自己要建的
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
	d.whale, d.now, d.raise, d.offer = r.Whale, r, raise, 0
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
		title := locales.CommonDeleteTitle(r.Title)
		panel.Role(ui.RoleAlertDialog).Label(title)
		kit.Aside(func() { kit.Icon(kit.Routine, theme.IconHero, theme.Secondary) }, title, func() {
			ui.Text(locales.RoutineDeleteDetail).Style(theme.Note, s.LineHeight(theme.LeadPassage))
		})
		kit.Choices(func(big kit.Large) {
			big.Button(locales.CommonCancel(), kit.Plain, func() { d.asking.Set(false) })
			big.Delete(locales.CommonDelete(), r.Title, func() { d.asking.Set(false); kit.Tell(locales.CommonNotDeleted(), d.Book.Delete(r.ID)) })
		})
	})
}

var rhythms = []struct {
	is   Rhythm
	name func() string
}{{Daily, locales.RoutineDaily}, {Workdays, locales.RoutineWorkdays}, {Weekly, locales.RoutineWeekly}, {Monthly, locales.RoutineMonthly}, {Hourly, locales.RoutineHourly}, {Once, locales.RoutineOnce}, {OnChange, locales.RoutineOnFolder}}

// form 是新建和编辑的那张表。改了什么时候，后面要填的几格跟着换。
func (d *Desk) form(panel ui.Element) {
	was, fresh := d.now, d.now.ID == 0
	heading, verb := locales.RoutineFormNew(), locales.CommonCreate()
	if !fresh {
		heading, verb = locales.CommonEditTitle(was.Title), locales.CommonSave()
	}
	panel.Label(heading)
	p := PlanOf(was.Spec.Trigger, d.Now())
	const work, remind = 0, 1
	kind := ui.NewSignal(work)
	if was.Spec.Remind != "" {
		kind = ui.NewSignal(remind)
	}
	reminds := func() bool { return kind.Get() == remind }
	title, prompt, wrong := ui.NewSignal(was.Spec.Title), ui.NewSignal(cmp.Or(was.Spec.Remind, was.Spec.Prompt)), ui.NewSignal("")
	rhythm, at, days := ui.NewSignal(p.Rhythm), ui.NewSignal(p.At), ui.NewSignalFunc(p.Days, nil)
	date, every, folder, pattern := ui.NewSignal(p.Date), ui.NewSignal(p.Every), ui.NewSignal(p.Folder), ui.NewSignal(p.Pattern)
	single, ends, until := ui.NewSignal(p.Single), ui.NewSignal(!p.Until.IsZero()), ui.NewSignal(p.Until)
	if p.Until.IsZero() {
		until = ui.NewSignal(d.Now().Truncate(time.Hour).Add(2 * time.Hour))
	}
	steps := []int64{100_000, 200_000, 500_000, 1_000_000, 3_000_000, 10_000_000}
	most := was.Spec.Limit
	if d.raise {
		for _, v := range steps {
			if v > d.limit(was.Spec.Limit) {
				most = v
				break
			}
		}
	}
	limit, stale := ui.NewSignal(most), ui.NewSignal(was.Spec.Stale)
	plan := func() Plan {
		now := Plan{Rhythm: rhythm.Get(), At: at.Get(), Days: days.Get(), Date: date.Get(), Every: every.Get(), Folder: folder.Get(), Pattern: pattern.Get(), Single: single.Get(), Cron: p.Cron}
		if now.Single && ends.Get() {
			now.Until = until.Get()
		}
		return now
	}
	ready := func() bool {
		now := plan()
		return strings.TrimSpace(title.Get()) != "" && strings.TrimSpace(prompt.Get()) != "" && (now.Rhythm != Weekly || len(now.Days) > 0) && (now.Rhythm != OnChange || now.Folder != "")
	}
	// keep 存下来，关掉表单。add 是新的怎么建。
	keep := func(add func(whale int64, s Spec) (Routine, error)) (r Routine, ok bool) {
		if !ui.Untrack(ready) {
			return was, false
		}
		spec := Spec{Title: strings.TrimSpace(title.Peek()), Prompt: strings.TrimSpace(prompt.Peek()), Trigger: ui.Untrack(plan).Trigger(), Timezone: was.Spec.Timezone, Limit: limit.Peek(), Stale: stale.Peek()}
		if spec.Trigger.Folder != "" {
			spec.Stale = 0 // 盯文件夹的说不上错过
		}
		if ui.Untrack(reminds) { // 不花钱，错过了总会补
			spec.Remind, spec.Prompt, spec.Limit, spec.Stale = spec.Prompt, "", 0, 0
		}
		made, err := was, error(nil)
		if fresh {
			made, err = add(d.whale, spec)
		} else {
			err = d.Book.Update(was.ID, spec)
		}
		if err != nil {
			wrong.Set(err.Error())
			return was, false
		}
		d.open.Set(false)
		return made, true
	}
	create, draft := d.Book.Create, d.Book.Draft
	if offer := d.offer; offer != 0 {
		create = func(_ int64, s Spec) (Routine, error) { return d.Book.Take(offer, s, false) }
		draft = func(_ int64, s Spec) (Routine, error) { return d.Book.Take(offer, s, true) }
	}
	save := func() {
		if made, ok := keep(create); ok && fresh {
			d.Made(made)
		}
	}
	try := func() { // 新的先停着，看过它会做什么再启用
		if made, ok := keep(draft); ok {
			d.Made(made)
			d.try(made.ID)
		}
	}
	ui.Text(heading).Style(theme.Headline, s.MaxLines(2)).Role(ui.RoleHeading)
	kit.Fields(panel, heading, save, func() {
		kit.Slot(locales.CommonFieldName(), "", func() {
			kit.Field(title, locales.RoutineFormNameHint()).OnSubmit(save).Label(locales.CommonFieldName).AutoFocus().Style(s.Width(s.Fill))
		})
		kit.Slot(locales.RoutineFormKind(), "", func() {
			ui.Row().Children(func() {
				kit.Segments(kind, locales.RoutineFormKind(), locales.RoutineFormWork(), locales.RoutineReminder())
			})
		})
		ui.Effect(func() {
			if reminds() && rhythm.Peek() == OnChange {
				rhythm.Set(Daily) // 提醒只按时间来
			}
		})
		ui.DynamicOn(reminds, func(reminds bool) {
			words, hint := locales.RoutineFormWhat, locales.RoutineFormWhatHint()
			if reminds {
				words, hint = locales.RoutineFormRemind, ""
			}
			kit.Slot(words(), "", func() {
				kit.Area(prompt, hint, theme.AreaMiddle).Label(words)
			})
		})
		kit.Slot(locales.RoutineFormWhen(), "", func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Align(s.Center), s.Wrap(true)).Children(func() {
				kit.PopUp(locales.RoutineFormWhen(), func() string { return called(rhythm.Get(), p) }, func(m *ui.Menu) {
					for _, r := range rhythms {
						if kind.Peek() == remind && r.is == OnChange {
							continue
						}
						kit.Pick(m, r.name(), rhythm.Peek() == r.is, func() { rhythm.Set(r.is) })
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
		ui.Show(func() bool { return rhythm.Get() == OnChange }, func() {
			kit.Slot(locales.RoutineFormSingle(), "", func() {
				ui.Row().Style(s.Height(theme.Pt(theme.HeightRegular)), s.Align(s.Center)).Children(func() {
					kit.Toggle(single, locales.RoutineFormSingle(), func() {})
				})
			})
			ui.Show(single.Get, func() { d.latest(ends, until) })
		})
		ui.Show(func() bool { return !reminds() }, func() {
			kit.Slot(locales.RoutineFormMost(), "", func() {
				kit.PopUp(locales.RoutineFormMost(), func() string { return d.Cap(limit.Get()) }, func(m *ui.Menu) {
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
				kit.Slot(locales.RoutineFormMissed(), "", func() {
					kit.PopUp(locales.RoutineFormMissed(), func() string { return Late(stale.Get()) }, func(m *ui.Menu) {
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
	})
	kit.Wrong(wrong)
	kit.Choices(func(big kit.Large) {
		big.Button(locales.CommonCancel(), kit.Plain, func() { d.open.Set(false) })
		ui.Show(func() bool { return !reminds() }, func() {
			big.Button(locales.RoutineTryFirst(), kit.Plain, try).Disabled(func() bool { return !ready() })
		})
		big.Button(verb, kit.Prominent, save).Disabled(func() bool { return !ready() })
	})
}

func called(r Rhythm, p Plan) string {
	for _, x := range rhythms {
		if x.is == r {
			return x.name()
		}
	}
	p.Rhythm = Written
	return p.Words()
}

// aside 是「什么时候」底下那句话，要你知道的才说。
func aside(p Plan, zone string) string {
	switch {
	case p.Rhythm == Monthly && p.Date > 28:
		return locales.RoutineShortMonths(p.Date)
	case p.Rhythm == OnChange:
		return locales.RoutineWhileClosed()
	case zone != "" && p.Rhythm != Once:
		return locales.RoutineZone(zone)
	}
	return ""
}

// when 是「多久一次」后面跟着的几格。
func (d *Desk) when(r Rhythm, at *ui.Signal[time.Time], date, every *ui.Signal[int]) {
	switch r {
	case Daily, Workdays, Weekly:
		kit.TimeOfDay(at)
	case Monthly:
		kit.PopUp(locales.RoutineDayOfMonth(), func() string { return locales.RoutineDate(date.Get()) }, func(m *ui.Menu) {
			for n := 1; n <= 31; n++ {
				kit.Pick(m, locales.RoutineDate(n), date.Peek() == n, func() { date.Set(n) })
			}
		})
		kit.TimeOfDay(at)
	case Hourly:
		kit.PopUp(locales.RoutineEveryLabel(), func() string { return Plan{Rhythm: Hourly, Every: every.Get()}.Words() }, func(m *ui.Menu) {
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
	ui.Row().Style(s.Gap(theme.XS)).Role(ui.RoleGroup).Label(locales.RoutineWeekdays).Children(func() {
		for _, day := range Week {
			n := int(day)
			on := func() bool { return slices.Contains(days.Get(), n) }
			b := ui.ButtonBase().Label(locales.WhenWeekdayName(dayOf(day))).AccessSelected(on).OnClick(func() {
				now := slices.DeleteFunc(slices.Clone(days.Peek()), func(d int) bool { return d == n })
				if len(now) == len(days.Peek()) {
					now = append(now, n)
				}
				days.Set(now)
			}).Style(s.Size(theme.Pt(theme.HeightRegular)), s.Radius(theme.RadiusRound), s.Align(s.Center), s.Justify(s.Center), s.Shrink(0), s.Dynamic(func() s.Attr {
				if on() {
					return s.Of(s.Background(theme.Accent), s.Pressed(s.Background(theme.Pushed)))
				}
				return s.Of(s.Background(theme.Fill), s.Pressed(s.Background(theme.Held)))
			}))
			b.Children(func() {
				ui.Text(locales.WhenWeekdayLetter(dayOf(day))).Style(theme.Body, s.TextColor(func() s.Color {
					if on() {
						return theme.OnAccent
					}
					return theme.Label
				}))
			})
		}
	})
}

// latest 是等一次的最晚等到什么时候，不填就一直等。
func (d *Desk) latest(ends *ui.Signal[bool], until *ui.Signal[time.Time]) {
	said := func(ends bool) string {
		if ends {
			return locales.RoutineUntilThen()
		}
		return locales.RoutineNoEnd()
	}
	kit.Slot(locales.RoutineFormLatest(), "", func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Align(s.Center), s.Wrap(true)).Children(func() {
			kit.PopUp(locales.RoutineFormLatest(), func() string { return said(ends.Get()) }, func(m *ui.Menu) {
				for _, v := range []bool{false, true} {
					kit.Pick(m, said(v), ends.Peek() == v, func() { ends.Set(v) })
				}
			})
			ui.Show(ends.Get, func() { d.when(Once, until, nil, nil) })
		})
	})
}

// watched 是盯哪个文件夹、只看什么样的文件。
func (d *Desk) watched(folder, pattern *ui.Signal[string]) {
	c := ui.Current()
	ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
		ui.DynamicOn(folder.Get, func(now string) {
			if now != "" {
				kit.Icon(kit.SymFolder, theme.IconRow, theme.Secondary)
				ui.Text(filepath.Base(now)).Style(theme.Body, theme.OneLine, s.MinWidth(0)).TruncateMiddle().Tooltip(now)
			}
		})
		kit.Button(func() string {
			if folder.Get() == "" {
				return locales.RoutineChooseFolder()
			}
			return locales.RoutineOtherFolder()
		}, kit.Plain, func() {
			go func() {
				if got := d.PickFolder(); got != "" {
					c.Post(func() { folder.Set(got) })
				}
			}()
		}).Disabled(d.PickFolder == nil)
		ui.Box().Style(s.Grow(1))
		kit.Field(pattern, locales.RoutinePatternHint()).Label(locales.RoutinePatternLabel).Style(s.Width(theme.FieldWidth), s.Shrink(0))
	})
}
