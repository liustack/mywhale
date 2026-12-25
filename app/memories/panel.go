package memories

import (
	"fmt"
	"maps"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// Panel 是右侧栏里的记忆：记住了什么，点开看是你哪句话让它记的。记对了说一声没错，
// 记错了当场改掉或忘掉，忘掉的能撤销。
func Panel(ms *ui.Signal[[]Memory], book Book, now func() time.Time, show func(entry int64)) {
	c := ui.Current()
	// 各开各的。点开一条就收起上面那条，这一条会从鼠标底下跑掉。
	open := ui.NewSignalFunc(map[int64]bool{}, nil)
	forget := func(m Memory) {
		if err := book.Forget(m.ID); err != nil {
			kit.Tell("没忘掉", err)
			return
		}
		c.ToastAction("忘掉了「"+m.Text+"」", "撤销", func() { kit.Tell("没找回来", book.Restore(m.ID)) })
	}
	// 时时记着会自己变，不放进行里：行一重画，拨到一半的开关就跳了。
	lines := func() []Memory {
		out := slices.Clone(ms.Get())
		for i := range out {
			out[i].Resident = false
		}
		return out
	}
	resident := func(id int64) bool {
		return slices.ContainsFunc(ms.Get(), func(m Memory) bool { return m.ID == id && m.Resident })
	}
	kit.Section("记忆", lines, func(m Memory) int64 { return m.ID }, func(n int) string { return fmt.Sprintf("全部 %d 条", n) }, func(m Memory) {
		opened := func() bool { return open.Get()[m.ID] }
		row := kit.Line(m.Text, theme.Row, func() {
			now := maps.Clone(open.Peek())
			now[m.ID] = !now[m.ID]
			open.Set(now)
		}, func() {
			ui.Text(m.Text).Style(theme.Body, s.Grow(1), s.MinWidth(0), s.Dynamic(func() s.Attr {
				if opened() {
					return s.MaxLines(0)
				}
				return s.MaxLines(2)
			}))
		})
		row.Expanded(opened).ContextMenu(func(menu *ui.Menu) {
			if m.Entry != 0 {
				menu.Item("看原话").Icon(kit.MenuIcon("text.bubble")).OnClick(func() { show(m.Entry) })
			}
			if !m.Confirmed {
				menu.Item("没错").Icon(kit.MenuIcon("checkmark")).OnClick(func() { kit.Tell("没记下", book.Confirm(m.ID)) })
			}
			menu.Item("忘掉").Icon(kit.MenuIcon("trash")).Danger().OnClick(func() { forget(m) })
		})
		ui.Show(opened, func() { origin(m, book, func() bool { return resident(m.ID) }, now(), show, func() { forget(m) }) })
	})
}

// from 是一条记忆从哪来的一句话。不是你说的不能写成你说的。
func from(m Memory, now time.Time) string {
	out := "你" + kit.Day(m.At, now) + "说的"
	switch {
	case m.Origin == Inferred:
		out = "它" + kit.Day(m.At, now) + "自己推断的"
	case m.Origin == External:
		out = "它" + kit.Day(m.At, now) + "从外面的内容里记下的"
	case m.Source == "":
		out = "你" + kit.Day(m.At, now) + "写的"
	}
	if m.Confirmed {
		out += "，你确认过"
	}
	if m.Shared {
		out += "，在我的资料里"
	}
	return out
}

// origin 是一条记忆的来由和能对它做的事：那句原话、哪天说的，对不对，要不要时时记着。
func origin(m Memory, book Book, resident func() bool, now time.Time, show func(int64), forget func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(theme.MD), s.Padding(0, theme.MD, theme.MD, theme.MD), kit.Arrive).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(0, 0, 0, theme.SM), s.BorderWidth(0, 0, 0, theme.Hair), s.BorderColor(theme.Separator), s.Gap(theme.Hair)).Children(func() {
			if m.Source != "" {
				ui.Text("「"+m.Source+"」").Style(theme.Note, s.TextColor(theme.Label))
			}
			ui.Text(from(m, now)).Style(theme.Note, theme.Figures)
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
			ui.Text("时时记着").Style(theme.Body, s.Grow(1))
			on := kit.Mirror(resident)
			kit.Toggle(on, "时时记着："+m.Text, func() {
				if err := book.SetResident(m.ID, on.Peek()); err != nil {
					on.Set(!on.Peek())
					kit.Tell("没改成", err)
				}
			})
		})
		ui.Row().Style(s.Gap(theme.SM)).Children(func() {
			if !m.Confirmed {
				kit.SmallButton("没错", func() { kit.Tell("没记下", book.Confirm(m.ID)) })
			}
			if m.Entry != 0 {
				kit.SmallButton("看原话", func() { show(m.Entry) })
			}
			kit.SmallButton("忘掉", forget)
		})
	})
}
