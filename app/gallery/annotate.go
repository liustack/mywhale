package gallery

import (
	"image"
	"math"
	"strconv"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego/objc"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// The marks on a PDF lie over its pages, in a view of ours: the file and the
// document that shows know nothing of them.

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

// shownMark is a mark as it lies on the pages: a frame around the part, a ring
// around a point, or none, and its number, if it has one.
type shownMark struct {
	mark
	frame, number id
	wide          float64 // the number's width
}

// The class of the view the marks lie on, over the one that scrolls the pages. It is
// told as they scroll or zoom, before that shows, and lays the marks where their
// parts are now, as large as ever. In the pages they would zoom along: PDFKit zooms
// by magnifying all that scrolls, annotations and views alike.
const marksClass = "MywhaleMarks"

// boards are the views the marks of a PDF lie on. The main thread's.
var boards = map[id]*paperView{}

var marksOnce = sync.OnceFunc(func() {
	lay := func(v id) {
		if p := boards[v]; p != nil {
			p.lay()
		}
	}
	if _, err := objc.RegisterClass(marksClass, objc.GetClass("NSView"), nil, nil, []objc.MethodDef{
		{Cmd: sel("isFlipped"), Fn: func(id, objc.SEL) bool { return true }},
		{Cmd: sel("hitTest:"), Fn: func(id, objc.SEL, point) id { return 0 }}, // the pages have the pointer
		{Cmd: sel("resizeWithOldSuperviewSize:"), Fn: func(v id, _ objc.SEL, _ size) { lay(v) }},
		{Cmd: sel("moved:"), Fn: func(v id, _ objc.SEL, _ id) { lay(v) }},
	}); err != nil {
		panic(err) // the name is ours
	}
})

func center() id { return class("NSNotificationCenter").Send(sel("defaultCenter")) }

func (p *paperView) unmark() {
	if p.board == 0 {
		return
	}
	center().Send(sel("removeObserver:"), p.board)
	delete(boards, p.board)
	p.board.Send(sel("removeFromSuperview"))
	p.board.Send(sel("release"))
	p.board, p.marks = 0, nil
}

func (p *paperView) Mark(all []mark, as inks) {
	p.unmark()
	clip := p.clip()
	if clip == 0 || len(all) == 0 {
		return
	}
	marksOnce()
	p.as = as
	p.board = framed(marksClass, rect{})
	boards[p.board] = p
	p.board.Send(sel("setWantsLayer:"), true)
	p.board.Send(sel("layer")).Send(sel("setMasksToBounds:"), true)
	p.board.Send(sel("setAccessibilityHidden:"), true) // the field below tells of them
	// As theme.Note and theme.Figures.
	font := class("NSFont").Send(sel("monospacedDigitSystemFontOfSize:weight:"), float64(as.figures), 0.0)
	for _, m := range all {
		w := shownMark{mark: m}
		point := m.patch.W == 0 && m.patch.H == 0
		if !point || m.n == 0 {
			w.frame = p.plate(p.board, as.edge.Alpha(theme.PointTint), theme.RadiusSmall)
			edge := w.frame.Send(sel("layer"))
			edge.Send(sel("setBorderWidth:"), float64(theme.PointEdge))
			edge.Send(sel("setBorderColor:"), nscolor(as.edge).Send(sel("CGColor")))
			if point {
				edge.Send(sel("setBackgroundColor:"), uintptr(0))
				edge.Send(sel("setCornerRadius:"), float64(theme.PointNumber/2))
			}
		}
		if m.n > 0 {
			w.number, w.wide = p.numbered(m.n, font, as)
		}
		p.marks = append(p.marks, w)
	}
	p.view.Send(sel("addSubview:"), p.board)
	clip.Send(sel("setPostsBoundsChangedNotifications:"), true)
	center().Send(sel("addObserver:selector:name:object:"), p.board, sel("moved:"), str("NSViewBoundsDidChangeNotification"), clip)
	p.lay()
}

// clip is the view the pages scroll and zoom in.
func (p *paperView) clip() id {
	return p.view.Send(sel("documentView")).Send(sel("enclosingScrollView")).Send(sel("contentView"))
}

// remark has the marks lie on the pages again, as another document came.
func (p *paperView) remark() {
	var all []mark
	for _, m := range p.marks {
		all = append(all, m.mark)
	}
	p.Mark(all, p.as)
}

// plate is a view of a color with round corners, in another, which owns it.
func (p *paperView) plate(in id, back s.Color, round float32) id {
	v := framed("NSView", rect{})
	v.Send(sel("setWantsLayer:"), true)
	v.Send(sel("layer")).Send(sel("setBackgroundColor:"), nscolor(back).Send(sel("CGColor")))
	v.Send(sel("layer")).Send(sel("setCornerRadius:"), float64(round))
	in.Send(sel("addSubview:"), v)
	v.Send(sel("release"))
	return v
}

// numbered is a number as kit.PointNumber draws it, and how wide it is.
func (p *paperView) numbered(n int, font id, as inks) (id, float64) {
	words := class("NSTextField").Send(sel("labelWithString:"), str(strconv.Itoa(n)))
	words.Send(sel("setFont:"), font)
	words.Send(sel("setTextColor:"), nscolor(as.on))
	words.Send(sel("sizeToFit"))
	of := objc.Send[rect](words, sel("frame")).size
	high := float64(theme.PointNumber)
	// A label has room of its own beside its words.
	least := math.Ceil(objc.Send[size](words.Send(sel("attributedStringValue")), sel("size")).W)
	wide := max(high, least+2*float64(theme.XS))
	v := p.plate(p.board, as.edge, theme.PointNumber/2)
	v.Send(sel("addSubview:"), words)
	place(words, rect{point{(wide - of.W) / 2, (high - of.H) / 2}, of})
	return v, wide
}

// lay lays the marks where their parts of the pages are now.
func (p *paperView) lay() {
	place(p.board, bounds(p.view))
	pages := p.view.Send(sel("documentView"))
	all := objc.Send[rect](p.board, sel("convertRect:fromView:"), bounds(pages), pages)
	half := float64(theme.PointNumber) / 2
	dots := objc.Send[size](p.board, sel("convertSizeToBacking:"), size{1, 1}).W
	whole := func(x float64) float64 { return math.Round(x*dots) / dots } // an edge between two pixels blurs
	for _, m := range p.marks {
		page := p.pageOf(m.patch.Page)
		for _, v := range []id{m.frame, m.number} {
			v.Send(sel("setHidden:"), page == 0) // the file changed, and has fewer
		}
		if page == 0 {
			continue
		}
		on := turningOf(page).rect(float64(m.patch.X), float64(m.patch.Y), float64(m.patch.W), float64(m.patch.H))
		at := objc.Send[rect](p.board, sel("convertRect:fromView:"), objc.Send[rect](p.view, sel("convertRect:fromPage:"), on, page), p.view)
		if m.frame != 0 {
			f := at
			if m.patch.W == 0 && m.patch.H == 0 {
				f = rect{point{at.X - half, at.Y - half}, size{2 * half, 2 * half}}
			}
			x, y := whole(f.X), whole(f.Y)
			place(m.frame, rect{point{x, y}, size{whole(f.X+f.W) - x, whole(f.Y+f.H) - y}})
		}
		if m.number != 0 { // at the corner, all of it on the pages
			x, y := min(max(at.X-half, all.X), all.X+all.W-m.wide), min(max(at.Y-half, all.Y), all.Y+all.H-2*half)
			place(m.number, rect{point{whole(x), whole(y)}, size{m.wide, 2 * half}})
		}
	}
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
