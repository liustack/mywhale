package gallery

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// One points at a place in the file that shows, a passage or a region, and says
// what is wrong with it in the field under it.

// A Pointed page has something chosen in it to talk about, as the menu asks.
type Pointed interface {
	Page
	// Chosen reports whether something is, Point puts it above the field.
	Chosen() bool
	Point()
}

// Talks has places in the file path go above the field to talk about it in.
func (h Here) Talks(t kit.PageTalk, path string) Here {
	if t.Point != nil {
		h.Point = func(p kit.Pointed) { t.Point(path, p) }
		h.CanPoint = func() bool { return t.CanPoint(path) }
	}
	return h
}

// can reports whether there is anybody to tell about the file.
func (h Here) can() bool { return h.CanPoint != nil && h.CanPoint() }

// choice is what is chosen on a page of text: chosen reports it, as what reads it
// follows, and point hands it on.
type choice struct {
	chosen func() bool
	point  func() ([]kit.Pointed, bool)
	put    func(kit.Pointed)
	anew   func()           // something else may be chosen now, can be nil
	used   *ui.Signal[bool] // it is above the field already
	unsure *ui.Signal[bool] // nobody can tell which place it is
}

// beside lays out content, and by what is chosen in it, once the button of the
// mouse is up, the button that talks about it.
func (h Here) beside(ch *choice, content func()) {
	fill := s.Of(s.Width(s.Fill), s.Height(s.Fill))
	if h.CanPoint == nil {
		content()
		return
	}
	ch.put, ch.used, ch.unsure = h.Point, ui.NewSignal(false), ui.NewSignal(false)
	at, held := ui.NewSignal(ui.Point{}), ui.NewSignal(false)
	box := ui.Box().Style(fill, s.Position(s.Relative))
	size := box.Size()
	box.Children(func() {
		ui.Box().Style(fill).ObserveInput(func(ev ui.InputEvent) {
			switch ev.Kind {
			case ui.InputPointerDown:
				held.Set(true)
				ch.again()
			case ui.InputPointerUp:
				at.Set(ui.Point{X: ev.X, Y: ev.Y})
				held.Set(false)
			case ui.InputKeyDown:
				ch.again()
			}
		}).Children(content)
		ui.Show(func() bool { return ch.chosen() && !held.Get() && !ch.used.Get() && h.can() }, func() {
			b := ui.Box()
			own := b.Size()
			b.Style(s.Position(s.Absolute),
				s.Left(func() s.Length { return s.Px(inside(at.Get().X, own.Get().Width, size.Get().Width)) }),
				s.Top(func() s.Length { return s.Px(inside(at.Get().Y+theme.MD, own.Get().Height, size.Get().Height)) }))
			b.Children(func() {
				ui.Show(ch.unsure.Get, func() { kit.PointNote(locales.PointUnsure()) }, func() { kit.PointButton(ch.do) })
			})
		})
	})
}

// inside keeps something of a length that wants to begin at at within all.
func inside(at, long, all float32) float32 {
	return max(min(at, all-long-theme.SM), theme.SM)
}

func (ch *choice) do() {
	all, ok := ch.point()
	if !ok {
		ch.unsure.Set(true)
		return
	}
	ch.used.Set(true)
	for _, p := range all {
		ch.put(p)
	}
}

// again is as something else may be chosen.
func (ch *choice) again() {
	if ch.anew != nil {
		ch.anew()
	}
	ch.used.Set(false)
	ch.unsure.Set(false)
}

// seen has what is chosen be what one came to see, not something new to talk about.
func (ch *choice) seen() {
	if ch.used != nil {
		ch.used.Set(true)
	}
}

// ready reports whether something is chosen that is not above the field yet.
func (ch *choice) ready() bool { return ch.put != nil && ch.chosen() && !ch.used.Get() }

// sourceAt is where in a text the byte at of what an editor makes of it is: an
// editor ends every line with one character.
func sourceAt(text string, at int) int {
	for i := 0; i < at && i < len(text); i++ {
		if text[i] == '\r' && i+1 < len(text) && text[i+1] == '\n' {
			i++
			at++
		}
	}
	return at
}

// editorAt is the other way round: where an editor has the byte at of a text.
func editorAt(text string, at int) int { return at - strings.Count(text[:at], "\r\n") }

// linesOf says on which lines of a text a passage of it stands.
func linesOf(text string, from, to int) string {
	first := strings.Count(text[:from], "\n") + 1
	last := first + strings.Count(strings.TrimRight(text[from:to], "\n"), "\n")
	if first == last {
		return locales.PointLine(first)
	}
	return locales.PointLines(first, last)
}
