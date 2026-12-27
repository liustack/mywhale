package files

import (
	"context"
	"image"
	"image/draw"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// The pictures of files are made as rows come near the screen, a few at a
// time, and kept while there is room. All of it is on the main thread but the
// making.

const (
	hands  = 3        // pictures made at once
	budget = 64 << 20 // bytes of pictures kept, some forty of the largest
)

// frame is one picture of one file in one size.
type frame struct {
	path string
	w, h int // pixels, at most
}

// version is what tells that a file is not the one looked at before.
type version struct {
	size     int64
	modified int64
	seen     uint64 // of a web page, which may be looked at again as it is
}

func (s Sight) version() version { return version{s.Size, s.Modified.UnixNano(), s.seen} }

// shot is a picture made of a file as it was at of. It has none when the
// system could not.
type shot struct {
	of   version
	pic  *ui.Bitmap
	size int // bytes
	used int
}

type order struct {
	frame
	of version
}

// album keeps the pictures of a window. The zero value is empty.
type album struct {
	shots map[frame]*shot
	size  int
	clock int

	busy    int
	pending []*job
	asked   map[order]*job
}

type job struct {
	order
	want  func() bool // whether somebody still waits
	then  []func()
	begun bool
	make  func(ctx context.Context) (*image.RGBA, error)
}

// find gives the picture of a file as it is now. With an unknown sight it is
// the last one made, for a row that comes back to show it at once.
func (a *album) find(f frame, now Sight) (*shot, bool) {
	s := a.shots[f]
	if s == nil || now.Known && s.of != now.version() {
		return nil, false
	}
	a.clock++
	s.used = a.clock
	return s, true
}

// keep puts a picture in, over that of an earlier version of the file, and
// lets go of the ones not seen for longest.
func (a *album) keep(f frame, s *shot) {
	if a.shots == nil {
		a.shots = map[frame]*shot{}
	}
	if was := a.shots[f]; was != nil {
		a.size -= was.size
	}
	a.clock++
	s.used = a.clock
	a.shots[f], a.size = s, a.size+s.size
	for a.size > budget && len(a.shots) > 1 {
		var oldest frame
		for g, t := range a.shots {
			if was := a.shots[oldest]; was == nil || t.used < was.used {
				oldest = g
			}
		}
		a.size -= a.shots[oldest].size
		delete(a.shots, oldest)
	}
}

// ask has a picture made, once for all who want it, and then tells them.
func (k *Peek) ask(o order, alive func() bool, make func(ctx context.Context) (*image.RGBA, error), then func()) {
	a := &k.album
	if j := a.asked[o]; j != nil {
		was := j.want
		j.want, j.then = func() bool { return was() || alive() }, append(j.then, then)
		return
	}
	if a.asked == nil {
		a.asked = map[order]*job{}
	}
	j := &job{order: o, want: alive, then: []func(){then}, make: make}
	a.asked[o] = j
	a.pending = append(a.pending, j)
	k.work()
}

// work makes the next pictures. What scrolled away before its turn is left.
func (k *Peek) work() {
	a, c := &k.album, ui.Current()
	for a.busy < hands && len(a.pending) > 0 {
		j := a.pending[0]
		a.pending = a.pending[1:]
		if !j.want() {
			delete(a.asked, j.order)
			continue
		}
		a.busy++
		k.Beside(func() {
			ctx, cancel := context.WithTimeout(context.Background(), patience)
			defer cancel()
			img, err := j.make(ctx)
			c.Post(func() {
				a.busy--
				delete(a.asked, j.order)
				s := &shot{of: j.of}
				if err == nil {
					s.pic, s.size = ui.NewBitmap(img), len(img.Pix)
				}
				a.keep(j.frame, s)
				for _, fn := range j.then {
					fn()
				}
				k.work()
			})
		})
	}
}

// looking is what shows of a picture: which version of the file, and whether
// it was there from the start.
type looking struct {
	*shot
	atOnce bool
}

// Frame is the room a picture takes, chosen before the picture is there.
type Frame struct {
	p       *Spot
	W, H    float32
	kind    kind
	cropped bool
	raw     Shape
	seen    *ui.Signal[looking]
}

// CanLook reports whether a file is one to show as a picture, going by its
// name and what was found when it was handed over.
func (k *Peek) CanLook(f File) bool {
	if f.Gone || f.Plain {
		return false
	}
	switch kindOf(f.Path) {
	case 0:
		return false
	case web:
		return k.Page != nil && f.Whale != 0
	}
	return k.Draw != nil
}

// Frame keeps room for a picture of the file inside w by h, and sets out to
// fill it. Call it where the file is drawn, for a file CanLook is true of.
func (p *Spot) Frame(w, h float32) *Frame {
	k, c := p.k, ui.Current()
	f := &Frame{p: p, kind: kindOf(p.Path), raw: p.shape(), seen: ui.NewSignal(looking{})}
	f.W, f.H = f.raw.within(w, h)
	f.cropped = f.raw.framed() != f.raw
	// What is cropped is made as large as it would be whole, up to what a
	// thumbnail may be.
	askW, askH := f.W, f.H
	if f.cropped {
		askW, askH = max(askW, f.H*f.raw.W/f.raw.H), max(askH, f.W*f.raw.H/f.raw.W)
	}
	// A picture from the album is put up right away, which writes seen: in the
	// apply of a watch, never while the row is being made.
	type around struct {
		now   Sight
		scale float32
	}
	first := true
	ui.Watch(func() around { return around{p.now.Get(), c.Scale().Get()} }, func(seen, _ around) {
		now, scale := seen.now, seen.scale
		atOnce := first
		first = false
		if now.Known && (!now.Here || now.Runs) {
			f.seen.Set(looking{})
			return
		}
		at := min(scale, mostPixels/max(askW, askH))
		name := frame{p.Local(), int(askW * at), int(askH * at)}
		show := func(atOnce bool) bool {
			s, ok := k.album.find(name, p.now.Peek())
			if ok && f.seen.Peek().shot != s {
				f.seen.Set(looking{s, atOnce})
			}
			return ok
		}
		if show(atOnce) || !now.Known {
			return
		}
		o := order{name, now.version()}
		k.ask(o, func() bool { return k.spots[p] }, func(ctx context.Context) (*image.RGBA, error) {
			if f.kind == web {
				return k.pictured(p.File, o.of)
			}
			img, err := k.Draw(ctx, name.path, askW, askH, at)
			if err != nil {
				return nil, err
			}
			return f.crop(img), nil
		}, func() {
			if k.spots[p] && p.now.Peek().version() == o.of {
				show(false)
			}
		})
	})
	return f
}

// Paint draws the room and, once it is there, the picture in it, whole and
// never stretched. A narrow place makes the room smaller in both directions.
func (f *Frame) Paint(look ...st.Attr) ui.Element {
	box := ui.Box().AccessHidden(true).Style(st.Width(f.W), st.MaxWidth(st.Fill), st.AspectRatio(f.W/f.H), st.Position(st.Relative), st.Overflow(st.Clip),
		st.Background(theme.Group), st.BorderWidth(theme.Hairline), st.BorderColor(theme.PaperEdge)).Style(look...)
	at := float32(0)
	if s := f.seen.Peek(); s.shot != nil && s.atOnce {
		at = 1
	}
	in := ui.NewAnimated(at, theme.Reveal)
	fill := st.Of(st.Position(st.Absolute), st.Insets(0))
	box.Children(func() {
		ui.DynamicOn(func() *ui.Bitmap {
			if s := f.seen.Get(); s.shot != nil {
				return s.pic
			}
			return nil
		}, func(pic *ui.Bitmap) {
			if pic == nil {
				return
			}
			in.Set(1)
			fit := ui.ScaleDown
			if w, h := ui.ImageSize(pic); w >= f.W && alike(w, h, f.W, f.H) {
				fit = ui.Cover // the same but for a pixel, which would show as a line
			}
			ui.Box().Style(fill, ui.LiveOpacity(in)).Children(func() {
				ui.Image(pic).Fit(fit).AccessHidden(true).Style(st.Width(st.Fill), st.Height(st.Fill))
				if f.kind == film {
					ui.Box().Style(fill, st.Align(st.Center), st.Justify(st.Center)).Children(func() { kit.PlayMark(min(f.W, f.H)) })
				}
			})
		})
	})
	f.p.face(box)
	return box
}

// mostPixels is the longest side a picture is asked for in.
const mostPixels = 4096

// Shows reports whether the room is still kept: until the system says that
// there is nothing to see, or the file is gone or turns out to run.
func (f *Frame) Shows() bool {
	if now := f.p.now.Get(); f.p.Missing() || now.Runs {
		return false
	}
	s := f.seen.Get()
	return s.shot == nil || s.pic != nil
}

// alike says two shapes are one, but for the rounding to pixels.
func alike(w, h, x, y float32) bool { r := w * y / (h * x); return r > 0.97 && r < 1.03 }

// crop keeps the start of a picture too long for its room, so that the rest
// takes no memory.
func (f *Frame) crop(img *image.RGBA) *image.RGBA {
	at := img.Bounds()
	w, h := float32(at.Dx()), float32(at.Dy())
	if !f.cropped || !alike(w, h, f.raw.W, f.raw.H) {
		return img
	}
	part := image.Rect(0, 0, int(min(w, h*f.W/f.H)), int(min(h, w*f.H/f.W)))
	out := image.NewRGBA(part)
	draw.Draw(out, part, img, at.Min, draw.Src)
	return out
}
