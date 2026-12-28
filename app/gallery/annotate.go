package gallery

import (
	"image"
	"math"
	"runtime"
	"strconv"
	"unsafe"

	"github.com/ebitengine/purego/objc"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// The marks on a PDF are annotations of PDFKit's, which scroll and zoom with the
// page. They are in the document that shows alone: the file is never written.

// upright turns a point of a page's own space, which begins at its bottom left, to
// where it shows on the page, from its top left. back is the other way round.
type turning struct {
	box  rect
	turn int // a quarter, clockwise
}

func turningOf(page id) turning {
	q := objc.Send[int](page, sel("rotation")) / 90
	return turning{objc.Send[rect](page, sel("boundsForBox:"), cropBox), (q%4 + 4) % 4}
}

func (t turning) upright(p point) point {
	x, y := p.X-t.box.X, t.box.Y+t.box.H-p.Y
	switch t.turn {
	case 1:
		return point{t.box.H - y, x}
	case 2:
		return point{t.box.W - x, t.box.H - y}
	case 3:
		return point{y, t.box.W - x}
	}
	return point{x, y}
}

func (t turning) back(p point) point {
	x, y := p.X, p.Y
	switch t.turn {
	case 1:
		x, y = p.Y, t.box.H-p.X
	case 2:
		x, y = t.box.W-p.X, t.box.H-p.Y
	case 3:
		x, y = t.box.W-p.Y, p.X
	}
	return point{x + t.box.X, t.box.Y + t.box.H - y}
}

// rect is a part of the page, as it shows, in its own space.
func (t turning) rect(x, y, w, h float64) rect {
	a, b := t.back(point{x, y}), t.back(point{x + w, y + h})
	return rect{point{min(a.X, b.X), min(a.Y, b.Y)}, size{math.Abs(a.X - b.X), math.Abs(a.Y - b.Y)}}
}

// inside1 is a point of the view, from its top left as the stage has it, as AppKit
// has it.
func (p *paperView) inside1(a ui.Point) point {
	at := point{float64(a.X), float64(a.Y)}
	if !objc.Send[bool](p.view, sel("isFlipped")) {
		at.Y = bounds(p.view).H - at.Y
	}
	return at
}

func (p *paperView) Under(a, b ui.Point) (kit.Patch, bool) {
	doc := p.view.Send(sel("document"))
	if doc == 0 {
		return kit.Patch{}, false
	}
	from, to := p.inside1(a), p.inside1(b)
	page := p.view.Send(sel("pageForPoint:nearest:"), from, true)
	if page == 0 {
		return kit.Patch{}, false
	}
	t := turningOf(page)
	x := t.upright(objc.Send[point](p.view, sel("convertPoint:toPage:"), from, page))
	y := t.upright(objc.Send[point](p.view, sel("convertPoint:toPage:"), to, page))
	if a == b {
		y = x
	}
	w, h := turned(page)
	patch, ok := within(x.X, x.Y, y.X, y.Y, int(math.Round(float64(w))), int(math.Round(float64(h))))
	patch.Page = objc.Send[int](doc, sel("indexForPage:"), page) + 1
	return patch, ok
}

func (p *paperView) pageOf(n int) id {
	doc := p.view.Send(sel("document"))
	if doc == 0 || n < 1 || n > objc.Send[int](doc, sel("pageCount")) {
		return 0
	}
	return doc.Send(sel("pageAtIndex:"), n-1)
}

func (p *paperView) unmark() {
	for _, m := range p.marks {
		m.page.Send(sel("removeAnnotation:"), m.note)
		m.note.Send(sel("release"))
		m.page.Send(sel("release"))
	}
	p.marks = nil
}

// note is an annotation, and the page it is on.
type note struct{ page, note id }

func (p *paperView) Mark(all []mark, ink, on s.Color) {
	p.unmark()
	if p.view.Send(sel("document")) == 0 {
		return
	}
	side := float64(theme.PointNumber) / objc.Send[float64](p.view, sel("scaleFactor")) // as large as on a picture
	for _, m := range all {
		page := p.pageOf(m.patch.Page)
		if page == 0 {
			continue
		}
		t := turningOf(page)
		x, y, w, h := float64(m.patch.X), float64(m.patch.Y), float64(m.patch.W), float64(m.patch.H)
		if w > 0 || h > 0 {
			p.add(page, "/Square", t.rect(x, y, w, h), ink, ink.Alpha(theme.PointTint))
		}
		// The number at its corner, all of it on the page.
		left, top := min(max(x-side/2, 0), float64(m.patch.Width)-side), min(max(y-side/2, 0), float64(m.patch.Height)-side)
		at := t.rect(left, top, side, side)
		if m.n == 0 {
			if w == 0 && h == 0 {
				p.add(page, "/Circle", at, ink, s.Transparent)
			}
			continue
		}
		p.add(page, "/Circle", at, ink, ink)
		// The figures begin at the top of their box.
		figures := side * figures
		p.number(page, t.rect(left, top+(side-figures*figuresLine)/2, side, side), strconv.Itoa(m.n), on, figures)
	}
}

func (p *paperView) add(page id, kind string, at rect, edge, in s.Color) id {
	n := class("PDFAnnotation").Send(sel("alloc")).Send(sel("initWithBounds:forType:withProperties:"), at, str(kind), id(0))
	border := class("PDFBorder").Send(sel("alloc")).Send(sel("init"))
	border.Send(sel("setLineWidth:"), float64(theme.PointEdge))
	n.Send(sel("setBorder:"), border)
	border.Send(sel("release"))
	n.Send(sel("setColor:"), nscolor(edge))
	if in.A > 0 {
		n.Send(sel("setInteriorColor:"), nscolor(in))
	}
	page.Send(sel("addAnnotation:"), n)
	p.marks = append(p.marks, note{page.Send(sel("retain")), n})
	return n
}

// figures is how large a number's are in its circle, and figuresLine how high their
// line is to that.
const (
	figures     = 0.62
	figuresLine = 1.7
)

func (p *paperView) number(page id, at rect, words string, ink s.Color, large float64) {
	n := class("PDFAnnotation").Send(sel("alloc")).Send(sel("initWithBounds:forType:withProperties:"), at, str("/FreeText"), id(0))
	n.Send(sel("setContents:"), str(words))
	n.Send(sel("setFont:"), class("NSFont").Send(sel("systemFontOfSize:"), large))
	n.Send(sel("setFontColor:"), nscolor(ink))
	n.Send(sel("setColor:"), nscolor(s.Transparent))
	center := 1 // NSTextAlignmentCenter, which Intel's Macs count otherwise
	if runtime.GOARCH == "amd64" {
		center = 2
	}
	n.Send(sel("setAlignment:"), center)
	page.Send(sel("addAnnotation:"), n)
	p.marks = append(p.marks, note{page.Send(sel("retain")), n})
}

func (p *paperView) GoTo(m kit.Patch) {
	page := p.pageOf(m.Page)
	if page == 0 {
		return
	}
	p.view.Send(sel("goToRect:onPage:"), turningOf(page).rect(float64(m.X), float64(m.Y), float64(max(m.W, 1)), float64(max(m.H, 1))), page)
}

func (p *paperView) Push(dx, dy float32) {
	scroll := p.view.Send(sel("documentView")).Send(sel("enclosingScrollView"))
	if scroll == 0 {
		return
	}
	clip := scroll.Send(sel("contentView"))
	at := objc.Send[rect](clip, sel("bounds"))
	at.X += float64(dx)
	if objc.Send[bool](clip, sel("isFlipped")) {
		at.Y += float64(dy)
	} else {
		at.Y -= float64(dy)
	}
	at = objc.Send[rect](clip, sel("constrainBoundsRect:"), at)
	clip.Send(sel("scrollToPoint:"), at.point)
	scroll.Send(sel("reflectScrolledClipView:"), clip)
}

// How a page is drawn for a picture of a part of it: cropSharp times its own size at
// most, and no longer than pageMost pixels.
const (
	cropSharp = 3
	pageMost  = 4096
)

// cropPage is a part of a page of a PDF, as PDFKit draws it.
func cropPage(path string, p kit.Patch) (img image.Image, err error) {
	load()
	r := p.Cut()
	pool(func() {
		doc := class("PDFDocument").Send(sel("alloc")).Send(sel("initWithURL:"), fileURL(path))
		if doc == 0 {
			err = errNoPDF
			return
		}
		defer doc.Send(sel("release"))
		if p.Page > objc.Send[int](doc, sel("pageCount")) {
			err = errUnread
			return
		}
		page := doc.Send(sel("pageAtIndex:"), p.Page-1)
		w, h := turned(page)
		k := min(cropSharp, float64(cropMost)/float64(max(r.Dx(), r.Dy())), pageMost/float64(max(w, h)))
		all := rect{size: size{math.Round(float64(w) * k), math.Round(float64(h) * k)}}
		pic := page.Send(sel("thumbnailOfSize:forBox:"), all.size, cropBox)
		if pic == 0 {
			err = errUnread
			return
		}
		cg := uintptr(pic.Send(sel("CGImageForProposedRect:context:hints:"), unsafe.Pointer(&all), uintptr(0), uintptr(0)))
		if cg == 0 {
			err = errUnread
			return
		}
		whole := pixels(cg)
		if whole == nil {
			err = errUnread
			return
		}
		img = cutOut(whole, r, image.Pt(p.Width, p.Height))
	})
	return img, err
}
