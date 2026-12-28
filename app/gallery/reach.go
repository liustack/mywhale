package gallery

import (
	"slices"
	"strconv"
	"strings"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// Going back to a place one pointed at: from the field, or from what one said.

// A Reached page goes to a place in its file, as one asks to see it again.
type Reached interface {
	Page
	Reach(p kit.Pointed)
}

// Reach has the file path stop at a place as it shows next, or goes there now, if
// it shows, and reports whether it does.
func (v *Viewer) Reach(path string, p kit.Pointed) bool {
	v.goals[path] = p
	sit := v.now.Peek()
	if sit == nil || sit.leaving.Peek() || sit.paths[sit.at.Peek()] != path {
		return false
	}
	sit.arrive()
	return true
}

// arrive goes to the place asked for in the file that shows, once it is laid out.
func (sit *sitting) arrive() {
	path := sit.paths[sit.at.Peek()]
	p, ok := sit.v.goals[path]
	if !ok {
		return
	}
	l := sit.pages[sit.at.Peek()]
	if l == nil {
		return
	}
	if p.Patch != nil {
		if ui.Untrack(func() bool { return sit.rests(l.i) }) && sit.reachMark(l, p) {
			delete(sit.v.goals, path)
		}
		return
	}
	if l.drawn.Peek() == nil {
		return
	}
	delete(sit.v.goals, path)
	if page, ok := l.drawn.Peek().(Reached); ok {
		page.Reach(p)
	}
}

// standing finds a passage in the text as it is now: where it stood, or the one
// place it stands at. at is where it stood when it is gone, only to have
// something near it in sight.
func standing(text string, p kit.Pointed) (at int, ok bool) {
	if p.Raw != "" {
		if p.At <= len(text) && strings.HasPrefix(text[p.At:], p.Raw) {
			return p.At, true
		}
		if at := strings.Index(text, p.Raw); at >= 0 && !strings.Contains(text[at+1:], p.Raw) {
			return at, true
		}
	}
	return min(p.At, len(text)), false
}

// lit is the words of a document that are marked, those one came to see: the
// match at of all of them in it. The zero value marks nothing.
type lit struct {
	words  string
	at, of int
}

// reached lays what marks the words over a document.
func (m *markdownPage) reached(view ui.Element) {
	var found *ui.TextHighlight
	found = &ui.TextHighlight{
		Color: s.Transparent, CurrentColor: theme.Found,
		Terms: func() []string { return []string{m.lit.Get().words} },
		Current: func() int {
			// What is counted here and what shows are the same words, or
			// another place would be marked.
			if l := m.lit.Get(); l.of > 0 && found.Count() == l.of {
				return l.at
			}
			return -1
		},
	}
	view.HighlightText(found)
}

// anchor names a block for the view to scroll to.
const anchor = "place-"

func anchored(_ *parser.Document, name string) int {
	n, ok := strings.CutPrefix(name, anchor)
	if !ok {
		return -1
	}
	i, err := strconv.Atoi(n)
	if err != nil {
		return -1 // a heading of the document's that begins so
	}
	return i
}

func (m *markdownPage) Reach(p kit.Pointed) {
	if m.ShowsSource() {
		m.source.Reach(p)
		return
	}
	at, ok := standing(m.text, p)
	block, l := m.places.lit(at, at+len(p.Raw))
	if block == 0 {
		return
	}
	m.lit.Set(lit{})
	m.view.ScrollToAnchor(anchor + strconv.Itoa(block))
	if ok {
		ui.Current().Post(func() { m.lit.Set(l) }) // anew, should it be the same
	}
}

// lit finds the words that are written from from to to, those of the first text of
// them, and the block that text is in: at least the nearest one after them.
func (m *mdPlaces) lit(from, to int) (block int, l lit) {
	if m.doc == nil {
		return 0, lit{}
	}
	texts := textsOf(m.doc)
	for i, t := range texts {
		a := slices.IndexFunc(t.from, func(at int) bool { return at >= from })
		if a < 0 {
			continue
		}
		z := a
		for z < len(t.to) && t.to[z] <= to {
			z++
		}
		if z == a {
			return t.block, lit{}
		}
		words := []rune(t.text)[a:z]
		l.words = string(words)
		for k, u := range texts {
			for _, n := range matches(u.text, words) {
				if k == i && n == a {
					l.at = l.of
				}
				l.of++
			}
		}
		return t.block, l
	}
	if len(texts) == 0 {
		return 0, lit{}
	}
	return texts[len(texts)-1].block, lit{}
}

// matches is where words stand in a text, the way a find finds them.
func matches(text string, words []rune) (out []int) {
	in := []rune(text)
	for i := 0; i+len(words) <= len(in); i++ {
		if slices.EqualFunc(in[i:i+len(words)], words, func(a, b rune) bool { return unicode.ToLower(a) == unicode.ToLower(b) }) {
			out = append(out, i)
			i += len(words) - 1
		}
	}
	return out
}

func (t *textPage) Reach(p kit.Pointed) {
	if t.st == nil {
		t.goal = &p
		return
	}
	at, ok := standing(t.text, p)
	from := editorAt(t.text, at)
	to := from
	if ok {
		to = editorAt(t.text, at+len(p.Raw))
	}
	t.st.GoTo(t.st.Buffer.Pos(from)) // in the middle, and then all of it chosen
	if ok {
		t.st.Select(from, to)
		t.pick.Seen()
	}
}

func (t *tablePage) Reach(p kit.Pointed) {
	at, ok := standing(t.text, p)
	first := slices.IndexFunc(t.ends, func(end int) bool { return end > at }) - 1 // the header is record 0
	if first < 0 || first >= len(t.rows) {
		return
	}
	t.query.Set("")
	t.grid.ScrollTo(first, s.Center)
	if !ok {
		return
	}
	last := first
	for last+1 < len(t.rows) && t.ends[last+1] < at+len(p.Raw) {
		last++
	}
	cols := t.touched(p, at, first, last)
	t.span.Set(ui.ColumnRange{Cursor: strconv.Itoa(cols[0]), Anchor: strconv.Itoa(cols[len(cols)-1])})
	var rows []int
	for r := first; r <= last; r++ {
		rows = append(rows, r)
	}
	t.chosen.Replace(rows...)
	t.pick.Seen()
}

// touched are the columns a place is of.
func (t *tablePage) touched(p kit.Pointed, at, first, last int) (out []int) {
	for c := range t.head {
		if len(p.Columns) > 0 {
			if slices.Contains(p.Columns, t.title(c)) {
				out = append(out, c)
			}
			continue
		}
		if from, to, ok := t.cells(first, c, c); first != last || !ok || from < at+len(p.Raw) && to > at {
			out = append(out, c)
		}
	}
	if len(out) == 0 { // its columns have other names now
		return []int{0, len(t.head) - 1}
	}
	return out
}
