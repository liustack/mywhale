package gallery

import (
	"image"
	"math"
	"time"
	"unsafe"

	"github.com/ebitengine/purego/objc"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/theme"
)

// Quick Look reads a document each time its view gets it, a moment in which the
// view is white, and two views are all there are: at most the file before or the
// one after has one, by the way the pages go. So a document that showed leaves a
// picture of what its view drew, which lies where the view would, until the view
// drew it again. The thumbnail would not do: it has another size and other margins.

// Pictured is a view of the system's that gives a picture of what it shows.
type Pictured interface {
	Readier
	// Picture takes one and hands it over on the main thread, none if it could not.
	Picture(done func(shot))
}

// shot is a picture of what a view drew, or of the part of it that has anything.
type shot struct {
	img image.Image
	at  ui.Rect // where in the view
}

// drew is what a document left as it showed: the picture, nil if there is none to be
// had, and how large its box was.
type drew struct {
	pic *ui.Bitmap
	at  ui.Rect
	in  ui.Size
}

// needs reports whether the document of a page has no picture to show yet, in the
// box as large as it is.
func (sit *sitting) needs(l *leaf) bool {
	if l == nil || !l.kind.Plain || l.failed.Peek() != nil {
		return false
	}
	d, box := l.drew.Peek(), ui.Untrack(func() ui.Rect { return sit.box(l) })
	return d == nil || d.in != (ui.Size{Width: box.W, Height: box.H})
}

// depict takes the picture of a document as its view drew it, once the pages rest.
func (sit *sitting) depict(l *leaf, view Live) {
	size := func() ui.Size {
		box := ui.Untrack(func() ui.Rect { return sit.box(l) })
		return ui.Size{Width: box.W, Height: box.H}
	}
	v, ok := view.(Pictured)
	if !ok {
		l.drew.Set(&drew{in: size()})
		return
	}
	l.depicts++
	turn := l.depicts
	mine := func() bool { return !sit.gone && l.depicts == turn && l.live.Peek() == view }
	drawn := false
	var look func()
	look = func() {
		switch {
		case !mine():
		case !drawn && v.Ready():
			drawn = true
			sit.c.After(theme.StillHold, look) // it says so a little before it shows
		case !drawn || sit.g.on || !ui.Untrack(sit.pos.Settled):
			sit.c.After(readyLook, look)
		default:
			in := size()
			v.Picture(func(p shot) { // AppKit may call from outside the window's turn
				sit.c.Post(func() {
					if !mine() {
						return
					}
					d := &drew{at: p.at, in: in}
					if p.img != nil {
						d.pic = ui.NewBitmap(p.img)
					}
					l.depicted = turn
					l.drew.Set(d)
					sit.trace("drew %d", l.i)
					sit.near1()
				})
			})
		}
	}
	look()
}

// drewOf is the picture a document left, where its view drew it. In a box of another
// size it is as wide as that.
func (sit *sitting) drewOf(l *leaf) {
	ui.DynamicOn(l.drew.Get, func(d *drew) {
		if d == nil || d.pic == nil {
			return
		}
		ui.Image(d.pic).Fit(ui.FillBox).AccessHidden(true).PassThrough(true).Style(s.Position(s.Absolute), s.Dynamic(func() s.Attr {
			k := sit.box(l).W / d.in.Width
			return s.Of(s.Left(d.at.X*k), s.Top(d.at.Y*k), s.Width(d.at.W*k), s.Height(d.at.H*k))
		}))
	})
}

// drawWait is how long the picture a document left waits for its view to draw it
// again, before Quick Look shows for itself what keeps it.
const drawWait = 5 * time.Second

// uncovers has what lies over the view of a file go, once the view drew: the picture
// or the paper of a document, the still of another. It gives what stops it.
func (sit *sitting) uncovers(l *leaf, v Live) (stop func()) {
	last := func() {}
	stop = func() { last() }
	fade := func() { last = sit.c.After(theme.StillHold, func() { l.cover.Animate(0, theme.Fade) }) }
	r, ok := v.(Readier)
	if !ok {
		fade()
		return stop
	}
	waited := time.Duration(0)
	var wait func()
	wait = func() {
		most := time.Duration(math.MaxInt64)
		if l.kind.Plain {
			most = theme.SpinnerWait // bare paper hides that Quick Look is at it
			if d := l.drew.Peek(); d != nil && d.pic != nil {
				most = drawWait
			}
		}
		if r.Ready() || waited >= most {
			fade()
			return
		}
		waited += readyLook
		last = sit.c.After(readyLook, wait)
	}
	wait()
	return stop
}

// inside are the views in one, and those in them.
func inside(v id, found func(id) bool) id {
	subs := v.Send(sel("subviews"))
	for i := range objc.Send[uint](subs, sel("count")) {
		sub := subs.Send(sel("objectAtIndex:"), i)
		if found(sub) {
			return sub
		}
		if in := inside(sub, found); in != 0 {
			return in
		}
	}
	return 0
}

// web is the web view Quick Look shows a document of Word's, Excel's or iWork's in,
// none for one it draws itself.
func (l *lookView) web() id {
	return inside(l.view, func(v id) bool { return is(v, "WKWebView") })
}

// Ready reports whether Quick Look drew the file. Until it read it there is nothing
// in its container, or what turns as it reads one that takes long.
func (l *lookView) Ready() bool {
	box := l.view.Send(sel("subviews")).Send(sel("firstObject"))
	if l.drawn() == 0 || inside(box, func(v id) bool { return is(v, "NSProgressIndicator") }) != 0 {
		return false
	}
	web := l.web()
	return web == 0 || !objc.Send[bool](web, sel("isLoading"))
}

// drawn is the view in Quick Look's that has the file, none until it read it.
func (l *lookView) drawn() id {
	return l.view.Send(sel("subviews")).Send(sel("firstObject")).Send(sel("subviews")).Send(sel("firstObject"))
}

func (l *lookView) Picture(done func(shot)) {
	web := l.web()
	of := web
	if web == 0 {
		of = l.drawn() // without the scroll bars, which lie around it and show a while
	}
	if of == 0 {
		done(shot{})
		return
	}
	on := objc.Send[rect](l.view, sel("convertRect:fromView:"), bounds(of), of)
	if !objc.Send[bool](l.view, sel("isFlipped")) {
		on.Y = bounds(l.view).H - on.Y - on.H
	}
	at := ui.Rect{X: float32(on.X), Y: float32(on.Y), W: float32(on.W), H: float32(on.H)}
	if web == 0 {
		done(shot{drawnLayer(of.Send(sel("layer")), on.size, l.dots()), at})
		return
	}
	turn := l.turn
	taken := objc.NewBlock(func(_ objc.Block, pic, fail id) {
		var p shot
		if pic != 0 && turn == l.turn { // it shows the same file still
			if cg := uintptr(pic.Send(sel("CGImageForProposedRect:context:hints:"), unsafe.Pointer(nil), uintptr(0), uintptr(0))); cg != 0 {
				p = shot{pixels(cg), at}
			}
		}
		done(p)
	})
	defer taken.Release()
	web.Send(sel("takeSnapshotWithConfiguration:completionHandler:"), id(0), taken)
}

// dots is how many pixels a point of the view has.
func (l *lookView) dots() float64 {
	return objc.Send[size](l.view, sel("convertSizeToBacking:"), size{1, 1}).W
}

// drawnLayer is what a layer and those in it show, on nothing, as large as of.
func drawnLayer(layer id, of size, dots float64) image.Image {
	w, h := uint(math.Round(of.W*dots)), uint(math.Round(of.H*dots))
	if w == 0 || h == 0 {
		return nil
	}
	img := image.NewRGBA(image.Rect(0, 0, int(w), int(h)))
	space := namedSpace(srgb)
	defer letGo(space)
	ctx := bitmapContext(&img.Pix[0], w, h, 8, uint(img.Stride), space, premultipliedLast|bigEndian)
	if ctx == 0 {
		return nil
	}
	defer letGo(ctx)
	scaleContext(ctx, dots, dots)
	layer.Send(sel("renderInContext:"), ctx)
	return img
}
