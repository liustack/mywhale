package app

import (
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/notices"
	"github.com/liustack/mywhale/locales"
)

// facing 一直告诉引擎你正看着哪头鲸鱼。窗口不在最前面，或者在看「待处理」，就是没在看。
func (w *Window) facing() {
	active := w.c.WindowActive()
	ui.Effect(func() {
		id := max(w.at.Get(), 0)
		if !active.Get() {
			id = 0
		}
		w.sv.Whales.Facing(id)
	})
	ui.OnCleanup(func() { w.sv.Whales.Facing(0) })
}

// Visit 是点了系统通知：切到那头鲸鱼，停在那一条。只说了后台任务没说哪一条，就去它的卡片。
// 说不清是哪一头，或者它已经不在了，就去「待处理」。
func (w *Window) Visit(whale, entry, task int64) {
	if whale == 0 || w.Roster.Peek(whale).ID == 0 {
		w.show(0, 0)
		return
	}
	if entry == 0 && task != 0 {
		k, _ := w.sv.Tasks.Task(task) // 不在了就只切到那头鲸鱼
		entry = k.Card
	}
	w.show(whale, entry)
}

// hushed 是在系统通知上关掉的一类，还没在窗口里说。err 是没关成。
type hushed struct {
	kind notices.Kind
	err  error
}

// Hushed 是在系统通知上按了关掉这一类，已经关了，或者没关成（err）。话等窗口到了最前面再说。
func (w *Window) Hushed(k notices.Kind, err error) {
	w.hushes.Update(func(all []hushed) []hushed { return append(slices.Clone(all), hushed{k, err}) })
}

// hushing 在窗口到了最前面时说关掉了哪几类，带「撤销」。提示条过几秒就没了，窗口在后面时说了等于没说。
func (w *Window) hushing() {
	active := w.c.WindowActive()
	ui.Watch(func() bool { return active.Get() && len(w.hushes.Get()) > 0 }, func(tell, _ bool) {
		if !tell {
			return
		}
		all := w.hushes.Peek()
		w.hushes.Set(nil)
		for _, h := range all {
			w.sayHushed(h)
		}
	})
}

func (w *Window) sayHushed(h hushed) {
	if h.err != nil {
		w.Tell(locales.CommonNotChanged(), h.err.Error())
		return
	}
	if !w.sv.Notices.Muted(h.kind) {
		return // 这会儿已经在设置里又打开了
	}
	w.c.ToastAction(notices.IsOff[h.kind](), locales.CommonUndo(), func() {
		kit.Tell(locales.CommonNotChanged(), w.sv.Notices.Mute(h.kind, false))
	})
}
