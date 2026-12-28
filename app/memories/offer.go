package memories

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Title 是一条建议问你的那句话。
func (o Offer) Title() string {
	if o.Was != "" {
		return locales.WayTitleChange(o.Job)
	}
	return locales.WayTitle(o.Job)
}

// Card 画一条建议：一件活以后是不是都这样做。它不耽误谁，所以没有橙的，两颗按钮一样轻，不理也行。
// 全文收着，点开就地看。改的是已经记着的，只列改了哪几行。see 打开记住的那一篇，still 在变高变矮之前叫。
func Card(o Offer, book Book, fresh bool, see func(memory int64), still func()) {
	switch o.Status {
	case OfferOpen:
	case OfferTaken: // 和直接记住的那一行一个样子：整行去那一篇，行尾能撤销
		kit.Event{Icon: kit.Memory, Top: locales.WayRemembered(o.Job), Open: func() { see(o.Memory) },
			Act: locales.CommonUndo(), Do: func() { kit.Tell(locales.ChatNotUndone(), book.TakeBack(o.ID)) }}.Line()
		return
	case OfferUndone:
		kit.Event{Icon: kit.Memory, Top: locales.WayRemembered(o.Job), Open: func() { see(o.Memory) }, Done: locales.CommonUndone()}.Line()
		return
	default:
		kit.Outcome(kit.SymDenied, fresh, locales.WayOnceDone(), o.Job, func() {})
		return
	}
	kit.Card(func() {
		kit.Head(kit.Memory, o.Title(), nil)
		kit.Entry(theme.Row, func() {}, func() { ui.Text(o.Text).Style(theme.Body, theme.Passage, s.Grow(1), s.MinWidth(0)) })
		if o.Was != "" {
			approvals.ChangePart(approvals.Change{Path: o.Job, Before: ended(o.Was), After: ended(o.Full), Prose: true}, true, still)
		} else {
			open := ui.NewSignal(false)
			kit.Opener(locales.WayHow(), open.Get, func() { still(); open.Set(!open.Peek()) }, func() {
				ui.Text(locales.WayHow).Style(theme.Body, s.TextColor(theme.Secondary), s.Grow(1), s.MinWidth(0))
			})
			kit.Reveal(open.Get, func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(0, theme.MD, theme.SM, 0), s.PaddingLeft(kit.Start(theme.Lead))).Children(func() {
					markdown.View(o.Full, &markdown.Options{PreserveLineBreaks: true, Theme: theme.Steps()}).Style(s.Width(s.Fill))
				})
			})
		}
		if o.Outside {
			kit.Entry(theme.Row, func() {}, func() { kit.Plainly(locales.GoalReadOutside) })
		}
		kit.Foot(func() {
			kit.Button(locales.WayOnce(), kit.Plain, func() { kit.Tell(locales.CommonFailed(), book.Decline(o.ID)) })
			kit.Button(locales.WayAlways(), kit.Plain, func() { kit.Tell(locales.CommonFailed(), book.Take(o.ID)) })
		})
	}).Role(ui.RoleGroup).Label(o.Title())
}

// ended 让一段话以换行收尾，不然改动里会多出一句和内容无关的提醒。
func ended(text string) string {
	if text == "" || text[len(text)-1] == '\n' {
		return text
	}
	return text + "\n"
}
