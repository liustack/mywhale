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
	return &kit.Page{Title: func() string { return "花费" }, Body: func() {
		have := kit.Follow(p.Watch, func() (n now) {
			var err error
			n.limits, n.err = p.Limits()
			if n.today, err = p.Today(); err != nil {
				n.err = errors.Join(n.err, err)
			}
			return n
		})
		kit.Leaf(at, "花费", func() {
			ui.Show(func() bool { return have.Get().err != nil }, func() {
				kit.Group("", "", func() {
					kit.Fact("exclamationmark.circle", "花费读不出来", have.Peek().err.Error(), nil)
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
		return "不到 1%"
	}
	return kit.Count1(int(math.Round(float64(n)*100/float64(limit)))) + "%"
}

// today 是今天花的。raise 去调高上限。
func today(of func() Today, o Around, raise func()) {
	out := func() bool { t := of(); return t.Limit > 0 && t.Spent >= t.Limit }
	kit.Group("今天，你没看着的时候", "你在旁边跟它们说话花的不算，也不设上限。花的是 DeepSeek Harness 里登录的那个账号的额度。", func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(theme.MD), s.Gap(theme.SM)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
				ui.Text(func() string { return "用了上限的 " + share(of().Spent, of().Limit) }).Style(theme.Headline, theme.Figures, s.Grow(1))
				ui.Text(func() string {
					t := of()
					if over := t.Spent - t.Limit; t.Limit > 0 && over > 0 {
						return "超了 " + kit.Tokens(over)
					}
					return bare(t.Spent) + "，上限 " + kit.Tokens(t.Limit)
				}).Style(theme.Note, theme.Figures)
			})
			kit.MeterIn(func() float64 {
				t := of()
				if t.Limit <= 0 {
					return 0
				}
				return min(float64(t.Spent)/float64(t.Limit), 1)
			}, func() s.Color {
				if out() {
					return theme.Bad
				}
				return theme.Accent
			}).Label("今天用了上限的几成")
			ui.Show(func() bool { return of().Guessed > 0 }, func() {
				ui.Text("有几次没做完，花了多少是估的，往多里算。").Style(theme.Note, s.LineHeight(theme.LeadPassage))
			})
			ui.Show(out, func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(theme.XS), s.Align(s.Center)).Role(ui.RoleStatus).Children(func() {
					kit.Icon("exclamationmark.circle.fill", theme.IconNote, theme.Bad)
					ui.Text("花到上限了，你没看着的活先不往下做。等到明天，或者").Style(theme.Note, s.TextColor(theme.Label), s.MinWidth(0))
					kit.Button("调高上限", kit.Quiet, raise)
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
			more := func() string { return "全部 " + kit.Count1(len(of().Parts)) + " 项" }
			kit.Line(ui.Untrack(more), theme.Row, func() { all.Set(true) }, func() {
				ui.Text(more).Style(theme.Body, s.Grow(1))
				kit.Icon("chevron.right", theme.IconTick, theme.Tertiary)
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
			name = "在对话里"
		case name == "":
			return kit.Tokens(of().Spent)
		}
		return name + "，" + kit.Tokens(of().Spent)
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
	kit.EntryButton(theme.RowTall, "", func() { o.Go(p.Whale, p.Task) }, lead, row).Label(func() string { return whales.Say(of().What, under(), "占上限的 "+much()) })
}

// limits 是三道上限。返回的函数把光标放进一天的那一格。
func limits(p Purse, of func() Limits, habit func() Habit) (raise func()) {
	row := func(title string, get func(*Limits) *int64, worth func(limit int64) string) func() {
		return limit(title, func() int64 { l := of(); return *get(&l) }, func(n int64) error {
			l := ui.Untrack(of)
			*get(&l) = n
			return p.SetLimits(l)
		}, worth)
	}
	kit.Group("你没看着的时候最多花", "到了上限，鲸鱼做完手上这一步就停下，不会接着花。已经在做的长活，还照它开始时的上限。", func() {
		raise = row("所有鲸鱼，一天加起来", func(l *Limits) *int64 { return &l.Day }, func(n int64) string { return enough(n, habit().Task) })
		kit.Rule(theme.MD)
		row("一件长活", func(l *Limits) *int64 { return &l.Task }, func(n int64) string { return usual(n, habit().Task, "一件") })
		kit.Rule(theme.MD)
		row("例行任务，跑一次", func(l *Limits) *int64 { return &l.Run }, func(n int64) string { return usual(n, habit().Run, "一次") })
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
		return "照最近一周，不够做完一件长活"
	case n >= 20: // 是个约数，不装得很准
		n = (n + 5) / 10 * 10
	}
	return "照最近一周，大约够做 " + kit.Count1(int(n)) + " 件长活"
}

// usual 说平常的一件用到这道上限的几成。
func usual(limit, spent int64, one string) string {
	switch {
	case spent <= 0:
		return ""
	case spent > limit:
		return "照最近一周，多半会半路停下"
	}
	return "最近一周，" + one + "平均用到上限的 " + share(spent, limit)
}

// limit 是一道上限，按万填，底下跟着写够做什么，边填边变。按回车或者离开那一格就生效，
// 填得不对说一声，原来的还在。返回的函数把光标放进这一格。
func limit(title string, get func() int64, set func(int64) error, worth func(limit int64) string) (focus func()) {
	text, wrong := ui.NewSignal(show(ui.Untrack(get))), ui.NewSignal("")
	ui.Watch(get, func(n, _ int64) { text.Set(show(n)) })
	settle := func() {
		n, ok := parse(text.Peek())
		switch {
		case !ok:
			wrong.Set("要填一个大于 0 的数，还按 " + kit.Tokens(ui.Untrack(get)) + " 算")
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
		kit.Two(func() { ui.Text(title).Style(theme.Body) }, func() {
			ui.Show(func() bool { return wrong.Get() != "" }, func() {
				ui.Row().Style(s.Gap(theme.XS), s.Align(s.Center)).Role(ui.RoleAlert).Children(func() {
					kit.Icon("exclamationmark.circle.fill", theme.IconNote, theme.Bad)
					ui.Text(wrong).Style(theme.Note, s.TextColor(theme.Label))
				})
			}, func() {
				ui.Show(func() bool { return told() != "" }, func() { ui.Text(told).Style(theme.Note, theme.Figures) })
			})
		})
		f := kit.Field(text, "").OnSubmit(settle).OnTextKey(func(k ui.TextKey) bool {
			if k.Key != ui.KeyEscape {
				return false
			}
			text.Set(show(ui.Untrack(get)))
			wrong.Set("")
			return true
		})
		f.Label(title+"，万 token").Style(s.Width(theme.Pt(theme.NumberWidth)), s.TextAlign(s.End), theme.Figures, s.Shrink(0))
		f.OnFocus(func(in bool) {
			if !in {
				settle()
			}
		})
		focus = func() { f.Focus() }
		ui.Text("万 token").Style(theme.Body, s.TextColor(theme.Secondary), s.Shrink(0))
	})
	return focus
}

// bare 是花了多少，不带单位，后面还要写一次的时候用。
func bare(n int64) string { return strings.TrimSuffix(kit.Tokens(n), " token") }

const wan = 10_000

func show(n int64) string { return strconv.FormatFloat(float64(n)/wan, 'f', -1, 64) }

// parse 读一个按万填的数，逗号和空格不算。
func parse(text string) (n int64, ok bool) {
	v, err := strconv.ParseFloat(strings.NewReplacer(",", "", "，", "", " ", "").Replace(text), 64)
	n = int64(math.Round(v * wan))
	return n, err == nil && n > 0 && v < 1e9
}
