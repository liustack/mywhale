package spending

import (
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"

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

// Habit 是最近一周平常花多少，换算上限够做几件用。没有就是 0。
type Habit struct {
	Task int64 // 做完的一件长活
	Run  int64 // 例行任务做完的一次
}

// Around 是这一页要从别处借的。
type Around struct {
	Whales func() []whales.Whale
	Habit  func() Habit
	// Go 去一头鲸鱼那里，task 不是 0 就停在那件长活跟前。没有地方去就是 nil。
	Go func(whale, task int64)
}

// Page 是设置里的花费：今天没有你看着时用了上限的几成，是谁花的，最多花多少。
func Page(p Purse, o Around) *kit.Page {
	at := ui.NewScrollState()
	return &kit.Page{Title: locales.SettingsSpending, Body: func() {
		have := kit.Follow(p.Watch, func() (n now) {
			var err error
			n.limits, n.err = p.Limits()
			if n.today, err = p.Today(); err != nil {
				n.err = errors.Join(n.err, err)
			}
			return n
		})
		kit.Leaf(at, locales.SettingsSpending(), func() {
			ui.Show(func() bool { return have.Get().err != nil }, func() {
				kit.Group("", "", func() {
					kit.Fact("exclamationmark.circle", locales.SpendingUnreadable(), have.Peek().err.Error(), nil)
				})
			}, func() {
				raise := func() {}
				today(func() Today { return have.Get().today }, o, func() { raise() })
				raise = limits(p, func() Limits { return have.Get().limits }, o.Habit)
			})
		})
	}}
}

// few 是花在哪先列几样，再多就收着。
const few = 5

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

// today 是今天花的。raise 去调高上限。
func today(of func() Today, o Around, raise func()) {
	out := func() bool { t := of(); return t.Limit > 0 && t.Spent >= t.Limit }
	kit.Group(locales.SpendingToday(), locales.SpendingTodayDetail(), func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(theme.MD), s.Gap(theme.SM)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
				ui.Text(func() string { return locales.SpendingShareOfLimit(share(of().Spent, of().Limit)) }).Style(theme.Headline, theme.Figures, s.Grow(1))
				ui.Text(func() string {
					t := of()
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
				ui.Row().Style(s.Width(s.Fill), s.Gap(theme.XS), s.Align(s.Center)).Role(ui.RoleStatus).Children(func() {
					ui.Text(locales.SpendingAtLimit()).Style(theme.Note, s.TextColor(theme.Label), s.MinWidth(0))
					kit.Button(locales.SpendingRaise(), kit.Quiet, raise)
				})
			})
		})
		type spot [2]int64 // 哪头鲸鱼，哪件长活
		all := ui.NewSignal(false)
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
				if !all.Get() && len(ps) > few {
					ps = ps[:few]
				}
				out := make([]spot, len(ps))
				for i, p := range ps {
					out[i] = spot{p.Whale, p.Task}
				}
				return out
			}, theme.Lead, func(at spot) {
				part(func() Part { return find(at) }, func() int64 { return of().Limit }, o)
			})
		})
		ui.Show(func() bool { return !all.Get() && len(of().Parts) > few }, func() {
			kit.Rule(theme.MD)
			more := func() string { return locales.SpendingAll(len(of().Parts)) }
			kit.Line("", theme.Row, func() { all.Set(true) }, func() {
				ui.Text(more).Style(theme.Body, s.Grow(1))
				kit.Icon("chevron.right", theme.IconTick, theme.Tertiary)
			}).Label(more)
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
			kit.Icon("chevron.right", theme.IconTick, theme.Tertiary)
		}
	}
	if !there {
		kit.Entry(theme.RowTall, lead, row)
		return
	}
	kit.EntryButton(theme.RowTall, "", func() { o.Go(p.Whale, p.Task) }, lead, row).Label(func() string { return kit.Say(of().What, under(), locales.SpendingPartShare(much())) })
}

// limits 是三道上限。返回的函数把光标放进一天的那一格。
func limits(p Purse, of func() Limits, habit func() Habit) (raise func()) {
	row := func(title func() string, get func(*Limits) *int64, worth func(limit int64) string) func() {
		return limit(title, func() int64 { l := of(); return *get(&l) }, func(n int64) error {
			l := ui.Untrack(of)
			*get(&l) = n
			return p.SetLimits(l)
		}, worth)
	}
	kit.Group(locales.SpendingLimits(), locales.SpendingLimitsDetail(), func() {
		raise = row(locales.SpendingLimitDay, func(l *Limits) *int64 { return &l.Day }, func(n int64) string { return enough(n, habit().Task) })
		kit.Rule(theme.MD)
		row(locales.SpendingLimitTask, func(l *Limits) *int64 { return &l.Task }, func(n int64) string { return usual(n, habit().Task, locales.SpendingUsualTask) })
		kit.Rule(theme.MD)
		row(locales.SpendingLimitRun, func(l *Limits) *int64 { return &l.Run }, func(n int64) string { return usual(n, habit().Run, locales.SpendingUsualRun) })
	})
	return raise
}

// enough 把一天的上限换算成够做几件长活。没做完过就换算不了，不写。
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

// usual 说平常的一件用到这道上限的几成。
func usual(limit, spent int64, say func(share string) string) string {
	switch {
	case spent <= 0:
		return ""
	case spent > limit:
		return locales.SpendingTooLow()
	}
	return say(share(spent, limit))
}

// limit 是一道上限，按界面语言的大单位填（中文是万，英文是百万），底下跟着写够做什么，边填边变。按回车或者离开那一格就生效，
// 填得不对说一声，原来的还在。返回的函数把光标放进这一格。
func limit(title func() string, get func() int64, set func(int64) error, worth func(limit int64) string) (focus func()) {
	text, wrong := ui.NewSignal(show(ui.Untrack(get))), ui.NewSignal("")
	ui.Watch(get, func(n, _ int64) { text.Set(show(n)) })
	settle := func() {
		n, ok := parse(text.Peek())
		switch {
		case !ok:
			wrong.Set(locales.SpendingWrong(kit.Tokens(ui.Untrack(get))))
			return
		case n != ui.Untrack(get):
			if err := set(n); err != nil {
				wrong.Set(err.Error())
				return
			}
		}
		wrong.Set("")
		text.Set(show(n))
	}
	told := func() string {
		n, ok := parse(text.Get())
		if !ok {
			return ""
		}
		return worth(n)
	}
	kit.Still(theme.RowTall, func() {
		kit.Two(func() { ui.Text(title()).Style(theme.Body) }, func() {
			kit.Refused(wrong)
			ui.Show(func() bool { return wrong.Get() == "" && told() != "" }, func() { ui.Text(told).Style(theme.Note, theme.Figures) })
		})
		f := kit.Field(text, "").OnSubmit(settle).OnTextKey(func(k ui.TextKey) bool {
			if k.Key != ui.KeyEscape {
				return false
			}
			text.Set(show(ui.Untrack(get)))
			wrong.Set("")
			return true
		})
		f.Label(func() string { return locales.SpendingField(title()) }).Style(s.Width(theme.Pt(theme.NumberWidth)), s.TextAlign(s.End), theme.Figures, s.Shrink(0))
		f.OnFocus(func(in bool) {
			if !in {
				settle()
			}
		})
		focus = func() { f.Focus() }
		ui.Text(locales.SpendingUnit()).Style(theme.Body, s.TextColor(theme.Secondary), s.Shrink(0))
	})
	return focus
}

// bare 是花了多少，不带单位，后面还要写一次的时候用。
func bare(n int64) string { return kit.Amount(n) }

// unit 是那一格里填的 1 是多少 token，跟着界面语言走。
func unit() float64 {
	n, err := strconv.ParseFloat(locales.SpendingUnitSize(), 64)
	if err != nil {
		panic("spending: spendingUnitSize is not a number: " + err.Error())
	}
	return n
}

func show(n int64) string { return strconv.FormatFloat(float64(n)/unit(), 'f', -1, 64) }

// parse 读一个按 unit 填的数，逗号和空格不算。
func parse(text string) (n int64, ok bool) {
	digits := strings.NewReplacer(",", "", "，", "", " ", "") // i18n: 中文输入法打出来的逗号也不算
	v, err := strconv.ParseFloat(digits.Replace(text), 64)
	n = int64(math.Round(v * unit()))
	return n, err == nil && n > 0 && v*unit() < 1e13
}
