package chat

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Quick 是小面板里的一份草稿：发给谁随时能换（改 Whale），话进那头鲸鱼的对话。
// 它不看对话，所以没有停下，也改不了上一句。
type Quick struct {
	*Thread
	// Send 是按了发送或回车，由面板接着办：发不发得了，发完去哪。open 是按着 Cmd，发完要打开主窗口。
	// 返回发出去了没有。
	Send func(text string, open bool) bool
	// Skipped 是贴进来的文件里有几个加不进来。
	Skipped func(n int)
}

// NewQuick 做一份，text 是上次写了一半的。
func NewQuick(src Conversations, whale int64, text string) *Quick {
	q := &Quick{Thread: &Thread{
		Whale: whale, src: quick{src}, byID: map[int64]*line{}, whole: true,
		Text: ui.NewSignal(text), NewGoal: ui.NewSignal(false), Goals: func() bool { return false }, Files: ui.NewSignalFunc([]Attachment(nil), nil), Points: ui.NewSignalFunc([]kit.Pointed(nil), nil), Pace: ui.NewSignal(Resting),
		News: ui.NewSignal(0), typing: ui.NewSignal(false), found: newFound(), lines: ui.NewSignalFunc([]*line(nil), nil),
	}}
	q.submit = func() { q.Send(q.Text.Peek(), false) }
	q.skipped = func(n int) { q.Skipped(n) }
	return q
}

// quick 的草稿跟着窗口的样子一起存，不是哪头鲸鱼的草稿。
type quick struct{ Conversations }

func (quick) SaveDraft(int64, string) {}

// Empty 报告什么都没写、什么都没放。
func (q *Quick) Empty() bool { return trim(q.Text.Get()) == "" && len(q.Files.Get()) == 0 }

// View 是输入区的紧凑版：和对话底下的是同一个，只是没有药丸和加号，字大一点。
// lead 画在打字的地方前面，keys 先看每个键，它要了就不再当打字。
func (q *Quick) View(lead func(), keys func(ui.TextKey) bool) {
	ui.Column().Style(s.Width(s.Fill), s.Shrink(0)).Children(func() {
		ui.Show(func() bool { return len(q.Files.Get()) > 0 }, q.bag)
		q.write(writing{
			row: s.Of(s.Padding(theme.QuickPad), s.Gap(theme.SM)), lead: lead,
			field: s.Of(theme.QuickBody, s.Padding(theme.QuickAbove, 0, theme.QuickBelow, 0)), hint: locales.QuickHint,
			keys: func(k ui.TextKey) bool {
				switch {
				case keys(k):
				case k.Key == ui.KeyEnter && (k.Mods == 0 || k.Mods == ui.Cmd):
					if q.Send(k.Text(), k.Mods == ui.Cmd) {
						k.SetText("")
					}
				case k.Key == ui.KeyBackspace && k.Mods == 0 && k.Text() == "" && len(q.Files.Peek()) > 0:
					q.Detach(q.Files.Peek()[len(q.Files.Peek())-1]) // 没字可删了，去掉最后放进来的那一样
				default:
					return false
				}
				return true
			},
		})
	})
}

// bag 是放进来的文件，和输入框上面那一排一个样子。这里不看里面，看一眼要另开窗口，面板就收起来了。
func (q *Quick) bag() {
	ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Wrap(true), s.Padding(theme.QuickPad, theme.QuickPad, 0, theme.QuickPad)).Children(func() {
		ui.For(q.Files, func(a Attachment) string { return a.Path + a.Name }, func(a Attachment) {
			icon := kit.FileIcon(a.Name)
			if a.Folder {
				icon = kit.SymFolder
			}
			ui.Box().Group().Style(s.Position(s.Relative), kit.Arrive).Children(func() {
				ui.Row().Style(chipped()).Children(func() {
					badge(func() { kit.Icon(icon, theme.IconRow, theme.Secondary) })
					kit.Two(func() { ui.Text(a.Name).Style(theme.Body, theme.OneLine).TruncateMiddle() }, func() {
						if !a.Folder {
							ui.Text(kit.Bytes(a.Size)).Style(theme.Note, theme.Figures, theme.OneLine)
						}
					})
				})
				pluck(locales.CommonRemoveNamed(a.Name), func() { q.Detach(a); q.Focus() })
			})
		})
	})
}
