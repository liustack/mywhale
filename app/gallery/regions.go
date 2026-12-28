package gallery

import (
	"cmp"
	"image"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// In a picture, and on a page of a PDF, one points by marking a part: a drag draws
// a rectangle, a click sets a point. It takes a mode of its own (ToggleMarking), as
// a drag on a PDF chooses its text, and two fingers move what is zoomed in.

// Papered is a view of the system's that tells which part of which page lies
// between two points of it, and shows the marks itself, as only it knows where its
// pages are.
type Papered interface {
	// Under is what lies between two points, from the view's top left, on the
	// page the first is on, false for nothing of it.
	Under(a, b ui.Point) (kit.Patch, bool)
	Mark(all []mark, as inks)
	GoTo(p kit.Patch)
	Push(dx, dy float32)
}

// inks are what a view of the system's draws the marks in: the color of the edges
// and the numbers' ground, that of the figures on it, and how large those are.
type inks struct {
	edge, on s.Color
	figures  float32
}

// mark is a part that shows as marked. n is its number above the field, 0 for one
// that somebody came back to see.
type mark struct {
	n     int
	patch kit.Patch
}

// visited is the part of the file i that somebody came back to see, none when it
// has no width of a whole.
type visited struct {
	i     int
	patch kit.Patch
}

// rubber is the rectangle being drawn, on the stage. It stays until the mark comes.
type rubber struct {
	on   bool
	turn int
	a, b ui.Point
}

func (r rubber) rect() ui.Rect {
	return ui.Rect{X: min(r.a.X, r.b.X), Y: min(r.a.Y, r.b.Y), W: abs(r.a.X - r.b.X), H: abs(r.a.Y - r.b.Y)}
}

// steady is how far a hand moves a click.
const steady = 4

// markable reports whether one can mark a part of a file, as what reads it follows.
func (sit *sitting) markable(l *leaf) bool {
	t := sit.v.o.Talk
	if l == nil || l.kind.Crop == nil || t.Point == nil || l.failed.Get() != nil || !t.CanPoint(sit.paths[l.i]) {
		return false
	}
	if l.kind.Live == nil {
		return l.size.Get().W > 0 && l.still.Get() != nil
	}
	_, ok := l.live.Get().(Papered)
	return ok
}

// CanMark reports whether one can mark a part of the file that shows, Marking
// whether a drag does, and ToggleMarking turns that.
func (v *Viewer) CanMark() bool {
	sit := v.now.Get()
	return sit != nil && !sit.leaving.Get() && sit.markable(sit.pages[sit.at.Get()])
}

func (v *Viewer) Marking() bool { return v.CanMark() && v.now.Get().marking.Get() }

func (v *Viewer) ToggleMarking() {
	if ui.Untrack(v.CanMark) {
		sit := v.now.Peek()
		sit.marking.Set(!sit.marking.Peek())
		sit.root.Focus()
	}
}

// marks are those of the file i, as what reads it follows.
func (sit *sitting) marks(i int) (out []mark) {
	t := sit.v.o.Talk
	if t.Points == nil {
		return nil
	}
	for n, p := range t.Points(sit.paths[i]) {
		if p.Patch != nil {
			out = append(out, mark{n + 1, *p.Patch})
		}
	}
	if m := sit.seen.Get(); m.patch.Width > 0 && m.i == i {
		out = append(out, mark{patch: m.patch})
	}
	return out
}

// overlay is what lies over a file one can mark parts of: the marks, and in the
// mode the field a drag draws on.
func (sit *sitting) overlay(l *leaf) {
	if l.kind.Crop == nil || sit.v.o.Talk.Point == nil {
		return
	}
	// No frame tells of it: the stage may be still by then.
	ui.Watch(func() bool { return sit.rests(l.i) && sit.markable(l) }, func(ready, _ bool) {
		if ready {
			sit.arrive()
		}
	})
	if l.kind.Live == nil {
		ui.Show(func() bool {
			return sit.rests(l.i) && (!sit.growing.Get() || sit.grown.Settled() && sit.grown.Get() > 0)
		}, func() {
			ui.Dynamic(func() {
				for _, m := range sit.marks(l.i) {
					sit.outline(func() ui.Rect { return sit.over1(l, m.patch) }, m.n, m.patch.W == 0 && m.patch.H == 0)
				}
			})
		})
	} else {
		ui.Effect(func() {
			if v, ok := l.live.Get().(Papered); ok {
				t := sit.c.Theme()
				v.Mark(sit.marks(l.i), inks{t.Accent, t.AccentText, theme.Pt(theme.SizeNote)()})
			}
		})
	}
	ui.Show(func() bool { return sit.marking.Get() && sit.rests(l.i) && sit.markable(l) }, func() {
		ui.Box().Label(locales.PointMark()).Style(s.Position(s.Absolute), s.Insets(0), s.Cursor(s.CursorCrosshair)).
			OnPointer(func(ev ui.PointerEvent) { sit.draws(l, ev) }).
			OnScroll(func(ev ui.ScrollEvent) bool { return sit.pushes(l, ev) })
		ui.Show(func() bool { return sit.drawn.Get().on }, func() { sit.outline(func() ui.Rect { return sit.drawn.Get().rect() }, 0, false) })
	})
}

// outline is a marked part on the stage, with its number at its corner. A point is
// its number alone, or a ring without one.
func (sit *sitting) outline(at func() ui.Rect, n int, point bool) {
	half := theme.PointNumber / 2
	box := s.Of(s.Position(s.Absolute), s.BorderWidth(theme.PointEdge), s.BorderColor(theme.Accent))
	switch {
	case !point:
		ui.Box().PassThrough(true).AccessHidden(true).Style(box, s.Radius(theme.RadiusSmall), s.Background(theme.Dropping), s.Dynamic(func() s.Attr {
			r := at()
			return s.Of(s.Left(r.X), s.Top(r.Y), s.Width(r.W), s.Height(r.H))
		}))
	case n == 0:
		ui.Box().PassThrough(true).AccessHidden(true).Style(box, s.Radius(theme.RadiusRound), s.Size(2*half), s.Dynamic(func() s.Attr {
			r := at()
			return s.Of(s.Left(r.X-half), s.Top(r.Y-half))
		}))
	}
	if n > 0 {
		ui.Box().PassThrough(true).AccessHidden(true).Style(s.Position(s.Absolute), s.Dynamic(func() s.Attr {
			r, size := at(), sit.area()
			return s.Of(s.Left(clamp(r.X-half, 0, size.Width-2*half)), s.Top(clamp(r.Y-half, 0, size.Height-2*half)))
		})).Children(func() { kit.PointNumber(func() string { return strconv.Itoa(n) }) })
	}
}

// draws follows the pointer drawing a rectangle.
func (sit *sitting) draws(l *leaf, ev ui.PointerEvent) {
	r, p := sit.drawn.Peek(), ui.Point{X: ev.X, Y: ev.Y}
	switch ev.Kind {
	case ui.PointerPress:
		if ev.Button == 0 {
			sit.seen.Set(visited{})
			sit.hand = true
			sit.drawn.Set(rubber{turn: r.turn + 1, a: p, b: p})
		}
	case ui.PointerMove:
		if sit.hand {
			r.b = p
			r.on = abs(r.a.X-p.X) > steady || abs(r.a.Y-p.Y) > steady
			sit.drawn.Set(r)
		}
	case ui.PointerCancel:
		sit.hand = false
		sit.drawn.Set(rubber{turn: r.turn})
	case ui.PointerRelease:
		if sit.hand {
			sit.hand = false
			sit.marked(l, r)
		}
	}
}

// marked makes a mark of what was drawn, and a picture of it away from the UI
// thread, and puts it above the field.
func (sit *sitting) marked(l *leaf, r rubber) {
	if !r.on {
		r.b = r.a
	}
	patch, ok := sit.between(l, r.a, r.b)
	if !ok {
		sit.drawn.Set(rubber{turn: r.turn})
		return
	}
	path, crop, c, shows := sit.paths[l.i], l.kind.Crop, sit.c, sit.last
	p := kit.Pointed{Path: path}
	if patch.Page > 0 {
		p.Where = locales.PointPage(patch.Page)
	}
	go func() {
		p.Why = cropped(path, &patch, crop)
		if shows.at == l.i && (shows.size != patch.Size || !shows.when.Equal(patch.Changed)) && p.Why == "" {
			p.Why = kit.PointChanged // it was drawn on what the file was before
		}
		p.Patch = &patch
		c.Post(func() {
			if sit.drawn.Peek().turn == r.turn {
				sit.drawn.Set(rubber{turn: r.turn})
			}
			sit.v.o.Talk.Point(path, p)
		})
	}()
}

// cropped notes how the file is, and writes the picture of the part beside.
func cropped(path string, p *kit.Patch, crop func(string, kit.Patch) (image.Image, error)) kit.Unpointed {
	info, err := os.Stat(path)
	if err != nil {
		return kit.PointNoFile
	}
	p.Size, p.Changed = info.Size(), info.ModTime()
	img, err := crop(path, *p)
	if err != nil {
		return kit.PointChanged // it showed a moment ago, and does not read now
	}
	dir, err := os.MkdirTemp("", "mywhale-pointed-") // only the user reads it
	if err != nil {
		return "" // it goes without a picture of it, as one too large does
	}
	to := filepath.Join(dir, "crop.png")
	f, err := os.Create(to)
	if err != nil {
		return ""
	}
	if err := cmp.Or(png.Encode(f, img), f.Close()); err != nil {
		return ""
	}
	p.Crop = to
	return ""
}

// pushes scrolls the pages under the field a drag draws on, which would keep the
// fingers from them.
func (sit *sitting) pushes(l *leaf, ev ui.ScrollEvent) bool {
	v, ok := l.live.Peek().(Papered)
	if !ok {
		return false
	}
	if abs(ev.DY) >= abs(ev.DX) {
		v.Push(0, ev.DY)
		return true
	}
	if w, ok := v.(Sideways); ok && w.Slides(float64(-ev.DX)) {
		v.Push(ev.DX, 0)
		return true
	}
	return false
}

// between is what of a file lies between two points of the stage.
func (sit *sitting) between(l *leaf, a, b ui.Point) (kit.Patch, bool) {
	at := ui.Untrack(func() ui.Rect { return sit.box(l) })
	if v, ok := l.live.Peek().(Papered); ok {
		return v.Under(ui.Point{X: a.X - at.X, Y: a.Y - at.Y}, ui.Point{X: b.X - at.X, Y: b.Y - at.Y})
	}
	dots := l.size.Peek().Dots
	c, z := sit.middle(l), l.z
	on := func(p ui.Point) (x, y float64) {
		k := z.k.Peek()
		return float64(((p.X-c.X-z.x.Peek())/k+c.X-at.X)/at.W) * float64(dots.X), float64(((p.Y-c.Y-z.y.Peek())/k+c.Y-at.Y)/at.H) * float64(dots.Y)
	}
	x0, y0 := on(a)
	x1, y1 := on(b)
	return within(x0, y0, x1, y1, dots.X, dots.Y)
}

// within is the part of something w by h between two corners, on whole numbers,
// false when nothing of it is.
func within(x0, y0, x1, y1 float64, w, h int) (kit.Patch, bool) {
	p := kit.Patch{Width: w, Height: h}
	if x0 == x1 && y0 == y1 {
		p.X, p.Y = int(math.Floor(x0)), int(math.Floor(y0))
		return p, x0 >= 0 && y0 >= 0 && p.X < w && p.Y < h
	}
	cut := func(a, b float64, most int) (from, long int) {
		lo, hi := max(min(a, b), 0), min(max(a, b), float64(most))
		if lo >= hi {
			return 0, 0
		}
		from = int(math.Floor(lo))
		return from, int(math.Ceil(hi)) - from
	}
	p.X, p.W = cut(x0, x1, w)
	p.Y, p.H = cut(y0, y1, h)
	return p, p.W > 0 && p.H > 0
}

// over1 is where a part of a picture lies on the stage, zoomed as it is.
func (sit *sitting) over1(l *leaf, p kit.Patch) ui.Rect {
	at := sit.box(l)
	c := ui.Point{X: at.X + at.W/2, Y: at.Y + at.H/2}
	pose := l.z.pose()
	x := at.X + at.W*float32(p.X)/float32(p.Width)
	y := at.Y + at.H*float32(p.Y)/float32(p.Height)
	return ui.Rect{X: c.X + (x-c.X)*pose.Scale + pose.X, Y: c.Y + (y-c.Y)*pose.Scale + pose.Y,
		W: at.W * float32(p.W) / float32(p.Width) * pose.Scale, H: at.H * float32(p.H) / float32(p.Height) * pose.Scale}
}

// reachMark goes to a marked part in the file that shows, and reports whether it
// shows yet. In a file that changed since, the same place may be of something else:
// nothing is marked in it.
func (sit *sitting) reachMark(l *leaf, p kit.Pointed) bool {
	if !ui.Untrack(func() bool { return sit.markable(l) }) {
		return l.failed.Peek() != nil // it never will
	}
	info, err := os.Stat(sit.paths[l.i])
	if err != nil || info.Size() != p.Patch.Size || !info.ModTime().Equal(p.Patch.Changed) {
		return true
	}
	if v, ok := l.live.Peek().(Papered); ok {
		v.GoTo(*p.Patch)
	} else if l.z.in() {
		sit.zoomBy(0)
	}
	if !slices.ContainsFunc(ui.Untrack(func() []mark { return sit.marks(l.i) }), func(m mark) bool { return m.n > 0 && (kit.Pointed{Patch: &m.patch}).Same(kit.Pointed{Patch: p.Patch}) }) {
		sit.seen.Set(visited{l.i, *p.Patch})
	}
	return true
}

// cropMost is how many pixels the picture of a part has on its longer side at most.
const cropMost = 1024

// cutOut is a part of a picture of the whole, r of all.
func cutOut(whole image.Image, r image.Rectangle, all image.Point) image.Image {
	b := whole.Bounds()
	kx, ky := float64(b.Dx())/float64(all.X), float64(b.Dy())/float64(all.Y)
	from := image.Rect(int(math.Floor(float64(r.Min.X)*kx)), int(math.Floor(float64(r.Min.Y)*ky)), int(math.Ceil(float64(r.Max.X)*kx)), int(math.Ceil(float64(r.Max.Y)*ky))).
		Add(b.Min).Intersect(b)
	out := image.NewRGBA(image.Rect(0, 0, from.Dx(), from.Dy()))
	draw.Draw(out, out.Bounds(), whole, from.Min, draw.Src)
	return out
}

// cropPicture is a part of a picture, from its own pixels.
func cropPicture(path string, p kit.Patch) (image.Image, error) {
	load()
	r := p.Cut()
	k := min(1, float64(cropMost)/float64(max(r.Dx(), r.Dy())))
	whole, err := decoded1(path, int(math.Ceil(float64(max(p.Width, p.Height))*k)))
	if err != nil {
		return nil, err
	}
	return cutOut(whole, r, image.Pt(p.Width, p.Height)), nil
}
