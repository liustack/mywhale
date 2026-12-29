package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// 窗口停在哪，除了鲸鱼的号还有这两处。它们都不是正数，鲸鱼的号总是正数。
const (
	inbox  int64 = 0  // 「需要你的」
	nobody int64 = -2 // 头一次打开，引擎还没把小鲸建好
)

// begin 是「新目标」：去小鲸那里，输入框前面挂上「新目标」，你说一句是什么事。
// 卡片当场就在小鲸的对话里，它写上代号和目标，你点头才建。小鲸还没建好就什么都不做。
func (w *Window) begin() {
	main := w.Roster.Main()
	if main == 0 {
		return
	}
	w.Go(main)
	w.leavePage()
	w.threadOf(main).OpenGoal()
}

// canWrite 报告眼前有没有输入框。
func (w *Window) canWrite() bool { return w.hasTalk() }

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
		ui.Column().Style(s.Width(s.Fill), s.Gap(theme.SM)).Children(func() {
			for _, say := range says {
				kit.Offer(say, func() { t.Fill(say) })
			}
		})
	})
}
