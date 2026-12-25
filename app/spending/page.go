package spending

import (
	"errors"
	"math"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// now 是这会儿读到的花费。err 是没读出来的原因。
type now struct {
	limits Limits
	today  Today
	err    error
}

// Page 是设置里的花费：今天没有你看着时花了多少，花在哪，最多花多少。
func Page(p Purse) *kit.Page {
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
				today(func() Today { return have.Get().today })
				limits(p, func() Limits { return have.Get().limits })
			})
		})
	}}
}

// few 是花在哪先列几样，再多就收着。
const few = 5

func today(of func() Today) {
	out := func() bool { t := of(); return t.Limit > 0 && t.Spent >= t.Limit }
	kit.Group("今天，你没看着的时候", "你在旁边跟它们说话花的不算，也不设上限。花的是 DeepSeek Harness 里登录的那个账号的额度。", func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(theme.MD), s.Gap(theme.SM)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
				ui.Text(func() string { return kit.Tokens(of().Spent) }).Style(theme.Headline, theme.Figures, s.Grow(1))
				ui.Text(func() string { return "上限 " + kit.Tokens(of().Limit) }).Style(theme.Note, theme.Figures)
			})
			kit.Meter(func() float64 {
				t := of()
				if t.Limit <= 0 {
					return 0
				}
				return min(float64(t.Spent)/float64(t.Limit), 1)
			}).Label("今天花到上限的几成")
			ui.Show(func() bool { return of().Guessed > 0 }, func() {
				ui.Text(func() string {
					return "其中 " + kit.Tokens(of().Guessed) + " 是估的。停掉和出错的那几次没有账单，按多的算"
				}).Style(theme.Note, theme.Figures, s.LineHeight(theme.LeadPassage))
			})
			ui.Show(out, func() {
				ui.Row().Style(s.Gap(theme.XS), s.Align(s.Center)).Role(ui.RoleStatus).Children(func() {
					kit.Icon("exclamationmark.circle.fill", theme.IconNote, theme.Bad)
					ui.Text("花到上限了。你没看着的活先不往下做，调高上限，或者等到明天").Style(theme.Note, s.TextColor(theme.Label))
				})
			})
		})
		all := ui.NewSignal(false)
		ui.For(func() []Part {
			ps := of().Parts
			if !all.Get() && len(ps) > few {
				ps = ps[:few]
			}
			return ps
		}, func(p Part) [2]any { return [2]any{p.Task, p.Whale} }, func(p Part) {
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				kit.Rule(theme.MD)
				kit.Still(theme.Row, func() {
					ui.Text(p.What).Style(theme.Body, theme.OneLine, s.Grow(1), s.MinWidth(0))
					if p.Task == 0 {
						ui.Text("在对话里").Style(theme.Note)
					}
					ui.Text(kit.Tokens(p.Spent)).Style(theme.Body, theme.Figures, s.TextColor(theme.Secondary), s.Shrink(0))
				})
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

func limits(p Purse, of func() Limits) {
	row := func(title string, get func(*Limits) *int64) {
		limit(title, func() int64 { l := of(); return *get(&l) }, func(n int64) error {
			l := ui.Untrack(of)
			*get(&l) = n
			return p.SetLimits(l)
		})
	}
	kit.Group("你没看着的时候最多花", "到了上限，鲸鱼做完手上这一步就停下，不会接着花。已经在做的长活，还照它开始时的上限。", func() {
		row("所有鲸鱼，一天加起来", func(l *Limits) *int64 { return &l.Day })
		kit.Rule(theme.MD)
		row("一件长活", func(l *Limits) *int64 { return &l.Task })
		kit.Rule(theme.MD)
		row("例行任务，跑一次", func(l *Limits) *int64 { return &l.Run })
	})
}

// limit 是一道上限，按万填。按回车或者离开那一格就生效，填得不对说一声，原来的还在。
func limit(title string, get func() int64, set func(int64) error) {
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
	kit.Still(theme.Row, func() {
		kit.Two(func() { ui.Text(title).Style(theme.Body) }, func() {
			ui.Show(func() bool { return wrong.Get() != "" }, func() {
				ui.Row().Style(s.Gap(theme.XS), s.Align(s.Center)).Role(ui.RoleAlert).Children(func() {
					kit.Icon("exclamationmark.circle.fill", theme.IconNote, theme.Bad)
					ui.Text(wrong).Style(theme.Note, s.TextColor(theme.Label))
				})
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
		ui.Text("万 token").Style(theme.Body, s.TextColor(theme.Secondary), s.Shrink(0))
	})
}

const wan = 10_000

func show(n int64) string { return strconv.FormatFloat(float64(n)/wan, 'f', -1, 64) }

// parse 读一个按万填的数，逗号和空格不算。
func parse(text string) (n int64, ok bool) {
	v, err := strconv.ParseFloat(strings.NewReplacer(",", "", "，", "", " ", "").Replace(text), 64)
	n = int64(math.Round(v * wan))
	return n, err == nil && n > 0 && v < 1e9
}
