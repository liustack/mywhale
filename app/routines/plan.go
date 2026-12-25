package routines

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
)

// Rhythm 是多久一次，新建和编辑时从这几样里挑。
type Rhythm uint8

const (
	Daily    Rhythm = iota // 每天
	Workdays               // 每个工作日
	Weekly                 // 每周的哪几天
	Monthly                // 每月几号
	Hourly                 // 隔几个小时
	Once                   // 只做一次
	OnChange               // 文件夹里有变化
	Written                // 上面几样都说不出的 cron，照原样留着
)

// Plan 是界面上填的「什么时候做」，和 Trigger 互相换得来。
type Plan struct {
	Rhythm  Rhythm
	At      time.Time // 几点几分。只做一次的，连日期一起
	Days    []int     // 每周哪几天，0 是周日
	Date    int       // 每月几号
	Every   int       // 隔几个小时
	Folder  string
	Pattern string
	Single  bool      // 盯文件夹的，等到头一批文件就算办完
	Until   time.Time // 盯文件夹的，最晚等到什么时候
	Cron    string    // Written 才有
}

// PlanOf 把触发的条件拆成界面上的几格。now 给没说清的几格一个像样的起点。
func PlanOf(t Trigger, now time.Time) Plan {
	nine := time.Date(now.Year(), now.Month(), now.Day(), 9, 0, 0, 0, now.Location())
	p := Plan{At: nine, Days: []int{int(now.Weekday())}, Date: now.Day(), Every: 2, Pattern: t.Pattern, Folder: t.Folder, Single: t.Once, Until: t.Until, Cron: t.Cron}
	switch {
	case t.Folder != "":
		p.Rhythm = OnChange
	case !t.At.IsZero():
		p.Rhythm, p.At = Once, t.At.In(now.Location())
	case t.Cron != "":
		p.read(t.Cron)
	}
	return p
}

func (p *Plan) read(cron string) {
	p.Rhythm = Written
	f := strings.Fields(cron)
	if len(f) != 5 || f[3] != "*" {
		return
	}
	if n, ok := number(strings.TrimPrefix(f[1], "*/")); ok && strings.HasPrefix(f[1], "*/") && f[0] == "0" && f[2] == "*" && f[4] == "*" {
		p.Rhythm, p.Every = Hourly, n
		return
	}
	m, ok := number(f[0])
	h, ok2 := number(f[1])
	if !ok || !ok2 || m > 59 || h > 23 {
		return
	}
	y, mo, d := p.At.Date()
	at := time.Date(y, mo, d, h, m, 0, 0, p.At.Location())
	switch {
	case f[2] == "*" && f[4] == "*":
		p.Rhythm, p.At = Daily, at
	case f[2] == "*" && f[4] == "1-5":
		p.Rhythm, p.At = Workdays, at
	case f[2] == "*":
		var days []int
		for one := range strings.SplitSeq(f[4], ",") {
			n, ok := number(one)
			if !ok || n > 6 {
				return
			}
			days = append(days, n)
		}
		p.Rhythm, p.At, p.Days = Weekly, at, days
	case f[4] == "*":
		if n, ok := number(f[2]); ok && n >= 1 && n <= 31 {
			p.Rhythm, p.At, p.Date = Monthly, at, n
		}
	}
}

func number(s string) (int, bool) {
	n, err := strconv.Atoi(s)
	return n, err == nil && n >= 0
}

// Trigger 是填好的这几格说的条件。
func (p Plan) Trigger() Trigger {
	clock := fmt.Sprintf("%d %d", p.At.Minute(), p.At.Hour())
	switch p.Rhythm {
	case Daily:
		return Trigger{Cron: clock + " * * *"}
	case Workdays:
		return Trigger{Cron: clock + " * * 1-5"}
	case Weekly:
		days := slices.Sorted(slices.Values(p.Days))
		each := make([]string, len(days))
		for i, d := range days {
			each[i] = strconv.Itoa(d)
		}
		return Trigger{Cron: clock + " * * " + strings.Join(each, ",")}
	case Monthly:
		return Trigger{Cron: fmt.Sprintf("%s %d * *", clock, p.Date)}
	case Hourly:
		return Trigger{Cron: fmt.Sprintf("0 */%d * * *", p.Every)}
	case Once:
		return Trigger{At: p.At.Truncate(time.Minute)}
	case OnChange:
		return Trigger{Folder: p.Folder, Pattern: strings.TrimSpace(p.Pattern), Once: p.Single, Until: p.Until}
	}
	return Trigger{Cron: p.Cron}
}

// Week 是一周的几天，从周一排起，取值照 time.Weekday。
var Week = []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday, time.Saturday, time.Sunday}

// dayOf 是一个落在周几的日子，目录里周几的写法要拿日子去问。
func dayOf(d time.Weekday) time.Time { return time.Date(2023, 1, 1+int(d), 12, 0, 0, 0, time.Local) } // 这一天是周日

// Words 把这几格念成一句话。
func (p Plan) Words() string {
	at := kit.Clock(p.At)
	switch p.Rhythm {
	case Daily:
		return locales.WhenAt(locales.WhenEveryDay(), at)
	case Workdays:
		return locales.WhenAt(locales.WhenEveryWorkday(), at)
	case Weekly:
		var names []string
		for _, d := range Week {
			if slices.Contains(p.Days, int(d)) {
				names = append(names, locales.WhenWeekday(dayOf(d)))
			}
		}
		return locales.WhenAt(locales.WhenEveryWeek(kit.List(names...)), at)
	case Monthly:
		return locales.WhenAt(locales.WhenEveryMonth(locales.WhenDate(p.Date)), at)
	case Hourly:
		return locales.WhenEveryHours(p.Every)
	case Once:
		return locales.WhenOnce(p.At.Format(time.DateOnly), at)
	case OnChange:
		when := locales.WhenFolder(filepath.Base(p.Folder))
		if pattern := strings.TrimSpace(p.Pattern); pattern != "" {
			when = locales.WhenFolderPattern(pattern, filepath.Base(p.Folder))
		}
		switch {
		case !p.Until.IsZero():
			until := p.Until.In(p.At.Location())
			return locales.WhenFolderUntil(when, locales.DayAt(until.Format(time.DateOnly), kit.Clock(until)))
		case p.Single:
			return locales.WhenFolderOnce(when)
		}
		return when
	}
	return locales.WhenRaw(p.Cron)
}
