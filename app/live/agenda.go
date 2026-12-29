package live

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/routines"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/routine"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/tools/toolname"
)

// 例行任务。

type agenda struct{ l *Live }

func (a agenda) Routines(whaleID int64) []routines.Routine { return a.l.routines.of(whaleID) }
func (a agenda) Watch(fn func()) (stop func())             { return a.l.routines.watch(fn) }

func (l *Live) readRoutines(whaleID int64) ([]routines.Routine, error) {
	all, err := l.eng.Routines(l.ctx, whaleID)
	if err != nil {
		return nil, err
	}
	out := make([]routines.Routine, len(all))
	for i, r := range all {
		out[i] = l.routine(r)
	}
	return out, nil
}

func (l *Live) routine(r engine.Routine) routines.Routine {
	t := r.Trigger
	out := routines.Routine{
		ID: r.ID, Whale: r.WhaleID, Title: r.Title, Paused: r.Paused, Next: r.Next, Entry: r.MessageID, Last: locales.RoutinePastNone(), LastOK: true,
		Spec: routines.Spec{Title: r.Title, Prompt: r.Prompt, Remind: r.Remind, Timezone: r.Timezone, Limit: r.TokenCap, Stale: r.StaleAfter, FollowUp: r.FollowUp,
			Trigger: routines.Trigger{Cron: t.Cron, At: t.At, Folder: t.Watch.Path, Pattern: t.Watch.Pattern, Once: t.Once, Until: t.Until}},
	}
	out.When = when(out.Spec.Trigger, l.Now())
	if t.Cron != "" && !here(r.Timezone, l.Now()) {
		out.When = locales.WhenZone(out.When, r.Timezone)
	}
	out.When = routines.Called(out.Spec, out.When)
	if r.Last != nil {
		out.Last, out.Ran = ranLine(*r.Last), r.Last.DueAt
		switch r.Last.Status {
		case routine.StatusFailed, routine.StatusInterrupted, routine.StatusOverCap, routine.StatusSkippedExpired, routine.StatusSkippedOverlap:
			out.LastOK = false
			out.Over = r.Last.Status == routine.StatusOverCap
		}
	}
	return out
}

// here 报告一个时区这会儿和这台电脑的钟点是不是一样。
func here(zone string, now time.Time) bool {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return false
	}
	_, a := now.Zone()
	_, b := now.In(loc).Zone()
	return a == b
}

func (a agenda) spec(s routines.Spec) engine.RoutineSpec {
	return engine.RoutineSpec{
		Title: s.Title, Prompt: s.Prompt, Remind: s.Remind, Timezone: s.Timezone, TokenCap: s.Limit, StaleAfter: s.Stale,
		Trigger: engine.RoutineTrigger{Cron: s.Trigger.Cron, At: s.Trigger.At, Watch: engine.Watch{Path: s.Trigger.Folder, Pattern: s.Trigger.Pattern}, Once: s.Trigger.Once, Until: s.Trigger.Until},
	}
}

func (a agenda) Create(whaleID int64, s routines.Spec) (made routines.Routine, err error) {
	err = a.change(func() error {
		r, err := a.l.eng.CreateRoutine(a.l.ctx, whaleID, a.spec(s))
		if err == nil {
			made = a.l.routine(r)
		}
		return err
	})
	return made, err
}

func (a agenda) Take(offer int64, s routines.Spec, paused bool) (made routines.Routine, err error) {
	err = a.change(func() error {
		r, err := a.l.eng.TakeOffer(a.l.ctx, offer, a.spec(s), paused)
		if err == nil {
			made = a.l.routine(r)
		}
		return err
	})
	return made, err
}

func (a agenda) Decline(offer int64) error {
	return a.l.using(func() error { return a.l.eng.DeclineOffer(a.l.ctx, offer) })
}

// offer 是一条建议在界面上的样子，什么时候和列表里写的一样。
func (l *Live) offer(o engine.RoutineOffer) *routines.Offer {
	r := l.routine(engine.Routine{WhaleID: o.WhaleID, RoutineSpec: o.Spec})
	return &routines.Offer{ID: o.ID, Whale: o.WhaleID, Spec: r.Spec, When: r.When, Outside: o.Outside, Status: routines.OfferStatus(o.Status)}
}

func (a agenda) Update(id int64, s routines.Spec) error {
	return a.change(func() error { _, err := a.l.eng.UpdateRoutine(a.l.ctx, id, a.spec(s)); return err })
}

func (a agenda) SetPaused(id int64, on bool) error {
	return a.change(func() error { return a.l.eng.PauseRoutine(a.l.ctx, id, on) })
}

func (a agenda) Delete(id int64) error {
	return a.change(func() error { return a.l.eng.DeleteRoutine(a.l.ctx, id) })
}

func (a agenda) RunNow(id int64) error {
	done, err := a.l.work.begin()
	if err != nil {
		return err
	}
	defer done()
	return a.change(func() error { _, err := a.l.eng.RunRoutine(a.l.ctx, id); return err })
}

// change 改完马上重读，开关不会先跳回去再跳过来。
func (a agenda) change(f func() error) error {
	err := a.l.using(f)
	a.l.turn.Lock()
	defer a.l.turn.Unlock()
	a.l.check(a.l.routines.key, a.l.routines.refresh(func(int64) bool { return true }))
	return err
}

func (a agenda) Runs(id int64) ([]routines.Run, error) {
	all, err := a.l.eng.RoutineRuns(a.l.ctx, id)
	if err != nil {
		return nil, plain(reading(locales.ReadRuns, err))
	}
	out := make([]routines.Run, len(all))
	for i, r := range all {
		out[i] = ran(r)
	}
	return out, nil
}

func (a agenda) Draft(whaleID int64, s routines.Spec) (made routines.Routine, err error) {
	err = a.change(func() error {
		r, err := a.l.eng.DraftRoutine(a.l.ctx, whaleID, a.spec(s))
		if err == nil {
			made = a.l.routine(r)
		}
		return err
	})
	return made, err
}

func (a agenda) Try(id int64) error {
	done, err := a.l.work.begin()
	if err != nil {
		return err
	}
	defer done()
	return a.change(func() error { _, err := a.l.eng.TryRoutine(a.l.ctx, id); return err })
}

func (a agenda) StopTrial(_, trial int64) error {
	return a.change(func() error { return a.l.eng.StopTrial(a.l.ctx, trial) })
}

func (a agenda) Tried(id int64) (*routines.Trial, error) {
	x, err := a.l.eng.LastTrial(a.l.ctx, id)
	if err != nil {
		return nil, plain(reading(locales.ReadRuns, err))
	}
	if x == nil {
		return nil, nil
	}
	out := &routines.Trial{ID: x.ID, At: x.StartedAt, Status: routines.Status(x.Status), Spent: x.Tokens, Said: x.Summary, Changed: x.Changed}
	if x.Why != nil {
		out.Why, out.Slipped = sentence(*x.Why), slipped(*x)
	}
	for _, st := range x.Held {
		if st.Asks {
			out.Asks = append(out.Asks, a.l.tried(st))
		} else {
			out.Would = append(out.Would, a.l.tried(st))
		}
	}
	for _, st := range x.Looked {
		out.Looked = append(out.Looked, a.l.tried(st))
	}
	return out, nil
}

// tried 是试的时候看了、或者本来会做的一件事的说法。它自己说的照它说的写，
// 工具调用照对话里那一步的叫法。
func (l *Live) tried(st engine.TrialStep) routines.Deed {
	name, ours := toolname.Ours(st.Tool)
	if ours && name == tools.WouldDo {
		var w tools.Would
		if json.Unmarshal(st.Args, &w) != nil {
			return routines.Deed{Do: chat.DeedOther.Word(), What: string(st.Args)}
		}
		switch w.Kind {
		case tools.WouldWrite:
			return routines.Deed{Do: chat.DeedWrite.Word(), What: l.short(w.What), More: w.Detail}
		case tools.WouldRun:
			return routines.Deed{Do: chat.DeedRun.Word(), What: w.What, More: w.Detail, Command: true}
		}
		return routines.Deed{What: w.What, More: w.Detail}
	}
	if st.Change != nil {
		return l.triedDiary(st)
	}
	do, object := deedOf(st.Tool, st.Summary, st.Args)
	out := routines.Deed{Do: do.Word(), What: l.short(object)}
	var args map[string]any
	if json.Unmarshal(st.Args, &args) != nil {
		return out
	}
	switch {
	case name == "whale_ask":
		out.More, _ = args["message"].(string)
	case name == "whale_propose":
		out.What, _ = args["name"].(string)
	case !ours && strings.HasPrefix(st.Tool, "mcp__"): // 外面的工具，带了什么都写出来
		out.What = plug(st.Tool)
		var lines []string
		for _, k := range slices.Sorted(maps.Keys(args)) {
			v, is := args[k].(string)
			if !is {
				raw, err := json.Marshal(args[k])
				if err != nil {
					panic(err) // 刚从 JSON 里读出来的
				}
				v = string(raw)
			}
			lines = append(lines, locales.JoinColon(k, v))
		}
		out.More = strings.Join(lines, "\n")
	}
	return out
}

// triedDiary 是本来会怎么改日历，和等你批准的那张卡片说的一样。
func (l *Live) triedDiary(st engine.TrialStep) routines.Deed {
	r := approvals.Request{Loses: !st.Loss.None()}
	l.layDiary(&r, st.Change, true)
	if r.Loses {
		r.Title = losing(st.Loss, oneLine)
	}
	var lines []string
	for _, f := range r.Facts {
		lines = append(lines, f.Said())
	}
	return routines.Deed{What: r.Title, More: strings.Join(lines, "\n")}
}

// slipped 说试的时候有一步没挡住，那就不能说什么都没改。
func slipped(x engine.Trial) bool {
	return x.Why != nil && x.Why.Kind == engine.NoticeUnapproved
}

// triedLine 是对话里试过一次的那一行。
func triedLine(x engine.Trial) string {
	switch {
	case x.Status == routine.StatusRunning:
		return locales.TrialLineNow(x.Title)
	case x.Status == routine.StatusDone:
		return locales.TrialLineDone(x.Would, x.Title)
	case slipped(x):
		return locales.TrialLineSlipped(x.Title)
	}
	return locales.TrialLineShort(x.Title)
}

func ran(r engine.Run) routines.Run {
	out := routines.Run{
		ID: r.ID, Due: r.DueAt, Started: r.StartedAt, Ended: r.EndedAt, Status: routines.Status(r.Status), Cause: routines.Cause(r.Cause),
		Missed: r.Missed, Task: r.TaskID, Spent: r.Tokens, Line: ranLine(r),
	}
	if r.Quiet != nil {
		out.Said = r.Quiet.Said
	}
	return out
}

// ranLine 说一次做得怎么样。错过的和补的都说出来。
func ranLine(r engine.Run) string {
	switch r.Status {
	case routine.StatusSkippedExpired:
		return locales.RunExpiredCount(r.Missed + 1)
	case routine.StatusSkippedOverlap:
		return locales.RunOverlapped()
	}
	var out string
	switch {
	case r.Folder != "":
		return locales.RunNothingCame()
	case r.Remind != "":
		out = locales.RunReminded()
	case r.FollowUp && r.Quiet != nil:
		out = lookedQuietly(r.Quiet.Why)
	case r.FollowUp:
		out = locales.RunLookedAgain()
	case r.Outcome != nil:
		out = came(*r.Outcome)
	default:
		out = say(stages, r.Status, locales.NoticeUnknown)
	}
	switch {
	case r.Missed > 0:
		return locales.RunCaughtUp(r.Missed+1, out)
	case r.Cause == routine.TriggerCatchUp:
		return locales.RunLate(out)
	}
	return out
}

// lookedQuietly 是回头看那一次鲸鱼看过、没出声，带着它给的理由。
func lookedQuietly(why engine.Quiet) string {
	switch why {
	case engine.QuietAlreadyTold:
		return locales.RunQuietTold()
	case engine.QuietAskedTo:
		return locales.RunQuietAsked()
	case engine.QuietHolding:
		return locales.RunQuietHolding()
	case engine.QuietNothingToAdd:
		return locales.RunQuietNothing()
	}
	return locales.NoticeUnknown(string(why))
}

// stages 是一次做到了哪一步，还没有结果可说时用。
var stages = map[engine.RunStatus]func() string{
	routine.StatusWaiting: locales.RunLineWaiting, routine.StatusRunning: locales.RunWorking, routine.StatusDone: locales.RunDone,
	routine.StatusFailed: locales.RunFailed, routine.StatusInterrupted: locales.RunLineCutOff, routine.StatusOverCap: locales.RunOverLimit,
}

// causes 是一次例行任务为什么在这会儿做，写在它那个后台任务的卡片上面。
var causes = map[engine.RunCause]func() string{
	routine.TriggerScheduled: locales.RunCardOnTime, routine.TriggerCatchUp: locales.RunCardMissed,
	routine.TriggerManual: locales.RunCardYou, routine.TriggerEvent: locales.RunCardChange, routine.TriggerResumed: locales.RunCardResumed,
}

// ranBy 是例行任务在对话里的那一条。做起来的是一个后台任务的卡片，没做起来的说明白为什么。
func (l *Live) ranBy(e *chat.Entry, r engine.Run) {
	in := ran(r)
	e.Run = &in
	if text, about, ok := l.reminds(r); ok {
		e.Kind, e.Notice, e.Text, e.Detail = chat.Notice, chat.NoticeReminder, text, about
		return
	}
	if r.TaskID != 0 {
		e.Kind, e.Task = chat.Task, r.TaskID
		switch {
		case r.Missed > 0:
			e.Text = locales.RunCardCaughtUp(r.Missed+1, l.due(r))
		case r.Cause == routine.TriggerCatchUp:
			e.Text = locales.RunCardLate(l.due(r))
		default:
			e.Text = say(causes, r.Cause, locales.NoticeUnknown)
		}
		return
	}
	e.Kind, e.Notice, e.Text = chat.Notice, chat.NoticeInfo, l.runCard(r)
	switch r.Status {
	case routine.StatusFailed, routine.StatusOverCap, routine.StatusInterrupted:
		e.Notice = chat.NoticeError
	}
}

// reminds 是只跟你说一声的那几次：说什么，底下写它是哪来的、本来是几点的。
func (l *Live) reminds(r engine.Run) (text, about string, ok bool) {
	switch when := l.due(r); {
	case r.Status == routine.StatusSkippedOverlap || r.Status == routine.StatusSkippedExpired:
		return "", "", false
	case r.Folder != "":
		return locales.NothingCame(filepath.Base(r.Folder)), locales.NothingCameBy(r.Title, when), true
	case r.Remind == "":
		return "", "", false
	case r.Missed > 0:
		return r.Remind, locales.ReminderCaughtUp(r.Missed+1, when), true
	case r.Cause == routine.TriggerCatchUp:
		return r.Remind, locales.ReminderLate(when), true
	default:
		return r.Remind, locales.ReminderAt(when), true
	}
}

// runCard 用一行说一次例行任务：是哪一件，怎么样了。平平常常到点开始的只有名字。
func (l *Live) runCard(r engine.Run) string {
	usual := r.Missed == 0 && r.Cause != routine.TriggerCatchUp
	text, _, reminds := l.reminds(r)
	switch {
	case reminds && r.Folder != "":
		return locales.JoinColon(r.Title, text)
	case reminds:
		return locales.JoinColon(locales.RoutineReminder(), text)
	case r.Status == routine.StatusSkippedOverlap:
		return locales.JoinColon(r.Title, locales.RunCardOverlapped(l.due(r)))
	case usual && (r.TaskID != 0 || r.Status == routine.StatusWaiting):
		return r.Title
	}
	return locales.JoinColon(r.Title, ranLine(r))
}

// due 是一次本来该在什么时候做。
func (l *Live) due(r engine.Run) string {
	now := l.Now()
	return kit.DayTime(r.DueAt.In(now.Location()), now)
}

// when 说什么时候做，和编辑页上是同一个说法。那几格里填不出来的 cron，这里再认一遍。
func when(t routines.Trigger, now time.Time) string {
	if p := routines.PlanOf(t, now); p.Rhythm != routines.Written {
		return p.Words()
	}
	return every(t.Cron)
}

// every 把 cron 说成话。认不出的原样给，不猜。
func every(expr string) string {
	raw := locales.WhenRaw(expr)
	f := strings.Fields(expr)
	if len(f) != 5 {
		return raw
	}
	day, daily, ok := days(f[2], f[3], f[4])
	if !ok {
		return raw
	}
	at, join, ok := hours(f[0], f[1])
	switch {
	case !ok:
		return raw
	case join != nil:
		return join(day, at)
	case daily:
		return at
	}
	return locales.WhenDaysAnd(day, at)
}

// hours 说一天里的什么时候，join 把它接在哪几天后面。整天每隔多久一次的没有 join，每天都这样就不用说哪几天。
func hours(minute, hour string) (text string, join func(days, at string) string, ok bool) {
	if n, ok := stride(minute); ok && hour == "*" {
		return locales.WhenEveryMinutes(n), nil, true
	}
	m, ok := number(minute)
	if !ok || m > 59 {
		return "", nil, false
	}
	if n, ok := stride(hour); ok && m == 0 {
		return locales.WhenEveryHours(n), nil, true
	}
	if hour == "*" {
		if m == 0 {
			return locales.WhenOnTheHour(), nil, true
		}
		return locales.WhenPastTheHour(m), nil, true
	}
	clock := func(hour string) (string, bool) {
		h, ok := number(hour)
		return kit.Clock(time.Date(2023, 1, 1, h, m, 0, 0, time.UTC)), ok && h < 24
	}
	if a, b, ok := strings.Cut(hour, "-"); ok {
		from, ok1 := clock(a)
		to, ok2 := clock(b)
		return locales.WhenHourlyBetween(from, to), locales.WhenDaysAnd, ok1 && ok2
	}
	var at []string
	for h := range strings.SplitSeq(hour, ",") {
		c, ok := clock(h)
		if !ok {
			return "", nil, false
		}
		at = append(at, c)
	}
	return kit.List(at...), locales.WhenAt, true
}

// days 说哪几天，daily 说就是每天。
func days(date, month, week string) (text string, daily, ok bool) {
	switch {
	case date == "*" && month == "*" && week == "*":
		return locales.WhenEveryDay(), true, true
	case date == "*" && month == "*" && (week == "1-5" || strings.EqualFold(week, "mon-fri")):
		return locales.WhenEveryWorkday(), false, true
	case date == "*" && month == "*":
		var names []string
		for w := range strings.SplitSeq(week, ",") {
			n, ok := number(w)
			if !ok || n > 6 {
				return "", false, false
			}
			names = append(names, locales.WhenWeekday(time.Date(2023, 1, 1+n, 12, 0, 0, 0, time.Local))) // 这一天是周日
		}
		return locales.WhenEveryWeek(kit.List(names...)), false, true
	case week != "*":
		return "", false, false
	}
	var plain, dates []string
	for d := range strings.SplitSeq(date, ",") {
		n, ok := number(d)
		if !ok {
			return "", false, false
		}
		plain, dates = append(plain, strconv.Itoa(n)), append(dates, locales.WhenDate(n))
	}
	if month == "*" {
		return locales.WhenEveryMonth(kit.List(dates...)), false, true
	}
	n, ok := number(month)
	return locales.WhenEveryYear(locales.WhenMonth(strconv.Itoa(n)), kit.List(plain...)), false, ok && n >= 1 && n <= 12
}

func number(s string) (int, bool) {
	n, err := strconv.Atoi(s)
	return n, err == nil && n >= 0
}

func stride(s string) (int, bool) {
	rest, ok := strings.CutPrefix(s, "*/")
	if !ok {
		return 0, false
	}
	return number(rest)
}
