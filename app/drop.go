package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// catches 让一块地方接住从别的应用拖来的文件，挂到 to 给的那条对话的输入框上。拖着经过时这一块亮起来，
// 写上 words，在 fill 的上面。to 给 nil 就不接。
func (w *Window) catches(box ui.Element, to func() *chat.Thread, words func() string, fill func()) {
	over := ui.NewSignal(false)
	box.OnFileDrop(func(files []string) {
		if t := to(); t != nil {
			w.dropped(t, files)
		}
	})
	box.OnFileDragOver(func(on bool) { over.Set(on && to() != nil) })
	box.Children(func() {
		fill()
		ui.Show(over, func() {
			ui.Column().PassThrough(true).Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0),
				s.Background(theme.Dropping), s.Align(s.Center), s.Justify(s.Center), kit.Arrive).Children(func() {
				kit.Glass(ui.Row(), theme.RadiusRound).Style(s.Height(theme.Pt(theme.Toast)), s.Padding(0, theme.MD), s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
					kit.Icon(kit.SymAttach, theme.IconRow, theme.Accent)
					ui.Text(words).Style(theme.Headline)
				})
			})
		})
	})
}
