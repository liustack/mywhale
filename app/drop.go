package app

import (
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/kit"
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
		ui.Show(over, func() { kit.DropHint(kit.SymAttach, words, 0) })
	})
}
