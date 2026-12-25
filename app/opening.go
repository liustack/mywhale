package app

import (
	"cmp"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Opening 是老数据还没更新完时的主窗口：正中一句灰字，更新好了就地换成真的。
type Opening struct {
	text    float32
	undoing *ui.Signal[bool]
	win     *ui.Signal[*Window]
	shown   func()
}

func NewOpening(saved Saved) *Opening {
	return &Opening{text: cmp.Or(saved.TextSize, theme.SizeBody), undoing: ui.NewSignal(false), win: ui.NewSignal[*Window](nil)}
}

// Undo 说没更新成，正在把原来的数据放回去。
func (o *Opening) Undo() { o.undoing.Set(true) }

// Done 换成真的窗口，它头一帧画出来以后叫一次 shown。
func (o *Opening) Done(w *Window, shown func()) {
	o.shown = sync.OnceFunc(shown)
	o.win.Set(w)
}

func (o *Opening) View() {
	ui.DynamicOn(o.win.Get, func(w *Window) {
		if w != nil {
			w.View()
			ui.AfterFrame(o.shown)
			return
		}
		theme.ApplyAt(ui.Current(), func() float32 { return o.text })
		ui.Column().DragWindow().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(theme.XL), s.Background(theme.Canvas)).Children(func() {
			ui.Text(func() string {
				if o.undoing.Get() {
					return locales.StartUndoing()
				}
				return locales.StartUpdating()
			}).Style(theme.Body, s.TextColor(theme.Secondary), s.TextAlign(s.Center))
		})
	})
}
