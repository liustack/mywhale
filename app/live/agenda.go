package live

import (
	"cmp"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/routines"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/routine"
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
		ID: r.ID, Whale: r.WhaleID, Title: r.Title, Paused: r.Paused, Next: r.Next, Entry: r.MessageID, Last: "还没做过", LastOK: true,
		Spec: routines.Spec{Title: r.Title, Prompt: r.Prompt, Timezone: r.Timezone, Limit: r.TokenCap, Stale: r.StaleAfter,
			Trigger: routines.Trigger{Cron: t.Cron, At: t.At, Folder: t.Watch.Path, Pattern: t.Watch.Pattern}},
	}
	switch {
	case t.Cron != "":
		out.When = every(t.Cron)
		if here(r.Timezone, l.Now()) {
			break
		}
		out.When += "（" + r.Timezone + "）"
	case t.Watch.Path != "":
		out.When = "「" + filepath.Base(t.Watch.Path) + "」里有" + cmp.Or(pad(t.Watch.Pattern), "文件") + "变了就做"
	default:
		out.When = t.At.Format("2006-01-02 15:04") + "，只做一次"
	}
	if r.Last != nil {
		out.Last = ranLine(*r.Last)
		switch r.Last.Status {
		case routine.StatusFailed, routine.StatusInterrupted, routine.StatusOverCap, routine.StatusSkippedExpired, routine.StatusSkippedOverlap:
			out.LastOK = false
			out.Over = r.Last.Status == routine.StatusOverCap
		}
	}
	return out
}

func pad(s string) string {
	if s == "" {
		return ""
	}
	return " " + s + " "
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
		Title: s.Title, Prompt: s.Prompt, Timezone: s.Timezone, TokenCap: s.Limit, StaleAfter: s.Stale,
		Trigger: engine.RoutineTrigger{Cron: s.Trigger.Cron, At: s.Trigger.At, Watch: engine.Watch{Path: s.Trigger.Folder, Pattern: s.Trigger.Pattern}},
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
	a.l.check(a.l.routines.what, a.l.routines.refresh(func(int64) bool { return true }))
	return err
}

func (a agenda) Runs(id int64) ([]routines.Run, error) {
	all, err := a.l.eng.RoutineRuns(a.l.ctx, id)
	if err != nil {
		return nil, plain(reading("例行任务的记录", err))
	}
	out := make([]routines.Run, len(all))
	for i, r := range all {
		out[i] = ran(r)
	}
	return out, nil
}

func ran(r engine.Run) routines.Run {
	return routines.Run{
		ID: r.ID, Due: r.DueAt, Started: r.StartedAt, Ended: r.EndedAt, Status: routines.Status(r.Status), Cause: routines.Cause(r.Cause),
		Missed: r.Missed, Task: r.TaskID, Spent: r.Tokens, Line: ranLine(r),
	}
}

// ranLine 说一次做得怎么样。错过的和补的都说出来。
func ranLine(r engine.Run) string {
	var out string
	switch r.Status {
	case routine.StatusWaiting:
		out = "等着做"
	case routine.StatusRunning:
		out = "正在做"
	case routine.StatusDone:
		out = cmp.Or(r.Note, "做完了")
	case routine.StatusFailed:
		out = cmp.Or(r.Note, "没做成")
	case routine.StatusInterrupted:
		out = cmp.Or(r.Note, "没做完就断了")
	case routine.StatusOverCap:
		out = cmp.Or(r.Note, "花到上限，停了")
	case routine.StatusSkippedExpired:
		return fmt.Sprintf("错过了 %d 次，过了期限，没有补", r.Missed+1)
	case routine.StatusSkippedOverlap:
		return "上一次还没做完，这次跳过了"
	default:
		out = cmp.Or(r.Note, string(r.Status))
	}
	switch {
	case r.Missed > 0:
		return fmt.Sprintf("错过了 %d 次，只补最后一次。%s", r.Missed+1, out)
	case r.Cause == routine.TriggerCatchUp:
		return "晚了，补的这次。" + out
	}
	return out
}

// causes 是一次例行任务为什么在这会儿做，写在它那件长活的卡片上面。
var causes = map[engine.RunCause]string{
	routine.TriggerScheduled: "例行任务，到点了", routine.TriggerCatchUp: "例行任务，补做错过的一次",
	routine.TriggerManual: "例行任务，你让它现在做", routine.TriggerEvent: "例行任务，文件夹里有变化",
}

// ranBy 是例行任务在对话里的那一条。做起来的是一件长活的卡片，没做起来的说明白为什么。
func ranBy(e *chat.Entry, m engine.Message) {
	r := ran(*m.Run)
	e.Run = &r
	rest, more := strings.CutPrefix(m.Text, m.Run.Title+"：")
	if m.Run.TaskID != 0 {
		e.Kind, e.Task, e.Text = chat.Task, m.Run.TaskID, causes[m.Run.Cause]
		if more {
			e.Text = "例行任务，" + rest
		}
		return
	}
	e.Kind, e.Notice, e.Text = chat.Notice, chat.NoticeInfo, m.Text
	switch m.Run.Status {
	case routine.StatusWaiting:
		return
	case routine.StatusFailed, routine.StatusOverCap, routine.StatusInterrupted:
		e.Notice = chat.NoticeError
	}
	if !more { // 只有名字，要说出怎么了
		e.Text = m.Run.Title + "：" + ranLine(*m.Run)
	}
}

// every 把常见的 cron 说成话。认不出的原样给，不猜。
func every(expr string) string {
	raw := "按「" + expr + "」"
	f := strings.Fields(expr)
	if len(f) != 5 {
		return raw
	}
	day, ok := days(f[2], f[3], f[4])
	if !ok {
		return raw
	}
	at, ok := hours(f[0], f[1])
	if !ok {
		return raw
	}
	if day == "每天" && strings.HasPrefix(at, "每") {
		return at
	}
	return day + " " + at
}

func hours(minute, hour string) (string, bool) {
	if n, ok := stride(minute); ok && hour == "*" {
		return fmt.Sprintf("每 %d 分钟", n), true
	}
	m, ok := number(minute)
	if !ok {
		return "", false
	}
	if n, ok := stride(hour); ok && m == 0 {
		return fmt.Sprintf("每 %d 小时", n), true
	}
	if hour == "*" {
		if m == 0 {
			return "每小时整点", true
		}
		return fmt.Sprintf("每小时的第 %d 分", m), true
	}
	if a, b, ok := strings.Cut(hour, "-"); ok {
		from, ok1 := number(a)
		to, ok2 := number(b)
		return fmt.Sprintf("%02d:%02d 到 %02d:%02d 每小时", from, m, to, m), ok1 && ok2
	}
	var at []string
	for h := range strings.SplitSeq(hour, ",") {
		n, ok := number(h)
		if !ok {
			return "", false
		}
		at = append(at, fmt.Sprintf("%02d:%02d", n, m))
	}
	return strings.Join(at, "、"), true
}

var weekdays = []string{"日", "一", "二", "三", "四", "五", "六"}

func days(date, month, week string) (string, bool) {
	switch {
	case date == "*" && month == "*" && week == "*":
		return "每天", true
	case date == "*" && month == "*" && (week == "1-5" || strings.EqualFold(week, "mon-fri")):
		return "每个工作日", true
	case date == "*" && month == "*":
		var names []string
		for w := range strings.SplitSeq(week, ",") {
			n, ok := number(w)
			if !ok || n >= len(weekdays) {
				return "", false
			}
			names = append(names, weekdays[n])
		}
		return "每周" + strings.Join(names, "、"), true
	case week != "*":
		return "", false
	}
	var dates []string
	for d := range strings.SplitSeq(date, ",") {
		n, ok := number(d)
		if !ok {
			return "", false
		}
		dates = append(dates, strconv.Itoa(n))
	}
	if month == "*" {
		return "每月 " + strings.Join(dates, "、") + " 号", true
	}
	n, ok := number(month)
	return fmt.Sprintf("每年 %d 月 %s 日", n, strings.Join(dates, "、")), ok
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
