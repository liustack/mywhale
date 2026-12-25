package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// finder 是在对话里找：数的是整条对话里有几条提到，不只是眼前画出来的。
type finder struct {
	open  *ui.Signal[bool]
	query *ui.Signal[string]
	at    *ui.Signal[int]
	marks *ui.TextHighlight
}

func newFinder() finder {
	f := finder{open: ui.NewSignal(false), query: ui.NewSignal(""), at: ui.NewSignal(0)}
	f.marks = &ui.TextHighlight{Color: theme.Found, Terms: func() []string {
		if !f.open.Get() || f.query.Get() == "" {
			return nil
		}
		return []string{f.query.Get()}
	}}
	return f
}

func (w *Window) startFind() {
	if w.at.Peek() == 0 {
		return
	}
	w.find.open.Set(true)
}

func (w *Window) stopFind() {
	w.find.open.Set(false)
	w.thread().Focus()
}

// searching 是查找条占着多高，没在找就是 0。
func (w *Window) searching() float32 {
	if w.at.Get() == 0 || !w.find.open.Get() || !w.hasTalk() {
		return 0
	}
	return theme.Pt(theme.FindBar)()
}

// findBar 是工具栏底下单开的一条，和正文一样宽。工具栏上的东西都不用给它让。
func (w *Window) findBar() {
	f := w.find
	hits := ui.NewMemoFunc(func() []int64 { return w.threadOf(w.whale.Get()).Find(f.query.Get()) }, nil)
	go1 := func(step int) {
		n := len(hits.Peek())
		if n == 0 {
			return
		}
		f.at.Set((f.at.Peek() + step + n) % n)
		w.thread().Reveal(hits.Peek()[f.at.Peek()])
	}
	// 一开始停在最近的一处，往上找是往旧的找。
	ui.Watch(f.query.Get, func(string, string) {
		f.at.Set(max(len(hits.Peek())-1, 0))
		go1(0)
	})
	none := func() bool { return len(hits.Get()) == 0 }
	ui.Row().Style(s.Position(s.Absolute), s.Top(theme.BarHeight), s.Left(func() s.Length { return s.Px(w.lean()) }), s.Right(0), s.Height(theme.Pt(theme.FindBar)), s.Padding(0, theme.LG), s.Justify(s.Center)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.MaxWidth(theme.Pt(theme.Column)), s.Height(s.Fill), s.Gap(theme.SM), s.Align(s.Center), s.BorderWidth(theme.Line, 0), s.BorderColor(theme.Separator), kit.Arrive).
			Role(ui.RoleToolbar).Label(locales.FindLabel()).Children(func() {
			box := ui.Row().Style(s.Grow(1), s.MaxWidth(theme.Pt(theme.FindWidth)), s.MinWidth(0), s.Height(theme.Pt(theme.ControlSmall)), s.Padding(0, theme.SM), s.Gap(theme.XS), s.Align(s.Center), s.Radius(theme.RadiusRound), s.Background(theme.Hover))
			box.Children(func() {
				kit.Icon("magnifyingglass", theme.IconNote, theme.Secondary)
				ui.TextInput(f.query).Placeholder(locales.FindLabel()).OnTextKey(func(k ui.TextKey) bool {
					switch k.Key {
					case ui.KeyEnter:
						if k.Mods == ui.Shift {
							go1(1)
						} else {
							go1(-1)
						}
						return true
					case ui.KeyEscape:
						w.stopFind()
						return true
					}
					return false
				}).Label(locales.FindLabel()).AutoFocus().FocusRing(false).Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Background(s.Transparent), s.BorderWidth(0), s.Padding(0), theme.Body, s.PlaceholderColor(theme.Secondary))
				ui.Text(func() string {
					n := len(hits.Get())
					switch {
					case f.query.Get() == "":
						return ""
					case n == 0:
						return locales.CommonNotFound()
					}
					return locales.FindPlace(n-min(f.at.Get(), n-1), n)
				}).Style(theme.Note, theme.Figures, s.Shrink(0)).Role(ui.RoleStatus)
			})
			ui.Row().Style(s.Height(theme.Pt(theme.ControlSmall)), s.Radius(theme.RadiusControl), s.Background(theme.Fill), s.Overflow(s.Clip), s.Shrink(0)).Children(func() {
				step := func(icon, label string, by int) {
					kit.RingInside(ui.ButtonBase().Label(label).Tooltip(label).OnClick(func() { go1(by) })).Disabled(none).
						Style(s.Width(theme.Control), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Pressed(s.Background(theme.Fill))).
						Children(func() { kit.Icon(icon, theme.IconTick, theme.Label) })
				}
				step("chevron.up", locales.FindPrevious(), -1)
				ui.Box().Style(s.Width(theme.Line), s.Height(s.Fill), s.Background(theme.Separator))
				step("chevron.down", locales.FindNext(), 1)
			})
			ui.Spacer()
			kit.SmallButton(locales.CommonDone, w.stopFind)
		})
	})
}
