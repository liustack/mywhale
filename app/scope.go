package app

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/skills"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// 搜索的筛选：输入框底下一排三格弹出菜单，照访达搜索时的那一排条件。

// findable 是要找哪一种，空的是都要。
type findable string

const (
	findAny      findable = ""
	findSaid     findable = "said"
	findFiles    findable = "files"
	findTasks    findable = "tasks"
	findRoutines findable = "routines"
	findSkills   findable = "skills"
	findMemories findable = "memories"
)

// findables 是菜单里的次序。
var findables = []findable{findFiles, findTasks, findRoutines, findSaid, findSkills, findMemories}

func (f findable) word() string {
	switch f {
	case findFiles:
		return locales.JumpKindFiles()
	case findTasks:
		return locales.JumpKindThreads()
	case findRoutines:
		return locales.JumpKindRoutines()
	case findSaid:
		return locales.JumpGroupSaid()
	case findSkills:
		return locales.JumpKindSkills()
	case findMemories:
		return locales.JumpKindMemories()
	}
	return locales.JumpKindAny()
}

// stretch 是哪一段时间。
type stretch int

const (
	anyTime stretch = iota
	sinceToday
	sinceWeek
	sinceMonth
	beforeMonth
)

// 一段是几天，今天算一天。
const (
	weekDays  = 7
	monthDays = 30
)

func (p stretch) word() string {
	switch p {
	case sinceToday:
		return locales.JumpTimeToday()
	case sinceWeek:
		return locales.JumpTimeDays(weekDays)
	case sinceMonth:
		return locales.JumpTimeDays(monthDays)
	case beforeMonth:
		return locales.JumpTimeBefore(monthDays)
	}
	return locales.JumpTimeAny()
}

// scope 是筛成了什么样，零值是没筛。
type scope struct {
	kind  findable
	whale int64
	when  stretch
}

func (c scope) on() bool { return c != scope{} }

// takes 报告要不要这一种。
func (c scope) takes(k findable) bool { return c.kind == findAny || c.kind == k }

// most 是一样东西列几条：平常几样挤在一起，只要一样时地方都给它。
func (c scope) most(usual int) int {
	if c.kind == findAny {
		return usual
	}
	return jumpReach
}

// bounds 是从哪一刻起、到哪一刻止（不算），零值是不限。都从零点算。
func (c scope) bounds(now time.Time) (since, until time.Time) {
	back := func(days int) time.Time {
		return time.Date(now.Year(), now.Month(), now.Day()-days+1, 0, 0, 0, 0, now.Location())
	}
	switch c.when {
	case sinceToday:
		return back(1), until
	case sinceWeek:
		return back(weekDays), until
	case sinceMonth:
		return back(monthDays), until
	case beforeMonth:
		return since, back(monthDays)
	}
	return since, until
}

// within 报告从 from 到 to 的一件事，在不在这一段时间里。没有日子的（零值），限了时间就不在。
func (c scope) within(from, to, now time.Time) bool {
	if c.when == anyTime {
		return true
	}
	since, until := c.bounds(now)
	return !from.IsZero() && !to.Before(since) && (until.IsZero() || from.Before(until))
}

// among 是要找的那几头鲸鱼，归档了的也在。
func (w *Window) among(c scope) []whales.Whale {
	return slices.DeleteFunc(w.Roster.Everyone(), func(k whales.Whale) bool { return c.whale != 0 && k.ID != c.whale })
}

// owns 报告以前存下的一个技能是不是给了那头鲸鱼。没限鲸鱼就都算。
func (w *Window) owns(c scope) func(skill int64) bool {
	if c.whale == 0 {
		return func(int64) bool { return true }
	}
	uses := w.sv.Skills.OfWhale(c.whale).Uses
	return func(skill int64) bool {
		return slices.ContainsFunc(uses, func(u skills.Use) bool { return u.Skill == skill && u.State != skills.Off })
	}
}

// scopes 画那一排。Tab 从输入框走过来，空格打开，挑完叫 done。
func (w *Window) scopes(c *ui.Signal[scope], done func()) {
	set := func(f func(*scope)) func() {
		return func() {
			now := c.Peek()
			f(&now)
			c.Set(now)
			done()
		}
	}
	ui.Row().Style(s.Width(s.Fill), s.Padding(0, theme.LG, theme.SM, theme.LG), s.Gap(theme.SM), s.Align(s.Center), s.Shrink(0)).Children(func() {
		kit.PopUp(locales.JumpByKind(), func() string { return c.Get().kind.word() }, func(m *ui.Menu) {
			at := c.Peek().kind
			kit.Pick(m, findAny.word(), at == findAny, set(func(n *scope) { n.kind = findAny }))
			m.Separator()
			for _, k := range findables {
				kit.Pick(m, k.word(), at == k, set(func(n *scope) { n.kind = k }))
			}
		})
		// 名字多长都有，挤不下时让它缩
		kit.PopUp(locales.JumpByWhale(), func() string {
			if id := c.Get().whale; id != 0 {
				return w.Roster.Find(id).Name
			}
			return locales.JumpWhaleAny()
		}, func(m *ui.Menu) {
			at := c.Peek().whale
			kit.Pick(m, locales.JumpWhaleAny(), at == 0, set(func(n *scope) { n.whale = 0 }))
			for _, some := range [][]whales.Whale{w.Roster.All.Peek(), w.Roster.Archived.Peek()} {
				if len(some) > 0 {
					m.Separator()
				}
				for _, k := range some {
					kit.Pick(m, k.Name, at == k.ID, set(func(n *scope) { n.whale = k.ID }))
				}
			}
		}).Style(s.MinWidth(0), s.Shrink(1))
		kit.PopUp(locales.JumpByTime(), func() string { return c.Get().when.word() }, func(m *ui.Menu) {
			at := c.Peek().when
			kit.Pick(m, anyTime.word(), at == anyTime, set(func(n *scope) { n.when = anyTime }))
			m.Separator()
			for _, p := range []stretch{sinceToday, sinceWeek, sinceMonth, beforeMonth} {
				kit.Pick(m, p.word(), at == p, set(func(n *scope) { n.when = p }))
			}
		})
		ui.Show(func() bool { return c.Get().on() }, func() {
			ui.Spacer()
			kit.Button(locales.JumpClear(), kit.Quiet, set(func(n *scope) { *n = scope{} }))
		})
	})
}
