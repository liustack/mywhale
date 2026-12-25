package app

import "github.com/egoist/mygo/ui"

// facing 一直告诉引擎你正看着哪头鲸鱼。窗口不在最前面，或者在看「等你处理」，就是没在看。
func (w *Window) facing() {
	active := w.c.WindowActive()
	ui.Effect(func() {
		id := w.at.Get()
		if !active.Get() {
			id = 0
		}
		w.sv.Whales.Facing(id)
	})
	ui.OnCleanup(func() { w.sv.Whales.Facing(0) })
}

// Visit 是点了系统通知：切到那头鲸鱼，停在那一条。只说了长活没说哪一条，就去它的卡片。
// 说不清是哪一头，或者它已经不在了，就去「等你处理」。
func (w *Window) Visit(whale, entry, task int64) {
	if whale == 0 || w.Roster.Peek(whale).ID == 0 {
		w.show(0, 0, 0)
		return
	}
	if entry == 0 && task != 0 {
		k, _ := w.sv.Tasks.Task(task) // 不在了就只切到那头鲸鱼
		entry = k.Card
	}
	thread := int64(0)
	if e, ok := w.sv.Threads.Root(whale, entry); ok && e.Side != nil && (e.Side.Waiting || e.Side.Unread > 0) {
		thread = entry // 通知说的是它下面那一串里的事，打开那一串
	}
	w.show(whale, thread, entry)
}

// Visit 翻到一页，停在里面的那一项上：一个技能，或者一个连接器。id 是 0 就只翻页。
func (v *Settings) Visit(p Pane, id int64) {
	v.Go(p)
	if id == 0 {
		return
	}
	v.build()
	switch p {
	case PaneSkills:
		v.cupboard.Show(id)
	case PaneConnectors:
		v.sockets.Show(id)
	}
}
