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

// 窗口停在哪，除了鲸鱼的号还有这几处。它们都不是正数，鲸鱼的号总是正数。
const (
	inbox  int64 = 0  // 等你处理
	fresh  int64 = -1 // 空白页：发出第一句，才有一头鲸鱼
	nobody int64 = -2 // 头一次打开，引擎还没把小鲸建好
)

// begin 翻到空白页。同一时候只有一张，写了一半走开，回来还是它。
func (w *Window) begin() {
	w.Go(fresh)
	w.home() // 已经在这一页上，光标也回到输入框
}

// begun 是第一句发出去了，鲸鱼有了：空白页上什么都不留，人去到它的对话里。
func (w *Window) begun(id int64) {
	delete(w.threads, fresh)
	w.saved.Fresh = ""
	w.Roster.Refresh()
	w.Go(id)
}

// written 是空白页上写了还没发的。
func (w *Window) written() string {
	if t := w.threads[fresh]; t != nil {
		return t.Text.Peek()
	}
	return w.saved.Fresh
}

// leave 从空白页回到来的地方。
func (w *Window) leave() {
	to := w.came
	if to > 0 && w.Roster.Peek(to).ID == 0 {
		to = w.whale.Peek()
	}
	w.Go(to)
}

// canWrite 报告眼前有没有输入框：一条对话，或者空白页。
func (w *Window) canWrite() bool {
	return w.hasTalk() || w.at.Get() == fresh && !w.sick.Get().Blocking()
}

// ask 是空白页：大字问一句，底下三句例子，点一句就写进输入框，你看过、改过再发。
func (w *Window) ask(t *chat.Thread) {
	w.opening(locales.OneThingAsk, func() {
		ui.Text(locales.OneThingAsk).Style(theme.Title, s.TextAlign(s.Center), s.MaxWidth(theme.Pt(theme.Column))).Role(ui.RoleHeading)
		examples(t, whales.Starters(""))
	})
}

// opening 是还没有话的一页，东西摆在正中，给工具栏和输入区让开。窗口小、字大，放不下就能滚。
func (w *Window) opening(name func() string, fill func()) {
	page := ui.ScrollView().Label(name).ScrollPadding(func() (float32, float32) { return theme.BarHeight + theme.EdgeFade, w.foot.Peek() }).
		Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill))
	ui.Effect(func() { page.ScrollbarInsets(s.Pad(theme.BarHeight, 0, w.foot.Get(), 0)) })
	page.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MinHeight(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Dynamic(func() s.Attr {
			return s.Padding(theme.BarHeight+theme.EdgeFade, theme.LG, w.foot.Get(), theme.LG)
		})).Children(fill)
	})
}

// examples 是能先说的几句，没有就不画。
func examples(t *chat.Thread, says []string) {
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
}
