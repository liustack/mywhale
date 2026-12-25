package memories

import (
	"maps"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// Panel 是右侧栏里的记忆：记住了什么，点开看是你哪句话让它记的，记错了当场忘掉，能撤销。
func Panel(ms *ui.Signal[[]Memory], book Book, now func() time.Time, show func(entry int64)) {
	c := ui.Current()
	// 各开各的。点开一条就收起上面那条，这一条会从鼠标底下跑掉。
	open := ui.NewSignalFunc(map[int64]bool{}, nil)
	forget := func(m Memory) {
		if err := book.Forget(m.ID); err != nil {
			c.AddToast(ui.Toast{Title: "没忘掉", Description: err.Error(), Type: "error"})
			return
		}
		c.ToastAction("忘掉了「"+m.Text+"」", "撤销", func() { book.Restore(m.ID) })
	}
	kit.Section(kit.Memory, "记忆", func() int { return len(ms.Get()) }, func() {
		ui.For(ms, func(m Memory) int64 { return m.ID }, func(m Memory) {
			opened := func() bool { return open.Get()[m.ID] }
			row := kit.Line(m.Text, func() {
				now := maps.Clone(open.Peek())
				now[m.ID] = !now[m.ID]
				open.Set(now)
			}, func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(theme.SM)).Children(func() {
					ui.Text(m.Text).Style(theme.Label, s.LineHeight(theme.BodyLeading))
					ui.Show(opened, func() { origin(m, now(), show, func() { forget(m) }) })
				})
			})
			row.Expanded(opened).ContextMenu(func(menu *ui.Menu) {
				if m.Entry != 0 {
					menu.Item("看原话").Icon(kit.MenuIcon("text.bubble")).OnClick(func() { show(m.Entry) })
				}
				menu.Item("忘掉").Icon(kit.MenuIcon("trash")).Danger().OnClick(func() { forget(m) })
			})
		})
	})
}

// origin 是一条记忆的来由：那句原话、哪天说的。
func origin(m Memory, now time.Time, show func(int64), forget func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(theme.SM), kit.Arrive).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(0, 0, 0, theme.RowInset), s.BorderWidth(0, 0, 0, 2), s.BorderColor(theme.Line), s.Gap(theme.Hair)).Children(func() {
			ui.Text("「"+m.Source+"」").Style(theme.Small, s.LineHeight(theme.BodyLeading))
			said := "你" + kit.Day(m.At, now) + "说的"
			if m.Shared {
				said += "，在我的资料里"
			}
			ui.Text(said).Style(theme.Caption, theme.Figures)
		})
		ui.Row().Style(s.Gap(theme.SM)).Children(func() {
			if m.Entry != 0 {
				kit.Button("看原话", kit.Plain, func() { show(m.Entry) })
			}
			kit.Button("忘掉", kit.Plain, forget)
		})
	})
}
