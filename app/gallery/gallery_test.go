package gallery

import (
	"bytes"
	stdimage "image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// AppKit's views belong to the main thread. The tests run beside it and have
// it do what touches them (onMain). No window is made: the stage stands in a
// view of its own, and nothing shows on the screen.
func init() { runtime.LockOSThread() }

var jobs = make(chan func())

func TestMain(m *testing.M) {
	done := make(chan int)
	go func() { done <- m.Run() }()
	for {
		select {
		case code := <-done:
			os.Exit(code)
		case fn := <-jobs:
			fn()
		}
	}
}

func onMain(fn func()) {
	done := make(chan struct{})
	jobs <- func() { defer close(done); pool(fn) }
	<-done
}

// hall is a gallery without a window: what it posts and waits for runs as the
// test spins its main thread.
type hall struct {
	t      *testing.T
	g      *Gallery
	frame  id // the view it stands in, which counts the keys that come up to it
	posts  chan func()
	timers []*timer
	turns  []int
	went   int
}

type timer struct {
	at time.Time
	fn func()
}

var keysUp int

func init() {
	// Loaded here, as the classes of the test come before the first gallery.
	if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_GLOBAL|purego.RTLD_LAZY); err != nil {
		panic(err)
	}
	if _, err := objc.RegisterClass("MywhaleTestFrame", objc.GetClass("NSView"), nil, nil, []objc.MethodDef{
		{Cmd: objc.RegisterName("keyDown:"), Fn: func(id, objc.SEL, id) { keysUp++ }},
	}); err != nil {
		panic(err)
	}
}

func (h *hall) host() Host {
	return Host{
		Post: func(fn func()) { h.posts <- fn },
		After: func(d time.Duration, fn func()) func() {
			t := &timer{time.Now().Add(d), fn}
			h.timers = append(h.timers, t)
			return func() { t.fn = nil }
		},
		Turning: func() { h.went++ },
		Turned:  func(i int) { h.turns = append(h.turns, i) },
	}
}

func hang(t *testing.T, paths []string, at int) *hall {
	t.Helper()
	h := &hall{t: t, posts: make(chan func(), 100)}
	onMain(func() {
		h.g = Open(paths, at, h.host())
		h.frame = framed("MywhaleTestFrame", rect{size: size{800, 600}})
		h.frame.Send(sel("addSubview:"), h.g.stage)
		place(h.g.stage, rect{size: size{800, 600}})
	})
	h.until("the first page", func() bool { return h.g.begun })
	t.Cleanup(func() {
		onMain(func() { h.g.Close(); h.frame.Send(sel("release")) })
	})
	return h
}

// spin runs the main thread's loop once, with what is due.
func (h *hall) spin() {
	onMain(func() {
		class("NSRunLoop").Send(sel("currentRunLoop")).Send(sel("runUntilDate:"), class("NSDate").Send(sel("dateWithTimeIntervalSinceNow:"), 0.01))
		for {
			select {
			case fn := <-h.posts:
				fn()
				continue
			default:
			}
			break
		}
		due := h.timers
		h.timers = nil
		for _, t := range due {
			if t.fn != nil && time.Now().Before(t.at) {
				h.timers = append(h.timers, t)
			} else if t.fn != nil {
				t.fn()
			}
		}
	})
}

func (h *hall) until(what string, ok func() bool) {
	h.t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); {
		h.spin()
		var is bool
		onMain(func() { is = ok() })
		if is {
			return
		}
	}
	h.t.Fatalf("waited too long for %s", what)
}

func (h *hall) turn(by int) {
	h.t.Helper()
	to := h.g.at + by
	onMain(func() { h.g.Turn(by) })
	h.until("a turn", func() bool { return h.g.at == to && h.g.turning == 0 })
}

// sample writes a few files of every kind. The film has nothing in it a player
// could play, which the pages have to live with too.
func sample(t *testing.T, names ...string) []string {
	t.Helper()
	dir := t.TempDir()
	var out []string
	for i, n := range names {
		var data []byte
		switch filepath.Ext(n) {
		case ".png":
			var b bytes.Buffer
			if err := png.Encode(&b, stdimage.NewGray(stdimage.Rect(0, 0, 300+i, 200))); err != nil {
				t.Fatal(err)
			}
			data = b.Bytes()
		case ".pdf":
			data = []byte(leaflet)
		default:
			data = []byte("one, two\n")
		}
		p := filepath.Join(dir, n)
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		out = append(out, p)
	}
	return out
}

const leaflet = "%PDF-1.4\n1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n2 0 obj\n<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>\nendobj\n" +
	"3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] >>\nendobj\n4 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] >>\nendobj\n" +
	"trailer\n<< /Size 5 /Root 1 0 R >>\n%%EOF\n"

// The pages go in the order the files came in, from the one asked for, and
// stop at both ends.
func TestTurnsInOrder(t *testing.T) {
	h := hang(t, sample(t, "a.png", "b.pdf", "c.mov", "d.csv", "e.png"), 1)
	h.turn(1)
	h.turn(1)
	h.turn(1)
	onMain(func() { h.g.Turn(1) })
	h.spin()
	for range 4 {
		h.turn(-1)
	}
	onMain(func() { h.g.Turn(-1) })
	h.spin()
	if want := []int{1, 2, 3, 4, 3, 2, 1, 0}; !slices.Equal(h.turns, want) {
		t.Errorf("showed %v, want %v", h.turns, want)
	}
	if h.went != 7 {
		t.Errorf("told of %d turns starting, want 7", h.went)
	}
}

// The arrows held down turn one page after another, and never two at once.
func TestTurnsAskedForTogether(t *testing.T) {
	h := hang(t, sample(t, "a.png", "b.png", "c.pdf", "d.png", "e.csv"), 0)
	onMain(func() {
		for range 5 {
			h.g.Turn(1)
		}
		if h.g.turning != 1 {
			t.Errorf("%d pages turn at once", h.g.turning)
		}
	})
	h.until("the turns", func() bool { return h.g.at == 2 && h.g.turning == 0 })
	onMain(func() { h.g.Turn(1); h.g.Turn(1); h.g.Turn(-1) })
	h.until("the last asked for", func() bool { return h.g.at == 2 && h.g.turning == 0 && len(h.turns) == 5 })
}

// The page that shows has the system's view of its kind on its own file, and
// no other page has anything going.
func TestOnlyThePageThatShowsIsAwake(t *testing.T) {
	paths := sample(t, "a.png", "b.pdf", "c.mov", "d.csv", "e.txt")
	h := hang(t, paths, 0)
	for i, want := range []string{"NSScrollView", "PDFView", "AVPlayerView", "QLPreviewView", "QLPreviewView"} {
		if i > 0 {
			h.turn(1)
		}
		onMain(func() {
			p := h.g.showing()
			if !is(p.live, want) || p.at != i || !p.awake {
				t.Errorf("%s shows in %s on the file %d, awake %v", filepath.Base(paths[i]), p.kind, p.at, p.awake)
			}
			for _, o := range h.g.pages {
				if o != p && (o.awake || o.player != 0) {
					t.Errorf("a page of %s stays awake behind %s", o.kind, filepath.Base(paths[i]))
				}
			}
		})
	}
}

// Files far more than pages: NSPageController uses the pages of a kind over,
// and only what is near the page that shows is held.
func TestPagesAreUsedOver(t *testing.T) {
	var names []string
	for i := range 24 {
		names = append(names, string(rune('a'+i))+[]string{".png", ".pdf", ".csv"}[i%3])
	}
	h := hang(t, sample(t, names...), 0)
	for range len(names) - 1 {
		h.turn(1)
	}
	h.until("the stills", func() bool { return h.g.items[21].still != 0 })
	kinds, held := map[kind]int{}, 0
	onMain(func() {
		for _, p := range h.g.pages {
			kinds[p.kind]++
		}
		for _, it := range h.g.items {
			if it.still != 0 || it.doc != 0 {
				held++
			}
		}
	})
	for k, n := range kinds {
		if n > 3 {
			t.Errorf("%d pages of %s for 8 files, want them used over", n, k)
		}
	}
	if held > 5 {
		t.Errorf("%d files are held at the end, want the few near it", held)
	}
}

// A file that went while the gallery is open is a blank page, not a crash, and
// so is one that is not what its name says.
func TestAFileThatIsGone(t *testing.T) {
	paths := sample(t, "a.png", "b.pdf", "c.mov", "d.csv", "e.png")
	if err := os.WriteFile(paths[4], []byte("not a picture"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := hang(t, paths, 0)
	for _, p := range paths[1:4] {
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 4 {
		h.turn(1)
		onMain(func() {
			if p := h.g.showing(); i < 3 && (p.at != -1 || p.awake) {
				t.Errorf("%s is gone, and its page shows the file %d", filepath.Base(paths[i+1]), p.at)
			}
		})
	}
	h.turn(-1)
}

// weak is a pointer of Objective-C's that is 0 once the object is gone.
type weak struct{ at *id }

var (
	keepWeak func(at *id, o id) id
	loadWeak func(at *id) id
)

func weakly(o id) weak {
	if keepWeak == nil {
		purego.RegisterLibFunc(&keepWeak, purego.RTLD_DEFAULT, "objc_initWeak")
		purego.RegisterLibFunc(&loadWeak, purego.RTLD_DEFAULT, "objc_loadWeakRetained")
	}
	w := weak{new(id)}
	keepWeak(w.at, o)
	return w
}

func (w weak) alive() bool {
	o := loadWeak(w.at)
	o.Send(sel("release"))
	return o != 0
}

// Closed, all of it goes: the stage, NSPageController, every page and the
// system's views in them. Opened over and over, nothing adds up.
func TestCloseLetsGoOfEverything(t *testing.T) {
	paths := sample(t, "a.png", "b.pdf", "c.mov", "d.csv")
	names := []string{}
	var held []weak
	for range 4 {
		h := hang(t, paths, 0)
		for range 3 {
			h.turn(1)
		}
		onMain(func() {
			g := h.g
			watch := func(name string, o id) { names, held = append(names, name), append(held, weakly(o)) }
			watch("stage", g.stage)
			watch("NSPageController", g.pc)
			watch("delegate", g.delegate)
			for _, p := range g.pages {
				watch("page of "+string(p.kind), p.view)
				watch("controller of "+string(p.kind), p.vc)
				watch("system's view of "+string(p.kind), p.live)
			}
			g.Close()
			g.Close()
			// What the window does as it lets go (native.Detach).
			h.frame.Send(sel("setSubviews:"), class("NSArray").Send(sel("array")))
		})
	}
	left := func() (out []string) {
		onMain(func() {
			for i, w := range held {
				if w.alive() {
					out = append(out, names[i])
				}
			}
		})
		return out
	}
	h := &hall{t: t, posts: make(chan func(), 1)}
	for end := time.Now().Add(10 * time.Second); len(left()) > 0 && time.Now().Before(end); {
		h.spin()
	}
	if l := left(); len(l) > 0 {
		t.Errorf("%d of %d are still there: %s", len(l), len(held), strings.Join(l, ", "))
	}
	onMain(func() {
		if n := len(galleries) + len(pages); n != 0 || monitor != 0 {
			t.Errorf("%d entries are left, the keys are watched: %v", n, monitor != 0)
		}
	})
}

// Whichever view inside has the keyboard, Escape, Space and the arrows to the
// sides go up to the window. Other keys, chords, and keys pressed elsewhere are
// left alone.
func TestKeysComeBackFromEveryPage(t *testing.T) {
	// Send takes no arguments as narrow as the last two.
	var keyEvent func(cls id, cmd objc.SEL, kind uint, at point, mods uint, when float64, win int, ctx, chars, plain id, again bool, code uint16) id
	purego.RegisterLibFunc(&keyEvent, purego.RTLD_DEFAULT, "objc_msgSend")
	h := hang(t, sample(t, "a.png", "b.pdf", "c.mov", "d.csv"), 0)
	press := func(code uint16, mods uint, first id) bool {
		ev := keyEvent(class("NSEvent"), sel("keyEventWithType:location:modifierFlags:timestamp:windowNumber:context:characters:charactersIgnoringModifiers:isARepeat:keyCode:"),
			keyDown, point{}, mods, 0, 0, 0, str("x"), str("x"), false, code)
		return h.g.takes(ev, first)
	}
	for i := range 4 {
		if i > 0 {
			h.turn(1)
		}
		onMain(func() {
			p := h.g.showing()
			inner := p.live
			if p.kind == paper {
				inner = p.live.Send(sel("documentView"))
			}
			keysUp = 0
			for code := range ours {
				if !press(code, 0, inner) {
					t.Errorf("the key %d stays in the page of %s", code, p.kind)
				}
			}
			if keysUp != len(ours) {
				t.Errorf("%d keys of %d came up from the page of %s", keysUp, len(ours), p.kind)
			}
			if press(125, 0, inner) || press(124, 1<<20, inner) || press(53, 0, h.frame) || press(53, 0, 0) {
				t.Errorf("the page of %s gives up a key that is not the gallery's", p.kind)
			}
		})
	}
}

func TestFit(t *testing.T) {
	box := rect{size: size{800, 600}}
	for _, c := range []struct {
		name string
		s    size
		grow bool
		want rect
	}{
		{"wide", size{1600, 600}, false, rect{point{0, 150}, size{800, 300}}},
		{"small stays", size{200, 100}, false, rect{point{300, 250}, size{200, 100}}},
		{"small grows", size{200, 100}, true, rect{point{0, 100}, size{800, 400}}},
		{"nothing known", size{}, false, box},
	} {
		if got := fit(c.s, box, c.grow); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

// A picture sits in the middle, and grown past the window it stops at its own
// edges, where the next swipe turns the page.
func TestAPictureGrownStopsAtItsEdges(t *testing.T) {
	h := hang(t, sample(t, "a.png"), 0)
	onMain(func() {
		p := h.g.showing()
		clip := p.live.Send(sel("contentView"))
		if b := bounds(clip); b.X != -250 || b.Y != -200 {
			t.Errorf("a picture of 300 by 200 sits at %+v, want the middle", b)
		}
		p.live.Send(sel("setMagnification:centeredAtPoint:"), float64(8), point{150, 100})
		clip.Send(sel("scrollToPoint:"), point{-1000, -1000})
		at := objc.Send[rect](clip, sel("constrainBoundsRect:"), rect{point{-1000, 5000}, bounds(clip).size})
		if at.X != 0 || at.Y+at.H != 200 {
			t.Errorf("a picture grown is held at %+v, want its left and top edges", at)
		}
	})
}

// Every page has a still over it as it turns, where the system's view would
// draw blank, at the place of the pages of a PDF, and loses it a moment later.
func TestStillsCoverATurn(t *testing.T) {
	h := hang(t, sample(t, "a.png", "b.pdf"), 0)
	h.turn(1)
	onMain(func() {
		p := h.g.showing()
		if n := objc.Send[int](p.veil.Send(sel("subviews")), sel("count")); !p.veiled || n != 1 {
			t.Fatalf("the PDF turned to is covered %v by %d pages, want the one that shows", p.veiled, n)
		}
		still := objc.Send[rect](p.veil.Send(sel("subviews")).Send(sel("firstObject")), sel("frame"))
		if still.W < 700 || still.Y+still.H > 600 || still.Y+still.H < 580 {
			t.Errorf("its still is at %+v, want the page from the top", still)
		}
	})
	h.until("the still to lift", func() bool { return !h.g.showing().veiled })
}
