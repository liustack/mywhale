//go:build darwin

// Command appcheck opens the app's own window, as go run ./cmd/mywhale -fake
// -gallery does, in a window nobody sees, and works it the way a person does:
// it clicks a file where the window draws it, and the gallery opens from
// there; keys, scrolls of a touchpad and of a mouse's wheel and pinches come
// through AppKit to whatever view is under them, the gallery's monitor of
// the app's events first. What it does is a list of steps:
//
//	go run ./app/gallery/appcheck -out <folder> -steps 'click:runs.pdf wait:2 shot:pdf key:124 wait:1 shot:next'
//
//	click:<name>        a click on the file named so, in the panel of files
//	clickat:<x>,<y>     a click at a point of the window, in points from its top left
//	key:<code>          a key going down and up, by its key code (124 the right arrow)
//	swipe:<x>,<y>,<dx>,<dy>  two fingers on the touchpad going dx, dy over a point
//	wheel:<x>,<y>,<dy>  a notch of a mouse's wheel, up for a positive dy
//	pinch:<x>,<y>,<by>  two fingers pinching over a point, growing it by times by
//	rawswipe:…, rawpinch:…   the same, handed to the window past the app's monitors
//	hold:<x>,<y>,<dx>,<dy>   two fingers going dx, dy over a point, and staying down
//	lift:<x>,<y>        the fingers held down leaving the touchpad there, with no throw
//	dblat:<x>,<y>       a double click at a point
//	move:<x>,<y>        the pointer moving to a point
//	pdf                 how far the PDF that shows is scrolled and zoomed, into the results
//	wait:<seconds>      a while
//	shot:<name>         a picture of the window alone, <name>.png
//	state               what the gallery shows, into the results
//	views               the views of the system's in the window, into the results
//	deep                all the views of the window and their layers, into the results
//	watch:<seconds>     how the system's views show, as it changes, for a while
//	paint               the pages inside the system's views paint, though the window is covered
//	ax:<name>           what the window says it shows, <name>.txt
//
// Only for developing the gallery. The window starts clear and goes under the
// desktop's picture before it turns opaque: nobody sees it. The app never
// comes to the front: it is an accessory, its window never becomes key, and
// no event goes to the system. A step stops the check if the app turned
// active all the same. Pictures need the terminal to have leave to record
// the screen.
//
// With -frame x,y,w,h the window is one as the app opens its own, with its
// frame and at its level, at that place on the screens (from the main one's
// top left, a screen at its left is below 0), behind all the others, or with
// -under just behind the window of that number. It draws only while some of
// it shows, as the app's does: deep says so (occlusion, 2 in it for seen).
//
// This is a program of its own: what it links is what the gallery links, and
// no more, so that a view the app could not show does not show here. It is
// still not the app. cmd/mywhale's own tests say what the app links.
//
// What it cannot tell: AppKit hands a pinch the app takes from its queue to
// no window the pointer is not over, and this one is under the desktop, so
// a pinch shows only past the monitors (rawpinch). PDFView does not scroll
// for two fingers made in the program, past the monitors too; a mouse's
// wheel it does. Those stay for a person to try.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/app/gallery"
	"github.com/liustack/mywhale/theme"
)

type id = objc.ID

type (
	point struct{ X, Y float64 }
	size  struct{ W, H float64 }
	rect  struct {
		point
		size
	}
)

func sel(name string) objc.SEL { return objc.RegisterName(name) }
func class(name string) id     { return id(objc.GetClass(name)) }
func str(v string) id          { return class("NSString").Send(sel("stringWithUTF8String:"), v) }
func text(v id) string {
	if v == 0 {
		return ""
	}
	return objc.Send[string](v, sel("UTF8String"))
}

var (
	cgScroll    func(source uintptr, units, wheels uint32, by, across, third int32) uintptr
	cgSetInt    func(ev uintptr, field uint32, v int64)
	cgSetFloat  func(ev uintptr, field uint32, v float64)
	cgSetType   func(ev uintptr, kind uint32)
	cgSetPlace  func(ev uintptr, at point)
	cgPlace     func(ev uintptr) point
	cfRelease   func(ref uintptr)
	windowLevel func(key int32) int32
	keyEvent    func(cls id, cmd objc.SEL, kind uint, at point, mods uint, when float64, win int, ctx, chars, plain id, again bool, code uint16) id
	mouseEvent  func(cls id, cmd objc.SEL, kind uint, at point, mods uint, when float64, win int, ctx id, number, clicks int, pressure float32) id
)

var load = sync.OnceFunc(func() {
	cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_GLOBAL|purego.RTLD_LAZY)
	if err != nil {
		log.Fatal(err)
	}
	purego.RegisterLibFunc(&cgScroll, cg, "CGEventCreateScrollWheelEvent2")
	purego.RegisterLibFunc(&cgSetInt, cg, "CGEventSetIntegerValueField")
	purego.RegisterLibFunc(&cgSetFloat, cg, "CGEventSetDoubleValueField")
	purego.RegisterLibFunc(&cgSetType, cg, "CGEventSetType")
	purego.RegisterLibFunc(&cgSetPlace, cg, "CGEventSetLocation")
	purego.RegisterLibFunc(&cgPlace, cg, "CGEventGetLocation")
	purego.RegisterLibFunc(&cfRelease, cg, "CFRelease")
	purego.RegisterLibFunc(&windowLevel, purego.RTLD_DEFAULT, "CGWindowLevelForKey")
	purego.RegisterLibFunc(&keyEvent, purego.RTLD_DEFAULT, "objc_msgSend")
	purego.RegisterLibFunc(&mouseEvent, purego.RTLD_DEFAULT, "objc_msgSend")
})

type check struct {
	win    *mygo.Window
	model  *app.Window
	v      *gallery.Viewer
	out    string
	report []string
	done   bool
	raw    bool // events go to the window, past the app's monitors
	real   *mygo.Rectangle
	under  int
}

func main() {
	out := flag.String("out", "", "the folder the results and pictures go to")
	steps := flag.String("steps", "", "what to do, steps apart by spaces")
	dark := flag.Bool("dark", false, "in the dark appearance")
	frame := flag.String("frame", "", "x,y,w,h on the screens, from the main one's top left: a window as the app's own, with its frame and at its level, behind all others")
	under := flag.Int("under", 0, "with -frame: the number of a window on the screen this one shows just behind, not behind all")
	flag.Parse()
	if *out == "" {
		log.Fatal("appcheck: -out is needed")
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	load()
	dir, err := os.MkdirTemp("", "appcheck")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(dir)
	world := fake.CalmIn(dir, time.Now, 40)
	world.Exhibit()
	ck := &check{out: *out, under: *under}
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory) // never in front of the user's apps
	mygo.App.WhenReady(func() {
		if *dark {
			mygo.Theme.SetSource(mygo.ThemeDark)
		}
		// As the demo has it (cmd/mywhale: dress and looks).
		ck.model = app.NewWindow(world.Services(), app.Saved{})
		ck.model.Peek.Draw = files.Draw
		ck.v = ck.model.UseGallery(gallery.Options{
			Window:  func() uintptr { return ck.win.NativeHandle() },
			Forward: func(ev uintptr) bool { return ck.win.ForwardEvent(ev) },
			Trial:   gallery.TrialFromEnv(),
		})
		o := mygo.WindowOptions{
			Unseen: true, Width: int(theme.WindowWidth), Height: int(theme.WindowHeight),
			TitleBarStyle: mygo.TitleBarHiddenInset, Content: ui.View(ck.model.View),
		}
		if *frame != "" {
			// As cmd/mywhale opens its own (frame), shown by the check, behind.
			o.Unseen, o.Hidden, o.Title = false, true, "appcheck"
			o.MinWidth, o.MinHeight = int(theme.WindowMinWidth), int(theme.WindowMinHeight)
		}
		ck.win = mygo.NewWindow(o)
		ck.win.OnClose(func(e *mygo.CloseEvent) {
			if !e.Quitting && !ck.done {
				e.PreventDefault()
			}
		})
		if *frame != "" {
			var r [4]int
			for i, f := range strings.Split(*frame, ",") {
				if r[i], err = strconv.Atoi(f); err != nil {
					log.Fatalf("appcheck: -frame %q: %v", *frame, err)
				}
			}
			ck.real = &mygo.Rectangle{X: r[0], Y: r[1], Width: r[2], Height: r[3]}
		}
		go ck.run(strings.Fields(*steps))
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func onMain(fn func()) {
	mygo.RunOnMain(func() {
		p := class("NSAutoreleasePool").Send(sel("alloc")).Send(sel("init"))
		defer p.Send(sel("drain"))
		fn()
	})
}

func (ck *check) nswin() id { return id(ck.win.NativeHandle()) }

func (ck *check) say(format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	log.Println("appcheck:", line)
	ck.report = append(ck.report, line)
}

func (ck *check) run(steps []string) {
	defer func() {
		b, _ := json.MarshalIndent(ck.report, "", "  ")
		if err := os.WriteFile(filepath.Join(ck.out, "results.json"), b, 0o644); err != nil {
			log.Println(err)
		}
		ck.done = true
		ck.win.Destroy()
		mygo.App.Quit()
	}()
	if ck.real != nil {
		ck.win.SetBounds(*ck.real)
		if ck.under == 0 {
			ck.win.Blur() // orderBack: it shows behind every window, and the app stays where it is
		} else {
			onMain(func() { ck.nswin().Send(sel("orderWindow:relativeTo:"), -1, ck.under) }) // NSWindowBelow
		}
	} else {
		onMain(func() {
			w := ck.nswin()
			w.Send(sel("setLevel:"), int(windowLevel(2))-1) // under the desktop's picture: kCGDesktopWindowLevelKey
			w.Send(sel("setAlphaValue:"), 1.0)
		})
	}
	time.Sleep(2 * time.Second)
	for _, step := range steps {
		if ck.active() {
			ck.say("STOP: the app came to the front at %q", step)
			return
		}
		what, arg, _ := strings.Cut(step, ":")
		nums := func() []float64 {
			var out []float64
			for _, f := range strings.Split(arg, ",") {
				n, err := strconv.ParseFloat(f, 64)
				if err != nil {
					log.Fatalf("appcheck: %q: %v", step, err)
				}
				out = append(out, n)
			}
			return out
		}
		switch what {
		case "wait":
			n := nums()
			time.Sleep(time.Duration(n[0] * float64(time.Second)))
		case "shot":
			ck.shoot(arg)
		case "click":
			ck.clickOn(arg)
		case "clickat":
			n := nums()
			ck.click(n[0], n[1], 1)
		case "dblat":
			n := nums()
			ck.click(n[0], n[1], 1)
			ck.click(n[0], n[1], 2)
		case "move":
			n := nums()
			ck.move(n[0], n[1])
		case "key":
			n := nums()
			ck.press(uint16(n[0]))
		case "swipe":
			n := nums()
			ck.say("swipe over %s", ck.swipe(n[0], n[1], n[2], n[3]))
		case "hold":
			n := nums()
			ck.say("hold over %s", ck.hold(n[0], n[1], n[2], n[3]))
		case "lift":
			n := nums()
			ck.say("lift over %s", ck.lift(n[0], n[1]))
		case "rawswipe":
			n := nums()
			ck.raw = true
			ck.say("swipe past the monitors over %s", ck.swipe(n[0], n[1], n[2], n[3]))
			ck.raw = false
		case "pdf":
			ck.pdfAt()
		case "rawpinch":
			n := nums()
			ck.raw = true
			ck.say("pinch past the monitors over %s", ck.pinch(n[0], n[1], n[2]))
			ck.raw = false
		case "wheel":
			n := nums()
			ck.say("wheel over %s", ck.wheel(n[0], n[1], n[2]))
		case "pinch":
			n := nums()
			ck.say("pinch over %s", ck.pinch(n[0], n[1], n[2]))
		case "state":
			ck.state()
		case "views":
			ck.views()
		case "deep":
			ck.deep()
		case "watch":
			ck.watch(time.Duration(nums()[0] * float64(time.Second)))
		case "paint":
			ck.paint()
		case "ax":
			ck.dumpAX(arg)
		default:
			log.Fatalf("appcheck: no step %q", step)
		}
	}
	if ck.active() {
		ck.say("STOP: the app came to the front")
	}
}

// active reports whether the app is the one in front: it must never be.
func (ck *check) active() bool {
	var on bool
	onMain(func() { on = objc.Send[bool](class("NSApplication").Send(sel("sharedApplication")), sel("isActive")) })
	return on
}

func (ck *check) state() {
	var path string
	var showing, zoomable bool
	done := make(chan struct{})
	ck.win.Update(func() {
		defer close(done)
		path, showing, zoomable = ui.Untrack(ck.v.Path), ui.Untrack(ck.v.Showing), ui.Untrack(ck.v.Zoomable)
	})
	<-done
	ck.say("gallery showing %v at %q zoomable %v", showing, filepath.Base(path), zoomable)
}

// node is an element the window tells assistive technology of.
type node struct {
	role, label string
	frame       rect // in the window, from its top left
	depth       int
}

// tree reads what the window shows, as assistive technology does.
func (ck *check) tree() []node {
	var out []node
	onMain(func() {
		win := ck.nswin()
		frame := objc.Send[rect](win, sel("frame"))
		content := objc.Send[rect](win.Send(sel("contentView")), sel("frame"))
		var walk func(obj id, depth int)
		walk = func(obj id, depth int) {
			// What Quick Look's view holds of its own process is told
			// through a stand-in that answers none of this: it is left out.
			if depth > 40 || !objc.Send[bool](obj, sel("respondsToSelector:"), sel("accessibilityChildren")) {
				return
			}
			kids := obj.Send(sel("accessibilityChildren"))
			if depth > 0 {
				f := objc.Send[rect](obj, sel("accessibilityFrame"))
				// From the screen's bottom left to the window's top left.
				x := f.X - frame.X
				y := content.H - (f.Y - frame.Y) - f.H
				out = append(out, node{
					role: text(obj.Send(sel("accessibilityRole"))), label: text(obj.Send(sel("accessibilityLabel"))) + text(obj.Send(sel("accessibilityTitle"))),
					frame: rect{point{x, y}, size{f.W, f.H}}, depth: depth,
				})
			}
			if kids == 0 {
				return
			}
			for i := range objc.Send[uint](kids, sel("count")) {
				walk(kids.Send(sel("objectAtIndex:"), i), depth+1)
			}
		}
		walk(ck.surface(), 0)
	})
	return out
}

// surface is mygo's view of the window, which draws all but the system's
// views.
func (ck *check) surface() id {
	var found id
	var walk func(v id)
	walk = func(v id) {
		if found != 0 {
			return
		}
		if text(v.Send(sel("className"))) == "MyGoSurfaceView" {
			found = v
			return
		}
		subs := v.Send(sel("subviews"))
		for i := range objc.Send[uint](subs, sel("count")) {
			walk(subs.Send(sel("objectAtIndex:"), i))
		}
	}
	walk(ck.nswin().Send(sel("contentView")))
	return found
}

func (ck *check) dumpAX(name string) {
	ck.tree() // the first ask turns the tree on: it comes with the next frame
	time.Sleep(500 * time.Millisecond)
	var b strings.Builder
	for _, n := range ck.tree() {
		fmt.Fprintf(&b, "%s%s %q %.0f,%.0f %.0fx%.0f\n", strings.Repeat("  ", n.depth), n.role, n.label, n.frame.X, n.frame.Y, n.frame.W, n.frame.H)
	}
	if err := os.WriteFile(filepath.Join(ck.out, name+".txt"), []byte(b.String()), 0o644); err != nil {
		log.Println(err)
	}
}

// clickOn clicks what is named name where the window draws it: the element
// of just that name, or the one whose name has it, the rightmost, the
// panel of files being at the right.
func (ck *check) clickOn(name string) {
	ck.tree()
	time.Sleep(500 * time.Millisecond)
	var at *node
	exact := false // an element named just so goes before one whose name has it
	for _, n := range ck.tree() {
		if !strings.Contains(n.label, name) || n.frame.W <= 0 || n.frame.H <= 0 {
			continue
		}
		n, is := n, n.label == name
		if at == nil || is && !exact || is == exact && n.frame.X > at.frame.X {
			at, exact = &n, is
		}
	}
	if at == nil {
		ck.say("no %q to click", name)
		return
	}
	x, y := at.frame.X+at.frame.W/2, at.frame.Y+at.frame.H/2
	ck.say("click %q (%s) at %.0f,%.0f", name, at.role, x, y)
	ck.click(x, y, 1)
}

// click is a press and a release of the mouse's button at a point of the
// window, handed to the view under it, as the window hands it on: never
// through the window, which would make itself key and the app active.
func (ck *check) click(x, y float64, clicks int) {
	onMain(func() {
		win := ck.nswin()
		content := objc.Send[rect](win.Send(sel("contentView")), sel("frame"))
		loc := point{x, content.H - y}
		n := objc.Send[int](win, sel("windowNumber"))
		hit := win.Send(sel("contentView")).Send(sel("hitTest:"), loc)
		if hit == 0 {
			ck.say("nothing under %.0f,%.0f", x, y)
			return
		}
		chain := []string{}
		for r := hit; r != 0 && len(chain) < 6; r = r.Send(sel("nextResponder")) {
			chain = append(chain, text(r.Send(sel("className"))))
		}
		ck.say("click %.0f,%.0f over %s", x, y, strings.Join(chain, " < "))
		for _, t := range []struct {
			kind uint
			do   string
		}{{1, "mouseDown:"}, {2, "mouseUp:"}} {
			ev := mouseEvent(class("NSEvent"), sel("mouseEventWithType:location:modifierFlags:timestamp:windowNumber:context:eventNumber:clickCount:pressure:"),
				t.kind, loc, 0, uptime(), n, 0, 0, clicks, 1)
			hit.Send(sel(t.do), ev)
		}
	})
}

// move is the pointer moving to a point of the window, as the window hands
// it to its content.
func (ck *check) move(x, y float64) {
	onMain(func() {
		win := ck.nswin()
		content := objc.Send[rect](win.Send(sel("contentView")), sel("frame"))
		ev := mouseEvent(class("NSEvent"), sel("mouseEventWithType:location:modifierFlags:timestamp:windowNumber:context:eventNumber:clickCount:pressure:"),
			5, point{x, content.H - y}, 0, uptime(), objc.Send[int](win, sel("windowNumber")), 0, 0, 0, 0)
		ck.surface().Send(sel("mouseMoved:"), ev)
	})
}

func uptime() float64 {
	return objc.Send[float64](class("NSProcessInfo").Send(sel("processInfo")), sel("systemUptime"))
}

// press is a key going down and up, as AppKit hands keys of the key
// window: the app's monitors first, then the first responder. The window
// is never key, so the app takes it only while a view of the system's has
// the keyboard, as the gallery's monitor is for those; mygo's own view
// takes it from the window.
func (ck *check) press(code uint16) {
	chars := map[uint16]string{123: "\uf702", 124: "\uf703", 125: "\uf701", 126: "\uf700", 53: "\x1b", 49: " "}[code]
	onMain(func() {
		win := ck.nswin()
		n := objc.Send[int](win, sel("windowNumber"))
		for _, kind := range []uint{10, 11} {
			ev := keyEvent(class("NSEvent"), sel("keyEventWithType:location:modifierFlags:timestamp:windowNumber:context:characters:charactersIgnoringModifiers:isARepeat:keyCode:"),
				kind, point{}, 0, uptime(), n, 0, str(chars), str(chars), false, code)
			if r := win.Send(sel("firstResponder")); r == 0 || r == win || text(r.Send(sel("className"))) == "MyGoSurfaceView" {
				win.Send(sel("sendEvent:"), ev)
				continue
			}
			class("NSApplication").Send(sel("sharedApplication")).Send(sel("sendEvent:"), ev)
		}
	})
}

// event is a touchpad's scroll, or a mouse's wheel, at a point of the window.
func (ck *check) scrollEvent(x, y, dx, dy float64, phase, momentum int64, precise bool) id {
	// Made from a move of the pointer in the window, which AppKit places
	// there, turned into a scroll: kCGEventScrollWheel.
	cg := ck.moved(x, y)
	cgSetType(cg, 22)
	cgSetInt(cg, 11, int64(dy)) // kCGScrollWheelEventDeltaAxis1, in lines
	cgSetInt(cg, 12, int64(dx))
	if precise {
		cgSetInt(cg, 88, 1) // continuous
		cgSetFloat(cg, 96, dy)
		cgSetFloat(cg, 97, dx)
		cgSetInt(cg, 99, map[int64]int64{0: 0, 1: 1, 4: 2, 8: 4}[phase])
		cgSetInt(cg, 123, map[int64]int64{0: 0, 1: 1, 4: 2, 8: 3}[momentum])
	} else {
		cgSetInt(cg, 88, 0)
		cgSetFloat(cg, 93, dy) // kCGScrollWheelEventFixedPtDeltaAxis1
		cgSetFloat(cg, 96, dy*10)
	}
	return class("NSEvent").Send(sel("eventWithCGEvent:"), cg)
}

// moved is the CGEvent of a move of the pointer to a point of the window,
// which AppKit has placed in it.
func (ck *check) moved(x, y float64) uintptr {
	win := ck.nswin()
	content := objc.Send[rect](win.Send(sel("contentView")), sel("frame"))
	ev := mouseEvent(class("NSEvent"), sel("mouseEventWithType:location:modifierFlags:timestamp:windowNumber:context:eventNumber:clickCount:pressure:"),
		5, point{x, content.H - y}, 0, uptime(), objc.Send[int](win, sel("windowNumber")), 0, 0, 0, 0)
	return uintptr(ev.Send(sel("CGEvent")))
}

// send hands an event of the pointer to the app, as AppKit does as it
// takes one from its queue: the monitors see it, and the window hands it to
// the view under it. It says what view that is.
func (ck *check) send(ev id, x, y float64) string {
	win := ck.nswin()
	content := objc.Send[rect](win.Send(sel("contentView")), sel("frame"))
	hit := win.Send(sel("contentView")).Send(sel("hitTest:"), point{x, content.H - y})
	over := text(hit.Send(sel("className")))
	if at := objc.Send[point](ev, sel("locationInWindow")); abs(at.X-x) > 0.5 || abs(at.Y-(content.H-y)) > 0.5 {
		over += fmt.Sprintf(" (AT %.0f,%.0f, NOT %.0f,%.0f)", at.X, content.H-at.Y, x, y)
	}
	if got := ev.Send(sel("window")); got != win {
		return over + " (NOT THE WINDOW'S EVENT)"
	}
	if ck.raw {
		win.Send(sel("sendEvent:"), ev)
		return over
	}
	class("NSApplication").Send(sel("sharedApplication")).Send(sel("sendEvent:"), ev)
	return over
}

// pdfAt says how far the PDF that shows is scrolled, and how far it zooms.
func (ck *check) pdfAt() {
	onMain(func() {
		var walk func(v id)
		walk = func(v id) {
			if text(v.Send(sel("className"))) == "PDFView" {
				clip := v.Send(sel("documentView")).Send(sel("enclosingScrollView")).Send(sel("contentView"))
				b := objc.Send[rect](clip, sel("bounds"))
				ck.say("PDF scrolled to %.0f,%.0f, scale %.3f", b.X, b.Y, objc.Send[float64](v, sel("scaleFactor")))
				return
			}
			subs := v.Send(sel("subviews"))
			for i := range objc.Send[uint](subs, sel("count")) {
				walk(subs.Send(sel("objectAtIndex:"), i))
			}
		}
		walk(ck.nswin().Send(sel("contentView")))
	})
}

func (ck *check) swipe(x, y, dx, dy float64) string {
	const steps = 12
	var over string
	do := func(phase, momentum int64, ddx, ddy float64) {
		onMain(func() { over = ck.send(ck.scrollEvent(x, y, ddx, ddy, phase, momentum, true), x, y) })
	}
	do(1, 0, 0, 0)
	for range steps {
		time.Sleep(8 * time.Millisecond)
		do(4, 0, dx/steps, dy/steps)
	}
	do(8, 0, 0, 0)
	for i, m := range []int64{1, 4, 4, 8} {
		time.Sleep(8 * time.Millisecond)
		k := float64(max(3-i, 0)) / 10
		do(0, m, dx/steps*k, dy/steps*k)
	}
	return over
}

// hold is the start of a swipe: the fingers touch and go dx, dy, and stay.
func (ck *check) hold(x, y, dx, dy float64) string {
	const steps = 12
	var over string
	do := func(phase int64, ddx, ddy float64) {
		onMain(func() { over = ck.send(ck.scrollEvent(x, y, ddx, ddy, phase, 0, true), x, y) })
	}
	do(1, 0, 0)
	for range steps {
		time.Sleep(8 * time.Millisecond)
		do(4, dx/steps, dy/steps)
	}
	return over
}

// lift is the end of a swipe held down: the fingers leave, still.
func (ck *check) lift(x, y float64) string {
	var over string
	onMain(func() { over = ck.send(ck.scrollEvent(x, y, 0, 0, 8, 0, true), x, y) })
	return over
}

func (ck *check) wheel(x, y, dy float64) string {
	var over string
	onMain(func() { over = ck.send(ck.scrollEvent(x, y, 0, dy, 0, 0, false), x, y) })
	return over
}

// pinch is two fingers on the touchpad pinching over a point, in steps that
// grow it by times by in all, as the system tells a magnification: began,
// changed, ended.
func (ck *check) pinch(x, y, by float64) string {
	const steps = 10
	var over string
	per := 0.0
	if by > 0 {
		per = pow(by, 1.0/steps) - 1
	}
	do := func(phase int64, m float64) {
		onMain(func() {
			win := ck.nswin()
			content := objc.Send[rect](win.Send(sel("contentView")), sel("frame"))
			moved := mouseEvent(class("NSEvent"), sel("mouseEventWithType:location:modifierFlags:timestamp:windowNumber:context:eventNumber:clickCount:pressure:"),
				5, point{x, content.H - y}, 0, uptime(), objc.Send[int](win, sel("windowNumber")), 0, 0, 0, 0)
			cg := uintptr(moved.Send(sel("CGEvent")))
			cgSetType(cg, 29)                                           // kCGSEventGesture
			cgSetInt(cg, 110, 8)                                        // kIOHIDEventTypeZoom
			cgSetFloat(cg, 113, m)                                      // its magnification
			cgSetInt(cg, 132, map[int64]int64{1: 1, 4: 2, 8: 4}[phase]) // its phase: CoreGraphics began, changed, ended
			ev := class("NSEvent").Send(sel("eventWithCGEvent:"), cg)
			if ev == 0 || objc.Send[int](ev, sel("type")) != 30 {
				over = "no magnify event"
				return
			}
			over = ck.send(ev, x, y) + fmt.Sprintf(" (phase %d)", objc.Send[int](ev, sel("phase")))
		})
	}
	do(1, 0)
	for range steps {
		time.Sleep(10 * time.Millisecond)
		do(4, per)
	}
	do(8, 0)
	return over
}

func pow(x, y float64) float64 {
	r := 1.0
	// x^y for y = 1/steps, by Newton's way on r^steps = x.
	n := int(1 / y)
	for range 60 {
		p := 1.0
		for range n - 1 {
			p *= r
		}
		r -= (p*r - x) / (float64(n) * p)
	}
	return r
}

// views counts the system's views in the window, and says where they are.
func (ck *check) views() {
	onMain(func() {
		var walk func(v id, depth int)
		walk = func(v id, depth int) {
			name := text(v.Send(sel("className")))
			if depth > 0 && name != "MyGoSurfaceView" && depth <= 3 {
				f := objc.Send[rect](v, sel("frame"))
				ck.say("view %s%s %.0f,%.0f %.0fx%.0f hidden %v", strings.Repeat(". ", depth), name, f.X, f.Y, f.W, f.H, objc.Send[bool](v, sel("isHidden")))
			}
			subs := v.Send(sel("subviews"))
			for i := range objc.Send[uint](subs, sel("count")) {
				walk(subs.Send(sel("objectAtIndex:"), i), depth+1)
			}
		}
		walk(ck.nswin().Send(sel("contentView")), 0)
	})
}

// shoot takes a picture of the window alone.
func (ck *check) shoot(name string) {
	var n int
	onMain(func() { n = objc.Send[int](ck.nswin(), sel("windowNumber")) })
	if err := exec.Command("screencapture", "-x", "-o", "-l", strconv.Itoa(n), filepath.Join(ck.out, name+".png")).Run(); err != nil {
		ck.say("no picture %s: %v", name, err)
	}
}

func abs(x float64) float64 { return max(x, -x) }

// paint has the web views inside the system's views paint, as Quick Look's
// of a Word or an Excel file: WebKit stops painting a page whose window it
// finds covered, as this one is, under the desktop. It says whether each
// page takes itself to show.
func (ck *check) paint() {
	onMain(func() {
		var walk func(v id)
		walk = func(v id) {
			if objc.Send[bool](v, sel("isKindOfClass:"), class("WKWebView")) && objc.Send[bool](v, sel("respondsToSelector:"), sel("_setWindowOcclusionDetectionEnabled:")) {
				v.Send(sel("_setWindowOcclusionDetectionEnabled:"), false)
				// It looks again as it is hidden and shown.
				v.Send(sel("setHidden:"), true)
				v.Send(sel("setHidden:"), false)
				name := text(v.Send(sel("className")))
				done := objc.NewBlock(func(_ objc.Block, res, err id) {
					if err != 0 {
						ck.say("page of %s: %s", name, text(err.Send(sel("localizedDescription"))))
						return
					}
					ck.say("page of %s is %s", name, text(res))
				})
				v.Send(sel("evaluateJavaScript:completionHandler:"), str("document.visibilityState"), done)
			}
			subs := v.Send(sel("subviews"))
			for i := range objc.Send[uint](subs, sel("count")) {
				walk(subs.Send(sel("objectAtIndex:"), i))
			}
		}
		walk(ck.nswin().Send(sel("contentView")))
	})
}

// deep says all the views of the window, the frame's too, and their layers.
func (ck *check) deep() {
	onMain(func() {
		win := ck.nswin()
		f := objc.Send[rect](win, sel("frame"))
		ck.say("window %.0f,%.0f %.0fx%.0f level %d opaque %v alpha %.2f visible %v occlusion %d scale %.1f screen %s",
			f.X, f.Y, f.W, f.H, objc.Send[int](win, sel("level")), objc.Send[bool](win, sel("isOpaque")), objc.Send[float64](win, sel("alphaValue")),
			objc.Send[bool](win, sel("isVisible")), objc.Send[uint](win, sel("occlusionState")), objc.Send[float64](win, sel("backingScaleFactor")),
			text(win.Send(sel("screen")).Send(sel("localizedName"))))
		var walk func(v id, depth int)
		walk = func(v id, depth int) {
			name := text(v.Send(sel("className")))
			f := objc.Send[rect](v, sel("frame"))
			b := objc.Send[rect](v, sel("bounds"))
			inWin := objc.Send[rect](v, sel("convertRect:toView:"), b, id(0))
			line := fmt.Sprintf("%s%s frame %.0f,%.0f %.0fx%.0f inwin %.0f,%.0f %.0fx%.0f hidden %v alpha %.2f", strings.Repeat(". ", depth), name, f.X, f.Y, f.W, f.H,
				inWin.X, inWin.Y, inWin.W, inWin.H, objc.Send[bool](v, sel("isHiddenOrHasHiddenAncestor")), objc.Send[float64](v, sel("alphaValue")))
			if l := v.Send(sel("layer")); l != 0 {
				lf := objc.Send[rect](l, sel("frame"))
				line += fmt.Sprintf(" layer %s %.0f,%.0f %.0fx%.0f opaque %v opacity %.2f hidden %v z %.0f subs %d mask %v", text(l.Send(sel("className"))), lf.X, lf.Y, lf.W, lf.H,
					objc.Send[bool](l, sel("isOpaque")), objc.Send[float32](l, sel("opacity")), objc.Send[bool](l, sel("isHidden")), objc.Send[float64](l, sel("zPosition")),
					objc.Send[uint](l.Send(sel("sublayers")), sel("count")), l.Send(sel("mask")) != 0)
				subs := l.Send(sel("sublayers"))
				for i := range objc.Send[uint](subs, sel("count")) {
					sl := subs.Send(sel("objectAtIndex:"), i)
					if cn := text(sl.Send(sel("className"))); cn == "CAMetalLayer" {
						sf := objc.Send[rect](sl, sel("frame"))
						line += fmt.Sprintf(" [metal %.0f,%.0f %.0fx%.0f opaque %v]", sf.X, sf.Y, sf.W, sf.H, objc.Send[bool](sl, sel("isOpaque")))
					}
				}
			}
			ck.say("%s", line)
			if depth > 7 {
				return
			}
			subs := v.Send(sel("subviews"))
			for i := range objc.Send[uint](subs, sel("count")) {
				walk(subs.Send(sel("objectAtIndex:"), i), depth+1)
			}
		}
		walk(win.Send(sel("contentView")).Send(sel("superview")), 0)
	})
}

// watch says, for a while, how the system's views show as it changes: how
// opaque each is, where, and whether the surface over them lets them through.
func (ck *check) watch(long time.Duration) {
	start, last := time.Now(), ""
	for time.Since(start) < long {
		var now string
		onMain(func() {
			content := ck.nswin().Send(sel("contentView"))
			subs := content.Send(sel("subviews"))
			for i := range objc.Send[uint](subs, sel("count")) {
				v := subs.Send(sel("objectAtIndex:"), i)
				switch text(v.Send(sel("className"))) {
				case "MyGoClipView":
					f := objc.Send[rect](v, sel("frame"))
					now += fmt.Sprintf("view %.0f,%.0f %.0fx%.0f alpha %.2f; ", f.X, f.Y, f.W, f.H, objc.Send[float64](v, sel("alphaValue")))
				case "MyGoSurfaceView":
					layers := v.Send(sel("layer")).Send(sel("sublayers"))
					for j := range objc.Send[uint](layers, sel("count")) {
						if l := layers.Send(sel("objectAtIndex:"), j); text(l.Send(sel("className"))) == "CAMetalLayer" {
							now += fmt.Sprintf("surface opaque %v", objc.Send[bool](l, sel("isOpaque")))
						}
					}
				}
			}
		})
		if now != last {
			ck.say("+%4dms %s", time.Since(start).Milliseconds(), now)
			last = now
		}
		time.Sleep(4 * time.Millisecond)
	}
}
