package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// hello 是还没说过话的鲸鱼：它是谁，管什么事。还没接事的给三句例子，点一句就写进输入框，
// 你看过、改过再发。
func (w *Window) hello(t *chat.Thread) {
	who := func() whales.Whale {
		k := w.Roster.Find(t.Whale)
		return whales.Whale{Name: k.Name, Duty: k.Duty, Look: k.Look}
	}
	ui.DynamicOn(who, func(k whales.Whale) {
		ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(0, theme.LG, theme.Composer, theme.LG)).Children(func() {
			whales.Face(k.Look, k.Name, func() whales.State { return w.Roster.Find(t.Whale).State }, theme.FaceBig)
			ui.Text(k.Name).Style(theme.Title, s.Margin(theme.LG, 0, theme.XS, 0)).Role(ui.RoleHeading)
			duty := k.Duty
			if duty == "" {
				duty = locales.HelloNoJob()
			}
			ui.Text(duty).Style(theme.Body, s.TextColor(theme.Secondary), s.TextAlign(s.Center), s.MaxWidth(theme.Pt(theme.SheetWidth)))
			says := whales.Starters(k.Duty)
			if len(says) == 0 {
				return
			}
			ui.Box().Style(s.Width(s.Fill), s.MaxWidth(theme.Pt(theme.SheetWidth)), s.Margin(theme.LG, 0, 0, 0)).Role(ui.RoleGroup).Label(locales.HelloSuggestions()).Children(func() {
				kit.Panel(func() {
					for i, say := range says {
						if i > 0 {
							kit.Rule(theme.MD)
						}
						kit.Line(say, theme.Row, func() { t.Fill(say) }, func() { ui.Text(say).Style(theme.Body, s.Grow(1), s.MinWidth(0)) })
					}
				})
			})
		})
	})
}
