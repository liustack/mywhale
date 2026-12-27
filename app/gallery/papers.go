package gallery

import (
	"errors"
	"image"
	"math"
	"unsafe"

	"github.com/ebitengine/purego/objc"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// A PDF lies on the stage as PDFKit lays it, one page under another, as wide
// as the frame and no more than theme.PDFMost of its own size. One page lies
// on the stage's white paper, edged and lifted; pages, on the stage itself,
// theme.PageGap apart. Its still is PDFKit's own picture of the first page,
// where the view draws it.

// Paged is a view of pages: which of how many shows.
type Paged interface {
	Paging() (at, of int)
}

// Finder is a view that finds text in its file: Find shows the next of what
// it found, way 1, the one before, -1, or the first, 0, and says which of how
// many that is; EndFind lets go of what it found.
type Finder interface {
	Find(text string, way int) (at, of int)
	EndFind()
}

// Zoomer is a view that zooms what it shows itself: a step in, 1, out, -1,
// or back to fit, 0; ActualSize shows it at its own size, or as it was.
type Zoomer interface {
	ZoomBy(way int)
	ActualSize()
}

// Sideways is a view that scrolls sideways itself, as it is zoomed in:
// Slides reports whether fingers going dx (right, past 0) move it, before it
// is at that edge.
type Sideways interface {
	Slides(dx float64) bool
}

// edges are an NSEdgeInsets.
type edges struct{ T, L, B, R float64 }

// The NSRect of a PDF page's crop box: what PDFKit shows of it.
const cropBox = 1 // kPDFDisplayBoxCropBox

// measurePDF reads the pages of a PDF, without drawing them: how large the
// first is, upright, and how tall all are, one under another.
func measurePDF(path string) (m Measure, err error) {
	load()
	pool(func() {
		doc := class("PDFDocument").Send(sel("alloc")).Send(sel("initWithURL:"), fileURL(path))
		if doc == 0 {
			err = errNoPDF
			return
		}
		defer doc.Send(sel("release"))
		n := objc.Send[int](doc, sel("pageCount"))
		if n == 0 {
			err = errNoPDF
			return
		}
		for i := range n {
			w, h := turned(doc.Send(sel("pageAtIndex:"), i))
			if i == 0 {
				m.W, m.H = w, h
			}
			m.Tall += h // PDFKit scales every page alike, by how the first fits
		}
		m.Pages = n
	})
	if err == nil && (m.W <= 0 || m.H <= 0) {
		err = errNoPDF
	}
	return m, err
}

// turned is how large a page shows, turned as it says.
func turned(page id) (w, h float32) {
	r := objc.Send[rect](page, sel("boundsForBox:"), cropBox)
	w, h = float32(r.W), float32(r.H)
	if objc.Send[int](page, sel("rotation"))%180 != 0 {
		w, h = h, w
	}
	return w, h
}

// column is where a PDF lies in the frame, in the middle, no larger than
// theme.PDFMost of its own size: one page whole, pages as wide as the frame
// and as tall as they are, the frame's height at most.
func column(m Measure, f ui.Rect) ui.Rect {
	k := min(f.W/m.W, theme.PDFMost)
	if m.Pages <= 1 {
		k = min(k, f.H/m.H)
	}
	w, h := m.W*k, m.H*k
	if m.Pages > 1 {
		h = min((m.Tall+float32(m.Pages)*theme.PageGap)*k, f.H)
	}
	return ui.Rect{X: f.X + (f.W-w)/2, Y: f.Y + (f.H-h)/2, W: w, H: h}
}

// firstPage is PDFKit's picture of a PDF's first page, px pixels on its
// longer side, drawn as the view draws it.
func firstPage(path string, px int) (img image.Image, err error) {
	load()
	pool(func() {
		doc := class("PDFDocument").Send(sel("alloc")).Send(sel("initWithURL:"), fileURL(path))
		if doc == 0 || objc.Send[int](doc, sel("pageCount")) == 0 {
			err = errNoPDF
			return
		}
		defer doc.Send(sel("release"))
		page := doc.Send(sel("pageAtIndex:"), 0)
		w, h := turned(page)
		k := float64(px) / float64(max(w, h))
		r := rect{size: size{math.Round(float64(w) * k), math.Round(float64(h) * k)}}
		pic := page.Send(sel("thumbnailOfSize:forBox:"), r.size, cropBox)
		if pic == 0 {
			err = errUnread
			return
		}
		if cg := uintptr(pic.Send(sel("CGImageForProposedRect:context:hints:"), unsafe.Pointer(&r), uintptr(0), uintptr(0))); cg != 0 {
			img = pixels(cg)
		}
		if img == nil {
			err = errUnread
		}
	})
	return img, err
}

// errNoPDF is a PDF PDFKit cannot read.
var errNoPDF = errors.New("gallery: PDFKit cannot read the file")

// paperView is PDFKit's view of a PDF: its pages one under the other, as
// wide as the view.
type paperView struct {
	view  id
	found id // what the last Find found, an NSArray of PDFSelections
	at    int
	was   float64 // the scale before ActualSize
}

func newPDF(ground s.Color) Live {
	v := framed("PDFView", rect{size: size{400, 300}})
	v.Send(sel("setDisplayMode:"), 1) // kPDFDisplaySinglePageContinuous
	v.Send(sel("setAutoScales:"), true)
	v.Send(sel("setBackgroundColor:"), nscolor(ground))
	light(v)
	return &paperView{view: v}
}

func (p *paperView) NativeView() uintptr { return uintptr(p.view) }

func (p *paperView) Show(path string) error {
	doc := class("PDFDocument").Send(sel("alloc")).Send(sel("initWithURL:"), fileURL(path))
	if doc == 0 {
		return errNoPDF
	}
	// One page fills the view, as its paper does; pages have the gap
	// below each, as column laid them.
	pages := objc.Send[int](doc, sel("pageCount")) > 1
	p.view.Send(sel("setDisplaysPageBreaks:"), pages)
	// The stage lifts one page on its sheet. Pages each have the light
	// shadow of paper from PDFKit, on the ground between them.
	p.view.Send(sel("enablePageShadows:"), pages)
	if pages {
		p.view.Send(sel("setPageBreakMargins:"), edges{B: float64(theme.PageGap)})
	}
	p.view.Send(sel("setAutoScales:"), true)
	p.view.Send(sel("setDocument:"), doc)
	doc.Send(sel("release"))
	// Fitting its width, PDFView grows the page around the middle, and
	// opens it with the top cut off.
	p.view.Send(sel("documentView")).Send(sel("scrollPoint:"), point{})
	return nil
}

func (p *paperView) Clear() {
	p.EndFind()
	p.view.Send(sel("setDocument:"), id(0))
}

func (p *paperView) Close() {
	parted(p)
	p.Clear()
	p.view.Send(sel("release"))
	p.view = 0
}

func (p *paperView) Paging() (at, of int) {
	doc := p.view.Send(sel("document"))
	if doc == 0 {
		return 0, 0
	}
	page := p.view.Send(sel("currentPage"))
	if page == 0 {
		return 0, 0
	}
	return objc.Send[int](doc, sel("indexForPage:"), page) + 1, objc.Send[int](doc, sel("pageCount"))
}

func (p *paperView) Find(text string, way int) (at, of int) {
	doc := p.view.Send(sel("document"))
	if doc == 0 {
		return 0, 0
	}
	if way == 0 {
		p.EndFind()
		if text == "" {
			return 0, 0
		}
		const caseless = 1 // NSCaseInsensitiveSearch
		p.found = doc.Send(sel("findString:withOptions:"), str(text), caseless).Send(sel("retain"))
		p.view.Send(sel("setHighlightedSelections:"), p.found)
	}
	if p.found == 0 {
		return 0, 0
	}
	n := objc.Send[int](p.found, sel("count"))
	if n == 0 {
		return 0, 0
	}
	p.at = ((p.at+way)%n + n) % n
	if way == 0 {
		p.at = 0
	}
	sel1 := p.found.Send(sel("objectAtIndex:"), p.at)
	p.view.Send(sel("setCurrentSelection:animate:"), sel1, true)
	p.view.Send(sel("goToSelection:"), sel1)
	return p.at + 1, n
}

func (p *paperView) EndFind() {
	if p.found == 0 {
		return
	}
	p.view.Send(sel("setHighlightedSelections:"), id(0))
	p.view.Send(sel("setCurrentSelection:"), id(0))
	p.found.Send(sel("release"))
	p.found, p.at = 0, 0
}

func (p *paperView) ZoomBy(way int) {
	if way == 0 {
		p.view.Send(sel("setAutoScales:"), true)
		return
	}
	fit := objc.Send[float64](p.view, sel("scaleFactorForSizeToFit"))
	k := objc.Send[float64](p.view, sel("scaleFactor")) * math.Pow(float64(theme.ZoomStep), float64(way))
	k = min(max(k, fit), fit*float64(theme.ZoomMost))
	p.view.Send(sel("setAutoScales:"), false)
	p.view.Send(sel("setScaleFactor:"), k)
}

func (p *paperView) ActualSize() {
	k := objc.Send[float64](p.view, sel("scaleFactor"))
	if math.Abs(k-1) < zoomNone && p.was > 0 {
		p.view.Send(sel("setScaleFactor:"), p.was)
		return
	}
	p.was = k
	p.view.Send(sel("setAutoScales:"), false)
	p.view.Send(sel("setScaleFactor:"), 1.0)
}

func (p *paperView) Slides(dx float64) bool {
	scroll := p.view.Send(sel("documentView")).Send(sel("enclosingScrollView"))
	if scroll == 0 || dx == 0 {
		return false
	}
	shown := objc.Send[rect](scroll.Send(sel("contentView")), sel("bounds"))
	all := objc.Send[rect](scroll.Send(sel("documentView")), sel("frame"))
	if dx > 0 {
		return shown.X > all.X+edgeSlack // the left of it is out of sight
	}
	return shown.X+shown.W < all.X+all.W-edgeSlack
}

// findBar is the field that finds in a view of the system's, at the top of
// its box while it is out (Command-F): Return goes to the next found,
// Shift-Return to the one before, Escape puts it away.
func (sit *sitting) findBar(l *leaf, f Finder) {
	ui.Show(l.finding.Get, func() {
		query, found := ui.NewSignal(""), ui.NewSignal([2]int{})
		ui.Watch(query.Get, func(q, _ string) {
			if q == "" {
				f.EndFind()
				found.Set([2]int{})
				return
			}
			at, of := f.Find(q, 0)
			found.Set([2]int{at, of})
		})
		step := func(way int) {
			at, of := f.Find(query.Peek(), way)
			found.Set([2]int{at, of})
		}
		ui.Row().OnHover(sit.hovered).Style(s.Position(s.Absolute), s.Top(theme.SM), s.Right(theme.SM), s.Width(theme.FindWide),
			s.Padding(theme.XS, theme.SM), s.Radius(theme.RadiusPanel), s.Background(theme.Raised), s.Shadow(theme.Float), s.Align(s.Center), s.Gap(theme.SM)).Children(func() {
			kit.SearchField(query, locales.GalleryFindInFile()).AutoFocus().Style(s.Grow(1)).OnKey(func(k ui.KeyEvent) bool {
				switch {
				case k.Key == ui.KeyEscape && k.Mods == 0:
					f.EndFind()
					l.finding.Set(false)
					sit.root.Focus()
				case k.Key == ui.KeyEnter && k.Mods == 0:
					step(1)
				case k.Key == ui.KeyEnter && k.Mods == ui.Shift:
					step(-1)
				default:
					return false
				}
				return true
			})
			ui.Text(func() string {
				switch n := found.Get(); {
				case query.Get() == "":
					return ""
				case n[1] == 0:
					return locales.GalleryNotFound()
				default:
					return locales.GalleryCount(n[0], n[1])
				}
			}).Style(theme.Note, theme.Figures, theme.OneLine, s.TextColor(theme.Secondary))
		})
	})
}

// paged has the note of which page shows come up a while, as the pages of
// the file that shows scroll.
func (sit *sitting) paged() {
	l := sit.pages[sit.at.Peek()]
	if l == nil {
		return
	}
	p, ok := l.live.Peek().(Paged)
	if !ok {
		return
	}
	at, of := p.Paging()
	if of < 2 {
		return
	}
	sit.pageAt.Set([2]int{at, of})
	if sit.pageShown.Target() != 1 {
		sit.pageShown.Animate(1, ui.Animation{Duration: theme.ControlsIn, Ease: ui.EaseOut, NonMotion: true})
	}
	sit.pageRest()
	sit.pageRest = sit.c.After(theme.ControlsRest, func() {
		sit.pageShown.Animate(0, ui.Animation{Duration: theme.ControlsOut, Ease: ui.EaseInOut, NonMotion: true})
	})
}

// pageNote is which page shows, of how many, at the foot of the stage, as
// the pages scroll.
func (sit *sitting) pageNote() {
	ui.Box().PassThrough(true).AccessHidden(true).Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(theme.MD), s.Justify(s.Center), s.Align(s.Center),
		ui.LiveOpacity(sit.pageShown.Get)).Children(func() {
		ui.Text(func() string { n := sit.pageAt.Get(); return locales.GalleryPage(n[0], n[1]) }).
			Style(theme.Note, theme.Figures, theme.OneLine, s.Padding(theme.XS, theme.SM), s.Radius(theme.RadiusRound), s.Background(theme.Raised), s.Shadow(theme.Float))
	})
}

// pageKept is where one was in a PDF: the page.
type pageKept int

func (p *paperView) Keep() any {
	at, _ := p.Paging()
	if at == 0 {
		return nil
	}
	return pageKept(at - 1)
}

func (p *paperView) Restore(v any) {
	i, ok := v.(pageKept)
	doc := p.view.Send(sel("document"))
	if !ok || doc == 0 || int(i) >= objc.Send[int](doc, sel("pageCount")) || i == 0 {
		return
	}
	p.view.Send(sel("goToPage:"), doc.Send(sel("pageAtIndex:"), int(i)))
}
