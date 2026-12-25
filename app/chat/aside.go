package chat

import (
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// Asides 是主对话里和消息串有关的那几样，由窗口接上。没有就看不见串，也开不了。
type Asides struct {
	// Can 报告一条下面能不能另开一串。
	Can func(e Entry) bool
	// Open 打开一条消息下面的串，没人说过话的也行。
	Open func(root int64)
	// Shown 是正开着的那一串挂在哪条消息下面，没有就是 0。
	Shown func() int64
}

// words 是一条说了什么，拷贝用。
func words(l *line) string { return l.text.Peek() }

// menu 是一条消息的右键菜单：编辑那几样，拷贝整条，在下面另开一串，存成技能。
func (v *Stage) menu(t *Thread, l *line) func(m *ui.Menu) {
	return func(m *ui.Menu) {
		m.EditItems()
		if words(l) != "" {
			m.Item("拷贝这一条").Icon(kit.MenuIcon("document.on.document")).OnClick(func() { ui.Current().WriteClipboard(words(l)) })
		}
		if v.opens(l) {
			name := "在下面另开一串"
			if l.entry.Peek().Side != nil {
				name = "打开下面那一串"
			}
			m.Item(name).Icon(kit.MenuIcon(kit.Thread)).OnClick(func() { v.Asides.Open(l.id) })
		}
		if v.Learn != nil && (l.kind == User || l.kind == Whale) {
			m.Item("把这段做法存成技能…").Icon(kit.MenuIcon(kit.Skill)).OnClick(func() { v.Learn(t, l.id) })
		}
	}
}

// opens 报告一条下面这会儿能不能另开一串。
func (v *Stage) opens(l *line) bool { return v.Asides != nil && v.Asides.Can(l.entry.Peek()) }

// branch 是悬停在一条消息上才露出来的按钮，点它在下面另开一串。
// 键盘走右键菜单和菜单栏，所以它不占 Tab 的一站。
func (v *Stage) branch(l *line) {
	able := func() bool { return v.Asides != nil && v.Asides.Can(l.entry.Get()) && l.done.Get() }
	ui.Show(able, func() {
		kit.QuietIcon(kit.Thread, "在下面另开一串", func() { v.Asides.Open(l.id) }).TabStop(false).Style(s.Opacity(0), s.GroupHover(s.Opacity(1)))
	})
}

// under 是一条消息下面那一串露在主对话里的一行：几条回复，最后说了什么。那一串开着时这行亮着。
func (v *Stage) under(t *Thread, l *line) {
	if v.Asides == nil {
		return
	}
	has := func() bool { return l.entry.Get().Side != nil }
	side := func() Side {
		if sd := l.entry.Get().Side; sd != nil {
			return *sd
		}
		return Side{}
	}
	ui.Show(has, func() {
		var last Side
		now := func() Side { // 收走的时候还画着最后的样子
			if sd := side(); sd.Root != 0 {
				last = sd
			}
			return last
		}
		on := func() bool { return v.Asides.Shown() == l.id }
		b := aside(ui.ButtonBase().Label(func() string { return Glance(now()) }).AccessSelected(on).OnClick(func() { t.still(); v.Asides.Open(l.id) }))
		b.Style(kit.Arrive, s.Dynamic(func() s.Attr {
			at := s.AlignSelf(s.Start)
			if l.kind == User {
				at = s.Of(s.AlignSelf(s.End), s.Margin(0, -theme.SM, 0, 0))
			}
			if on() {
				return s.Of(at, s.Background(theme.Fill))
			}
			return at
		}))
		b.Children(func() { Peek(now) })
	})
}

// Peek 是一串露在主对话里的那一行里的东西。
func Peek(side func() Side) {
	ui.Box().Style(s.Size(theme.IconBar.Size), s.Align(s.Center), s.Justify(s.Center), s.Shrink(0)).Children(func() {
		ui.DynamicOn(func() string { return sign(side()) }, func(m string) {
			if m == "" {
				kit.Icon(kit.Thread, theme.IconNote, theme.Secondary)
				return
			}
			signed(m)
		})
	})
	ui.Text(func() string { return kit.Count1(side().Replies) + " 条回复" }).Style(theme.Body, theme.Figures, theme.OneLine, s.Shrink(0))
	ui.Text(func() string { return gist(side()) }).Style(theme.Body, theme.OneLine, s.TextColor(theme.Secondary), s.MinWidth(0))
	ui.Show(func() bool { return side().Unread > 0 }, func() { kit.Dot(func() s.Color { return theme.Unseen }) })
}

// Peep 是一串列在右栏里的第二行：在忙、在停、等你的先给个记号，再是那一句，没看的带蓝点。
func Peep(sd Side) {
	if m := sign(sd); m != "" {
		signed(m)
	}
	ui.Text(gist(sd)).Style(theme.Note, theme.OneLine, s.Grow(1), s.MinWidth(0))
	if sd.Unread > 0 {
		kit.Dot(func() s.Color { return theme.Unseen })
	}
}

// sign 是一串此刻要不要先给个记号：等你、在停、在忙，闲着就是空的。
func sign(sd Side) string {
	switch {
	case sd.Waiting:
		return "等"
	case sd.Pace == Stopping:
		return "停"
	case sd.Pace == Busy:
		return "忙"
	}
	return ""
}

func signed(m string) {
	switch m {
	case "停":
		kit.Winding(theme.IconNote.Size, theme.Secondary)
	case "忙":
		kit.Pulse(theme.IconNote.Size, theme.Accent)
	case "等":
		kit.Icon(kit.Thread, theme.IconNote, theme.Waiting)
	}
}

// gist 是一串此刻最该知道的一句：等你，在做什么，或者最后说了什么。
func gist(sd Side) string {
	switch {
	case sd.Waiting:
		return "有事等你定"
	case sd.Pace == Stopping:
		return "正在停"
	case sd.Pace == Busy:
		if sd.Doing != "" {
			return sd.Doing
		}
		return "在干活"
	case sd.Mine:
		return "你：" + sd.Last
	}
	return sd.Last
}

// Glance 是读屏念的一整行。
func Glance(sd Side) string {
	out := "消息串，" + kit.Count1(sd.Replies) + " 条回复"
	if sd.Unread > 0 {
		out += "，" + kit.Count1(sd.Unread) + " 条没看"
	}
	return out + "。" + gist(sd)
}

// long 是串顶上那条消息多长就先收着，只露头几行。
const long = 140

// root 是串的头一条：挂着它的那句话，和下面的回复隔开。太长的先收着，点一下全展开。
func (v *Stage) root(t *Thread, l *line) {
	more := ui.NewSignal(utf8.RuneCountInString(l.text.Peek()) <= long)
	ui.Column().Style(s.Width(s.Fill), s.Gap(theme.SM)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Position(s.Relative), s.Overflow(s.Clip), s.Dynamic(func() s.Attr {
			if more.Get() {
				return s.Of()
			}
			return s.MaxHeight(theme.Pt(theme.RootHeight))
		})).Children(func() {
			v.entry(t, l)
			ui.Show(func() bool { return !more.Get() }, func() { kit.EdgeOn(func() float32 { return 0 }, true, v.paper()) })
		})
		ui.Show(func() bool { return !more.Get() }, func() {
			kit.Button("展开", kit.Quiet, func() { t.still(); more.Set(true) }).Style(s.AlignSelf(s.Start))
		})
		n := func() int { return max(t.said()-1, 0) }
		ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Align(s.Center), s.PaddingTop(theme.SM)).Children(func() {
			ui.Text(func() string {
				if n() == 0 {
					return "还没有回复"
				}
				return kit.Count1(n()) + " 条回复"
			}).Style(theme.Note, theme.Figures, s.Shrink(0))
			ui.Box().Style(s.Grow(1), s.Height(theme.Line), s.Background(theme.Separator))
		})
		ui.Show(func() bool { return n() == 0 }, func() {
			ui.Text("在这里就这一条单独聊，它记得这条之前说过的话，这里说的不会回到主对话。长活、例行任务和问别的鲸鱼，回主对话说。").Style(theme.Body, theme.Passage, s.TextColor(theme.Secondary), s.Padding(theme.SM, 0))
		})
	})
}

// said 是这条对话里你和鲸鱼一共说了几条，还没写出字的不算。
func (t *Thread) said() int {
	n := 0
	for _, l := range t.lines.Get() {
		if (l.kind == User || l.kind == Whale) && l.text.Get() != "" || l.id == t.Root {
			n++
		}
	}
	return n
}

func (v *Stage) paper() func() s.Color {
	if v.Paper != nil {
		return v.Paper
	}
	return func() s.Color { return theme.Canvas }
}
