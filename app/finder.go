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
	w.Pages.Leave()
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

// hits 是对话里提到它的那几条，从旧到新。
func (w *Window) hits() []int64 { return w.threadOf(w.whale.Get()).Find(w.find.query.Get()) }

// findStep 走到下一处（1，往新的）或上一处（-1），到头了从另一头接着。
func (w *Window) findStep(way int) {
	hits := ui.Untrack(w.hits)
	if n := len(hits); n > 0 {
		at := (w.find.at.Peek() + way + n) % n
		w.find.at.Set(at)
		w.thread().Reveal(hits[at])
	}
}

// findBar 是工具栏底下单开的一条，和正文一样宽，底下一根线。工具栏上的东西都不用给它让。
func (w *Window) findBar() {
	f := w.find
	hits := ui.NewMemoFunc(w.hits, nil)
	ui.Watch(f.query.Get, func(string, string) { // 一开始停在最近的一处
		f.at.Set(max(len(hits.Peek())-1, 0))
		w.findStep(0)
	})
	ui.Row().Style(s.Position(s.Absolute), s.Top(theme.BarHeight), s.Left(0), s.Right(0), s.Height(theme.Pt(theme.FindBar)), s.Padding(0, theme.LG), s.Justify(s.Center)).Children(func() {
		kit.FindBar(kit.Finding{
			Label: locales.FindLabel(), Query: f.query, Step: w.findStep, Done: w.stopFind,
			Place: func() (at, of int) { n := len(hits.Get()); return min(f.at.Get(), n-1) + 1, n },
		}).Style(s.Width(s.Fill), s.MaxWidth(theme.Pt(theme.Column)), s.Height(s.Fill), s.BorderWidth(0, 0, theme.Line, 0), s.BorderColor(theme.Separator), kit.Arrive)
	})
}
