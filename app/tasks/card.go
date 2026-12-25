package tasks

import (
	"reflect"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// Word 是阶段的说法。「已核对」和「它说做完了」分开写，不混成一个「完成」。
func Word(p Phase) string {
	switch p {
	case Running:
		return "在做"
	case AwaitingApproval:
		return "等你批准"
	case AwaitingAnswer:
		return "等你回答"
	case AwaitingReview: // 引擎从不停在这里，见 live 包
		return "等你看一眼"
	case Verified:
		return "已核对"
	case Claimed:
		return "它说做完了"
	case Failed:
		return "没做成"
	case Interrupted:
		return "中断了"
	case Stopped:
		return "已停"
	}
	return string(p)
}

// Mark 是阶段的图标和颜色。绿色只给核对过的。
func Mark(p Phase) (icon string, ink s.Color) {
	switch p {
	case AwaitingApproval, AwaitingAnswer, AwaitingReview:
		return kit.Task, theme.Waiting
	case Verified:
		return "checkmark.seal.fill", theme.Good
	case Claimed:
		return "checkmark.circle.dotted", theme.Secondary
	case Failed, Interrupted:
		return "exclamationmark.circle.fill", theme.Bad
	case Stopped:
		return "stop.circle.fill", theme.Secondary
	}
	return kit.Task, theme.Secondary
}

// Word 是这件长活走到哪了，正在停的先说正在停。
func (t Task) Word() string {
	if t.Stopping {
		return "正在停"
	}
	return Word(t.Phase)
}

// Meta 是花了多久。还在花的，快到上限了也说一声。
func Meta(t Task, now time.Time) string {
	end := t.Ended
	if end.IsZero() {
		end = now
	}
	out := kit.Span(end.Sub(t.Started))
	if used := kit.Used(t.Spent, t.Limit); used != "" && !t.Phase.Over() {
		out += " · " + used
	}
	return out
}

// Hands 是卡片要用到的：看哪、交给谁。
type Hands struct {
	Board   Board
	Desk    approvals.Desk
	Replies *approvals.Replies
	Now     func() time.Time
	// Look 打开长活里的那段对话，nil 就没有这个入口。
	Look func(id int64)
	// Say 替你跟它说一句，没说出去返回 false。Give 把一句话写进输入框，等你加上东西再发。
	// Keep 把它的做法存成技能，Repeat 把它做成例行任务。nil 就没有要它们的那几颗按钮。
	Say          func(words string) bool
	Give         func(words string)
	Keep, Repeat func(t Task)
}

// shape 是卡片的三种样子：还没完的，核对过收成一行的，别的完了的。
type shape uint8

const (
	going shape = iota
	proved
	over
)

func shapeOf(t Task) shape {
	switch {
	case t.Phase == Verified:
		return proved
	case t.Phase.Over():
		return over
	}
	return going
}

// Card 画一件长活。task 每次都给最新的样子。要你定的事就在卡片里定，不用去别处。
// open 是核对过的那种展开了没有。展开、收起之前先叫 still，外面的滚动停在原处。
func Card(task func() Task, h Hands, open *ui.Signal[bool], still func()) {
	now := ui.NewMemoFunc(task, func(a, b Task) bool { return reflect.DeepEqual(a, b) })
	c := kit.Card(func() {
		ui.DynamicOn(func() shape { return shapeOf(now.Get()) }, func(sh shape) {
			t := ui.Untrack(now.Get)
			switch sh {
			case going:
				ongoing(now.Get, h, still)
			case proved: // 办完了的不占地方，一行说清，点开看证据
				icon, ink := Mark(t.Phase)
				kit.EntryButton(theme.RowHead, t.Title+"，"+Word(t.Phase), func() { still(); open.Set(!open.Peek()) }, func() { kit.Icon(icon, theme.IconBar, ink) }, func() {
					ui.Text(t.Title).Style(theme.Headline, theme.OneLine, s.Grow(1), s.MinWidth(0))
					ui.Text(Meta(t, h.Now())).Style(theme.Note, theme.Figures, theme.OneLine, s.Shrink(0))
					kit.Chevron(open.Get)
				}).Expanded(open)
				ui.Show(open, func() { proofs(t); past(t, h); keep(t, h) })
			case over:
				ui.DynamicOn(func() Phase { return now.Get().Phase }, func(Phase) { ended(ui.Untrack(now.Get), h) })
			}
		})
	})
	c.Role(ui.RoleGroup).Label(func() string { return "长活：" + now.Get().Title + "，" + Word(now.Get().Phase) })
}

// head 是卡片头上的两行：名字，停在哪一步、花了多久。
func head(task func() Task, h Hands, right func()) {
	mark := func() string { icon, _ := Mark(task().Phase); return icon }
	kit.Entry(theme.RowTall, func() {
		ui.DynamicOn(mark, func(icon string) {
			_, ink := Mark(ui.Untrack(task).Phase)
			if !ui.Untrack(task).Phase.Over() {
				ink = theme.Secondary // 要你定的事自己带着橙色，头上不再说一遍
			}
			kit.Icon(icon, theme.IconBar, ink)
		})
	}, func() {
		kit.Two(func() {
			ui.Text(func() string { return task().Title }).Style(theme.Headline, s.MaxLines(3)).Role(ui.RoleHeading)
		}, func() {
			ui.Text(func() string { t := task(); return t.Word() + " · " + Meta(t, h.Now()) }).Style(theme.Note, theme.Figures, s.MaxLines(2))
		})
		right()
	})
}

// ongoing 是还没完的：此刻在做什么，点它看里面的对话，等你定的事一件件排在下面。
func ongoing(task func() Task, h Hands, still func()) {
	stuck := func() bool { return len(task().Left) > 0 }
	stopping := func() bool { return task().Stopping && !stuck() }
	stop := func() { kit.Tell("没停下", h.Board.Stop(ui.Untrack(task).ID)) }
	head(task, h, func() {
		// 正在停的时候那颗按钮让给转着的弧，停不掉的能再停一次。
		ui.Show(stopping, func() {
			ui.Box().Style(s.Size(theme.Control), s.Align(s.Center), s.Justify(s.Center), s.Shrink(0)).Label("正在停").Role(ui.RoleStatus).Children(func() { kit.Winding(theme.IconBar.Size, theme.Secondary) })
		}, func() {
			ui.DynamicOn(stuck, func(again bool) {
				name := "停下这件长活"
				if again {
					name = "再停一次"
				}
				kit.StopButton(name, stop)
			})
		})
	})
	kit.Rule(theme.Lead)
	doing := func() string {
		switch t := task(); {
		case len(t.Left) > 0:
			return "停不掉，还在跑"
		case t.Stopping:
			return "正在停"
		case t.Phase != Running: // 头上写着在等你，这里不再说一遍
			return look
		case t.Doing != "":
			return t.Doing
		default:
			return Word(t.Phase)
		}
	}
	lead := func() {
		ui.DynamicOn(func() [2]bool { return [2]bool{stuck(), task().Phase == Running && !task().Stopping} }, func(on [2]bool) {
			switch {
			case on[0]:
				kit.Icon("exclamationmark.circle.fill", theme.IconBar, theme.Bad)
			case on[1]:
				kit.Pulse(theme.IconNote.Size, theme.Accent)
			case !ui.Untrack(stopping):
				kit.Icon("text.bubble", theme.IconBar, theme.Secondary)
			}
		})
	}
	words := func() {
		ui.Text(doing).Style(theme.Body, theme.OneLine, s.Grow(1), s.MinWidth(0))
	}
	if h.Look == nil {
		kit.Entry(theme.Row, lead, words)
	} else {
		kit.EntryButton(theme.Row, look, func() { h.Look(ui.Untrack(task).ID) }, lead, func() {
			words()
			kit.Icon("chevron.right", theme.IconTick, theme.Tertiary)
		}).Description(doing)
	}
	left := ui.NewMemoFunc(func() []string { return task().Left }, slices.Equal)
	ui.For(left, func(l string) string { return l }, func(l string) {
		kit.Rule(theme.Lead)
		kit.Entry(theme.Row, func() { kit.Icon("terminal", theme.IconBar, theme.Secondary) }, func() {
			ui.Text(l).Style(theme.Code, s.Grow(1), s.MinWidth(0), s.MaxLines(3)).Selectable()
		})
	})
	// 定完的那一件收起来，下面的顶上来。
	part := func(fn func()) {
		ui.Column().Style(s.Width(s.Fill), s.Overflow(s.Clip), ui.Animate(&ui.Transition{Animation: theme.Slide, Opacity: true, Height: true}), s.Exit(s.Opacity(0), s.Collapse(true))).Children(func() {
			kit.Rule(theme.Lead)
			fn()
		})
	}
	ui.For(ui.NewMemoFunc(func() []approvals.Request { return task().Requests }, same[approvals.Request]), func(r approvals.Request) int64 { return r.ID }, func(r approvals.Request) {
		part(func() { approvals.RequestPart(r, h.Desk, still) })
	})
	ui.For(ui.NewMemoFunc(func() []approvals.Question { return task().Questions }, same[approvals.Question]), func(q approvals.Question) int64 { return q.ID }, func(q approvals.Question) {
		part(func() { approvals.QuestionPart(q, h.Replies) })
	})
}

func same[T any](a, b []T) bool { return len(a) == 0 && len(b) == 0 || reflect.DeepEqual(a, b) }

// ended 是完了的、没核对过的：为什么停在这里，之前做了什么，能接着做的给出接着做。
func ended(t Task, h Hands) {
	head(func() Task { return t }, h, func() {})
	proofs(t)
	done(t)
	past(t, h)
	switch t.Phase {
	case Interrupted:
		kit.Rule(theme.Lead)
		resume(t, h)
	case Failed:
		again(t, h)
	case Claimed:
		recheck(t, h)
	}
}

// done 是停下之前做过的那几步。
func done(t Task) {
	if t.Phase != Stopped && t.Phase != Interrupted {
		return
	}
	kit.Rule(theme.Lead)
	kit.Entry(theme.Row, func() {}, func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(theme.XS)).Children(func() {
			if len(t.Did) == 0 {
				ui.Text("停之前还没动手").Style(theme.Body, s.TextColor(theme.Secondary))
				return
			}
			ui.Text("停之前做了").Style(theme.Note)
			for _, d := range t.Did {
				ui.Text(d).Style(theme.Body, s.MaxLines(2))
			}
		})
	})
}

// look 是看它怎么一步步做的入口叫什么，做着的、做完的都叫这个。
const look = "看经过"

// past 是那个入口。
func past(t Task, h Hands) {
	if h.Look == nil {
		return
	}
	kit.Rule(theme.Lead)
	kit.EntryButton(theme.Row, look, func() { h.Look(t.ID) }, func() { kit.Icon("text.bubble", theme.IconBar, theme.Secondary) }, func() {
		ui.Text(look).Style(theme.Body, theme.OneLine, s.Grow(1))
		kit.Icon("chevron.right", theme.IconTick, theme.Tertiary)
	})
}

// resume 是断了的那种底下的一排：左边不做了，右边接着做。花到上限的先放宽才走得下去。
func resume(t Task, h Hands) {
	spent := ui.NewSignal(t.Limit > 0 && t.Spent >= t.Limit)
	go1 := func(limit int64) {
		err := h.Board.Continue(t.ID, limit)
		if err != nil && limit == 0 && t.Limit > 0 {
			spent.Set(true) // 照原来的上限走不下去，换成放宽
		}
		kit.Tell("没接上", err)
	}
	if !t.Resumes {
		kit.Entry(theme.Row, func() { kit.Icon("info.circle.fill", theme.IconBar, theme.Secondary) }, func() {
			ui.Text("它不记得做到哪了，接着做会从头看起").Style(theme.Body, s.TextColor(theme.Secondary), s.Grow(1), s.MinWidth(0))
		})
		kit.Rule(theme.Lead)
	}
	kit.Foot(func() {
		kit.Button("不做了", kit.Plain, func() { kit.Tell("没成", h.Board.Stop(t.ID)) })
		ui.DynamicOn(spent.Get, func(over bool) {
			if !over {
				kit.Button("接着做", kit.Prominent, func() { go1(0) })
				return
			}
			kit.MenuButton("放宽上限", kit.Prominent, func(m *ui.Menu) {
				var last int64
				for i, limit := range Wider(t) {
					if limit == last { // 花得很少的时候，几档凑成同一个整数
						continue
					}
					last = limit
					m.Item("放宽到 " + kit.Tokens(limit) + "，" + times[i]).OnClick(func() { go1(limit) })
				}
			})
		})
	})
}

// Wider 是能放宽到的几档，连已经花掉的一起算，都是好念的整数。
func Wider(t Task) []int64 {
	base := max(t.Limit, t.Spent)
	unit := int64(10_000)
	for unit*100 < base {
		unit *= 10
	}
	var out []int64
	for _, by := range []int64{15, 20, 30, 50} {
		out = append(out, (base*by/10+unit-1)/unit*unit)
	}
	return out
}

// times 是 Wider 的几档，各是已经花掉的几倍。
var times = [...]string{"多一半", "多一倍", "多两倍", "多四倍"}

// proofs 是它交的话和证据。
func proofs(t Task) {
	if t.Summary != "" {
		kit.Rule(theme.Lead)
		kit.Entry(theme.Row, func() {}, func() { ui.Text(t.Summary).Style(theme.Body, s.Grow(1), s.MinWidth(0)) })
	}
	for _, e := range t.Evidence {
		kit.Rule(theme.Lead)
		proof(e)
	}
}

// proof 是一条证据。核对过的打勾，没核对上的写出来。
func proof(e Evidence) {
	icon := map[string]string{"command": "terminal", "link": "link"}[e.Kind]
	if icon == "" {
		icon = "doc.text"
	}
	kit.Entry(theme.RowTall, func() { kit.Icon(icon, theme.IconBar, theme.Secondary) }, func() {
		kit.Two(func() {
			st := theme.Body
			if e.Kind == "command" {
				st = theme.Code
			}
			name := ui.Text(e.Title).Style(st, theme.OneLine)
			if e.Kind == "file" {
				name.TruncateMiddle()
			}
		}, func() { ui.Text(e.Detail).Style(theme.Note, theme.OneLine) })
		if e.Verified {
			kit.Icon("checkmark", theme.IconBar, theme.Good)
		} else {
			ui.Row().Style(s.Gap(theme.XS), s.Align(s.Center), s.Shrink(0)).Children(func() {
				kit.Icon("exclamationmark.circle", theme.IconNote, theme.Secondary)
				ui.Text("没核对上").Style(theme.Note, theme.OneLine)
			})
		}
	}).Role(ui.RoleGroup).Label(func() string {
		if e.Verified {
			return e.Title + "，已核对"
		}
		return e.Title + "，没核对上：" + e.Detail
	})
}
