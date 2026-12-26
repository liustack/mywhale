// Package gallery is a sketch of looking through files inside the window: the
// system's own views, in NSPageController, which turns them under two fingers.
// It is there to be tried by hand (mywhale -fake -gallery), and nothing else
// of the app uses it.
package gallery

import (
	"math"
	"time"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo/native" // lets windows show views of the platform
)

// Host is what the gallery takes from the window it is in. Everything runs on
// the main thread, but for Post, which any thread calls to get there.
type Host struct {
	Post  func(fn func())
	After func(d time.Duration, fn func()) (cancel func())
	// Turning runs as a page starts to go, while it still shows. Its view may
	// have the keyboard, which goes nowhere once the view leaves.
	Turning func()
	// Turned tells which file shows, once it does.
	Turned func(i int)
}

// Gallery is the one view the window holds from opening to closing. The pages
// in it are used over and over: a view for each file would never be let go of.
type Gallery struct {
	host     Host
	items    []*item
	at       int
	stage    id // the view the window holds
	pc       id // the NSPageController
	delegate id
	pages    []*page
	size     size
	begun    bool
	closed   bool
	turning  int       // turns that have not ended
	wanted   int       // which way to turn once they have, 0 for none
	opened   time.Time // for trace
}

// What the callbacks of Objective-C find theirs by. Main thread only.
var (
	galleries = map[id]*Gallery{} // by stage and by delegate
	pages     = map[id]*page{}    // by view
)

// firsts is how long the first page waits for the stills beside it.
const firsts = 300 * time.Millisecond

// Open makes a gallery of files, at showing first. It shows with ui.NativeView.
func Open(paths []string, at int, host Host) *Gallery {
	load()
	g := &Gallery{host: host, at: at, opened: time.Now()}
	for _, p := range paths {
		g.items = append(g.items, &item{path: p, kind: kindOf(p)})
	}
	pool(func() {
		g.stage = framed("MywhaleGalleryStage", rect{})
		g.delegate = class("MywhaleGalleryDelegate").Send(sel("alloc")).Send(sel("init"))
		g.pc = class("NSPageController").Send(sel("alloc")).Send(sel("init"))
		view := framed("NSView", rect{})
		view.Send(sel("setAutoresizingMask:"), uint(fills))
		g.pc.Send(sel("setView:"), view)
		view.Send(sel("release"))
		g.pc.Send(sel("setTransitionStyle:"), 2) // NSPageControllerTransitionStyleHorizontalStrip
		g.pc.Send(sel("setDelegate:"), g.delegate)
		g.stage.Send(sel("addSubview:"), view)
	})
	galleries[g.stage], galleries[g.delegate] = g, g
	watchKeys()
	g.trace("open, %d files, at %d", len(g.items), at)
	return g
}

// NativeView is what the window holds, for ui.NativeView, 0 once closed.
func (g *Gallery) NativeView() uintptr { return uintptr(g.stage) }

// sized starts the gallery once the window gave it room: pages made before
// would be pictures of nothing.
func (g *Gallery) sized() {
	was := g.size
	g.size = bounds(g.stage).size
	g.trace("sized %.0fx%.0f (was %.0fx%.0f)", g.size.W, g.size.H, was.W, was.H)
	if was.W > 0 && was.H > 0 || g.size.W <= 0 || g.size.H <= 0 {
		return
	}
	ready := func() {
		if !g.begun && !g.closed {
			g.begun = true
			g.trace("begin at %.0fx%.0f", g.size.W, g.size.H)
			pool(g.begin)
		}
	}
	cancel := g.host.After(firsts, ready)
	g.near(func() { cancel(); ready() })
}

func (g *Gallery) begin() {
	all := class("NSMutableArray").Send(sel("array"))
	for i := range g.items {
		all.Send(sel("addObject:"), number(i))
	}
	at := g.at
	g.pc.Send(sel("setArrangedObjects:"), all)
	g.pc.Send(sel("setSelectedIndex:"), at)
	g.turned(at)
	g.settle()
}

// near has the stills of the files around the page made, and lets go of those
// further away. beside runs once the three that show first are there.
func (g *Gallery) near(beside func()) {
	left := 1
	arrived := func() {
		if left--; left == 0 && beside != nil {
			beside()
		}
	}
	for i, it := range g.items {
		d := max(i-g.at, g.at-i)
		if d > 3 {
			it.drop()
		}
		if d > 2 || it.asked {
			continue
		}
		it.asked = true
		if d <= 1 {
			left++
		}
		it.asks(g.pixels(), func(still id) {
			g.host.Post(func() {
				if g.closed || !it.asked {
					still.Send(sel("release"))
				} else {
					it.still.Send(sel("release"))
					it.still = still
					pool(func() { g.came(i) })
				}
				if d <= 1 {
					arrived()
				}
			})
		})
	}
	arrived()
}

// came gives the still of the file i to the pages that show it without.
func (g *Gallery) came(i int) {
	g.trace("still of %d came", i)
	for _, p := range g.pages {
		switch {
		case p.at != i:
		case p.awake && p.kind != image:
			p.layout()
		case p.awake:
			p.photo.Send(sel("setImage:"), g.items[i].still)
			p.layout()
		default:
			p.prepare(i)
		}
	}
}

// pixels is how large a still is made, at two pixels to a point.
func (g *Gallery) pixels() float64 { return 2 * max(g.size.W, g.size.H) }

// Turn goes to the next file, or with -1 to the one before, animated, and
// nowhere past the ends. While a page still turns it waits: NSPageController
// throws as one turn starts inside another.
func (g *Gallery) Turn(by int) {
	if to := g.at + by; !g.begun || g.closed || to < 0 || to >= len(g.items) {
		return
	}
	if g.turning > 0 {
		g.wanted = by
		return
	}
	pool(func() {
		if by > 0 {
			g.pc.Send(sel("navigateForward:"), id(0))
		} else {
			g.pc.Send(sel("navigateBack:"), id(0))
		}
	})
}

func (g *Gallery) turned(at int) {
	g.at = at
	g.near(nil)
	g.host.Turned(at)
}

// showing is the page NSPageController shows, nil before the first.
func (g *Gallery) showing() *page {
	return pages[objc.Send[id](g.pc.Send(sel("selectedViewController")), sel("view"))]
}

// settle has the page that shows come alive, and the others sleep.
func (g *Gallery) settle() {
	now := g.showing()
	for _, p := range g.pages {
		if p != now {
			p.sleep()
		}
	}
	if now != nil {
		now.wake()
	}
}

// Close takes the gallery out of its window and lets go of all of it.
func (g *Gallery) Close() {
	if g.closed {
		return
	}
	g.closed = true
	native.Detach(g)
	pool(func() {
		g.pc.Send(sel("setDelegate:"), id(0))
		for _, p := range g.pages {
			p.close()
		}
		g.pc.Send(sel("view")).Send(sel("removeFromSuperview"))
		for _, it := range g.items {
			it.drop()
		}
		delete(galleries, g.stage)
		delete(galleries, g.delegate)
		for _, o := range []id{g.pc, g.delegate, g.stage} {
			o.Send(sel("release"))
		}
	})
	g.stage, g.pc, g.delegate, g.pages = 0, 0, 0, nil
	unwatchKeys()
}

// classes makes the few classes of our own the system's views need.
func classes() {
	make := func(name, over string, methods ...objc.MethodDef) {
		if _, err := objc.RegisterClass(name, objc.GetClass(over), nil, nil, methods); err != nil {
			panic("gallery: " + err.Error()) // only a name taken twice fails
		}
	}
	on := func(name string, fn any) objc.MethodDef { return objc.MethodDef{Cmd: sel(name), Fn: fn} }

	make("MywhaleGalleryStage", "NSView", on("resizeSubviewsWithOldSize:", func(self id, cmd objc.SEL, was size) {
		superSize(above(self, "MywhaleGalleryStage"), cmd, was)
		if g := galleries[self]; g != nil {
			g.sized()
		}
	}))
	make("MywhaleGalleryPage", "NSView",
		on("resizeSubviewsWithOldSize:", func(self id, cmd objc.SEL, was size) {
			superSize(above(self, "MywhaleGalleryPage"), cmd, was)
			if p := pages[self]; p != nil {
				p.layout()
			}
		}),
		on("hitTest:", func(self id, cmd objc.SEL, at point) id {
			hit := superPoint(above(self, "MywhaleGalleryPage"), cmd, at)
			if p := pages[self]; p != nil && hit != 0 && p.passes(hit, at, eventType()) {
				return self
			}
			return hit
		}),
	)
	// A picture smaller than the window sits in the middle of it, and one that
	// grew past it ends at its own edges: there the next swipe turns the page.
	make("MywhaleGalleryClip", "NSClipView", on("constrainBoundsRect:", func(self id, cmd objc.SEL, want rect) rect {
		r := superRect(above(self, "MywhaleGalleryClip"), cmd, want)
		if doc := self.Send(sel("documentView")); doc != 0 {
			f := objc.Send[rect](doc, sel("frame"))
			if f.W < r.W {
				r.X = math.Round((f.W - r.W) / 2)
			}
			if f.H < r.H {
				r.Y = math.Round((f.H - r.H) / 2)
			}
		}
		return r
	}))
	// A click on the picture itself is not one beside it, which closes.
	make("MywhaleGalleryPhoto", "NSImageView", on("mouseDown:", func(id, objc.SEL, id) {}))

	of := func(self id) *Gallery { return galleries[self] }
	make("MywhaleGalleryDelegate", "NSObject",
		on("pageController:identifierForObject:", func(self id, _ objc.SEL, _, n id) id {
			return str(string(of(self).items[index(n)].kind))
		}),
		on("pageController:viewControllerForIdentifier:", func(self id, _ objc.SEL, _, name id) id {
			return of(self).newPage(kind(objc.Send[string](name, sel("UTF8String")))).vc
		}),
		on("pageController:prepareViewController:withObject:", func(self id, _ objc.SEL, _, vc, n id) {
			i := -1
			if n != 0 {
				i = index(n)
			}
			pages[vc.Send(sel("view"))].prepare(i)
		}),
		on("pageController:didTransitionToObject:", func(self id, _ objc.SEL, _, n id) {
			if g, i := of(self), index(n); i != g.at {
				g.turned(i)
			}
		}),
		on("pageControllerWillStartLiveTransition:", func(self id, _ objc.SEL, _ id) {
			g := of(self)
			g.turning++
			g.host.Turning()
			if p := g.showing(); p != nil {
				p.cover()
			}
		}),
		on("pageControllerDidEndLiveTransition:", func(self id, _ objc.SEL, pc id) {
			// Completed while the next one runs, a turn would take the pages
			// away from under it.
			g := of(self)
			if g.turning--; g.turning > 0 {
				return
			}
			pc.Send(sel("completeTransition"))
			g.settle()
			if by := g.wanted; by != 0 {
				g.wanted = 0
				g.host.Post(func() { g.Turn(by) })
			}
		}),
		on("magnifies:", func(self id, _ objc.SEL, note id) {
			if p := of(self).showing(); p != nil && p.live == note.Send(sel("object")) {
				p.sharpen()
			}
		}),
	)
}

func index(n id) int { return objc.Send[int](n, sel("integerValue")) }

// The types of NSEvent the pages tell apart.
const (
	leftDown = 1
	keyDown  = 10
	scrolls  = 22
)

// eventType is that of the event being handled, 0 for none.
func eventType() int {
	ev := class("NSApplication").Send(sel("sharedApplication")).Send(sel("currentEvent"))
	if ev == 0 {
		return 0
	}
	return objc.Send[int](ev, sel("type"))
}

// passes reports whether the page takes an event of a type at at from the view
// hit in it, to leave it to what is around: a scroll over a film, which would
// wind it instead of turning the page, and a click beside the pages of a PDF,
// which closes.
func (p *page) passes(hit id, at point, event int) bool {
	switch p.kind {
	case film:
		return event == scrolls
	case paper:
		return event == leftDown && !is(hit, "NSScroller") && p.blank(at)
	}
	return false
}
