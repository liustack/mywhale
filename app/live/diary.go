package live

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/calendar"
	"github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
)

// 日历和提醒事项：开关，和要改它们的那张审批。

type diaries struct{ l *Live }

func (d diaries) Watch(fn func()) (stop func()) { return d.l.extras.diaries.watch(fn) }

// Look 听着的时候引擎隔一会儿就去问系统，变了从事件里回来。
func (d diaries) Look(fn func()) (stop func()) {
	quiet := d.Watch(fn)
	ctx, leave := context.WithCancel(d.l.ctx)
	go d.l.eng.WatchCalendars(ctx)
	return func() { leave(); quiet() }
}

func (d diaries) Diary(k connectors.Diary) connectors.DiaryUse {
	all := d.l.extras.diaries.of(0)
	if i := slices.Index(connectors.Kept, k); i < len(all) {
		return all[i]
	}
	return connectors.DiaryUse{}
}

func (l *Live) readDiaries(int64) ([]connectors.DiaryUse, error) {
	all, err := l.eng.Calendars(l.ctx)
	if err != nil {
		return nil, err
	}
	out := make([]connectors.DiaryUse, len(connectors.Kept))
	for _, u := range all {
		out[slices.Index(connectors.Kept, connectors.Diary(u.Kind))] = connectors.DiaryUse{
			Connector: u.Connector, On: u.On, Supported: u.Supported, Needs: u.Needs, Usable: u.Usable, Leave: connectors.Leave(u.Access), Asking: u.Asking,
		}
	}
	return out, nil
}

func (d diaries) Set(k connectors.Diary, on bool) error {
	return rack(d).change(func() error { return d.l.eng.SetCalendar(d.l.ctx, engine.CalendarKind(k), on) })
}

func (d diaries) Ask(k connectors.Diary) error {
	return d.l.using(func() error { return d.l.eng.AllowCalendar(engine.CalendarKind(k)) })
}

// diaryOf 认出自带的两个连接器在底下的名字。
func diaryOf(name string) (connectors.Diary, bool) {
	switch name {
	case connector.Calendar:
		return connectors.Calendar, true
	case connector.Reminders:
		return connectors.Reminders, true
	}
	return "", false
}

// layDiary 把要改日历的一次调用排成几行看得懂的字：改的是哪一条，从什么改成什么。
func (l *Live) layDiary(r *approvals.Request, c *engine.CalendarChange, whole bool) {
	kind := connectors.Diary(c.Kind)
	event := kind == connectors.Calendar
	r.Icon, r.Why = kind.Icon(), ""
	r.Title = diaryTitle(c)
	if !r.Loses && r.Title == "" {
		panic("live: no words for " + string(c.Do))
	}
	if !whole {
		return
	}
	was, set := c.Was, c.Set
	if was == nil {
		was = &engine.CalendarEntry{}
	}
	if set == nil {
		set = &calendar.Fields{}
	}
	// 新的只有以后的样子，删的只有现在的样子，改的两样都有。
	add := func(icon string, name func() string, now string, to *string) {
		f := approvals.Fact{Icon: icon, Name: name(), Now: now}
		switch {
		case to == nil || *to == now:
			if now == "" {
				return
			}
		case c.Was == nil:
			if f.Now = *to; f.Now == "" {
				return
			}
		default:
			f.Changes, f.Was, f.Now = true, now, *to
		}
		r.Facts = append(r.Facts, f)
	}
	changed := c.Do == calendar.Update
	if changed {
		if set.Title != nil && *set.Title != was.Title {
			add("textformat", locales.FactTitle, was.Title, set.Title)
		}
	}
	if event {
		add("clock", locales.FactWhen, l.span(was.Start, was.End), l.spanSet(was, set))
	} else {
		add("clock", locales.FactDue, l.moment(was.Due), ptrOf(set.Due, l.moment))
	}
	place, name, icon := (*string)(nil), locales.FactCalendar, kit.Calendar
	if !event {
		name, icon = locales.FactList, kit.Reminders
	}
	if c.Place != "" {
		place = &c.Place
	}
	add(icon, name, was.Place, place)
	if set.Every != "" {
		every := repeating(set.Every)
		if set.Until != "" {
			every = kit.Named(func(day string) string { return locales.EventUntil(repeating(set.Every), day) }, l.moment(set.Until))
		}
		add(kit.Routine, locales.FactRepeats, "", &every)
	}
	// 别的几样，改的时候只写改了的，不改的不占地方。
	rest := func(icon string, name func() string, now string, to *string) {
		if !changed || to != nil && *to != now {
			add(icon, name, now, to)
		}
	}
	rest("mappin.and.ellipse", locales.FactPlace, was.Location, set.Location)
	if set.Alerts != nil {
		to := alerts(set.Alerts)
		now := ""
		if c.Was != nil {
			now = alerts(was.Alerts)
		}
		rest(kit.Reminder, locales.FactAlerts, now, &to)
	}
	priority := func(n int) string {
		if n == 0 && set.Priority == nil {
			return ""
		}
		return priorityWord(n)
	}
	rest("exclamationmark", locales.FactPriority, priority(was.Priority), ptrOf(set.Priority, priority))
	rest("text.alignleft", locales.FactNotes, was.Notes, set.Notes)
	say := func(icon, line string) { r.Facts = append(r.Facts, approvals.Fact{Icon: icon, Now: line}) }
	if was.People > 0 {
		say("person.2", locales.EventPeople(was.People))
	}
	switch {
	case !was.Repeats || c.Do == calendar.Reopen:
	case event && !c.Later:
		say(kit.Routine, locales.EventOnlyThis())
	case event && changed:
		say(kit.Routine, locales.EventLater())
	case c.Do == calendar.Complete:
		say(kit.Routine, locales.ReminderMovesOn())
	case !event && c.Do == calendar.Delete:
		say(kit.Routine, locales.ReminderAllGone())
	}
}

// diaryTitle 是那张卡片的标题。删掉的由 losing 说。
func diaryTitle(c *engine.CalendarChange) string {
	title := func() string {
		if c.Was != nil {
			return oneLine(c.Was.Title)
		}
		return oneLine(*c.Set.Title)
	}
	switch {
	case c.Do == calendar.Create && c.Kind == engine.CalendarEvents:
		return locales.ApprovalEventAdd(title())
	case c.Do == calendar.Create:
		return locales.ApprovalReminderAdd(title())
	case c.Do == calendar.Update && c.Kind == engine.CalendarEvents:
		return locales.ApprovalEventChange(title())
	case c.Do == calendar.Update:
		return locales.ApprovalReminderChange(title())
	case c.Do == calendar.Complete:
		return locales.ApprovalReminderDone(title())
	case c.Do == calendar.Reopen:
		return locales.ApprovalReminderReopen(title())
	}
	return ""
}

func ptrOf[T any](v *T, say func(T) string) *string {
	if v == nil {
		return nil
	}
	s := say(*v)
	return &s
}

// at 认一个日子或钟点，照这台电脑的钟。认不出是引擎的错，它给的只有这两种。
func (l *Live) at(text string) (t time.Time, day bool) {
	t, err := time.ParseInLocation(time.DateOnly, text, l.Now().Location())
	if err == nil {
		return t, true
	}
	t, err = time.ParseInLocation("2006-01-02T15:04", text, l.Now().Location())
	if err != nil {
		panic(err)
	}
	return t, false
}

// moment 是一个日子或钟点。
func (l *Live) moment(text string) string {
	if text == "" {
		return ""
	}
	t, day := l.at(text)
	if day {
		return kit.Day(t, l.Now())
	}
	return kit.DayTime(t, l.Now())
}

// span 是一个日程在什么时候。同一天的只写一遍日子。
func (l *Live) span(from, to string) string {
	if from == "" {
		return ""
	}
	a, day := l.at(from)
	b := a
	if to != "" {
		b, _ = l.at(to)
	}
	one := a.Format(time.DateOnly) == b.Format(time.DateOnly)
	switch {
	case day && one:
		return locales.EventAllDay(l.moment(from))
	case day:
		return locales.EventAllDay(between(l.moment(from), l.moment(to)))
	case to == "":
		return l.moment(from)
	case one:
		return between(l.moment(from), kit.Clock(b))
	}
	return between(l.moment(from), l.moment(to))
}

// spanSet 是改完以后在什么时候。只给了开头，一样长往后挪，和真的那样。
func (l *Live) spanSet(was *engine.CalendarEntry, set *calendar.Fields) *string {
	if set.Start == nil {
		return nil
	}
	end := ""
	if set.End != nil {
		end = *set.End
	} else if was.Start != "" && was.End != "" {
		from, day := l.at(was.Start)
		to, _ := l.at(was.End)
		if next, whole := l.at(*set.Start); whole == day {
			form := "2006-01-02T15:04"
			if day {
				form = time.DateOnly
			}
			end = next.Add(to.Sub(from)).Format(form)
		}
	}
	s := l.span(*set.Start, end)
	return &s
}

// between 是从哪到哪，挨着汉字的数字空一格。
func between(from, to string) string {
	const later = "\uE001" // 替后一头占着位置
	half := kit.Named(func(a string) string { return locales.EventSpan(a, later) }, from)
	return kit.Named(func(b string) string { return strings.Replace(half, later, b, 1) }, to)
}

func repeating(every string) string {
	return map[string]func() string{"day": locales.EventEveryDay, "week": locales.EventEveryWeek, "month": locales.EventEveryMonth, "year": locales.EventEveryYear}[every]()
}

func alerts(before []int) string {
	if len(before) == 0 {
		return locales.EventNoAlert()
	}
	var out []string
	for _, m := range before {
		switch d := time.Duration(m) * time.Minute; {
		case m == 0:
			out = append(out, locales.EventAlertAt())
		default:
			out = append(out, locales.EventAlertBefore(kit.Span(d)))
		}
	}
	return kit.List(out...)
}

func priorityWord(n int) string {
	switch {
	case n == 0:
		return locales.PriorityNone()
	case n < 5:
		return locales.PriorityHigh()
	case n == 5:
		return locales.PriorityMedium()
	}
	return locales.PriorityLow()
}

// diaryObject 是对话里那一步后面写的：找的词，或者起的名字。编号不是给人看的，不写。
func diaryObject(args json.RawMessage) string {
	var a struct{ Query, Title string }
	if json.Unmarshal(args, &a) != nil {
		return ""
	}
	return oneLine(kit.List(a.Title, a.Query))
}
