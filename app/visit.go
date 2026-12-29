package app

import (
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/notices"
	"github.com/liustack/mywhale/locales"
)

// facing 一直告诉引擎你正看着哪头鲸鱼。窗口不在最前面，或者在看「需要你的」，就是没在看。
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
// 说不清是哪一头，或者它已经不在了，就去「需要你的」。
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

// Hushed 是在系统通知上按了关掉这一类，已经关了，或者没关成（err）。话等窗口到了最前面再说。
func (w *Window) Hushed(k notices.Kind, err error) {
	w.later(func() { w.sayHushed(k, err) })
}

// NotTaken 是在系统通知上点了一颗按钮，没算数，why 是为什么。look 去看那件事。话等窗口到了最前面再说。
func (w *Window) NotTaken(why error, look func()) { w.NotSent(why, Unsent{}, look) }

// Unsent 是在系统通知上写了、没交出去的一句回答，Ask 是哪个提问。
type Unsent struct {
	Ask  int64
	Text string
	// Waits 报告那个提问是不是还等着。说的时候才问：等窗口到前面这一会儿，它可能已经答过了。
	Waits func() bool
}

// NotSent 是在系统通知上写了一句回答，没算数。提问还等着，那句话就放进它卡片上自己写的那一格，
// 你看过再交。不等了的不放。
func (w *Window) NotSent(why error, said Unsent, look func()) {
	w.later(func() {
		title := locales.NoticesNotTaken()
		if said.Text != "" && said.Waits() && w.replies.Keep(said.Ask, said.Text) {
			title = locales.NoticesNotSent()
		}
		w.c.AddToast(ui.Toast{Title: title, Description: why.Error(), Action: locales.NoticesLook(), OnAction: look, Timeout: notTaken})
	})
}

// notTaken 是那句话留多久，要来得及点「去看看」。
const notTaken = 10 * time.Second

func (w *Window) later(say func()) {
	w.unsaid.Update(func(all []func()) []func() { return append(slices.Clone(all), say) })
}

// saying 在窗口到了最前面时，说在系统通知上做了、还没说的那几件。提示条过几秒就没了，窗口在后面时说了等于没说。
func (w *Window) saying() {
	active := w.c.WindowActive()
	ui.Watch(func() bool { return active.Get() && len(w.unsaid.Get()) > 0 }, func(tell, _ bool) {
		if !tell {
			return
		}
		all := w.unsaid.Peek()
		w.unsaid.Set(nil)
		for _, say := range all {
			say()
		}
	})
}

func (w *Window) sayHushed(k notices.Kind, err error) {
	if err != nil {
		w.Tell(locales.CommonNotChanged(), err.Error())
		return
	}
	if !w.sv.Notices.Muted(k) {
		return // 这会儿已经在设置里又打开了
	}
	w.c.ToastAction(notices.IsOff[k](), locales.CommonUndo(), func() {
		kit.Tell(locales.CommonNotChanged(), w.sv.Notices.Mute(k, false))
	})
}
