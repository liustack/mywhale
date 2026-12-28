package gallery

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"errors"
	"image"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Page is what a kind of ours read of a file, which it draws itself on its
// sheet: no still, no view of the system's.
type Page interface {
	// View lays the file out, as large as the stage's frame, on the main
	// thread. h is what the stage does for it.
	View(h Here)
}

// Here is what the stage does for a page of ours.
type Here struct {
	Open, Reveal func()
	// Showing reports whether the page is the one that shows and lies at
	// rest, as what reads it follows: a web page runs only then.
	Showing func() bool
	// Back gives the keyboard back to the stage, as a field the page
	// opened closes.
	Back func()
	// Point puts a place in the file above the field to talk in, and CanPoint
	// reports whether there is anybody to tell. Nil without such a field.
	Point    func(kit.Pointed)
	CanPoint func() bool
}

// A Headed page has a head of its own: what it says beside the file's name, and
// the buttons there in place of the stage's.
type Headed interface {
	Page
	Says()
	Tools()
}

// A Sourced page shows its source too, as Command-/ asks.
type Sourced interface {
	Page
	HasSource() bool
	ShowsSource() bool
	ToggleSource()
}

// A Searched page finds within itself, as Command-F asks.
type Searched interface {
	Page
	Search()
}

// A Wrapped page wraps its long lines or not, as the menu asks.
type Wrapped interface {
	Page
	Wraps() bool
	ToggleWrap()
}

// errTooLarge is a file too large to read even the start of.
var errTooLarge = errors.New("gallery: the file is too large to read")

// readStart reads a file up to most bytes, and tells whether there is more.
func readStart(p string, most int) (b []byte, cut bool, err error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	b, err = io.ReadAll(io.LimitReader(f, int64(most)+1))
	if err != nil {
		return nil, false, err
	}
	if len(b) > most {
		b, cut = b[:most], true
		for len(b) > 0 && !utf8.Valid(b[len(b)-min(len(b), utf8.UTFMax):]) { // not in the middle of a character
			b = b[:len(b)-1]
		}
	}
	return b, cut, nil
}

// errNotText is a file that is not text.
var errNotText = errors.New("gallery: the file is not text")

// text is the start of a file as text, or errNotText.
func text(p string, most int) (string, bool, error) {
	b, cut, err := readStart(p, most)
	if err != nil {
		return "", false, err
	}
	if bytes.IndexByte(b, 0) >= 0 || !utf8.Valid(b) {
		return "", false, errNotText
	}
	return string(b), cut, nil
}

// cutNote says a file shows only its start.
func cutNote(cut bool, most int) {
	if !cut {
		return
	}
	ui.Text(locales.GalleryCut(kit.Bytes(int64(most)))).Style(theme.Note, s.TextColor(theme.Secondary), s.Padding(theme.SM, theme.SheetPad, 0))
}

// Markdown, as a chat shows it, on a sheet as wide as reading wants.
func readMarkdown(p string) (Page, error) {
	t, cut, err := text(p, theme.MarkdownMost)
	if err != nil {
		return nil, err
	}
	return &markdownPage{path: p, text: t, cut: cut, source: &textPage{path: p, text: t, cut: cut, most: theme.MarkdownMost}}, nil
}

type markdownPage struct {
	path, text string
	cut        bool
	showing    *ui.Signal[bool] // the source, not what it renders to
	source1    bool             // the source shows at first: it did as the file last showed
	source     *textPage
	places     mdPlaces
	pick       *kit.Choice
	view       *markdown.ViewElement
	lit        *ui.Signal[lit]
}

// reading is how wide a column of the text reads well, in the body's size:
// as many Han as reading takes, or letters.
func reading(t string) float32 {
	han, all := 0, 0
	for _, r := range t {
		switch {
		case unicode.Is(unicode.Han, r):
			han++
			all++
		case unicode.IsLetter(r):
			all++
		}
	}
	if all > 0 && han*3 > all {
		return theme.ReadCJK
	}
	return theme.ReadLatin
}

func (m *markdownPage) View(h Here) {
	if m.showing == nil {
		m.showing, m.lit = ui.NewSignal(m.source1), ui.NewSignal(lit{})
	}
	ui.DynamicOn(m.showing.Get, func(source bool) {
		if source {
			m.source.View(h)
			return
		}
		column := reading(m.text) * theme.SizeBody
		dir, scale := filepath.Dir(m.path), ui.Current().Scale().Peek()
		o := &markdown.Options{Theme: theme.Document(), LoadImage: func(url string) (ui.ImageSource, error) {
			return pictureAt(dir, url, int(column*scale))
		}}
		m.places = mdPlaces{marks: map[int]ui.Element{}}
		o.Block, o.AnchorBlock = m.places.mark, anchored
		m.pick = &kit.Choice{
			Chosen: func() bool { return !m.view.Selecting() && len(m.view.SelectedTexts()) > 0 },
			Point:  func() ([]kit.Pointed, bool) { return m.passage(m.view.SelectedTexts()) },
			Anew:   func() { m.lit.Set(lit{}) },
		}
		h.beside(m.pick, func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				cutNote(m.cut, theme.MarkdownMost)
				ui.Box().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
					m.view = markdown.View(m.text, o)
					m.reached(m.view.Style(s.Width(s.Fill), s.MaxWidth(column), s.Padding(theme.SheetPad)))
				})
			})
		})
	})
}

// passage is what is selected, as it is written in the file.
func (m *markdownPage) passage(parts []ui.SelectedText) ([]kit.Pointed, bool) {
	from, to, ok := m.places.find(parts)
	if !ok {
		return nil, false
	}
	lines := make([]string, len(parts))
	for i, p := range parts {
		lines[i] = string([]rune(p.Text)[p.Start:p.End])
	}
	return []kit.Pointed{{Path: m.path, Text: m.text, Raw: m.text[from:to], At: from, Shown: strings.Join(lines, "\n")}}, true
}

func (m *markdownPage) Chosen() bool {
	if m.ShowsSource() {
		return m.source.Chosen()
	}
	return m.pick != nil && m.pick.Ready()
}

func (m *markdownPage) Point() {
	if m.ShowsSource() {
		m.source.Point()
		return
	}
	m.pick.Do()
}

func (m *markdownPage) ShowsSource() bool { return m.showing != nil && m.showing.Get() }

func (m *markdownPage) HasSource() bool { return true }

func (m *markdownPage) Keep() any { return m.ShowsSource() }

func (m *markdownPage) Restore(v any) {
	if b, ok := v.(bool); ok {
		m.source1 = b
		if m.showing != nil {
			m.showing.Set(b)
		}
	}
}

func (m *markdownPage) ToggleSource() {
	if m.showing != nil {
		m.showing.Set(!m.showing.Peek())
	}
}

func (m *markdownPage) Search() {
	if m.showing != nil && m.showing.Peek() {
		m.source.Search()
	}
}

// pictureAt decodes a picture a document shows, beside it, as the gallery
// decodes its own: as wide as the column, the right way up. Pictures off
// the disk do not load.
func pictureAt(dir, url string, px int) (ui.ImageSource, error) {
	if strings.Contains(url, "://") || strings.HasPrefix(url, "data:") {
		return nil, os.ErrNotExist
	}
	p := strings.TrimPrefix(url, "file:")
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, filepath.FromSlash(p))
	}
	load()
	img, err := decoded1(p, max(px, 1))
	if err != nil {
		return nil, err
	}
	return ui.NewBitmap(img), nil
}

// ReadText reads text and code, which show read only, with the numbers of the lines.
func ReadText(p string) (Page, error) {
	t, cut, err := text(p, theme.TextMost)
	if err != nil {
		return nil, err
	}
	return &textPage{path: p, text: t, cut: cut, most: theme.TextMost}, nil
}

type textPage struct {
	path, text string
	cut        bool
	most       int
	wrap       *ui.Signal[bool]
	st         *editor.State
	pick       *kit.Choice
	goal       *kit.Pointed // to go to as it is first laid out
}

func (t *textPage) View(h Here) {
	if t.wrap == nil {
		t.wrap = ui.NewSignal(true)
	}
	t.pick = &kit.Choice{Chosen: func() bool { return t.st != nil && strings.TrimSpace(t.st.SelectedText()) != "" }, Point: t.passage}
	h.beside(t.pick, func() { t.sheet() })
	if p := t.goal; p != nil {
		t.goal = nil
		ui.Current().Post(func() { t.Reach(*p) })
	}
}

// passage is what is selected.
func (t *textPage) passage() ([]kit.Pointed, bool) {
	sel := t.st.Selection()
	from, to := sourceAt(t.text, sel.Start()), sourceAt(t.text, sel.End())
	return []kit.Pointed{{Path: t.path, Text: t.text, Raw: t.text[from:to], At: from, Where: linesOf(t.text, from, to)}}, true
}

func (t *textPage) Chosen() bool { return t.pick != nil && t.pick.Ready() }

func (t *textPage) Point() { t.pick.Do() }

func (t *textPage) sheet() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		cutNote(t.cut, t.most)
		ui.DynamicOn(t.wrap.Get, func(wrap bool) {
			buf := editor.NewBuffer(t.text)
			buf.SetLanguage(editor.LanguageFor(filepath.Base(t.path)))
			t.st = &editor.State{Buffer: buf, ReadOnly: true, SoftWrap: wrap, LineNumbers: editor.LineNumbersOn, NoActiveLine: true, NoScrollPastEnd: true,
				Font: editor.Font{Family: theme.CodeFont, Size: theme.SizeCode}, Theme: theme.Source(), Label: filepath.Base(t.path), RenderFindBar: findIn}
			st := t.st
			ui.OnCleanup(func() {
				if t.st == st { // it is away, and what is asked of it waits for the next
					t.st = nil
				}
			})
			editor.View(t.st).Style(s.Width(s.Fill), s.Grow(1), s.Padding(theme.SM, 0))
		})
	})
}

// findIn is the bar that finds in text and code: the same as in a PDF, what it
// finds told by the editor.
func findIn(bar ui.Element, f *editor.FindBar) {
	bar.Style(s.Width(theme.Pt(theme.FindWide)), s.MaxWidth(s.Percent(theme.SheetShare)))
	bar.Children(func() {
		findPanel(kit.Finding{
			Label: locales.GalleryFindInFile(), Query: f.Query(), Field: func(in *ui.TextInputElement) { f.QueryInput(in) },
			Place: func() (at, of int) {
				f.Status().Get() // it changes with what is found, which itself nothing follows
				n, now := f.Matches()
				return now + 1, n
			},
			Step: func(way int) {
				if way > 0 {
					f.Next()
				} else {
					f.Previous()
				}
			},
			Done: f.Close,
		}).Style(s.Width(s.Fill))
	})
}

func (t *textPage) Search() {
	if t.st == nil {
		return
	}
	if cmd, ok := editor.CommandNamed("find"); ok {
		t.st.Run(cmd)
	}
}

func (t *textPage) Wraps() bool { return t.wrap != nil && t.wrap.Get() }

func (t *textPage) ToggleWrap() {
	if t.wrap != nil {
		t.wrap.Set(!t.wrap.Peek())
	}
}

// A table of comma or tab separated values: the first row heads it and
// stays, the rows are numbered, numbers lie to the right.
func readTable(p string) (Page, error) {
	b, cut, err := readStart(p, theme.TextMost)
	if err != nil {
		return nil, err
	}
	r := csv.NewReader(bytes.NewReader(b))
	if strings.EqualFold(filepath.Ext(p), ".tsv") {
		r.Comma = '\t'
	}
	r.FieldsPerRecord, r.LazyQuotes = -1, true
	var rows [][]string
	var ends []int
	for len(rows) <= theme.TableMost {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			if cut || len(rows) > 0 { // the last line cut short
				break
			}
			return nil, err
		}
		rows, ends = append(rows, rec), append(ends, int(r.InputOffset()))
	}
	if len(rows) == 0 {
		return nil, errNotText
	}
	if len(rows) > theme.TableMost {
		rows, cut = rows[:theme.TableMost+1], true
	}
	// A last row short of the first's columns, with no line's end after
	// it, in a file that just changed, is one another program is writing.
	if last := rows[len(rows)-1]; !cut && len(rows) > 1 && len(last) < len(rows[0]) && !bytes.HasSuffix(b, []byte("\n")) {
		if info, err := os.Stat(p); err == nil && time.Since(info.ModTime()) < theme.WriteFresh {
			return nil, errWriting
		}
	}
	return &tablePage{path: p, text: string(b), comma: r.Comma, ends: ends, head: rows[0], rows: rows[1:], cut: cut}, nil
}

type tablePage struct {
	path, text string
	comma      rune
	ends       []int // where each record ends in the text, the header's first
	head       []string
	rows       [][]string
	cut        bool
	query      *ui.Signal[string]
	find       *ui.Signal[bool]
	// chosen are the rows of the block of cells the user chose, and columns
	// gives its columns.
	chosen  *ui.Set[int]
	columns func() []string
	grid    *ui.ListElement[int, int]
	span    *ui.Signal[ui.ColumnRange]
	pick    *kit.Choice
}

// numeric reports whether the cells of a column that are filled are all
// numbers, of the first rows.
func numeric(rows [][]string, col int) bool {
	some := false
	for _, r := range rows[:min(len(rows), sampled)] {
		if col >= len(r) || strings.TrimSpace(r[col]) == "" {
			continue
		}
		if _, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(r[col]), ",", ""), 64); err != nil {
			return false
		}
		some = true
	}
	return some
}

// sampled is how many rows a column's width and kind are told by.
const sampled = 200

// columnWidth is how wide a column is for its title and its cells, of the first
// rows.
func columnWidth(title string, rows [][]string, col int) float32 {
	n := utf8.RuneCountInString(title)
	for _, r := range rows[:min(len(rows), sampled)] {
		if col < len(r) {
			n = max(n, utf8.RuneCountInString(r[col]))
		}
	}
	return min(max(float32(n)*theme.CharWidth+3*theme.MD, theme.CellLeast), theme.CellMost)
}

func (t *tablePage) View(h Here) {
	if t.query == nil {
		t.query, t.find, t.chosen, t.span = ui.NewSignal(""), ui.NewSignal(false), ui.NewSet[int](), ui.NewSignal(ui.ColumnRange{})
	}
	t.pick = &kit.Choice{Chosen: func() bool { return t.chosen.Len() > 0 }, Point: t.passages}
	h.beside(t.pick, func() { t.sheet(h) })
}

func (t *tablePage) Chosen() bool { return t.pick != nil && t.pick.Ready() }

func (t *tablePage) Point() { t.pick.Do() }

func (t *tablePage) sheet(h Here) {
	cols := []ui.TableColumn{{ID: "#", Width: theme.RowNumbers, Align: s.End, RowHeader: true, Frozen: true, Fixed: true}}
	for i, h := range t.head {
		c := ui.TableColumn{Title: h, ID: strconv.Itoa(i), Width: columnWidth(h, t.rows, i)}
		if numeric(t.rows, i) {
			c.Align = s.End
		}
		cols = append(cols, c)
	}
	shown := func() []int {
		q := strings.ToLower(t.query.Get())
		var out []int
		for i, r := range t.rows {
			if q == "" || slices.ContainsFunc(r, func(c string) bool { return strings.Contains(strings.ToLower(c), q) }) {
				out = append(out, i)
			}
		}
		return out
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		cutNote(t.cut, theme.TableMost)
		ui.Show(t.find.Get, func() {
			ui.Box().Style(s.Padding(theme.SM, theme.MD)).Children(func() {
				kit.SearchField(t.query, locales.GalleryFilterRows()).AutoFocus().OnKey(func(k ui.KeyEvent) bool {
					if k.Key == ui.KeyEscape && k.Mods == 0 {
						t.query.Set("")
						t.find.Set(false)
						h.Back()
						return true
					}
					return false
				})
			})
		})
		var grid *ui.TableElement[int, int]
		grid = ui.Table(shown, func(i int) int { return i }, cols, func(i, col int) {
			if col == 0 {
				ui.Text(strconv.Itoa(i+1)).Style(theme.Note, theme.Figures, s.TextColor(theme.Secondary))
				return
			}
			if r := t.rows[i]; col-1 < len(r) {
				ui.Text(r[col-1]).Style(theme.Body, s.SingleLine(true), s.Dynamic(func() s.Attr {
					if grid.CellSelected(i, col) && grid.Rows.Focused() { // on the accent color
						return s.TextColor(theme.OnAccent)
					}
					return s.Attr{}
				})).TooltipTruncated()
			}
		}).SelectMany(t.chosen)
		grid.CellSelect(t.span).Style(s.Width(s.Fill), s.Grow(1))
		t.columns, t.grid = grid.SelectedColumns, grid.Rows
	})
}

func (t *tablePage) Search() {
	if t.find != nil {
		t.find.Set(true)
	}
}

// An archive's list of what is in it, as folders, without opening it up.
func readArchive(p string) (Page, error) {
	z, err := zip.OpenReader(p)
	if err != nil {
		return nil, err
	}
	defer z.Close()
	a := &archivePage{}
	folders := map[string]bool{}
	for _, f := range z.File {
		if len(a.rows) >= theme.ArchiveMost {
			a.cut = true
			break
		}
		name := strings.TrimSuffix(f.Name, "/")
		// The folders a file is in, even those the archive does not list.
		for d := path.Dir(name); d != "." && d != "/" && !folders[d]; d = path.Dir(d) {
			folders[d] = true
			a.rows = append(a.rows, entry{path: d, folder: true})
		}
		if f.FileInfo().IsDir() {
			if !folders[name] {
				folders[name] = true
				a.rows = append(a.rows, entry{path: name, folder: true, at: f.Modified})
			}
			continue
		}
		a.rows = append(a.rows, entry{path: name, size: int64(f.UncompressedSize64), at: f.Modified})
	}
	slices.SortFunc(a.rows, func(x, y entry) int { return strings.Compare(x.path, y.path) })
	return a, nil
}

type entry struct {
	path   string
	folder bool
	size   int64
	at     time.Time
}

type archivePage struct {
	rows  []entry
	cut   bool
	query *ui.Signal[string]
	find  *ui.Signal[bool]
}

func (a *archivePage) View(h Here) {
	if a.query == nil {
		a.query, a.find = ui.NewSignal(""), ui.NewSignal(false)
	}
	cols := []ui.TableColumn{{Title: locales.GalleryName()}, {Title: locales.GallerySize(), Width: theme.CellLeast * 2, Align: s.End}, {Title: locales.GalleryModified(), Width: theme.CellMost / 2}}
	shown := func() []int {
		q := strings.ToLower(a.query.Get())
		var out []int
		for i, e := range a.rows {
			if q == "" || strings.Contains(strings.ToLower(e.path), q) {
				out = append(out, i)
			}
		}
		return out
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		cutNote(a.cut, theme.ArchiveMost)
		ui.Show(a.find.Get, func() {
			ui.Box().Style(s.Padding(theme.SM, theme.MD)).Children(func() {
				kit.SearchField(a.query, locales.GalleryFilterFiles()).AutoFocus().OnKey(func(k ui.KeyEvent) bool {
					if k.Key == ui.KeyEscape && k.Mods == 0 {
						a.query.Set("")
						a.find.Set(false)
						h.Back()
						return true
					}
					return false
				})
			})
		})
		ui.Table(shown, func(i int) int { return i }, cols, func(i, col int) {
			e := a.rows[i]
			switch col {
			case 0:
				depth := float32(strings.Count(e.path, "/"))
				icon := kit.FileIcon(e.path)
				if e.folder {
					icon = kit.SymFolder
				}
				ui.Row().Style(s.Gap(theme.XS), s.Align(s.Center), s.Padding(0, 0, 0, depth*theme.LG)).Children(func() {
					kit.Icon(icon, theme.IconRow, theme.Secondary)
					ui.Text(path.Base(e.path)).Style(theme.Body, s.SingleLine(true)).TooltipTruncated()
				})
			case 1:
				if !e.folder {
					ui.Text(kit.Bytes(e.size)).Style(theme.Note, theme.Figures, s.TextColor(theme.Secondary))
				}
			case 2:
				if !e.at.IsZero() {
					ui.Text(kit.DayTime(e.at, ui.Current().Now())).Style(theme.Note, s.TextColor(theme.Secondary))
				}
			}
		}).Style(s.Width(s.Fill), s.Grow(1))
	})
}

func (a *archivePage) Search() {
	if a.find != nil {
		a.find.Set(true)
	}
}

// A file of a kind the gallery does not show: what the system knows of it,
// and the ways out.
func readUnknown(p string) (Page, error) {
	info, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	u := &unknownPage{name: filepath.Base(p), size: info.Size(), at: info.ModTime(), folder: info.IsDir()}
	u.kind, u.icon = described(p, iconPixels)
	return u, nil
}

// iconPixels is how many pixels the icon of a file the gallery does not
// show has on its side.
const iconPixels = 256

type unknownPage struct {
	name, kind string
	size       int64
	at         time.Time
	folder     bool
	icon       image.Image
}

func (u *unknownPage) View(h Here) {
	ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Column().Style(s.Align(s.Center), s.Gap(theme.SM), s.Padding(theme.SheetPad)).Children(func() {
			if u.icon != nil {
				ui.Image(ui.NewBitmap(u.icon)).Fit(ui.Contain).AccessHidden(true).Style(s.Width(theme.FileIcon), s.Height(theme.FileIcon))
			}
			ui.Text(u.name).Style(theme.Body, s.FontWeight(s.Semibold), s.MaxLines(2), s.TextAlign(s.Center))
			about := u.kind
			if !u.folder {
				about = locales.GalleryAbout(kit.Bytes(u.size), kit.DayTime(u.at, ui.Current().Now()))
				if u.kind != "" {
					about = locales.GalleryKindAbout(u.kind, about)
				}
			}
			ui.Text(about).Style(theme.Note, s.TextColor(theme.Secondary), s.TextAlign(s.Center))
			ui.Row().Style(s.Gap(theme.SM), s.Padding(theme.SM, 0, 0)).Children(func() {
				kit.Button(locales.FilesOpen(), kit.Plain, h.Open)
				kit.Button(locales.FilesReveal(), kit.Plain, h.Reveal)
			})
		})
	})
}
