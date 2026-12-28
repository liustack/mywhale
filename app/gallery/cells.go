package gallery

import (
	"encoding/csv"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
)

// passages are the cells that are chosen, as they are written in the file: of one
// row, from the first to the last, of several the rows whole, with the columns
// that are meant. Rows apart are places apart.
func (t *tablePage) passages() ([]kit.Pointed, bool) {
	rows := t.chosen.PeekKeys()
	slices.Sort(rows)
	var cols []int
	for _, id := range ui.Untrack(t.columns) {
		c, err := strconv.Atoi(id)
		if err != nil {
			panic(err) // the ids are ours
		}
		cols = append(cols, c)
	}
	if len(rows) == 0 || len(cols) == 0 {
		return nil, false
	}
	var out []kit.Pointed
	for len(rows) > 0 {
		n := 1
		for n < len(rows) && rows[n] == rows[0]+n {
			n++
		}
		out = append(out, t.block(rows[:n], cols))
		rows = rows[n:]
	}
	return out, true
}

// block is a run of rows that follow each other in the file.
func (t *tablePage) block(rows, cols []int) kit.Pointed {
	first, last := rows[0], rows[len(rows)-1]
	p := kit.Pointed{Path: t.path, Text: t.text, Where: locales.PointRow(first + 1)}
	if first != last {
		p.Where = locales.PointRows(first+1, last+1)
	}
	var names, shown []string
	for _, c := range cols {
		names = append(names, t.title(c))
	}
	for _, r := range rows {
		var cells []string
		for _, c := range cols {
			if c < len(t.rows[r]) {
				cells = append(cells, t.rows[r][c])
			}
		}
		shown = append(shown, strings.Join(cells, "  "))
	}
	all := len(cols) == len(t.head)
	if !all {
		p.Where = kit.Say(p.Where, kit.List(names...))
	}
	if first == last && !all {
		if from, to, ok := t.cells(first, cols[0], cols[len(cols)-1]); ok && strings.TrimSpace(t.text[from:to]) != "" {
			p.At, p.Raw, p.Shown = from, t.text[from:to], shown[0]
			return p
		}
	}
	from, _ := t.record(first + 1)
	_, to := t.record(last + 1)
	p.At, p.Raw, p.Shown = from, t.text[from:to], strings.Join(shown, "\n")
	if !all {
		p.Columns = names
	}
	return p
}

// title is what heads a column, its number where nothing does.
func (t *tablePage) title(col int) string {
	if h := strings.TrimSpace(t.head[col]); h != "" {
		return h
	}
	return "#" + strconv.Itoa(col+1)
}

// record is where a record stands in the file, without the end of its line. The
// first is the header.
func (t *tablePage) record(i int) (from, to int) {
	if i > 0 {
		from = t.ends[i-1]
	}
	to = t.ends[i]
	line := t.text[from:to]
	from += len(line) - len(strings.TrimLeft(line, "\r\n")) // empty lines before it
	return from, max(from, to-len(line)+len(strings.TrimRight(line, "\r\n")))
}

// cells is where the cells of a row from first to last stand, false when it has
// not as many.
func (t *tablePage) cells(row, first, last int) (from, to int, ok bool) {
	at, end := t.record(row + 1)
	line := t.text[at:end]
	r := csv.NewReader(strings.NewReader(line))
	r.Comma, r.LazyQuotes = t.comma, true
	rec, err := r.Read()
	if err != nil || last >= len(rec) {
		return 0, 0, false
	}
	start := func(i int) int { // in the line, where its text or its quotation mark is
		l, c := r.FieldPos(i)
		off := c - 1
		for rest := line; l > 1; l-- {
			n := strings.IndexByte(rest, '\n') + 1
			off, rest = off+n, rest[n:]
		}
		if off > 0 && line[off-1] == '"' {
			off--
		}
		return off
	}
	to = end
	if last+1 < len(rec) {
		to = at + start(last+1) - len(string(t.comma))
	}
	return at + start(first), to, true
}
