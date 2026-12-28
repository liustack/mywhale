package gallery

import (
	"strings"

	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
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

// beside lays out content, and by what is chosen in it the button that talks about
// it, where there is a field to talk in.
func (h Here) beside(ch *kit.Choice, content func()) {
	if h.Point == nil {
		content()
		return
	}
	ch.Put, ch.Can = h.Point, h.CanPoint
	ch.Beside(content)
}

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
