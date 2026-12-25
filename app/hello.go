package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/theme"
)

// hello 是还没说过话的鲸鱼：它是谁，负责什么。还没接事的给三句例子。
func (w *Window) hello(t *chat.Thread) {
	who := func() whales.Whale {
		k := w.Roster.Find(t.Whale)
		return whales.Whale{Name: k.Name, Duty: k.Duty, Main: k.Main, Look: k.Look}
	}
	ui.DynamicOn(who, func(k whales.Whale) {
		w.opening(func() string { return k.Name }, func() {
			whales.Face(k.Look, k.Name, func() whales.State { return w.Roster.Find(t.Whale).State }, theme.FaceBig)
			ui.Text(k.Name).Style(theme.Title, s.Margin(theme.LG, 0, theme.XS, 0)).Role(ui.RoleHeading)
			if job := k.Job(); job != "" {
				ui.Text(job).Style(theme.Body, s.TextColor(theme.Secondary), s.TextAlign(s.Center), s.MaxWidth(theme.Pt(theme.SheetWidth)))
			}
			examples(t, whales.Starters(k.Duty))
		})
	})
}
