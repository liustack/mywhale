package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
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
	f.marks = &ui.TextHighlight{Color: theme.FoundWash, Terms: func() []string {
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

// findBar 从查找按钮底下出来，贴着右上角。
func (w *Window) findBar() {
	f := w.find
	ui.Show(f.open, func() {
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
		row := ui.Row().Style(s.Position(s.Absolute), s.Top(theme.BarHeight+theme.XS), s.Right(theme.MD), s.Height(theme.Capsule), s.Padding(0, theme.XS, 0, theme.MD), s.Gap(theme.XS), s.Align(s.Center), kit.Arrive)
		kit.Glass(row, theme.RadiusRound).Role(ui.RoleToolbar).Label("在对话里找").Children(func() {
			kit.Icon("magnifyingglass", theme.IconNote, theme.Secondary)
			ui.TextInput(f.query).Placeholder("在对话里找").OnTextKey(func(k ui.TextKey) bool {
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
			}).Label("在对话里找").AutoFocus().FocusRing(false).Style(s.Width(theme.FindWidth), s.Height(theme.Pt(theme.Control)), s.Background(s.Transparent), s.BorderWidth(0), s.Padding(0, theme.XS), s.FontSize(theme.Pt(theme.SizeLabel)), s.PlaceholderColor(theme.Tertiary))
			ui.Text(func() string {
				n := len(hits.Get())
				switch {
				case f.query.Get() == "":
					return ""
				case n == 0:
					return "没有"
				}
				return kit.Count1(n-min(f.at.Get(), n-1)) + " / " + kit.Count1(n)
			}).Style(theme.Caption, theme.Figures, s.Shrink(0)).Role(ui.RoleStatus)
			kit.IconButton("chevron.up", "上一处", func() { go1(-1) })
			kit.IconButton("chevron.down", "下一处", func() { go1(1) })
			kit.IconButton("xmark", "收起", w.stopFind)
		})
	})
}
