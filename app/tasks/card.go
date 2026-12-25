package tasks

import (
	"fmt"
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

// Mark 是阶段的图标和颜色。
func Mark(p Phase) (icon string, ink s.Color) {
	switch p {
	case AwaitingApproval, AwaitingAnswer, AwaitingReview:
		return "eye.fill", theme.Buoy
	case Verified:
		return "checkmark.seal.fill", theme.Moss
	case Claimed:
		return "checkmark.circle.dotted", theme.Secondary
	case Failed:
		return "exclamationmark.triangle.fill", theme.Coral
	case Interrupted:
		return "exclamationmark.circle.fill", theme.Coral
	case Stopped:
		return "stop.circle.fill", theme.Tertiary
	}
	return "", theme.Accent
}

// Badge 是阶段标签。
func Badge(p Phase) {
	icon, ink := Mark(p)
	ui.Row().Style(s.Gap(theme.XS), s.Align(s.Center), s.Shrink(0)).Children(func() {
		if icon == "" {
			kit.Pulse(theme.IconNote.Size, theme.Accent)
		} else {
			kit.Icon(icon, theme.IconNote, ink)
		}
		word := ink
		if p == Running || p == Claimed || p == Stopped {
			word = theme.Secondary
		}
		ui.Text(Word(p)).Style(s.FontSize(theme.Pt(theme.SizeSmall)), s.FontWeight(s.Medium), s.TextColor(word), theme.OneLine)
	})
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
	return kit.Span(end.Sub(t.Started)) + "　" + cost
}

// Card 画一件长活。task 每次都给最新的样子。
func Card(task func() Task, board Board, now func() time.Time) {
	phase := ui.NewMemo(func() Phase { return task().Phase })
	c := kit.Card(func() {
		ui.Row().Style(s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
			kit.Icon(kit.Task, theme.IconBar, theme.Secondary)
			ui.Text(func() string { return task().Title }).Style(theme.Strong, s.Grow(1), s.MinWidth(0)).Role(ui.RoleHeading)
			ui.DynamicOn(phase.Get, Badge)
		})
		ui.DynamicOn(phase.Get, func(p Phase) {
			ui.Column().Style(s.Width(s.Fill), s.Gap(theme.MD)).Children(func() {
				if p == Running {
					running(task, board)
				} else {
					over(ui.Untrack(task))
				}
				// 花了多久、花了多少在左下，要你按的按钮在右下，同一行。
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(theme.SM)).Children(func() {
					ui.Text(func() string { return Meta(task(), now()) }).Style(theme.Caption, theme.Figures, theme.OneLine, s.Grow(1), s.MinWidth(0))
					if p == AwaitingReview {
						id := ui.Untrack(task).ID
						kit.Button("退回去改", kit.Plain, func() { kit.Tell("没成", board.Return(id)) })
						kit.Button("算做完", kit.Prominent, func() { kit.Tell("没成", board.Accept(id)) })
					}
				})
			})
		})
	})
	c.Role(ui.RoleGroup).Label(func() string { return "长活：" + task().Title + "，" + Word(phase.Get()) })
}

func running(task func() Task, board Board) {
	ui.Row().Style(s.Gap(theme.MD), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(theme.SM)).Children(func() {
			ui.Row().Style(s.Gap(theme.SM)).Children(func() {
				ui.Text(func() string { return task().Doing }).Style(theme.Small, theme.OneLine, s.Grow(1))
				ui.Text(func() string {
					if t := task(); t.Steps > 0 {
						return fmt.Sprintf("第 %d 步，共 %d 步", t.Step, t.Steps)
					}
					return ""
				}).Style(theme.Caption, theme.Figures, s.Shrink(0))
			})
			kit.Meter(func() float64 { return task().Progress })
		})
		kit.IconButton("stop.fill", "停下这件长活", func() { kit.Tell("没停下", board.Stop(task().ID)) }).Style(s.Background(theme.Pressed))
	})
}

func over(t Task) {
	if t.Summary != "" {
		ui.Text(t.Summary).Style(theme.Small, s.TextColor(theme.Text))
	}
	if len(t.Evidence) > 0 {
		kit.Inset(func() {
			for i, e := range t.Evidence {
				if i > 0 {
					ui.Box().Style(s.Height(0.5), s.Margin(0, 0, 0, theme.XXL+theme.XS), s.Background(theme.Line))
				}
				proof(e)
			}
		})
	}
}

// proof 是一条证据。核对过的打勾，没核对上的明说。
func proof(e Evidence) {
	icon := map[string]string{"command": "terminal", "link": "link"}[e.Kind]
	if icon == "" {
		icon = "doc.text"
	}
	ui.Row().Style(s.Gap(theme.MD), s.Padding(theme.SM, theme.MD), s.Align(s.Center)).Children(func() {
		kit.Icon(icon, theme.IconBar, theme.Secondary)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			st := theme.Label
			if e.Kind == "command" {
				st = theme.Mono
			}
			ui.Text(e.Title).Style(st, theme.OneLine)
			ui.Text(e.Detail).Style(theme.Caption, theme.OneLine)
		})
		if e.Verified {
			kit.Icon("checkmark", theme.IconNote, theme.Moss)
		} else {
			kit.Icon("questionmark", theme.IconNote, theme.Secondary)
		}
	}).Role(ui.RoleGroup).Label(func() string {
		if e.Verified {
			return e.Title + "，已核对"
		}
		return e.Title + "，没核对上：" + e.Detail
	})
}
