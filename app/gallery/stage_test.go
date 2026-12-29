package gallery

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	_ "github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// The stage in a Tester, with kinds of files that stand in for the system's:
// a picture is a still and nothing more, a document has a view of the
// system's, which counts itself, and a broken file has neither.
type room struct {
	*ui.Tester
	t      *testing.T
	c      *ui.Context
	v      *Viewer
	views  map[*standIn]bool // the views of the system's alive
	made   int
	opened []string
	mu     sync.Mutex
	tapes  []*tape       // the videos' views made
	books  []*book       // the PDFs' views made
	webs   []*web        // the web pages read
	whole  bool          // the file being written is whole
	asked  []int         // the pixels the photos' stills were asked for, the strip's too
	wait   chan struct{} // closed as the photos' stills may come
	frames int           // drawn so far
	// measuring is closed as the photos may be measured.
	measuring chan struct{}
}

// pageAsks are the pixels the photos' stills were asked for by their pages,
// the strip's thumbnails aside.
func (r *room) pageAsks() []int {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []int
	for _, px := range r.asked {
		if px != int(theme.GridCell*2) {
			out = append(out, px)
		}
	}
	return out
}

type standIn struct {
	r       *room
	shows   string
	cleared int // how many frames there were as it last let go of its file
}

func (f *standIn) NativeView() uintptr    { return 0 }
func (f *standIn) Show(path string) error { f.shows = path; return nil }
func (f *standIn) Clear()                 { f.shows, f.cleared = "", f.r.frames }
func (f *standIn) Close()                 { delete(f.r.views, f) }

// tape is a video's view that plays nothing, and tells what it was asked.
type tape struct {
	standIn
	on bool
	at time.Duration
}

func (t *tape) Playing() bool                      { return t.on }
func (t *tape) Play()                              { t.on = true }
func (t *tape) Pause()                             { t.on = false }
func (t *tape) At() (time.Duration, time.Duration) { return t.at, time.Minute }
func (t *tape) Seek(at time.Duration)              { t.at = at }
func (t *tape) Close()                             { delete(t.r.views, &t.standIn) }

// book is a PDF's view: it says which page shows, and tells what it was
// asked to find and how to zoom.
type book struct {
	standIn
	at, of       int
	finds        []string
	ends, actual int
	zooms        []int
	slides       bool
}

func (b *book) Paging() (int, int) { return b.at, b.of }
func (b *book) Find(text string, way int) (int, int) {
	b.finds = append(b.finds, fmt.Sprint(text, " ", way))
	if text == "" {
		return 0, 0
	}
	if text == "鲸" {
		return 1, 3
	}
	return 100, 3000
}
func (b *book) EndFind()            { b.ends++ }
func (b *book) ZoomBy(way int)      { b.zooms = append(b.zooms, way) }
func (b *book) ActualSize()         { b.actual++ }
func (b *book) Slides(float64) bool { return b.slides }
func (b *book) Close()              { delete(b.r.views, &b.standIn) }
func (b *book) Keep() any           { return b.at }
func (b *book) Restore(v any)       { b.at = v.(int) }
func (b *book) Clear()              { b.standIn.Clear(); b.at = 1 }

const width, height = 800, 600

// A picture of 600 by 400 pixels: 300 by 200 points, at the room's scale.
func picture(string, int) (image.Image, error) {
	img := image.NewRGBA(image.Rect(0, 0, 600, 400))
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	return img, nil
}

// window is a screenshot of a window, 3164 by 1800 pixels, as large as px on
// its longer side: light, in a dark line a pixel thin, with the corners one
// sees through, as the window's are.
func window(_ string, px int) (image.Image, error) {
	w, h := px, int(math.Round(float64(px)*1800/3164))
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{250, 250, 250, 0xff}
			if x == 0 || y == 0 || x == w-1 || y == h-1 {
				c = color.RGBA{60, 60, 60, 0xff}
			}
			img.SetRGBA(x, y, c)
		}
	}
	for _, p := range []image.Point{{0, 0}, {w - 1, 0}, {0, h - 1}, {w - 1, h - 1}} {
		img.SetRGBA(p.X, p.Y, color.RGBA{})
	}
	return img, nil
}

// measure is the picture's: 600 by 400 pixels at 144 dots an inch.
func measure(string) (Measure, error) { return Measure{W: 300, H: 200, Pixels: 600}, nil }

// hue is the color of a picture named so, "0.hue" to "7.hue": none is near another's,
// nor any of the page's.
func hue(path string) color.RGBA {
	n := filepath.Base(path)[0] - '0'
	on := func(bit uint8) uint8 {
		if n>>bit&1 != 0 {
			return 240
		}
		return 60
	}
	c := color.RGBA{on(0), on(1), on(2), 0xff}
	if n == 0 || n == 7 { // the grays
		c = color.RGBA{240, 60 + n*20, 150, 0xff}
	}
	return c
}

var errBroken = errors.New("broken")

func (r *room) kind(path string) Kind {
	switch filepath.Ext(path) {
	case ".png":
		return Kind{Name: "picture", Measure: measure, Still: picture}
	case ".night": // a picture as dark as the page's ground in dark mode
		return Kind{Name: "night", Measure: measure, Still: func(string, int) (image.Image, error) {
			img := image.NewRGBA(image.Rect(0, 0, 600, 400))
			for i := range img.Pix {
				img.Pix[i] = 0x1e
				if i%4 == 3 {
					img.Pix[i] = 0xff
				}
			}
			return img, nil
		}}
	case ".hue": // a picture of one color, its own: see hue
		return Kind{Name: "hue", Measure: measure, Still: func(path string, _ int) (image.Image, error) {
			img, c := image.NewRGBA(image.Rect(0, 0, 600, 400)), hue(path)
			for i := 0; i < len(img.Pix); i += 4 {
				copy(img.Pix[i:], []uint8{c.R, c.G, c.B, 0xff})
			}
			return img, nil
		}}
	case ".jpg", ".gif":
		// A photo of 3200 by 2400 pixels at 144 dots an inch, which says
		// what it was asked for; the gif has pixels one sees through.
		clear := filepath.Ext(path) == ".gif"
		return Kind{Name: "picture", Measure: func(string) (Measure, error) {
			r.mu.Lock()
			measuring := r.measuring
			r.mu.Unlock()
			if measuring != nil {
				<-measuring
			}
			return Measure{W: 1600, H: 1200, Pixels: 3200, Clear: clear}, nil
		}, Still: func(_ string, px int) (image.Image, error) {
			r.mu.Lock()
			r.asked = append(r.asked, px)
			wait := r.wait
			r.mu.Unlock()
			if wait != nil {
				<-wait
			}
			img := image.NewRGBA(image.Rect(0, 0, px, px*3/4))
			if !clear {
				for i := range img.Pix {
					img.Pix[i] = 0xff
				}
			}
			return img, nil
		}}
	case ".shot": // a screenshot of a window: see window
		return Kind{Name: "picture", Measure: func(string) (Measure, error) {
			return Measure{W: 1582, H: 900, Pixels: 3164, Clear: true}, nil
		}, Still: window}
	case ".mov":
		still := func(path string, px int) (image.Image, error) {
			r.mu.Lock()
			wait := r.wait
			r.mu.Unlock()
			if wait != nil {
				<-wait
			}
			return picture(path, px)
		}
		return Kind{Name: "film", Measure: func(string) (Measure, error) { return Measure{W: 640, H: 360, Pixels: 640}, nil }, Still: still, Live: func(s.Color) Live {
			f := &tape{standIn: standIn{r: r}}
			r.views[&f.standIn] = true
			r.made++
			r.tapes = append(r.tapes, f)
			return f
		}}
	case ".pdf":
		return Kind{Name: "pdf", Measure: func(string) (Measure, error) { return Measure{W: 612, H: 792, Pages: 3, Tall: 3 * 792}, nil },
			Place: column, Still: picture, Paper: true, Live: func(s.Color) Live {
				b := &book{standIn: standIn{r: r}, at: 2, of: 3}
				r.views[&b.standIn] = true
				r.made++
				r.books = append(r.books, b)
				return b
			}}
	case ".docx":
		return Kind{Name: "office", Still: picture, Paper: true, Plain: true, Live: func(s.Color) Live {
			f := &standIn{r: r}
			r.views[f] = true
			r.made++
			return f
		}}
	case ".part":
		return Kind{Name: "picture", Measure: func(string) (Measure, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			if !r.whole {
				return Measure{}, errWriting
			}
			return Measure{W: 300, H: 200, Pixels: 600}, nil
		}, Still: picture}
	case ".html":
		return Kind{Name: "web", Whole: true, Still: picture, Read: func(path string) (Page, error) { return r.web(path), nil }}
	case ".md", ".csv", ".txt", ".zip", ".xyz", ".mp3":
		return System(path)
	case ".bad":
		return Kind{Name: "broken", Still: func(string, int) (image.Image, error) { return nil, errBroken }}
	}
	return Kind{Name: "document", Still: picture, Paper: true, Live: func(s.Color) Live {
		f := &standIn{r: r}
		r.views[f] = true
		r.made++
		return f
	}}
}

func enter(t *testing.T, trial Trial) *room {
	t.Helper()
	r := &room{t: t, views: map[*standIn]bool{}}
	r.v = NewViewer(Options{Kinds: r.kind, Trial: trial, Open: func(p string) error { r.opened = append(r.opened, p); return nil }})
	r.Tester = ui.NewTesterWith(func() {
		r.c = ui.Current()
		theme.Apply(r.c)
		_ = locales.ChatLabel() // as the app's window, it is made anew as the language changes
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative)).Children(func() {
			ui.Text("the talk")
			ui.AfterFrame(func() { r.frames++ })
			r.v.View()
		})
	}, width, height, ui.TesterOptions{})
	r.SetLocale("zh-CN")
	r.SetScale(2)
	r.Advance(time.Second)
	t.Cleanup(func() {
		// No read outside a binding, no write as a view is made.
		for what, got := range map[string][]string{"untracked": r.Untracked(), "owned writes": r.OwnedWrites(), "static effects": r.StaticEffects(), "disposed memos": r.DisposedMemos()} {
			for _, at := range got {
				if strings.Contains(at, "mywhale") {
					t.Errorf("%s: %s", what, at)
				}
			}
		}
		r.Close()
	})
	return r
}

// settle lets the stills made beside the window come, and the window draw
// them.
func (r *room) settle() {
	for range 20 {
		time.Sleep(2 * time.Millisecond)
		r.Advance(50 * time.Millisecond)
	}
}

// until lets what is made beside the window come until ok, a few seconds at
// most: the race detector makes it slow. The window's clock stands still.
func (r *room) until(what string, ok func() bool) {
	r.t.Helper()
	for end := time.Now().Add(10 * time.Second); !ok(); {
		if time.Now().After(end) {
			r.t.Fatalf("waited in vain for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
		r.Frame()
	}
}

func (r *room) do(fn func()) {
	r.c.Post(fn)
	r.Advance(time.Second)
}

// post runs fn as a handler of the window does, and draws a frame.
func (r *room) post(fn func()) {
	r.c.Post(fn)
	r.Frame()
}

func (r *room) show(paths []string, at int, from func(int) (ui.Rect, bool)) *sitting {
	r.do(func() { r.v.Show(paths, at, from) })
	r.settle()
	return r.v.now.Peek()
}

// on is where the point p of the stage is in the window.
func (r *room) on(p ui.Point) ui.Point {
	o := r.v.now.Peek().origin()
	return ui.Point{X: p.X + o.X, Y: p.Y + o.Y}
}

// beside is a point of the stage beside the file, at its left.
func (r *room) beside() ui.Point {
	return r.on(ui.Point{X: 4, Y: ui.Untrack(r.v.now.Peek().area).Height / 2})
}

func (r *room) at() int {
	sit := r.v.now.Peek()
	if sit == nil {
		r.t.Fatal("the gallery is closed")
	}
	return sit.at.Peek()
}

func written(t *testing.T, names ...string) []string {
	t.Helper()
	dir, out := t.TempDir(), []string(nil)
	for _, n := range names {
		p := filepath.Join(dir, n)
		if err := os.WriteFile(p, []byte("1"), 0o600); err != nil {
			t.Fatal(err)
		}
		out = append(out, p)
	}
	return out
}

func five(t *testing.T) []string {
	return written(t, "甲.png", "乙.docx", "丙.png", "丁.pdf", "戊.png")
}

// The arrows turn and stop at the ends, held down they go on, and Escape
// and Space close. The Space that opened it, still down, does not.
func TestKeysOfTheGallery(t *testing.T) {
	r := enter(t, Trial{})
	paths := five(t)
	for _, key := range []ui.Key{ui.KeyEscape, ui.KeySpace} {
		r.show(paths, 0, nil)
		r.Key(0, ui.KeyLeft)
		if r.at() != 0 {
			t.Errorf("before the first, the arrow went to %d", r.at())
		}
		r.Key(0, ui.KeyRight)
		r.Key(0, ui.KeyRight)
		r.Key(0, ui.KeyLeft)
		if r.at() != 1 {
			t.Errorf("the arrows went to %d, want 1", r.at())
		}
		r.KeyRepeat(0, ui.KeyRight)
		r.KeyRepeat(0, ui.KeyRight)
		r.KeyRepeat(0, ui.KeyRight)
		r.KeyRepeat(0, ui.KeyRight)
		r.KeyRelease(0, ui.KeyRight)
		if r.at() != 4 {
			t.Errorf("held down, the arrow went to %d, want the last", r.at())
		}
		r.KeyRepeat(0, ui.KeySpace)
		r.Advance(time.Second)
		if !r.v.Showing() {
			t.Fatal("the Space still down from opening it closed it")
		}
		r.Key(0, key)
		r.Advance(time.Second)
		if r.v.now.Peek() != nil || r.HasText("甲.png") {
			t.Errorf("%v did not close it", key)
		}
	}
}

// Two fingers move the files 1:1 sideways, and the files settle where they
// were thrown: on to the next past half the way, or with a flick, back
// otherwise. Up and down is not the stage's, and past the ends the files
// give way less and come back.
func TestTwoFingersTurn(t *testing.T) {
	r := enter(t, Trial{})
	r.show(five(t), 1, nil)
	sit := r.v.now.Peek()
	stride := sit.stride()
	mid := ui.Point{X: width / 2, Y: height / 2}
	swipe := func(dx, dy float32, steps int, gap time.Duration) {
		r.SendScroll(mid, ui.ScrollEvent{Precise: true, Phase: ui.ScrollBegan})
		for range steps {
			r.Advance(gap)
			r.SendScroll(mid, ui.ScrollEvent{Precise: true, Phase: ui.ScrollMoved, DX: dx / float32(steps), DY: dy / float32(steps)})
		}
		r.SendScroll(mid, ui.ScrollEvent{Precise: true, Phase: ui.ScrollEnded})
		r.SendScroll(mid, ui.ScrollEvent{Precise: true, Momentum: true, DX: dx / float32(steps)})
		r.Advance(time.Second)
	}
	// Following the fingers, the files move as far as they do.
	r.SendScroll(mid, ui.ScrollEvent{Precise: true, Phase: ui.ScrollBegan})
	r.SendScroll(mid, ui.ScrollEvent{Precise: true, Phase: ui.ScrollMoved, DX: 100})
	if got, want := sit.pos.Peek(), 1+100/stride; abs(got-want) > 0.001 {
		t.Errorf("100 points to the side moved the files to %v, want %v", got, want)
	}
	r.SendScroll(mid, ui.ScrollEvent{Precise: true, Phase: ui.ScrollEnded})
	r.Advance(time.Second)
	if r.at() != 1 {
		t.Errorf("slowly an eighth of the way, it went to %d", r.at())
	}
	swipe(0.6*stride, 0, 30, 30*time.Millisecond)
	if r.at() != 2 {
		t.Errorf("slowly past half the way, it went to %d, want 2", r.at())
	}
	swipe(-0.2*stride, 0, 4, 8*time.Millisecond)
	if r.at() != 1 {
		t.Errorf("a flick back went to %d, want 1", r.at())
	}
	swipe(3*stride, 0, 10, 8*time.Millisecond)
	if r.at() != 2 {
		t.Errorf("thrown far, it went to %d: one file at most", r.at())
	}
	// Pulled aside and back quickly, then held still: lifted, the fingers
	// throw nothing.
	r.SendScroll(mid, ui.ScrollEvent{Precise: true, Phase: ui.ScrollBegan})
	for _, dx := range []float32{0.3 * stride, -0.3 * stride} {
		for range 3 {
			r.Advance(8 * time.Millisecond)
			r.SendScroll(mid, ui.ScrollEvent{Precise: true, Phase: ui.ScrollMoved, DX: dx / 3})
		}
		r.Advance(300 * time.Millisecond)
	}
	r.SendScroll(mid, ui.ScrollEvent{Precise: true, Phase: ui.ScrollEnded})
	r.Advance(time.Second)
	if r.at() != 2 {
		t.Errorf("held still where it was, it went to %d", r.at())
	}
	swipe(30, 300, 10, 16*time.Millisecond)
	if r.at() != 2 || sit.pos.Peek() != 2 {
		t.Errorf("up and down moved the files to %v", sit.pos.Peek())
	}
	r.do(func() { sit.go_(4) })
	r.SendScroll(mid, ui.ScrollEvent{Precise: true, Phase: ui.ScrollBegan})
	r.SendScroll(mid, ui.ScrollEvent{Precise: true, Phase: ui.ScrollMoved, DX: stride})
	if got := sit.pos.Peek(); got <= 4 || got >= 4.5 {
		t.Errorf("pulled a page past the last, it is at %v, want a little past it", got)
	}
	r.SendScroll(mid, ui.ScrollEvent{Precise: true, Phase: ui.ScrollEnded})
	r.Advance(time.Second)
	if r.at() != 4 || sit.pos.Peek() != 4 {
		t.Errorf("let go past the last, it is at %v", sit.pos.Peek())
	}
}

// Only the file that shows and the next one, the way it turns, have views
// of the system's, two of a kind at most, and none stays once it closes.
func TestViewsOfTheSystemAreFewAndGo(t *testing.T) {
	r := enter(t, Trial{})
	paths := written(t, "a.docx", "b.docx", "c.docx", "d.docx", "e.docx", "f.docx")
	sit := r.show(paths, 0, nil)
	live := func() []int {
		var out []int
		for i, l := range sit.pages {
			if l.live.Peek() != nil {
				out = append(out, i)
			}
		}
		slices.Sort(out)
		return out
	}
	if got := live(); !slices.Equal(got, []int{0, 1}) {
		t.Errorf("opened on the first, the views are of %v", got)
	}
	for range 3 {
		r.Key(0, ui.KeyRight)
	}
	r.Advance(2 * time.Second)
	if got := live(); !slices.Equal(got, []int{3, 4}) {
		t.Errorf("turned on to the fourth, the views are of %v", got)
	}
	r.Key(0, ui.KeyLeft)
	r.Advance(2 * time.Second)
	if got := live(); !slices.Equal(got, []int{1, 2}) {
		t.Errorf("turned back to the third, the views are of %v, want the third and the one before", got)
	}
	if len(r.views) > most {
		t.Errorf("%d views of one kind", len(r.views))
	}
	for l := range r.views {
		if l.shows == "" {
			continue
		}
		if l.shows != paths[1] && l.shows != paths[2] {
			t.Errorf("a view shows %s", filepath.Base(l.shows))
		}
	}
	r.Key(0, ui.KeyEscape)
	r.Advance(time.Second)
	if len(r.views) != 0 {
		t.Errorf("closed, %d views of the system's stay", len(r.views))
	}
}

// A file turned from slides off as it was: its view of the system's stays
// until the pages rest, and the next one gets its view then. The one before
// has a view as soon as the fingers pull it in. An Office document has no
// other picture, and would slide as blank paper.
func TestAFileSlidesWithItsView(t *testing.T) {
	r := enter(t, Trial{})
	paths := written(t, "a.docx", "b.docx", "c.docx", "d.docx")
	sit := r.show(paths, 1, nil)
	shows := func(i int) bool {
		f, ok := sit.leafOf(i).live.Peek().(*standIn)
		return ok && f.shows == paths[i]
	}
	r.c.Post(func() { r.v.Turn(1) })
	r.Advance(theme.ControlsIn / 2)
	if sit.pos.Settled() || sit.at.Peek() != 2 {
		t.Fatalf("at %d, at rest %v, want on the way to 2", sit.at.Peek(), sit.pos.Settled())
	}
	if !shows(1) || !shows(2) {
		t.Errorf("on the way, the one turned from has its view %v, the one turned to %v", shows(1), shows(2))
	}
	r.Advance(2 * time.Second)
	if shows(1) || !shows(2) || !shows(3) {
		t.Errorf("at rest, the views are: before %v, at it %v, next %v", shows(1), shows(2), shows(3))
	}
	if len(r.views) > most {
		t.Errorf("%d views of one kind", len(r.views))
	}

	mid := ui.Point{X: width / 2, Y: height / 2}
	r.SendScroll(mid, ui.ScrollEvent{Precise: true, Phase: ui.ScrollBegan})
	r.SendScroll(mid, ui.ScrollEvent{Precise: true, Phase: ui.ScrollMoved, DX: -100})
	r.Advance(100 * time.Millisecond)
	if !shows(2) || !shows(1) {
		t.Errorf("pulled back, the one that shows has its view %v, the one before %v", shows(2), shows(1))
	}
	r.SendScroll(mid, ui.ScrollEvent{Precise: true, Phase: ui.ScrollEnded})
	r.Advance(2 * time.Second)
	if !shows(sit.at.Peek()) || len(r.views) > most {
		t.Errorf("let go, the file has its view %v, of %d", shows(sit.at.Peek()), len(r.views))
	}
}

// The controls go once the pointer rests, unless it rests on them, and come
// back as it moves.
func TestTheControlsHideThemselves(t *testing.T) {
	r := enter(t, Trial{})
	r.post(func() { r.v.Show(five(t), 0, nil) })
	sit := r.v.now.Peek()
	r.Advance(theme.ControlsRest / 2)
	if sit.shown.Peek() != 1 {
		t.Fatal("the controls do not show as it opens")
	}
	r.Advance(theme.ControlsRest + theme.ControlsOut + time.Second)
	if sit.shown.Peek() != 0 {
		t.Errorf("the pointer at rest, the controls are at %v", sit.shown.Peek())
	}
	r.MoveTo(ui.Point{X: width / 2, Y: height / 2})
	r.Advance(theme.ControlsIn + 100*time.Millisecond)
	if sit.shown.Peek() != 1 {
		t.Errorf("the pointer moved, the controls are at %v", sit.shown.Peek())
	}
	r.MoveTo(r.beside())
	r.Advance(theme.ControlsRest + theme.ControlsOut + time.Second)
	if sit.shown.Peek() != 0 {
		t.Errorf("the pointer at rest again, the controls stay at %v", sit.shown.Peek())
	}
	// A click beside the file, the pointer still, has them back, and
	// another takes them away.
	r.ClickAt(r.beside())
	r.Advance(theme.ControlsIn + 100*time.Millisecond)
	if sit.shown.Peek() != 1 || !r.v.Showing() {
		t.Errorf("a click beside the file: the controls at %v, open %v", sit.shown.Peek(), r.v.Showing())
	}
	r.ClickAt(r.beside())
	r.Advance(theme.ControlsOut + 100*time.Millisecond)
	if sit.shown.Peek() != 0 {
		t.Errorf("another click beside it: the controls at %v", sit.shown.Peek())
	}
}

// A picture clicked where it shows in its own shape grows out of there, and
// goes back into it, on the springs of the panels. One of another shape, a
// document, or with less motion asked for, fades in and out.
func TestItGrowsOutOfThePlaceOfTheFile(t *testing.T) {
	paths := five(t)
	card := ui.Rect{X: 100, Y: 300, W: 60, H: 40} // 3:2, as the picture
	from := func(r ui.Rect) func(int) (ui.Rect, bool) { return func(int) (ui.Rect, bool) { return r, true } }
	bounds := func(r *room) ui.Rect {
		sit := r.v.now.Peek()
		l := sit.pages[0]
		box := sit.box(l)
		tr := sit.grow(0, box)
		if tr.Scale == 0 {
			tr.Scale = 1
		}
		w, h := box.W*tr.Scale, box.H*tr.Scale
		return ui.Rect{X: box.X + box.W/2 + tr.X - w/2, Y: box.Y + box.H/2 + tr.Y - h/2, W: w, H: h}
	}
	near := func(a, b ui.Rect) bool {
		return abs(a.X-b.X) < 1 && abs(a.Y-b.Y) < 1 && abs(a.W-b.W) < 1 && abs(a.H-b.H) < 1
	}

	r := enter(t, Trial{})
	r.post(func() { r.v.Show(paths, 0, from(card)) })
	sit := r.v.now.Peek()
	for i := 0; !sit.growing.Peek(); i++ {
		if i == 100 {
			t.Fatal("a picture of its shape does not grow out of its place")
		}
		time.Sleep(time.Millisecond) // the still is made beside the window
		r.Frame()
	}
	r.Frame()
	if b := bounds(r); near(b, sit.box(sit.pages[0])) || b.W >= sit.box(sit.pages[0]).W {
		t.Errorf("as it opens, the picture is at %+v, not on its way from %+v", b, card)
	}
	r.Advance(theme.Settle)
	if b := bounds(r); !near(b, sit.box(sit.pages[0])) {
		t.Errorf("opened, the picture is at %+v, want %+v", b, sit.box(sit.pages[0]))
	}
	r.Key(0, ui.KeyEscape)
	r.Frame()
	r.Frame()
	if b := bounds(r); b.W >= sit.box(sit.pages[0]).W {
		t.Errorf("closing, the picture is at %+v, not going back", b)
	}
	r.Advance(theme.Settle + time.Second)
	if r.v.now.Peek() != nil {
		t.Error("it did not close")
	}

	// Opened by fading, turned to another picture: it goes back into the
	// place of that one.
	r = enter(t, Trial{})
	square := ui.Rect{X: 100, Y: 300, W: 40, H: 40}
	r.show(paths, 0, func(i int) (ui.Rect, bool) {
		if i == 2 {
			return card, true
		}
		return square, true
	})
	sit = r.v.now.Peek()
	if sit.growing.Peek() {
		t.Fatal("a picture of another shape grew out of its place")
	}
	r.Key(0, ui.KeyRight)
	r.Key(0, ui.KeyRight)
	r.settle()
	r.Key(0, ui.KeyEscape)
	r.Frame()
	if !sit.growing.Peek() || sit.grower != 2 {
		t.Errorf("turned to the third, it closes growing %v into the place of %d", sit.growing.Peek(), sit.grower)
	}
	r.Advance(theme.Settle + time.Second)

	for name, try := range map[string]struct {
		at    int
		card  ui.Rect
		still bool
	}{
		"another shape": {0, ui.Rect{X: 100, Y: 300, W: 40, H: 40}, false},
		"a document":    {1, card, false},
		"less motion":   {0, card, true},
	} {
		r := enter(t, Trial{})
		r.SetReduceMotion(try.still)
		r.do(func() { r.v.Show(paths, try.at, from(try.card)) })
		sit := r.v.now.Peek()
		r.settle()
		if sit.growing.Peek() {
			t.Errorf("%s grows out of its place", name)
		}
	}
	// Fading takes the stage's light from 0 to 1 on theme.Fade.
	r = enter(t, Trial{})
	r.post(func() { r.v.Show(paths, 1, nil) })
	r.Frame()
	sit = r.v.now.Peek()
	if sit.light.Target() != 1 || sit.light.Peek() == 1 && theme.Fade.Duration > 0 {
		t.Errorf("the stage comes in at %v, headed for %v", sit.light.Peek(), sit.light.Target())
	}
}

// A file that cannot be read says so, and gives the ways out.
func TestAFileThatCannotOpen(t *testing.T) {
	r := enter(t, Trial{})
	paths := written(t, "a.png", "坏了.bad")
	r.show(paths, 1, nil)
	if !r.HasText("打不开「坏了.bad」") {
		t.Fatalf("a broken file says %q", r.Texts())
	}
	if err := r.Click("用默认应用打开"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.opened, []string{paths[1]}) {
		t.Errorf("the way out opened %q", r.opened)
	}
}

// A file that goes while it shows is told of, and one that comes back shows
// again.
func TestAFileThatGoesWhileItShows(t *testing.T) {
	r := enter(t, Trial{})
	paths := five(t)
	r.show(paths, 0, nil)
	const said = "找不到「甲.png」"
	told := func(want bool) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); r.HasText(said) != want; {
			if time.Now().After(end) {
				t.Fatalf("says %q: %v, want %v", said, !want, want)
			}
			time.Sleep(5 * time.Millisecond) // the disk is looked at beside the window
			r.Advance(lookEvery)
		}
	}
	told(false)
	if err := os.Remove(paths[0]); err != nil {
		t.Fatal(err)
	}
	told(true)
	r.Key(0, ui.KeyRight)
	told(false)
}

// Opened while the window is out of sight, the gallery shows in the first
// frame the window draws as it comes back: the file, not a blank stage.
func TestOpenedOutOfSight(t *testing.T) {
	r := enter(t, Trial{})
	r.SetWindowHidden(true)
	r.Advance(time.Second)
	r.c.Post(func() { r.v.Show(five(t), 0, nil) })
	for range 10 {
		time.Sleep(2 * time.Millisecond)
		r.Advance(100 * time.Millisecond)
	}
	r.SetWindowHidden(false)
	r.Frame()
	sit := r.v.now.Peek()
	box := sit.box(sit.pages[0])
	at := r.Image().RGBAAt(int((box.X+box.W/2)*2), int((box.Y+box.H/2)*2))
	if at != (color.RGBA{255, 255, 255, 255}) {
		t.Errorf("the first frame back shows %v in the middle of the picture, want its white", at)
	}
}

// What the user tries before it is settled: a click beside the file and a
// double click on it close, and a mouse's wheel turns.
func TestTheTrials(t *testing.T) {
	r := enter(t, Trial{BlankCloses: true})
	r.show(five(t), 0, nil)
	r.ClickAt(r.beside())
	r.Advance(time.Second)
	if r.v.now.Peek() != nil {
		t.Error("a click beside the file did not close it")
	}

	r = enter(t, Trial{DoubleCloses: true})
	r.show(five(t), 0, nil)
	r.ClickCount(ui.Point{X: width / 2, Y: height / 2}, 1)
	r.Advance(time.Second)
	if !r.v.Showing() {
		t.Fatal("a click on the file closed it")
	}
	r.ClickCount(ui.Point{X: width / 2, Y: height / 2}, 2)
	r.Advance(time.Second)
	if r.v.now.Peek() != nil {
		t.Error("a double click on the file did not close it")
	}

	for _, turns := range []bool{false, true} {
		r = enter(t, Trial{WheelTurns: turns})
		r.show(five(t), 0, nil)
		r.SendScroll(ui.Point{X: width / 2, Y: height / 2}, ui.ScrollEvent{DY: 40})
		r.Advance(time.Second)
		if want := map[bool]int{false: 0, true: 1}[turns]; r.at() != want {
			t.Errorf("with the wheel turning %v, a notch went to %d", turns, r.at())
		}
	}
}

// Every square of the strip shows something of its file: a picture of it
// where there is one, as for what is written in Markdown, a table or text,
// and our icon of it, as anywhere in the app, where there is none, as for an
// archive or a folder, or where none could be made, as of a file that is gone.
func TestTheStripShowsEveryFile(t *testing.T) {
	r := enter(t, Trial{})
	paths := written(t, "甲.png", "笔记.md", "表.csv", "怎么装.txt", "包.zip", "坏.bad")
	folder := filepath.Join(t.TempDir(), "素材.xyz")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	paths = append(paths, folder, filepath.Join(t.TempDir(), "不在了.md"))
	sit := r.show(paths, 0, nil)
	r.until("a square for each", func() bool {
		for i := range paths {
			if sit.thumbOf(i).Peek() == (squared{}) {
				return false
			}
		}
		return true
	})
	for i, want := range []string{"", "", "", "", kit.SymArchive, kit.SymFile, kit.SymFolder, kit.SymText} {
		if got := sit.thumbOf(i).Peek(); got.symbol != want || (got.pic == nil) != (want != "") {
			t.Errorf("%s: the square shows the icon %q and a picture %v, want the icon %q", filepath.Base(paths[i]), got.symbol, got.pic != nil, want)
		}
	}
}

// The head, the strip and the field to talk in come and go with the stage's
// ground: with that gone, none of them may lie on the talk, while a picture is
// still on its way back into its place. So does the overview.
func TestWhatIsAroundTheFileFadesWithTheStage(t *testing.T) {
	const high = 50
	around := func(img *image.RGBA) []uint8 { // the pixels above the stage and under it
		n, foot := img.Rect.Dy(), int(2*(theme.GalleryStrip+high))
		return append(append([]uint8(nil), img.Pix[:int(2*theme.BarHeight)*img.Stride]...), img.Pix[(n-foot)*img.Stride:]...)
	}
	for name, grid := range map[string]bool{"the file": false, "the overview": true} {
		t.Run(name, func(t *testing.T) {
			r := enter(t, Trial{})
			r.v.o.Talk = kit.PageTalk{Foot: func(string, func()) {
				ui.Box().Style(s.Height(high), s.Background(theme.Accent))
			}}
			talk := around(r.Image())
			sit := r.show(five(t), 0, func(int) (ui.Rect, bool) { return ui.Rect{X: 100, Y: 300, W: 60, H: 40}, true })
			if bytes.Equal(talk, around(r.Image())) {
				t.Fatal("nothing is around the file")
			}
			if grid {
				r.do(func() { sit.grid.Set(true) })
				r.settle()
			}
			r.post(sit.leave)
			r.Advance(theme.Fade.Duration + 50*time.Millisecond)
			if r.v.now.Peek() != sit || !sit.growing.Peek() || sit.light.Peek() != 0 {
				t.Fatal("the picture is not on its way back with the ground gone")
			}
			if !bytes.Equal(talk, around(r.Image())) {
				t.Error("with the ground gone, what was around the file still lies on the talk")
			}
			r.Advance(theme.Settle + time.Second)
		})
	}
}
