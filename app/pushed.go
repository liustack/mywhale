package app

import "github.com/egoist/mygo/ui"

// path 是推进来的那一页上看着的文件，没有就是空的。
func (w *Window) path() string {
	if w.galleryOpen() {
		return w.Gallery.Path()
	}
	return w.Pages.Path()
}

// leavePage 退掉推进来的一页，返回有没有这样一页。
func (w *Window) leavePage() bool {
	if ui.Untrack(w.galleryOpen) {
		w.Gallery.Hide()
		return true
	}
	return w.Pages.Leave()
}

// fills 报告推进来的一页铺满了窗口没有。
func (w *Window) fills() bool { return w.Gallery != nil && w.Gallery.Fills() || w.Pages.Fills() }
