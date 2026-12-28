package gallery

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/liustack/mywhale/theme"
)

// A Markdown file shows as what it renders to, and a selection in it is of that.
// Here is found where in the file the selected words are written.

// mdText is one of the texts of a document.
type mdText struct {
	block int
	text  string // as it shows
	// from and to are where in the source each character of it is written. An
	// entity or an escape is several bytes there, and goes whole.
	from, to []int
}

// textsOf reads the texts of a document as the view shows them.
func textsOf(d *parser.Document) []mdText {
	var out []mdText
	for i := 1; i < d.Len(); i++ {
		t := mdText{block: i}
		var b strings.Builder
		switch d.Block(i).Kind {
		case parser.Paragraph, parser.Heading, parser.TableCell:
			in := d.Inlines(i)
			t.inlines(&b, d.Source(), in, 0, len(in))
		case parser.CodeBlock:
			for k := range d.LineCount(i) {
				line, at := d.Line(i, k)
				if k > 0 {
					t.add(&b, "\n", at-1, at)
				}
				t.exactly(&b, d.Source(), line, at, at+len(line))
			}
		default:
			continue
		}
		if t.text = b.String(); t.text != "" {
			out = append(out, t)
		}
	}
	return out
}

// add takes text that is written as all of the source from from to to.
func (t *mdText) add(b *strings.Builder, text string, from, to int) {
	b.WriteString(text)
	for range text {
		t.from, t.to = append(t.from, from), append(t.to, to)
	}
}

// exactly takes text that stands in the source as it shows, if it does.
func (t *mdText) exactly(b *strings.Builder, src, text string, from, to int) {
	if to > len(src) || src[from:to] != text {
		t.add(b, text, from, min(to, len(src)))
		return
	}
	b.WriteString(text)
	for i, r := range text {
		t.from, t.to = append(t.from, from+i), append(t.to, from+i+utf8.RuneLen(r))
	}
}

func (t *mdText) inlines(b *strings.Builder, src string, in []parser.Inline, from, to int) {
	for k := from; k < to; k = in[k].Next {
		switch n := in[k]; n.Kind {
		case parser.SoftBreak:
			t.add(b, " ", n.Start, n.End)
		case parser.LineBreak:
			t.add(b, "\n", n.Start, n.End)
		case parser.Emphasis, parser.Strong, parser.Strikethrough, parser.Link:
			t.inlines(b, src, in, k+1, n.Next)
		case parser.Code, parser.Math:
			at := strings.Index(src[n.Start:n.End], n.Text)
			if at < 0 {
				t.add(b, n.Text, n.Start, n.End)
				continue
			}
			t.exactly(b, src, n.Text, n.Start+at, n.Start+at+len(n.Text))
		default:
			// What shows otherwise than it is written, a picture's description
			// or a footnote's number, makes the text differ from the one that
			// is selected, which is then found by its words alone.
			t.exactly(b, src, n.Text, n.Start, n.End)
		}
	}
}

// mdPlaces is a document as it lies on its sheet: a mark over each of its
// blocks, by which one of two paragraphs that read the same is told.
type mdPlaces struct {
	doc   *parser.Document
	marks map[int]ui.Element
}

// mark is asked of each block as it shows. It leaves the block to the view.
func (m *mdPlaces) mark(d *parser.Document, i int) bool {
	m.doc = d
	el := ui.Box().AccessHidden(true).PassThrough(true).Style(style.Position(style.Absolute), style.Insets(0))
	m.marks[i] = el
	ui.OnCleanup(func() {
		if m.marks[i] == el {
			delete(m.marks, i)
		}
	})
	return false
}

// find gives where in the source a selection is written, and false when nobody
// can tell.
func (m *mdPlaces) find(parts []ui.SelectedText) (from, to int, ok bool) {
	parts = slices.DeleteFunc(slices.Clone(parts), func(p ui.SelectedText) bool { return p.Start >= p.End })
	if m.doc == nil || len(parts) == 0 {
		return 0, 0, false
	}
	texts := textsOf(m.doc)
	// The dot of a list's item is selected with it, and written otherwise.
	shown := slices.DeleteFunc(slices.Clone(parts), func(p ui.SelectedText) bool {
		return !slices.ContainsFunc(texts, func(t mdText) bool { _, ok := t.holds(m.doc, p.Text); return ok })
	})
	if len(shown) == 0 {
		return m.byWords(parts)
	}
	parts = shown
	first, last := parts[0], parts[len(parts)-1]
	i, a := m.textOf(texts, parts, 0)
	j, z := m.textOf(texts, parts, len(parts)-1)
	if i < 0 || j < i {
		return m.byWords(parts)
	}
	from, to = texts[i].from[a+first.Start], texts[j].to[z+last.End-1]
	return from, to, from < to
}

// byWords finds a selection within one text by its words, where they are
// written as they show, once in the file.
func (m *mdPlaces) byWords(parts []ui.SelectedText) (from, to int, ok bool) {
	if len(parts) != 1 {
		return 0, 0, false
	}
	words, src := string([]rune(parts[0].Text)[parts[0].Start:parts[0].End]), m.doc.Source()
	from = strings.Index(src, words)
	if from < 0 || strings.Contains(src[from+1:], words) {
		return 0, 0, false
	}
	return from, from + len(words), true
}

// textOf tells which of the texts a selected one is, and how many characters
// into it that one begins: a long piece of code shows in several. -1 is not known.
func (m *mdPlaces) textOf(texts []mdText, parts []ui.SelectedText, k int) (i, into int) {
	type place struct{ i, into int }
	var all []place
	for i, t := range texts {
		if n, ok := t.holds(m.doc, parts[k].Text); ok {
			all = append(all, place{i, n})
		}
	}
	if len(all) > 1 { // by what is selected before and after it
		var near []place
		for _, p := range all {
			same := func(q int) bool {
				at := p.i + q - k
				return at >= 0 && at < len(texts) && texts[at].text == parts[q].Text
			}
			fits := true
			for q := range parts {
				fits = fits && (q == k || same(q))
			}
			if fits {
				near = append(near, p)
			}
		}
		if len(near) > 0 {
			all = near
		}
	}
	if len(all) > 1 { // by where it lies
		at := m.blockAt(parts[k].Element)
		all = slices.DeleteFunc(all, func(p place) bool { return !m.within(texts[p.i].block, at) })
		if len(all) > 1 && at > 0 && m.doc.Block(at).Kind == parser.Table {
			cell := m.cellAt(at, parts[k])
			all = slices.DeleteFunc(all, func(p place) bool { return texts[p.i].block != cell })
		}
	}
	if len(all) != 1 {
		return -1, 0
	}
	return all[0].i, all[0].into
}

// holds reports whether a text shows as text, or, of code, as some of its lines.
func (t *mdText) holds(d *parser.Document, text string) (into int, ok bool) {
	if t.text == text || t.text+"\n" == text {
		return 0, true
	}
	if d.Block(t.block).Kind != parser.CodeBlock || text == "" {
		return 0, false
	}
	text = strings.TrimSuffix(text, "\n")
	whole := "\n" + t.text + "\n"
	at := strings.Index(whole, "\n"+text+"\n")
	if at < 0 || strings.Contains(whole[at+1:], "\n"+text+"\n") {
		return 0, false
	}
	return utf8.RuneCountInString(t.text[:at]), true
}

// within reports whether a block is another or in it.
func (m *mdPlaces) within(block, in int) bool {
	return in > 0 && block >= in && block < m.doc.Block(in).Next
}

// blockAt is the innermost block an element lies in, 0 when that cannot be told.
func (m *mdPlaces) blockAt(el ui.Element) int {
	r := el.Bounds()
	x, y := r.X+r.W/2, r.Y+r.H/2
	best := 0
	for i, mark := range m.marks {
		if b := mark.Bounds(); x >= b.X && x <= b.X+b.W && y >= b.Y && y <= b.Y+b.H && (best == 0 || m.within(i, best)) {
			best = i
		}
	}
	return best
}

// The view makes no block of a cell, so a table is laid out here the way the
// view does, and what comes of it is only taken when it fits what shows.

// off is how far apart what is reckoned and what shows may be.
const off = 1.5

// cellLook is the text of a table's cells, tableMost how wide one grows before
// its text wraps, and cellPad the room around it, as theme.Document has them.
func cellLook(header bool) style.Attr {
	size := theme.SizeBody
	if header {
		size = theme.SizeNote
	}
	return style.Of(style.FontSize(size*theme.Ratio()), style.LineHeight(theme.LeadPassage))
}

func tableMost() float32 { return 24 * theme.SizeBody * theme.Ratio() } // the view's own, the theme names none

func cellPad() (x, y float32) { return theme.MD * theme.Ratio(), theme.SM * theme.Ratio() }

// rows are the rows of a table by their blocks, the header first.
func (m *mdPlaces) rows(table int) (out []int) { return slices.Collect(m.doc.Children(table)) }

// cells are those of a row, by their blocks.
func (m *mdPlaces) cells(row int) []int { return slices.Collect(m.doc.Children(row)) }

// shape lays the text of a cell out.
func (m *mdPlaces) shape(cell int, header bool, width float32) *ui.TextLayout {
	return ui.ShapeText(m.reads(cell), cellLook(header), width)
}

// rowsAt gives where each row of a table begins under its top. It reckons them
// from the bottom, as only the header has letters of another size.
func (m *mdPlaces) rowsAt(table int) (tops []float32, ok bool) {
	rows := m.rows(table)
	_, pad := cellPad()
	tall := func(row int, header bool) float32 {
		h := float32(0)
		for _, cell := range m.cells(row) {
			h = max(h, m.shape(cell, header, tableMost()).Height)
		}
		return h + 2*pad
	}
	tops = make([]float32, len(rows))
	y := m.marks[table].Bounds().H
	for r := len(rows) - 1; r > 0; r-- {
		y -= tall(rows[r], false)
		tops[r] = y
	}
	tops[0] = y - tall(rows[0], true)
	return tops, tops[0] >= -2*off && tops[0] <= theme.XL*theme.Ratio() // the room above a block is its own
}

// cellAt is the cell of a table a selected text is, 0 when what is reckoned does
// not fit what shows.
func (m *mdPlaces) cellAt(table int, p ui.SelectedText) int {
	tops, ok := m.rowsAt(table)
	if !ok {
		return 0
	}
	padX, pad := cellPad()
	at, of := p.Element.Bounds(), m.marks[table].Bounds()
	row := slices.IndexFunc(tops, func(y float32) bool { d := of.Y + y + pad - at.Y; return d < off && d > -off })
	if row < 0 {
		return 0
	}
	rows := m.rows(table)
	var same []int // the columns of the row that read so
	for k, cell := range m.cells(rows[row]) {
		if m.reads(cell) == p.Text {
			same = append(same, k)
		}
	}
	if len(same) == 1 {
		return m.cells(rows[row])[same[0]]
	}
	wide := make([]float32, len(m.cells(rows[0])))
	for r, row := range rows {
		for k, cell := range m.cells(row) {
			room := 2 * padX
			if k == 0 {
				room = padX
			}
			wide[k] = max(wide[k], min(m.shape(cell, r == 0, 0).Width, tableMost())+room+1)
		}
	}
	x, found := of.X, 0
	for k, w := range wide {
		left, room := x+padX, w-2*padX
		if k == 0 {
			left, room = x, w-padX
		}
		if d, e := left-at.X, room-at.W; slices.Contains(same, k) && d < off && d > -off && e < off && e > -off {
			found = m.cells(rows[row])[k]
		}
		x += w
	}
	if x > of.X+of.W+off { // it scrolls sideways, and what shows is not where it was reckoned
		return 0
	}
	return found
}

func (m *mdPlaces) reads(cell int) string {
	var b strings.Builder
	var t mdText
	in := m.doc.Inlines(cell)
	t.inlines(&b, m.doc.Source(), in, 0, len(in))
	return b.String()
}
