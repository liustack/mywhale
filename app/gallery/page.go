package gallery

import (
	"time"

	"github.com/ebitengine/purego/objc"
)

// How long the system's views take to draw once they show a file. None of
// them tells but the film's: the still stays over them that long.
const (
	paperDraws = 200 * time.Millisecond
	otherDraws = 500 * time.Millisecond
	filmAsks   = 40 * time.Millisecond // between two looks at whether it is ready
	filmWaits  = 3 * time.Second
	lifting    = 150 * time.Millisecond // the still fading off
)

// zoom is how many times its fitted size a picture grows to.
const zoom = 8

// page is a view controller of NSPageController's, which keeps a few of each
// kind and has them show one file after another. live is the system's view of
// the kind, and veil holds the stills over it.
type page struct {
	g      *Gallery
	kind   kind
	vc     id
	view   id
	live   id
	photo  id // the picture in live, of an image
	veil   id
	at     int  // which file, -1 for none
	awake  bool // live shows the file, as the page is the one that shows
	veiled bool
	sharp  bool // the picture is read whole
	player id
	output id
	stop   func() // of what waits to lift the veil
}

func (g *Gallery) newPage(k kind) *page {
	p := &page{g: g, kind: k, at: -1, stop: func() {}}
	full := rect{size: g.size}
	p.view = framed("MywhaleGalleryPage", full)
	p.view.Send(sel("setAutoresizingMask:"), uint(fills))
	switch k {
	case image:
		p.live = framed("NSScrollView", full)
		clip := framed("MywhaleGalleryClip", full)
		clip.Send(sel("setDrawsBackground:"), false)
		p.live.Send(sel("setContentView:"), clip)
		clip.Send(sel("release"))
		p.live.Send(sel("setDrawsBackground:"), false)
		for _, s := range []string{"setHasVerticalScroller:", "setHasHorizontalScroller:", "setAutohidesScrollers:", "setAllowsMagnification:"} {
			p.live.Send(sel(s), true)
		}
		p.live.Send(sel("setMinMagnification:"), float64(1))
		p.live.Send(sel("setMaxMagnification:"), float64(zoom))
		p.photo = framed("MywhaleGalleryPhoto", full)
		stretch(p.photo)
		p.live.Send(sel("setDocumentView:"), p.photo)
		center := class("NSNotificationCenter").Send(sel("defaultCenter"))
		center.Send(sel("addObserver:selector:name:object:"), g.delegate, sel("magnifies:"), str("NSScrollViewWillStartLiveMagnifyNotification"), p.live)
	case paper:
		p.live = framed("PDFView", full)
		p.live.Send(sel("setDisplayMode:"), 1) // kPDFDisplaySinglePageContinuous
		p.live.Send(sel("setAutoScales:"), true)
		p.live.Send(sel("setBackgroundColor:"), class("NSColor").Send(sel("textBackgroundColor")))
	case film:
		p.live = framed("AVPlayerView", full)
		p.live.Send(sel("setControlsStyle:"), 1) // AVPlayerViewControlsStyleInline
		p.live.Send(sel("setUpdatesNowPlayingInfoCenter:"), false)
	case other:
		p.live = framed("QLPreviewView", full)
		p.live.Send(sel("setShouldCloseWithWindow:"), false) // close() does
	}
	p.live.Send(sel("setHidden:"), true)
	p.view.Send(sel("addSubview:"), p.live)
	p.veil = framed("NSView", full)
	p.veil.Send(sel("setHidden:"), true)
	p.view.Send(sel("addSubview:"), p.veil)
	p.vc = class("NSViewController").Send(sel("alloc")).Send(sel("init"))
	p.vc.Send(sel("setView:"), p.view)
	g.pages = append(g.pages, p)
	pages[p.view] = p
	return p
}

// stretch has an image view show its picture as large as itself.
func stretch(view id) {
	view.Send(sel("setImageScaling:"), uint(1)) // NSImageScaleAxesIndependently
	view.Send(sel("setAnimates:"), true)
}

func (p *page) item() *item {
	if p.at < 0 {
		return nil
	}
	return p.g.items[p.at]
}

// prepare has the page look as the file i, -1 for none, at once: a picture of
// it may be taken as this returns. live gets going later, in wake.
func (p *page) prepare(i int) {
	if p.awake && p.at == i {
		return // a turn that went back, the file is where it was left
	}
	p.sleep()
	p.at = i
	it := p.item()
	if it == nil || it.gone() {
		p.at = -1 // blank. The window says why
		p.live.Send(sel("setHidden:"), true)
		p.unveil()
		return
	}
	switch p.kind {
	case image:
		p.photo.Send(sel("setImage:"), it.still)
		p.live.Send(sel("setMagnification:"), float64(1))
	case paper:
		p.live.Send(sel("setDocument:"), it.pages())
		// Fitting its width, PDFView grows the page around the middle, and
		// opens it with the top cut off.
		p.live.Send(sel("documentView")).Send(sel("scrollPoint:"), point{})
	}
	p.live.Send(sel("setHidden:"), p.kind == film || p.kind == other)
	p.layout()
	p.cover()
	p.g.trace("prepare %d (%s), still %v, page %.0fx%.0f", i, p.kind, it.still != 0, bounds(p.view).W, bounds(p.view).H)
}

// layout puts the views where the page's size wants them.
func (p *page) layout() {
	it, b := p.item(), bounds(p.view)
	if it == nil {
		return
	}
	place(p.veil, b)
	switch p.kind {
	case image:
		place(p.live, b)
		place(p.photo, rect{size: p.fitted(it.still, b, false).size})
	case film:
		place(p.live, p.fitted(it.still, b, true))
	default:
		place(p.live, b)
	}
	if p.veiled {
		p.cover()
	}
}

// fitted is where a picture shows whole in the middle of b, never larger than
// it is unless grow. One there is none of takes all of b.
func (p *page) fitted(picture id, b rect, grow bool) rect {
	if picture == 0 {
		return b
	}
	s := objc.Send[size](picture, sel("size"))
	return fit(s, b, grow)
}

func fit(s size, b rect, grow bool) rect {
	if s.W <= 0 || s.H <= 0 || b.W <= 0 || b.H <= 0 {
		return b
	}
	k := min(b.W/s.W, b.H/s.H)
	if !grow {
		k = min(k, 1)
	}
	w, h := s.W*k, s.H*k
	return rect{point{b.X + (b.W-w)/2, b.Y + (b.H-h)/2}, size{w, h}}
}

// cover puts a still over live, of what it shows now: live itself draws blank
// in the pictures NSPageController takes. The view of an image draws in them.
func (p *page) cover() {
	it := p.item()
	if it == nil || p.kind == image {
		return
	}
	p.stop()
	p.veil.Send(sel("setSubviews:"), class("NSArray").Send(sel("array")))
	b := bounds(p.view)
	switch p.kind {
	case paper:
		p.papers(it, b)
	case film:
		still := it.still
		if p.player != 0 {
			p.player.Send(sel("pause"))
			if now := p.now(it); now != 0 {
				defer now.Send(sel("release"))
				still = now
			}
		}
		p.lay(still, p.fitted(it.still, b, true))
	case other:
		p.lay(it.still, p.fitted(it.still, b, false))
	}
	p.veil.Send(sel("setAlphaValue:"), float64(1))
	p.veil.Send(sel("setHidden:"), false)
	p.veiled = true
}

// lay puts a still in the veil.
func (p *page) lay(still id, at rect) {
	if still == 0 {
		return
	}
	v := framed("NSImageView", at)
	stretch(v)
	v.Send(sel("setImage:"), still)
	p.veil.Send(sel("addSubview:"), v)
	v.Send(sel("release"))
}

// papers lays the pages of the PDF that show over themselves, drawn at once.
func (p *page) papers(it *item, b rect) {
	doc := it.pages()
	count := objc.Send[int](doc, sel("pageCount"))
	at := 0
	if now := p.live.Send(sel("currentPage")); now != 0 {
		at = objc.Send[int](doc, sel("indexForPage:"), now)
	}
	for i := max(at-2, 0); i < min(at+3, count); i++ {
		leaf := doc.Send(sel("pageAtIndex:"), i)
		r := objc.Send[rect](p.live, sel("convertRect:fromPage:"), objc.Send[rect](leaf, sel("boundsForBox:"), 1), leaf) // kPDFDisplayBoxCropBox
		if r.X < b.W && r.X+r.W > 0 && r.Y < b.H && r.Y+r.H > 0 {
			p.lay(leaf.Send(sel("thumbnailOfSize:forBox:"), size{r.W * 2, r.H * 2}, 1), r)
		}
	}
}

// now is the frame the film stopped at, which the caller owns, 0 at the start.
func (p *page) now(it *item) id {
	at := objc.Send[moment](p.player, sel("currentTime"))
	if at.Value == 0 || at.Flags&1 == 0 {
		return 0
	}
	if pixels := objc.Send[uintptr](p.output, sel("copyPixelBufferForItemTime:itemTimeForDisplay:"), at, uintptr(0)); pixels != 0 {
		defer letGo(pixels)
		var cg uintptr
		if pixelsImage(pixels, 0, &cg) == 0 {
			return picture(cg)
		}
	}
	return frame(it.path, at)
}

// wake has live show the file, as the page is the one that shows, and lifts
// the still off it once it draws.
func (p *page) wake() {
	it := p.item()
	if it == nil {
		return
	}
	if p.awake {
		p.after(0, p.lift)
		return
	}
	p.awake = true
	p.g.trace("wake %d (%s)", p.at, p.kind)
	switch p.kind {
	case paper:
		p.after(paperDraws, p.lift)
	case film:
		p.player = class("AVPlayer").Send(sel("playerWithURL:"), fileURL(it.path)).Send(sel("retain"))
		p.output = class("AVPlayerItemVideoOutput").Send(sel("alloc")).Send(sel("init"))
		p.player.Send(sel("currentItem")).Send(sel("addOutput:"), p.output)
		p.live.Send(sel("setPlayer:"), p.player)
		p.live.Send(sel("setHidden:"), false)
		p.await(filmWaits)
	case other:
		p.live.Send(sel("setPreviewItem:"), fileURL(it.path))
		p.live.Send(sel("setHidden:"), false)
		p.after(otherDraws, p.lift)
	}
}

// await lifts the still as the film draws its own first frame.
func (p *page) await(left time.Duration) {
	if left <= 0 || objc.Send[bool](p.live, sel("isReadyForDisplay")) {
		p.lift()
		return
	}
	p.after(filmAsks, func() { p.await(left - filmAsks) })
}

// after runs fn in a while, unless something else of the page comes first.
func (p *page) after(d time.Duration, fn func()) {
	p.stop()
	p.stop = p.g.host.After(d, func() { pool(fn) })
}

// lift fades the still off live.
func (p *page) lift() {
	if !p.veiled {
		return
	}
	p.g.trace("lift %d (%s), page %.0fx%.0f", p.at, p.kind, bounds(p.view).W, bounds(p.view).H)
	context := class("NSAnimationContext")
	context.Send(sel("beginGrouping"))
	context.Send(sel("currentContext")).Send(sel("setDuration:"), lifting.Seconds())
	p.veil.Send(sel("animator")).Send(sel("setAlphaValue:"), float64(0))
	context.Send(sel("endGrouping"))
	p.after(lifting, p.unveil)
}

func (p *page) unveil() {
	p.veil.Send(sel("setHidden:"), true)
	p.veil.Send(sel("setSubviews:"), class("NSArray").Send(sel("array")))
	p.veiled = false
}

// sleep lets go of what live holds: a film stops, a preview's process ends.
func (p *page) sleep() {
	p.stop()
	p.awake, p.sharp = false, false
	switch p.kind {
	case film:
		p.player.Send(sel("pause"))
		p.live.Send(sel("setPlayer:"), id(0))
		p.player.Send(sel("release"))
		p.output.Send(sel("release"))
		p.player, p.output = 0, 0
		p.live.Send(sel("setHidden:"), true)
	case other:
		p.live.Send(sel("setPreviewItem:"), id(0))
		p.live.Send(sel("setHidden:"), true)
	}
}

// sharpen reads the picture whole, as it starts to grow past its fitted size.
func (p *page) sharpen() {
	it, at := p.item(), p.at
	if it == nil || p.sharp {
		return
	}
	p.sharp = true
	const whole = 1 << 15 // wider than any picture ImageIO reads in one piece
	path := it.path
	go pool(func() {
		full := shrunk(path, whole)
		p.g.host.Post(func() {
			if !p.g.closed && p.at == at && p.sharp && full != 0 {
				p.photo.Send(sel("setImage:"), full)
			}
			full.Send(sel("release"))
		})
	})
}

// blank reports whether the PDF shows none of its pages at at, a place in the
// view holding the page's.
func (p *page) blank(at point) bool {
	in := objc.Send[point](p.live, sel("convertPoint:fromView:"), at, p.view.Send(sel("superview")))
	return p.live.Send(sel("pageForPoint:nearest:"), in, false) == 0
}

// close lets go of the page. Its view controller goes with NSPageController.
func (p *page) close() {
	p.sleep()
	switch p.kind {
	case image:
		class("NSNotificationCenter").Send(sel("defaultCenter")).Send(sel("removeObserver:name:object:"), p.g.delegate, id(0), p.live)
		p.photo.Send(sel("release"))
	case paper:
		p.live.Send(sel("setDocument:"), id(0))
	case other:
		p.live.Send(sel("close"))
	}
	delete(pages, p.view)
	for _, v := range []id{p.live, p.veil, p.view, p.vc} {
		v.Send(sel("release"))
	}
}
