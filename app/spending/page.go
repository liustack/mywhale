package spending

import (
	"errors"
	"math"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// now 是这会儿读到的花费。err 是没读出来的原因。
type now struct {
	limits Limits
	today  Today
	err    error
}

// Around 是这一页要从别处借的。
type Around struct {
	Whales func() []whales.Whale
	// Task 是最近一周做完的一件后台任务平均花多少，换算上限够做几件用。没有就是 0。
	Task func() int64
	// Go 去一头鲸鱼那里，task 不是 0 就停在那件后台任务跟前。没有地方去就是 nil。
	Go func(whale, task int64)
}

// Page 是设置里的花费：今天没有你看着时用了上限的几成，是谁花的，一天最多花多少。
func Page(p Purse, o Around) {
	have := kit.Follow(p.Watch, func() (n now) {
		var err error
		n.limits, n.err = p.Limits()
		if n.today, err = p.Today(); err != nil {
			n.err = errors.Join(n.err, err)
		}
		return n
	})
	ui.Show(func() bool { return have.Get().err != nil }, func() {
		kit.Group("", "", func() {
			kit.Fact("exclamationmark.circle", locales.SpendingUnreadable(), have.Peek().err.Error(), nil)
		})
	}, func() {
		today(func() Today { return have.Get().today }, o)
		limit(p, func() int64 { return have.Get().limits.Day }, o.Task)
	})
}

// few 是花在哪列几样，花得最多的几样。
const few = 3

// share 是 n 占上限的百分之几。
func share(n, limit int64) string {
	switch {
	case limit <= 0: // 还没读出来
		return ""
	case n > 0 && n*100 < limit:
		return locales.SpendingUnderOne()
	}
	return locales.SpendingPercent(kit.Percent(math.Round(float64(n)*100/float64(limit)) / 100))
}

// today 是今天花的。
func today(of func() Today, o Around) {
	out := func() bool { t := of(); return t.Limit > 0 && t.Spent >= t.Limit }
	kit.Group(locales.SpendingToday(), "", func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(theme.MD), s.Gap(theme.SM)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
				ui.Text(func() string {
					if of().Spent == 0 {
						return locales.SpendingNothing()
					}
					return locales.SpendingShareOfLimit(share(of().Spent, of().Limit))
				}).Style(theme.Headline, theme.Figures, s.Grow(1))
				ui.Text(func() string {
					t := of()
					if t.Spent == 0 { // 上限在底下那一组里写着，不用再说
						return ""
					}
					if over := t.Spent - t.Limit; t.Limit > 0 && over > 0 {
						return locales.SpendingOver(kit.Tokens(over))
					}
					return locales.SpendingUsedOf(bare(t.Spent), kit.Tokens(t.Limit))
				}).Style(theme.Note, theme.Figures)
			})
			kit.Meter(func() float64 {
				t := of()
				if t.Limit <= 0 {
					return 0
				}
				return min(float64(t.Spent)/float64(t.Limit), 1)
			}).Label(locales.SpendingMeter())
			ui.Show(func() bool { return of().Guessed > 0 }, func() {
				ui.Text(locales.SpendingGuessed()).Style(theme.Note, s.LineHeight(theme.LeadPassage))
			})
			ui.Show(out, func() {
				ui.Text(locales.SpendingAtLimit()).Style(theme.Note, s.TextColor(theme.Label), s.LineHeight(theme.LeadPassage)).Role(ui.RoleStatus)
			})
		})
		type spot [2]int64 // 哪头鲸鱼，哪个后台任务
		find := func(at spot) Part {
			ps := of().Parts
			if i := slices.IndexFunc(ps, func(p Part) bool { return at == spot{p.Whale, p.Task} }); i >= 0 {
				return ps[i]
			}
			return Part{}
		}
		some := func() bool { return len(of().Parts) > 0 }
		ui.Show(some, func() {
			kit.Rule(theme.MD)
			kit.Rows(func() []spot {
				ps := of().Parts
				ps = ps[:min(len(ps), few)]
				out := make([]spot, len(ps))
				for i, p := range ps {
					out[i] = spot{p.Whale, p.Task}
				}
				return out
			}, theme.Lead, func(at spot) {
				part(func() Part { return find(at) }, func() int64 { return of().Limit }, o)
			})
		})
	})
}

// part 是花在的一处：谁的头像，哪件事，占上限多少。点了过去看。鲸鱼不在了就点不动。
func part(of func() Part, limit func() int64, o Around) {
	p := ui.Untrack(of)
	who := func() whales.Whale {
		all := o.Whales()
		if i := slices.IndexFunc(all, func(k whales.Whale) bool { return k.ID == p.Whale }); i >= 0 {
			return all[i]
		}
		return whales.Whale{}
	}
	k := ui.Untrack(who)
	under := func() string {
		name := who().Name
		switch {
		case p.Task == 0:
			name = locales.SpendingInChat()
		case name == "":
			return kit.Tokens(of().Spent)
		}
		return locales.SpendingPart(name, kit.Tokens(of().Spent))
	}
	much := func() string { return share(of().Spent, limit()) }
	lead := func() {
		if k.ID != 0 {
			whales.Still(k.Look, k.Name, func() whales.State { return whales.Idle }, theme.FaceText)
		}
	}
	there := o.Go != nil && k.ID != 0
	row := func() {
		kit.Two(func() { ui.Text(func() string { return of().What }).Style(theme.Body, theme.OneLine) }, func() {
			ui.Text(under).Style(theme.Note, theme.OneLine, theme.Figures)
		})
		ui.Text(much).Style(theme.Body, theme.Figures, s.Shrink(0))
		if there {
			kit.Arrow()
		}
	}
	if !there {
		kit.Entry(theme.RowTall, lead, row)
		return
	}
	kit.EntryButton(theme.RowTall, "", func() { o.Go(p.Whale, p.Task) }, lead, row).Label(func() string { return kit.Say(of().What, under(), locales.SpendingPartShare(much())) })
}

// steps 是一天最多花多少的几档，都是好念的数。
var steps = []int64{10_000_000, 20_000_000, 50_000_000, 100_000_000}

// limit 是一天的上限，一行一个菜单。存着的不是那几档，就把它也列进去。
func limit(p Purse, of func() int64, task func() int64) {
	kit.Group("", locales.SpendingLimitsDetail(), func() {
		kit.Setting(locales.SpendingLimitDay(), func() string { return enough(of(), task()) }, func() {
			kit.PopUp(locales.SpendingLimitDay(), func() string { return kit.Tokens(of()) }, func(m *ui.Menu) {
				now, all := ui.Untrack(of), slices.Clone(steps)
				if !slices.Contains(all, now) {
					all = append(all, now)
					slices.Sort(all)
				}
				for _, n := range all {
					kit.Pick(m, kit.Tokens(n), n == now, func() { kit.Tell(locales.CommonNotChanged(), p.SetDay(n)) })
				}
			}).Style(s.AlignSelf(s.Center))
		})
	})
}

// enough 把一天的上限换算成够做几个后台任务。没做完过就换算不了，不写。
func enough(limit, task int64) string {
	if task <= 0 {
		return ""
	}
	n := limit / task
	switch {
	case n == 0:
		return locales.SpendingNotEnough()
	case n >= 20: // 是个约数，不装得很准
		n = (n + 5) / 10 * 10
	}
	return locales.SpendingEnough(int(n))
}

// bare 是花了多少，不带单位，后面还要写一次的时候用。
func bare(n int64) string { return kit.Amount(n) }
