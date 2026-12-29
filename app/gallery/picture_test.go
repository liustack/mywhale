package gallery

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/theme"
)

func near(a, b float32) bool { return math.Abs(float64(a-b)) < 0.01 }

// A photo is measured before anything of it comes: its box is laid out
// then, and the still comes into the same box, as many pixels as the box
// needs on this screen. The spinner comes only if it keeps the stage
// waiting.
func TestAPictureKeepsItsBox(t *testing.T) {
	r := enter(t, Trial{})
	r.wait = make(chan struct{})
	// The strip asks for its thumbnail first, as it may under load, and the
	// photo is measured after.
	r.measuring = make(chan struct{})
	paths := written(t, "照片.jpg")
	r.do(func() { r.v.Show(paths, 0, nil) })
	r.until("the strip's thumbnail", func() bool { r.mu.Lock(); defer r.mu.Unlock(); return len(r.asked) > 0 })
	close(r.measuring)
	sit := r.v.now.Peek()
	l := sit.pages[0]
	r.until("the photo's measure", func() bool { return l.size.Peek().W > 0 })
	f := ui.Untrack(sit.frame)
	box := ui.Untrack(func() ui.Rect { return sit.box(l) })
	if l.still.Peek() != nil || box.W >= f.W && box.H >= f.H {
		t.Fatalf("before the still, the box is %+v in the frame %+v: not the photo's", box, f)
	}
	if !near(box.W/box.H, 4.0/3) {
		t.Errorf("the box is %+v, not of the photo's shape", box)
	}
	if !r.HasText("正在载入") {
		_, ok := r.AccessNamed("正在载入")
		if !ok {
			t.Error("kept waiting past a while, no spinner")
		}
	}
	close(r.wait)
	r.until("the still", func() bool { return l.still.Peek() != nil })
	r.settle()
	if got := ui.Untrack(func() ui.Rect { return sit.box(l) }); got != box {
		t.Errorf("as the still came, the box went from %+v to %+v", box, got)
	}
	want := int(math.Ceil(float64(max(box.W, box.H) * 2)))
	if got := r.pageAsks(); len(got) != 1 || got[0] != want {
		t.Errorf("the page asked for its still at %v pixels, want once at %d: as large as it shows", got, want)
	}
	if _, ok := r.AccessNamed("正在载入"); ok {
		t.Error("the spinner stayed with the still")
	}
	if !l.kept {
		t.Error("the still that drew kept its pixels")
	}
}

// Command-Plus and -Minus zoom a step, Command-0 fits again, Z shows the
// photo at its own size and back, and a double click zooms in and back.
// Zoomed in past the still's pixels, the photo is decoded whole.
func TestZoomingAPicture(t *testing.T) {
	r := enter(t, Trial{})
	r.show(written(t, "照片.jpg", "文稿.docx"), 0, nil)
	sit := r.v.now.Peek()
	l := sit.pages[0]
	r.until("the photo's still", func() bool { return l.still.Peek() != nil })
	k := func() float32 { r.Advance(time.Second); return l.z.k.Peek() }
	if !ui.Untrack(r.v.Zoomable) {
		t.Fatal("a photo does not zoom")
	}
	r.Key(ui.Cmd, ui.KeyEqual)
	if got := k(); !near(got, theme.ZoomStep) {
		t.Errorf("Command-Plus zoomed %v, want %v", got, theme.ZoomStep)
	}
	r.Key(ui.Cmd, ui.KeyMinus)
	r.Key(ui.Cmd, ui.KeyMinus)
	if got := k(); got != 1 {
		t.Errorf("zoomed out past the fit, it is %v", got)
	}
	r.Key(ui.Cmd, ui.KeyEqual)
	r.Key(ui.Cmd, ui.Key0)
	if got := k(); got != 1 || l.z.x.Peek() != 0 || l.z.y.Peek() != 0 {
		t.Errorf("Command-0 left it %v, moved %v, %v", got, l.z.x.Peek(), l.z.y.Peek())
	}
	own := sit.actual(l)
	if own <= 1 {
		t.Fatalf("the photo shows at %v of its own size, fitted: too small a test", 1/own)
	}
	r.MoveTo(ui.Point{X: width / 2, Y: height / 2})
	r.Key(0, ui.KeyZ)
	if got := k(); !near(got, own) {
		t.Errorf("Z zoomed %v, want its own size %v", got, own)
	}
	// The page asks beside the window, so it may be a while after the key.
	r.until("a sharper still", func() bool { return len(r.pageAsks()) > 1 })
	if asked := r.pageAsks(); len(asked) != 2 || asked[1] != 3200 {
		t.Errorf("zoomed in to its own size, the still was asked for %v pixels, want all 3200 once, after the fit", asked)
	}
	r.Key(0, ui.KeyZ)
	if got := k(); got != 1 {
		t.Errorf("Z again went to %v, want back to the fit", got)
	}
	p := ui.Point{X: width / 2, Y: height / 2}
	r.ClickCount(p, 2)
	if got := k(); !near(got, theme.ZoomDouble) {
		t.Errorf("a double click zoomed %v, want %v", got, theme.ZoomDouble)
	}
	r.ClickCount(p, 2)
	if got := k(); got != 1 {
		t.Errorf("a double click again went to %v, want back to the fit", got)
	}
	// A document zooms not.
	r.Key(0, ui.KeyRight)
	r.settle()
	if ui.Untrack(r.v.Zoomable) {
		t.Error("a document zooms")
	}
}

// Two fingers pinch a photo around them, past its ends a little, and it
// comes back within them as they lift. Zoomed in, two fingers move it, and
// only from the edge that showed as they touched do they turn.
func TestPinchingAndMovingAPicture(t *testing.T) {
	r := enter(t, Trial{})
	r.show(written(t, "甲.png", "照片.jpg", "乙.png"), 1, nil)
	sit := r.v.now.Peek()
	l := sit.pages[1]
	z := l.z
	mid := r.on(sit.middle(l))
	r.PinchPhase(mid, 1, ui.ScrollBegan)
	r.PinchPhase(mid, 2, ui.ScrollMoved)
	if got := z.k.Peek(); !near(got, 2) {
		t.Errorf("fingers twice as far apart zoomed %v", got)
	}
	r.PinchPhase(mid, 1, ui.ScrollEnded)
	r.Advance(time.Second)
	if got := z.k.Peek(); !near(got, 2) {
		t.Errorf("lifted, it went to %v, want to stay at 2", got)
	}
	r.PinchPhase(mid, 1, ui.ScrollBegan)
	r.PinchPhase(mid, 0.1, ui.ScrollMoved)
	if got := z.k.Peek(); got >= 1 || got <= 1-theme.ZoomGive {
		t.Errorf("pinched to a twentieth, it is %v: it gives a little below the fit", got)
	}
	r.PinchPhase(mid, 1, ui.ScrollEnded)
	r.Advance(time.Second)
	if got := z.k.Peek(); got != 1 {
		t.Errorf("lifted below the fit, it went to %v", got)
	}
	most := sit.most(l)
	r.PinchPhase(mid, 1, ui.ScrollBegan)
	r.PinchPhase(mid, most*4, ui.ScrollMoved)
	if got := z.k.Peek(); got <= most || got >= most*(1+theme.ZoomGive) {
		t.Errorf("pinched past the most, it is %v", got)
	}
	r.PinchPhase(mid, 1, ui.ScrollEnded)
	r.Advance(time.Second)
	if got := z.k.Peek(); !near(got, most) {
		t.Errorf("lifted past the most, it went to %v, want %v", got, most)
	}
	// Around the fingers: the point under them stays.
	r.Key(ui.Cmd, ui.Key0)
	r.Advance(time.Second)
	off := ui.Point{X: mid.X + 100, Y: mid.Y + 50}
	r.PinchPhase(off, 1, ui.ScrollBegan)
	r.PinchPhase(off, 2, ui.ScrollMoved)
	if x, y := z.x.Peek(), z.y.Peek(); !near(x, -100) || !near(y, -50) {
		t.Errorf("zoomed twice around a point 100, 50 off the middle, it moved %v, %v, want -100, -50", x, y)
	}
	r.PinchPhase(off, 1, ui.ScrollEnded)
	r.Advance(time.Second)

	// Moved by two fingers, and not turned.
	drag := func(dx, dy float32) {
		r.SendScroll(mid, ui.ScrollEvent{Precise: true, Phase: ui.ScrollBegan})
		for range 10 {
			r.Advance(16 * time.Millisecond)
			r.SendScroll(mid, ui.ScrollEvent{Precise: true, Phase: ui.ScrollMoved, DX: dx / 10, DY: dy / 10})
		}
		r.SendScroll(mid, ui.ScrollEvent{Precise: true, Phase: ui.ScrollEnded})
		r.Advance(time.Second)
	}
	x0 := z.x.Peek()
	drag(40, 0)
	if r.at() != 1 || !near(z.x.Peek(), x0-40) {
		t.Errorf("40 points sideways, zoomed in, it went to file %d, moved from %v to %v", r.at(), x0, z.x.Peek())
	}
	lo, hi := sit.limits(l, z.k.Peek())
	// To the left edge, and on: it gives less and less, and comes back.
	r.SendScroll(mid, ui.ScrollEvent{Precise: true, Phase: ui.ScrollBegan})
	r.SendScroll(mid, ui.ScrollEvent{Precise: true, Phase: ui.ScrollMoved, DX: -4000})
	if got := z.x.Peek(); got <= hi.X || got >= hi.X+width {
		t.Errorf("pulled 4000 points, past its left edge at %v it went to %v", hi.X, got)
	}
	r.SendScroll(mid, ui.ScrollEvent{Precise: true, Phase: ui.ScrollEnded})
	r.Advance(time.Second)
	if r.at() != 1 || !near(z.x.Peek(), hi.X) {
		t.Errorf("pushed past its left edge, it went to file %d, at %v, want %v", r.at(), z.x.Peek(), hi.X)
	}
	drag(-0.6*sit.stride(), 0) // from the edge that showed: a turn
	if r.at() != 0 {
		t.Errorf("pushed on from the edge that showed, it went to file %d, want 0", r.at())
	}
	_ = lo
}

// The squares lie under a picture one sees through, light or dark as the
// menu says.
func TestSquaresUnderAClearPicture(t *testing.T) {
	r := enter(t, Trial{})
	r.show(written(t, "透明.gif"), 0, nil)
	sit := r.v.now.Peek()
	l := sit.pages[0]
	b := ui.Untrack(func() ui.Rect { return sit.box(l) })
	if !ui.Untrack(r.v.Clear) {
		t.Fatal("a see-through picture is not told so")
	}
	r.Advance(5 * time.Second) // the controls go
	img := r.Image()
	scale := 2
	at := func(x, y float32) [3]uint8 {
		c := img.At(int(x)*scale+1, int(y)*scale+1)
		cr, cg, cb, _ := c.RGBA()
		return [3]uint8{uint8(cr >> 8), uint8(cg >> 8), uint8(cb >> 8)}
	}
	cell := theme.CheckerCell
	x, y := b.X+b.W/2, b.Y+b.H/2
	x, y = x-float32(math.Mod(float64(x-b.X), float64(cell))), y-float32(math.Mod(float64(y-b.Y), float64(cell)))
	one, two := at(x, y), at(x+cell, y)
	if one == two {
		t.Errorf("two squares side by side are both %v", one)
	}
	r.do(r.v.ToggleSquares)
	r.Advance(time.Second)
	img = r.Image()
	if dark := at(x, y); dark[0] >= one[0] && dark[0] >= two[0] {
		t.Errorf("dark squares are %v, the light ones %v and %v", dark, one, two)
	}
}

// A picture one sees through fills its box to the edge, inside the thin
// edge around it: the squares under it show only where it is clear, never
// in a strip between the edge and the picture, which would cut its own thin
// edge into dashes.
func TestAClearPictureFillsItsBox(t *testing.T) {
	r := enter(t, Trial{})
	r.show(written(t, "窗口.shot"), 0, nil)
	sit := r.v.now.Peek()
	b := ui.Untrack(func() ui.Rect { return sit.box(sit.pages[0]) })
	if b.W/b.H < 1.5 {
		t.Fatalf("the box is %v, not as wide as the screenshot", b)
	}
	r.Advance(5 * time.Second) // the controls go
	img := r.Image()
	const scale = 2
	left, right := int(math.Floor(float64(b.X*scale))), int(math.Ceil(float64((b.X+b.W)*scale)))-1
	top, bottom := int((b.Y+b.H/4)*scale), int((b.Y+3*b.H/4)*scale)
	for _, x := range []int{left, left + 1, left + 2, right - 2, right - 1, right} {
		lo, hi := uint8(255), uint8(0)
		for y := top; y < bottom; y++ {
			c := img.RGBAAt(x, y).R
			lo, hi = min(lo, c), max(hi, c)
		}
		if hi-lo > 2 {
			t.Errorf("the column %d of the window, at the picture's side, goes from %d to %d down it: the squares show beside the picture", x, lo, hi)
		}
	}
}

// The still lies over the view of the system's that came under it a while,
// and fades away.
func TestTheStillFadesOffTheView(t *testing.T) {
	r := enter(t, Trial{})
	paths := written(t, "文稿.key")
	r.post(func() { r.v.Show(paths, 0, nil) })
	r.Advance(theme.StillHold / 2)
	sit := r.v.now.Peek()
	l := sit.pages[0]
	if l.live.Peek() == nil {
		t.Fatal("the document has no view")
	}
	if got := l.cover.Peek(); got != 1 {
		t.Errorf("as the view came, the still shows %v over it, want all", got)
	}
	r.settle()
	if l.still.Peek() == nil {
		t.Fatal("the document has no still")
	}
	if got := l.cover.Peek(); got != 0 {
		t.Errorf("a while after, the still shows %v over the view", got)
	}
	r.post(func() { sit.sleep(l) })
	if got := l.cover.Peek(); got != 1 {
		t.Errorf("with its view gone, the still shows %v", got)
	}
}

// The stage waits a while for the still of the file that opened it, to come
// in with it rather than have it come after: no longer, should it be slow.
func TestTheStageWaitsForThePicture(t *testing.T) {
	r := enter(t, Trial{})
	paths := written(t, "照片.jpg")
	r.wait = make(chan struct{})
	r.post(func() { r.v.Show(paths, 0, nil) })
	r.Advance(theme.OpenWait / 2)
	sit := r.v.now.Peek()
	if got := sit.light.Target(); got != 0 {
		t.Errorf("waiting for the still, the stage heads for %v", got)
	}
	r.Advance(theme.OpenWait)
	if got := sit.light.Target(); got != 1 {
		t.Errorf("the still kept it waiting too long, and the stage heads for %v", got)
	}
	close(r.wait)
	r.settle()
	r.do(r.v.Hide)

	r.wait = nil
	r.post(func() { r.v.Show(paths, 0, nil) })
	sit = r.v.now.Peek()
	r.until("the still", func() bool { return sit.pages[0].still.Peek() != nil })
	if got := sit.light.Target(); got != 1 {
		t.Errorf("with the still there, the stage heads for %v", got)
	}
}

// Two fingers going up and down over a picture that fits zoom it around
// the pointer, as a mouse's wheel does, a notch for every 40 points, both
// ways while they stay down. They turn no file.
func TestTwoFingersUpAndDownZoomAPicture(t *testing.T) {
	r := enter(t, Trial{})
	sit := r.show(written(t, "甲.png", "照片.jpg", "乙.png"), 1, nil)
	l := sit.pages[1]
	z := l.z
	off := r.on(sit.middle(l))
	off.X += 100
	r.MoveTo(off)
	r.SendScroll(off, ui.ScrollEvent{Precise: true, Phase: ui.ScrollBegan})
	for range 3 {
		r.Advance(16 * time.Millisecond)
		r.SendScroll(off, ui.ScrollEvent{Precise: true, Phase: ui.ScrollMoved, DY: -wheelLine})
	}
	want := theme.ZoomWheel * theme.ZoomWheel * theme.ZoomWheel
	if got := z.k.Peek(); !near(got, want) {
		t.Errorf("three notches' way up zoomed %v, want %v", got, want)
	}
	if x := z.x.Peek(); !near(x, -100*(want-1)) {
		t.Errorf("zoomed around a point 100 off the middle, it moved %v, want %v", x, -100*(want-1))
	}
	r.SendScroll(off, ui.ScrollEvent{Precise: true, Phase: ui.ScrollMoved, DY: wheelLine})
	if got := z.k.Peek(); !near(got, want/theme.ZoomWheel) {
		t.Errorf("one back down zoomed %v, want %v", got, want/theme.ZoomWheel)
	}
	r.SendScroll(off, ui.ScrollEvent{Precise: true, Phase: ui.ScrollEnded})
	r.SendScroll(off, ui.ScrollEvent{Precise: true, Momentum: true, DY: -wheelLine})
	r.Advance(time.Second)
	if got := z.k.Peek(); !near(got, want/theme.ZoomWheel) || r.at() != 1 {
		t.Errorf("lifted, it went to %v at file %d, want to stay at %v", got, r.at(), want/theme.ZoomWheel)
	}
}
