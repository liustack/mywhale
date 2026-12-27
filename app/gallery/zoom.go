package gallery

import (
	"image"
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/theme"
)

// zoom is how far a picture is zoomed in and where to: k times the size it
// fits at, moved x, y from the middle of its box, on the stage.
type zoom struct {
	k, x, y *ui.Animated
	was     float32 // the zoom Z goes back to from 100%
	raw     float32 // a pinch's, past the ends as the fingers have it
}

func newZoom() *zoom {
	return &zoom{k: ui.NewAnimated(1, theme.Slide), x: ui.NewAnimated(0, theme.Slide), y: ui.NewAnimated(0, theme.Slide), was: 1}
}

func (z *zoom) pose() s.Transform { return s.Transform{X: z.x.Get(), Y: z.y.Get(), Scale: z.k.Get()} }

// in reports whether the picture is larger than it fits, or on its way.
func (z *zoom) in() bool { return max(z.k.Target(), z.k.Peek()) > 1+zoomNone }

// zoomNone is a zoom too small to tell.
const zoomNone = 0.001

// wheelLine is how far a notch of a mouse's wheel scrolls, as mygo has it on
// macOS.
const wheelLine = 40

// zoomable reports whether the file i is a picture that zooms: measured, and
// not failed. What reads it follows.
func (sit *sitting) zoomable(l *leaf) bool {
	return l != nil && l.kind.Measure != nil && l.kind.Live == nil && l.size.Get().W > 0 && l.failed.Get() == nil
}

// zoomer is the picture that shows, laid out, if it zooms.
func (sit *sitting) zoomer() *leaf {
	l := sit.pages[sit.at.Peek()]
	if l == nil || l.z == nil || !ui.Untrack(func() bool { return sit.zoomable(l) }) {
		return nil
	}
	return l
}

// liveZoomer is the view of the system's that shows, if it zooms itself, as
// what reads it follows.
func (sit *sitting) liveZoomer() Zoomer {
	if sit.leaving.Get() {
		return nil
	}
	l := sit.pages[sit.at.Get()]
	if l == nil {
		return nil
	}
	z, _ := l.live.Get().(Zoomer)
	return z
}

// zoomedIn reports whether the file i shows zoomed in.
func (sit *sitting) zoomedIn(i int) bool {
	l := sit.pages[i]
	return l != nil && l.z != nil && l.z.in()
}

// actual is the zoom a picture shows at its own size, 100%.
func (sit *sitting) actual(l *leaf) float32 {
	m, b := ui.Untrack(l.size.Get), ui.Untrack(func() ui.Rect { return sit.box(l) })
	if b.W <= 0 {
		return 1
	}
	return max(m.W/b.W, 1)
}

// most is how far a picture zooms in: some times the size it fits at, and to
// its own size at least.
func (sit *sitting) most(l *leaf) float32 { return max(theme.ZoomMost, sit.actual(l)) }

// middle is the middle of a picture's box, on the stage, as its page shows.
func (sit *sitting) middle(l *leaf) ui.Point {
	b := ui.Untrack(func() ui.Rect { return sit.box(l) })
	return ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2}
}

// limits are how far a picture zoomed k times may move: as far as its edges
// stay out of the stage, not at all along a side it does not fill.
func (sit *sitting) limits(l *leaf, k float32) (lo, hi ui.Point) {
	b := ui.Untrack(func() ui.Rect { return sit.box(l) })
	size := sit.c.Size().Peek()
	c := sit.middle(l)
	lo = ui.Point{X: min(0, size.Width-c.X-b.W*k/2), Y: min(0, size.Height-c.Y-b.H*k/2)}
	hi = ui.Point{X: max(0, b.W*k/2-c.X), Y: max(0, b.H*k/2-c.Y)}
	return lo, hi
}

// around is where a picture zoomed k1 times and moved t is to move zoomed k,
// for the point p of the stage to stay where it is.
func around(p, c, t ui.Point, k1, k float32) ui.Point {
	r := k / k1
	return ui.Point{X: p.X - c.X - r*(p.X-c.X-t.X), Y: p.Y - c.Y - r*(p.Y-c.Y-t.Y)}
}

func clamp(v, lo, hi float32) float32 { return min(max(v, lo), hi) }

// zoomTo zooms a picture k times, within its ends, around the point p of the
// stage, quick as a wheel's notch or as a spring.
func (sit *sitting) zoomTo(l *leaf, k float32, p ui.Point, quick bool) {
	z := l.z
	k = clamp(k, 1, sit.most(l))
	t := around(p, sit.middle(l), ui.Point{X: z.x.Target(), Y: z.y.Target()}, z.k.Target(), k)
	lo, hi := sit.limits(l, k)
	a := theme.Slide
	if quick {
		a = ui.Animation{Duration: theme.ControlsIn, Ease: ui.EaseOut}
	}
	z.k.Animate(k, a)
	z.x.Animate(clamp(t.X, lo.X, hi.X), a)
	z.y.Animate(clamp(t.Y, lo.Y, hi.Y), a)
	sit.sharpen(l, k)
}

// zoomBy zooms the picture that shows a step in, 1, out, -1, or back to
// fit, 0, around its middle (Command-Plus, -Minus and -0).
func (sit *sitting) zoomBy(way int) bool {
	l := sit.zoomer()
	if l == nil {
		if z := sit.liveZoomer(); z != nil {
			z.ZoomBy(way)
			return true
		}
		return false
	}
	k := float32(1)
	switch way {
	case 1:
		k = l.z.k.Target() * theme.ZoomStep
	case -1:
		k = l.z.k.Target() / theme.ZoomStep
	}
	c := sit.middle(l)
	if way == 0 {
		c = ui.Point{X: c.X + l.z.x.Target(), Y: c.Y + l.z.y.Target()}
	}
	sit.zoomTo(l, k, c, false)
	return true
}

// actualSize shows the picture at its own size around the pointer, or as it
// was before, from there (Z).
func (sit *sitting) actualSize() bool {
	l := sit.zoomer()
	if l == nil {
		if z := sit.liveZoomer(); z != nil {
			z.ActualSize()
			return true
		}
		return false
	}
	z, own := l.z, sit.actual(l)
	if d := z.k.Target() - own; d < zoomNone && d > -zoomNone {
		sit.zoomTo(l, z.was, sit.pointer, false)
		return true
	}
	z.was = z.k.Target()
	sit.zoomTo(l, own, sit.pointer, false)
	return true
}

// double zooms a picture in a step around the pointer, or back to fit, as
// it is clicked twice.
func (sit *sitting) double(i int) {
	l := sit.zoomer()
	if l == nil || l.i != i {
		return
	}
	k := theme.ZoomDouble
	if l.z.in() {
		k = 1
	}
	sit.zoomTo(l, k, sit.pointer, false)
}

// pinch follows two fingers zooming the picture that shows around them,
// past its ends a little, and lets it back within them as they lift.
func (sit *sitting) pinch(p ui.Pinch) {
	l := sit.zoomer()
	if l == nil || sit.leaving.Peek() {
		return
	}
	z, at := l.z, ui.Point{X: p.X, Y: p.Y}
	switch p.Phase {
	case ui.ScrollBegan:
		z.raw = z.k.Peek()
		z.k.Jump(z.raw)
		z.x.Jump(z.x.Peek())
		z.y.Jump(z.y.Peek())
	case ui.ScrollEnded, ui.ScrollCanceled:
		sit.zoomTo(l, z.k.Peek(), at, false)
		return
	case ui.ScrollNoPhase:
		z.raw = z.k.Peek()
	}
	k1 := z.k.Peek()
	z.raw *= p.Scale
	k := sit.give(l, z.raw)
	t := around(at, sit.middle(l), ui.Point{X: z.x.Peek(), Y: z.y.Peek()}, k1, k)
	z.k.Jump(k)
	z.x.Jump(t.X)
	z.y.Jump(t.Y)
	if p.Phase == ui.ScrollNoPhase { // nothing tells when the fingers lift
		sit.zoomTo(l, k, at, false)
	}
}

// fingersZoom follows two fingers going up and down over a picture that
// fit as they touched: it zooms around the pointer as a mouse's wheel does,
// a notch every wheelLine points, both ways while they stay down, and
// settles within its edges as they lift. The momentum after them is taken,
// and does nothing.
func (sit *sitting) fingersZoom(ev ui.ScrollEvent) bool {
	g := &sit.g
	l := sit.zoomer()
	if l == nil {
		return true
	}
	z := l.z
	if ev.Phase == ui.ScrollEnded || ev.Phase == ui.ScrollCanceled {
		g.on, g.flings = false, true
		sit.zoomTo(l, z.k.Peek(), sit.pointer, false) // within its ends, and as sharp as it shows
		return true
	}
	k1 := z.k.Peek()
	k := clamp(k1*float32(math.Pow(float64(theme.ZoomWheel), float64(-ev.DY/wheelLine))), 1, sit.most(l))
	t := around(sit.pointer, sit.middle(l), ui.Point{X: z.x.Peek(), Y: z.y.Peek()}, k1, k)
	z.k.Jump(k)
	z.x.Jump(t.X) // as a pinch, it settles within its edges as they lift
	z.y.Jump(t.Y)
	return true
}

// give is how far a pinch zooms a picture as the fingers have it at raw:
// less and less past its ends.
func (sit *sitting) give(l *leaf, raw float32) float32 {
	most := sit.most(l)
	switch {
	case raw < 1:
		return 1 - theme.ZoomGive*pull(1-raw)
	case raw > most:
		return most * (1 + theme.ZoomGive*pull(raw/most-1))
	}
	return raw
}

// pull is how far something pulled over past an end goes, as a share of
// the room: less and less, as UIScrollView's.
func pull(over float32) float32 { return 1 - 1/(over*bandGive+1) }

// stretch is where a picture moved to v goes, past its ends lo and hi on a
// side as long as room.
func stretch(v, lo, hi, room float32) float32 {
	switch {
	case v < lo:
		return lo - room*pull((lo-v)/room)
	case v > hi:
		return hi + room*pull((v-hi)/room)
	}
	return v
}

// edgeSlack is how near its end a picture zoomed in may be and show it.
const edgeSlack = 0.5

// grab has two fingers that touch move the picture that shows, zoomed in:
// what it was doing stops, and the edge it shows is noted.
func (sit *sitting) grab() {
	l := sit.zoomer()
	if l == nil || !l.z.in() {
		return
	}
	g, z := &sit.g, l.z
	g.pan, g.x, g.y = l, z.x.Peek(), z.y.Peek()
	z.k.Jump(z.k.Peek())
	z.x.Jump(g.x)
	z.y.Jump(g.y)
	lo, hi := sit.limits(l, z.k.Peek())
	left, right := g.x >= hi.X-edgeSlack, g.x <= lo.X+edgeSlack
	switch {
	case left && right:
		g.edge = 2
	case left:
		g.edge = -1
	case right:
		g.edge = 1
	}
}

// pan moves the picture zoomed in with the fingers, past its ends a little,
// and lets it back within them as they lift: the momentum after carries it
// on to its ends (coast).
func (sit *sitting) pan(ev ui.ScrollEvent) bool {
	g := &sit.g
	l := g.pan
	z := l.z
	lo, hi := sit.limits(l, z.k.Peek())
	if ev.Phase == ui.ScrollEnded || ev.Phase == ui.ScrollCanceled {
		g.on, g.flings = false, true
		if x := clamp(z.x.Peek(), lo.X, hi.X); x != z.x.Peek() {
			z.x.Animate(x, theme.Slide)
		}
		if y := clamp(z.y.Peek(), lo.Y, hi.Y); y != z.y.Peek() {
			z.y.Animate(y, theme.Slide)
		}
		return true
	}
	size := sit.c.Size().Peek()
	g.x, g.y = g.x-ev.DX, g.y-ev.DY
	z.x.Jump(stretch(g.x, lo.X, hi.X, size.Width))
	z.y.Jump(stretch(g.y, lo.Y, hi.Y, size.Height))
	return true
}

// coast carries a picture on with the momentum of the fingers that moved
// it, up to its ends, unless it is on its way back within them.
func (sit *sitting) coast(ev ui.ScrollEvent) {
	l := sit.g.pan
	if l == nil || l.z == nil {
		return
	}
	z := l.z
	lo, hi := sit.limits(l, z.k.Peek())
	if z.x.Target() == z.x.Peek() {
		z.x.Jump(clamp(z.x.Peek()-ev.DX, lo.X, hi.X))
	}
	if z.y.Target() == z.y.Peek() {
		z.y.Jump(clamp(z.y.Peek()-ev.DY, lo.Y, hi.Y))
	}
}

// sharpen has a picture zoomed in past the pixels of its still decoded
// whole, as large as a texture may be at most, once.
func (sit *sitting) sharpen(l *leaf, k float32) {
	m := ui.Untrack(l.size.Get)
	if l.sharp || l.kind.Still == nil || l.px >= m.Pixels {
		return
	}
	b := ui.Untrack(func() ui.Rect { return sit.box(l) })
	if need := max(b.W, b.H) * k * sit.c.Scale().Peek(); need <= float32(l.px)*sharpSlack {
		return
	}
	l.sharp = true
	path, px, c, still, gen := sit.paths[l.i], min(m.Pixels, theme.LargestPicture), sit.c, l.kind.Still, l.gen
	go func() {
		img, err := still(path, px)
		c.Post(func() { sit.got(l, gen, img, err) })
	}()
	sit.trace("sharpen %d to %d", l.i, px)
}

// sharpSlack is how much larger than its pixels a still may show, and still
// look sharp.
const sharpSlack = 1.05

// tile is a square of the squares that lie under a see-through picture, light
// or dark, drawn over and over.
func (sit *sitting) tile(dark bool) *ui.Bitmap {
	if t := sit.tiles[dark]; t != nil {
		return t
	}
	a, b := theme.Checker, theme.CheckerSquare
	if dark {
		a, b = theme.CheckerNight, theme.CheckerNightSquare
	}
	cell := int(math.Round(float64(theme.CheckerCell * sit.c.Scale().Peek())))
	n := cell * tileCells
	img := image.NewRGBA(image.Rect(0, 0, n, n))
	for y := range n {
		for x := range n {
			c := a
			if (x/cell+y/cell)%2 == 1 {
				c = b
			}
			o := img.PixOffset(x, y)
			copy(img.Pix[o:o+4], []uint8{c.R, c.G, c.B, c.A})
		}
	}
	t := ui.NewBitmap(img)
	sit.tiles[dark] = t
	return t
}

// tileCells is how many squares a side of a tile has.
const tileCells = 8

// checkers lays the squares under a picture with pixels one sees through.
func (sit *sitting) checkers() {
	fill := s.Of(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0))
	ui.DynamicOn(sit.dark.Get, func(dark bool) {
		t := sit.tile(dark)
		side := theme.CheckerCell * tileCells
		ui.Box().AccessHidden(true).Style(fill, s.Radius(theme.PictureEdge), s.Overflow(s.Clip)).Draw(func(p *ui.Painter, r ui.Rect) {
			w, h := ui.ImageSize(t)
			for y := r.Y; y < r.Y+r.H; y += side {
				for x := r.X; x < r.X+r.W; x += side {
					dw, dh := min(side, r.X+r.W-x), min(side, r.Y+r.H-y)
					p.ImageRegion(t, ui.Rect{W: w * dw / side, H: h * dh / side}, ui.Rect{X: x, Y: y, W: dw, H: dh})
				}
			}
		})
	})
}
