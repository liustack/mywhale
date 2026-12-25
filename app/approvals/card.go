package approvals

import (
	"path"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// RequestCard 画一张审批。没决定时亮出全部要做的事，决定以后收成一行。
// fresh 是你刚刚决定的，勾当着你的面画出来。armed 说快捷键这会儿管不管这一张，
// 管才把键写在按钮上：两张摆在一起时，不能让人猜按下去定的是哪张。
// 点开、收起一个文件之前先叫 still，外面的滚动停在原处，点的那一行不从鼠标底下跑掉。
func RequestCard(r Request, desk Desk, fresh bool, armed func() bool, still func()) {
	if r.Verdict != Pending {
		settled(r, desk, fresh)
		return
	}
	kit.Card(func() {
		ui.Row().Style(s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
			kit.Icon(sign(r), theme.IconBar, theme.Buoy)
			ui.Text(r.Title).Style(theme.Item, s.Grow(1), s.MinWidth(0)).Role(ui.RoleHeading)
			where(r.Dir)
		})
		if r.Why != "" {
			ui.Text(r.Why).Style(theme.Small)
		}
		if r.Opaque {
			opaque()
		}
		for i := range r.Changes {
			change(r.Changes[i], i == 0 && small(r.Changes[i]), still)
		}
		if len(r.Commands) > 0 {
			kit.Inset(func() {
				for _, cmd := range r.Commands {
					ui.Row().Style(s.Gap(theme.SM), s.Padding(theme.SM, theme.MD), s.Align(s.Baseline)).Children(func() {
						ui.Text("$").Style(theme.Code, s.TextColor(theme.Tertiary)).AccessHidden(true)
						ui.Text(cmd).Style(theme.Code, s.Grow(1), s.MinWidth(0)).Selectable()
					})
				}
			})
		}
		if r.Raw != "" {
			kit.Inset(func() {
				ui.Text(r.Raw).Style(theme.Code, s.Padding(theme.SM, theme.MD), s.LineHeight(theme.CodeLeading)).Selectable()
			})
		}
		ui.Row().Style(s.Gap(theme.SM), s.Justify(s.End)).Children(func() {
			kit.KeyButton("批准", ui.ShortcutText(ui.Cmd, ui.KeyEnter), armed, kit.Plain, func() { kit.Tell("没成", desk.Approve(r.ID)) })
			kit.KeyButton("拒绝", ui.ShortcutText(ui.Cmd, ui.KeyBackspace), armed, kit.Prominent, func() { kit.Tell("没成", desk.Deny(r.ID)) })
		})
	}).Role(ui.RoleGroup).Label("等你批准：" + r.Title)
}

// sign 说这张审批主要是要动什么：文件、命令，还是看不到。
func sign(r Request) string {
	switch {
	case r.Opaque:
		return "eye.slash"
	case len(r.Changes) > 0:
		return "pencil.line"
	}
	return "terminal"
}

func where(dir string) {
	if dir == "" {
		return
	}
	ui.Row().Style(s.Gap(theme.XS), s.Align(s.Center), s.Shrink(0)).Children(func() {
		kit.Icon("folder", theme.IconNote, theme.Tertiary)
		ui.Text(dir).Style(theme.Caption, theme.OneLine)
	})
}

// opaque 是看不到内容时的那一块。不藏着，直说看不到，并说清怎么办。
func opaque() {
	kit.Inset(func() {
		ui.Row().Style(s.Gap(theme.MD), s.Padding(theme.MD), s.Align(s.Start)).Children(func() {
			ui.Column().Style(s.Gap(theme.Hair), s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Text("看不到它具体要做什么").Style(theme.Item)
				ui.Text("拿不准就拒绝，再问它打算做什么。").Style(theme.Small)
			})
		})
	})
}

func settled(r Request, desk Desk, fresh bool) {
	icon, ink, word := "", theme.Moss, "已批准"
	switch r.Verdict {
	case Denied:
		icon, ink, word = "xmark.circle.fill", theme.Tertiary, "已拒绝"
	case Lapsed:
		icon, ink, word = "clock.badge.xmark.fill", theme.Tertiary, "作废了"
	}
	ui.Row().Style(s.Gap(theme.SM), s.Align(s.Center), s.Height(theme.Pt(theme.Control))).Children(func() {
		if r.Verdict == Approved {
			kit.Tick(theme.IconBar, ink, fresh)
		} else {
			kit.Icon(icon, theme.IconBar, ink)
		}
		ui.Text(word).Style(theme.Small, s.Shrink(0))
		ui.Text(r.Title).Style(theme.Small, theme.OneLine)
		if r.Again {
			kit.Button("再批准", kit.Quiet, func() { kit.Tell("没成", desk.Approve(r.ID)) })
		}
	})
}

// small 报告一处改动小到可以直接摊开。
func small(c Change) bool {
	d := diffOf(c)
	added, gone := d.Stats()
	return added+gone <= 8 && !c.Removed
}

func diffOf(c Change) *editor.DiffState {
	lang := editor.LanguageFor(path.Base(c.Path))
	d := &editor.DiffState{Old: editor.NewBuffer(c.Before), New: editor.NewBuffer(c.After), Layout: editor.DiffUnified,
		FitContent: true, ContextLines: 1, NoScrollbars: true, LineHeight: theme.CodeLeading, Font: editor.Font{Family: theme.CodeFont, Size: theme.SizeSmall}, Theme: theme.Diff()}
	d.Old.SetLanguage(lang)
	d.New.SetLanguage(lang)
	return d
}

// change 是一个要改的文件：一行名字和增减，点开看改了什么。
func change(c Change, start bool, still func()) {
	d := diffOf(c)
	added, gone := d.Stats()
	open := ui.NewSignal(start)
	kit.Inset(func() {
		dir, name := path.Split(c.Path)
		row := ui.ButtonBase().Label(c.Path).Expanded(open).OnClick(func() { still(); open.Set(!open.Peek()) }).
			Style(s.Width(s.Fill), s.Height(theme.Pt(theme.LineRow)), s.Padding(0, theme.MD), s.Gap(theme.SM), s.Hover(s.Background(theme.Hover)), s.Pressed(s.Background(theme.Pressed)))
		row.Children(func() {
			kit.Chevron(open.Get)
			ui.Row().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Text(dir).Style(theme.Name, s.TextColor(theme.Tertiary), theme.OneLine)
				ui.Text(name).Style(theme.Name, theme.OneLine, s.Shrink(0))
			})
			switch {
			case c.New:
				ui.Text("新文件").Style(theme.Caption)
			case c.Removed:
				ui.Text("删掉").Style(theme.Caption, s.TextColor(theme.Coral))
			}
			if added > 0 {
				ui.Text("+"+strconv.Itoa(added)).Style(theme.Name, s.TextColor(theme.Moss), s.Shrink(0))
			}
			if gone > 0 {
				ui.Text("−"+strconv.Itoa(gone)).Style(theme.Name, s.TextColor(theme.Coral), s.Shrink(0))
			}
		})
		ui.Show(open, func() {
			ui.Column().Style(s.Width(s.Fill), s.BorderWidth(0.5, 0, 0, 0), s.BorderColor(theme.Line)).Children(func() {
				ui.DynamicOn(theme.Ratio, func(by float32) {
					d.Font.Size = theme.SizeSmall * by
					editor.DiffView(d).Style(s.Width(s.Fill))
				})
			})
		})
	})
}

// QuestionCard 画一个选择题。点一下就算答了，也可以自己写。
func QuestionCard(q Question, desk Desk, fresh bool) {
	if q.Answered() {
		reply := q.Reply
		if q.Picked >= 0 {
			reply = q.Options[q.Picked].Title
		}
		ui.Row().Style(s.Gap(theme.SM), s.Align(s.Center), s.Height(theme.Pt(theme.Control))).Children(func() {
			kit.Tick(theme.IconBar, theme.Moss, fresh)
			ui.Text(q.Ask).Style(theme.Small, theme.OneLine, s.Shrink(1))
			ui.Text(reply).Style(theme.Small, s.TextColor(theme.Text), theme.OneLine)
		})
		return
	}
	if q.Lapsed {
		ui.Row().Style(s.Gap(theme.SM), s.Align(s.Center), s.Height(theme.Pt(theme.Control))).Children(func() {
			kit.Icon("clock.badge.xmark.fill", theme.IconBar, theme.Tertiary)
			ui.Text("不用答了").Style(theme.Small, s.FontWeight(s.Medium), s.Shrink(0))
			ui.Text(q.Ask).Style(theme.Small, theme.OneLine)
		})
		return
	}
	own := ui.NewSignal("")
	kit.Card(func() {
		ui.Row().Style(s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
			kit.Icon("questionmark.bubble", theme.IconBar, theme.Buoy)
			ui.Text(q.Ask).Style(theme.Item, s.Grow(1), s.MinWidth(0)).Role(ui.RoleHeading)
		})
		kit.Inset(func() {
			for i, o := range q.Options {
				line := ui.ButtonBase().Label(o.Title).Description(o.Detail).OnClick(func() { kit.Tell("没答上", desk.Answer(q.ID, i, "")) }).
					Style(s.Width(s.Fill), s.Padding(theme.SM+1, theme.MD), s.Gap(theme.MD), s.Align(s.Center),
						s.Hover(s.Background(theme.Hover)), s.Pressed(s.Background(theme.Pressed)))
				line.Children(func() {
					ui.Text(strconv.Itoa(i+1)).Style(theme.Caption, theme.Figures, s.Width(theme.MD), s.TextAlign(s.Center), s.Shrink(0)).AccessHidden(true)
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
						ui.Text(o.Title).Style(theme.Label)
						ui.Text(o.Detail).Style(theme.Small)
					})
				})
				ui.Box().Style(s.Height(0.5), s.Margin(0, 0, 0, theme.MD*3), s.Background(theme.Line))
			}
			ui.TextInput(own).Placeholder("自己写一句").OnSubmit(func() {
				if t := own.Peek(); t != "" {
					kit.Tell("没答上", desk.Answer(q.ID, -1, t))
				}
			}).Label("自己写一句").FocusRing(false).Style(s.Width(s.Fill), s.Height(theme.Pt(theme.LineRow)), s.Background(s.Transparent), s.BorderWidth(0), s.Radius(0),
				s.FontSize(theme.Pt(theme.SizeLabel)), s.Padding(0, theme.MD, 0, theme.MD*3), s.PlaceholderColor(theme.Tertiary))
		})
	}).Role(ui.RoleGroup).Label("在问你：" + q.Ask)
}
