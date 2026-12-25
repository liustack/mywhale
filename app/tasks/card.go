package tasks

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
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
	case AwaitingReview:
		return "等你验收"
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

// Meta 是花了多久、花了多少。
func Meta(t Task, now time.Time) string {
	end := t.Ended
	if end.IsZero() {
		end = now
	}
	cost := kit.Tokens(t.Spent)
	if t.Guessed > 0 {
		cost += "，其中 " + kit.Tokens(t.Guessed) + "是估的"
	}
	if t.Limit > 0 && !t.Phase.Over() {
		cost += "，上限 " + kit.Tokens(t.Limit)
	}
	return kit.Span(end.Sub(t.Started)) + " · " + cost
}

// Card 画一件长活。task 每次都给最新的样子，还没有就什么都不画。
// open 是核对过的那种展开了没有。展开、收起之前先叫 still，外面的滚动停在原处。
func Card(task func() Task, board Board, now func() time.Time, open *ui.Signal[bool], still func()) {
	phase := ui.NewMemo(func() Phase { return task().Phase })
	title := func() string { return task().Title }
	meta := func() {
		ui.Text(func() string { return Meta(task(), now()) }).Style(theme.Note, theme.Figures, theme.OneLine, s.Shrink(0))
	}
	c := kit.Card(func() {
		ui.DynamicOn(phase.Get, func(p Phase) {
			icon, ink := Mark(p)
			t := ui.Untrack(task)
			switch p {
			case Running:
				running(task, title, board, now)
			case Verified: // 办完了的不占地方，一行说清，点开看证据
				kit.EntryButton(theme.RowHead, t.Title+"，"+Word(p), func() { still(); open.Set(!open.Peek()) }, func() { kit.Icon(icon, theme.IconBar, ink) }, func() {
					ui.Text(title).Style(theme.Headline, theme.OneLine, s.Grow(1), s.MinWidth(0))
					meta()
					kit.Chevron(open.Get)
				}).Expanded(open)
				ui.Show(open, func() { proofs(t) })
			default:
				kit.Head(icon, ink, title, func() {
					if p != AwaitingReview { // 等你验收的有按钮，看得出来。别的说清停在哪一步
						ui.Text(Word(p)).Style(theme.Note, theme.OneLine, s.Shrink(0))
					}
					meta()
				})
				proofs(t)
				if p == AwaitingReview {
					kit.Rule(theme.MD)
					kit.Foot(func() {
						kit.Button("退回", kit.Plain, func() { kit.Tell("没成", board.Return(t.ID)) })
						kit.Button("通过", kit.Prominent, func() { kit.Tell("没成", board.Accept(t.ID)) })
					})
				}
			}
		})
	})
	c.Role(ui.RoleGroup).Label(func() string { return "长活：" + title() + "，" + Word(phase.Get()) })
}

// running 是正在做的：名字和停止，做到哪，进度，花了多少，四行一条左边线。
func running(task func() Task, title func() string, board Board, now func() time.Time) {
	kit.Head(kit.Task, theme.Secondary, title, func() {
		kit.IconButton("stop.fill", "停下这件长活", func() { kit.Tell("没停下", board.Stop(ui.Untrack(task).ID)) })
	})
	kit.Rule(theme.MD)
	ui.Column().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Padding(theme.MD, theme.MD, theme.MD, theme.Lead)).Children(func() {
		note := func(text func() string) { ui.Text(text).Style(theme.Note, theme.Figures, theme.OneLine) }
		note(func() string { return Doing(task()) })
		// 说不准就不画，空着的一条看着像还没动。
		ui.Show(func() bool { return task().Progress >= 0 }, func() { kit.Meter(func() float64 { return task().Progress }) })
		note(func() string { return Meta(task(), now()) })
	})
}

// Doing 是做到哪了。
func Doing(t Task) string {
	parts := []string{}
	if t.Doing != "" {
		parts = append(parts, t.Doing)
	}
	if t.Steps > 0 {
		parts = append(parts, fmt.Sprintf("第 %d 步，共 %d 步", t.Step, t.Steps))
	}
	if len(parts) == 0 {
		return Word(t.Phase)
	}
	return strings.Join(parts, "，")
}

// proofs 是它交的话和证据。
func proofs(t Task) {
	if t.Summary != "" {
		kit.Rule(theme.MD)
		kit.Entry(theme.Row, func() {}, func() { ui.Text(t.Summary).Style(theme.Body, s.Grow(1), s.MinWidth(0)) })
	}
	for _, e := range t.Evidence {
		kit.Rule(theme.MD)
		proof(e)
	}
}

// proof 是一条证据。核对过的打勾，没核对上的明说。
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
			kit.Icon("questionmark", theme.IconBar, theme.Secondary)
		}
	}).Role(ui.RoleGroup).Label(func() string {
		if e.Verified {
			return e.Title + "，已核对"
		}
		return e.Title + "，没核对上：" + e.Detail
	})
}
