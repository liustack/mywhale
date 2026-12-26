//go:build darwin

// Command stagecheck opens the gallery's stage over the files of the demo's
// exhibit in a window nobody sees, with the system's own views, and checks
// what a test without a window cannot: the keys and the swipes over PDFKit's
// and Quick Look's views reach the stage through the event monitor, and no
// view of the system's stays once the gallery closes. Run with
// MYGO_FRAME_STATS=all to have mygo write how long each frame took.
//
//	MYGO_FRAME_STATS=all go run ./app/gallery/stagecheck -out <folder> 2> frames.log
//
// With -film and the recorder in ./film (swiftc -O -o <recorder>
// film/main.swift), it films instead every frame of pictures opening,
// turning and closing, twenty times, and judges each frame (judge.go): the
// results say what failed, and the frames that failed stay as pictures.
//
//	go run ./app/gallery/stagecheck -out <folder> -film <recorder>
//
// Only for developing the gallery. The window starts clear and goes under
// the desktop's picture before it turns opaque: nobody sees it, the app never
// comes to the front, and its events go to its own queue, not to the system.
// Pictures of it (-shots) need the terminal to have leave to record the
// screen.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/native"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/gallery"
	"github.com/liustack/mywhale/theme"
)

type id = objc.ID

type (
	point struct{ X, Y float64 }
	rect  struct{ X, Y, W, H float64 }
)

func sel(name string) objc.SEL { return objc.RegisterName(name) }
func class(name string) id     { return id(objc.GetClass(name)) }
func str(v string) id          { return class("NSString").Send(sel("stringWithUTF8String:"), v) }

var (
	cgScroll    func(source uintptr, units, wheels uint32, by, across, third int32) uintptr
	cgSetInt    func(ev uintptr, field uint32, v int64)
	cgSetFloat  func(ev uintptr, field uint32, v float64)
	cgSetPlace  func(ev uintptr, at point)
	cfRelease   func(ref uintptr)
	windowLevel func(key int32) int32
	keyEvent    func(cls id, cmd objc.SEL, kind uint, at point, mods uint, when float64, win int, ctx, chars, plain id, again bool, code uint16) id
)

var load = sync.OnceFunc(func() {
	cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_GLOBAL|purego.RTLD_LAZY)
	if err != nil {
		log.Fatal(err)
	}
	purego.RegisterLibFunc(&cgScroll, cg, "CGEventCreateScrollWheelEvent2")
	purego.RegisterLibFunc(&cgSetInt, cg, "CGEventSetIntegerValueField")
	purego.RegisterLibFunc(&cgSetFloat, cg, "CGEventSetDoubleValueField")
	purego.RegisterLibFunc(&cgSetPlace, cg, "CGEventSetLocation")
	purego.RegisterLibFunc(&cfRelease, cg, "CFRelease")
	purego.RegisterLibFunc(&windowLevel, purego.RTLD_DEFAULT, "CGWindowLevelForKey")
	purego.RegisterLibFunc(&keyEvent, purego.RTLD_DEFAULT, "objc_msgSend") // Send takes no arguments as narrow as the last two
})

const width, height = 1000, 700

type check struct {
	win     *mygo.Window
	v       *gallery.Viewer
	paths   []string
	out     string
	shots   bool
	report  map[string]any
	closing int
	done    bool
	set     string // what -film films
}

func main() {
	out := flag.String("out", "", "the folder the results and pictures go to")
	shots := flag.Bool("shots", false, "take pictures of the window")
	dark := flag.Bool("dark", false, "in the dark appearance")
	night := flag.Bool("night", false, "on the stage that is always dark")
	film := flag.String("film", "", "the recorder (stagecheck/film): film files opening, turning and closing, and judge every frame")
	set := flag.String("set", "pictures", "what -film films: pictures, ours (Markdown, text, a table, an archive, a file of no kind, a web page, a video and a sound), or papers (PDFs and a Word document)")
	flag.IntVar(&films, "times", films, "how many times -film opens, turns and closes")
	flag.Parse()
	if *out == "" {
		log.Fatal("stagecheck: -out is needed")
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	load()
	dir, err := os.MkdirTemp("", "stagecheck")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(dir)
	w := fake.CalmIn(dir, func() time.Time { return time.Date(2026, 12, 25, 10, 24, 0, 0, time.UTC) }, 0)
	before := len(w.Services().Artifacts.Files(fake.Main))
	w.Exhibit()
	fs := w.Services().Artifacts.Files(fake.Main)
	ck := &check{out: *out, shots: *shots, set: *set, report: map[string]any{}}
	for _, f := range fs[:len(fs)-before] {
		ck.paths = append(ck.paths, f.Path)
	}
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory) // never in front of the user's apps
	mygo.App.WhenReady(func() {
		if *dark {
			mygo.Theme.SetSource(mygo.ThemeDark)
		}
		ck.v = gallery.NewViewer(gallery.Options{
			Window:  func() uintptr { return ck.win.NativeHandle() },
			Forward: func(ev uintptr) bool { return ck.win.ForwardEvent(ev) },
			Trial:   gallery.Trial{NightStage: *night},
		})
		ck.win = mygo.NewWindow(mygo.WindowOptions{Unseen: true, Width: width, Height: height, Content: ui.View(func() {
			theme.Apply(ui.Current())
			ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative), s.Background(theme.Canvas)).Children(func() {
				ui.Text("the talk")
				ck.v.View()
			})
		})})
		ck.win.OnClose(func(e *mygo.CloseEvent) {
			if !e.Quitting && !ck.done {
				e.PreventDefault() // the panel of a window nobody sees closes at an Escape nothing took
				ck.closing++
			}
		})
		if *film != "" {
			go ck.runFilm(*film)
			return
		}
		go ck.run()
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

func (ck *check) ui(fn func()) {
	done := make(chan struct{})
	ck.win.Update(func() { defer close(done); fn() })
	<-done
}

func (ck *check) nswin() id { return id(ck.win.NativeHandle()) }

// runFilm films the pictures (film.go), in the window nobody sees.
func (ck *check) runFilm(recorder string) {
	defer ck.finish()
	ck.under()
	time.Sleep(time.Second)
	ck.filmKinds(recorder, ck.set)
}

func (ck *check) finish() {
	b, _ := json.MarshalIndent(ck.report, "", "  ")
	if err := os.WriteFile(filepath.Join(ck.out, "results.json"), b, 0o644); err != nil {
		log.Println(err)
	}
	fmt.Println(string(b))
	ck.done = true
	ck.win.Destroy()
	mygo.App.Quit()
}

// under puts the window under the desktop's picture, and only then makes it
// opaque: nobody sees it.
func (ck *check) under() {
	onMain(func() {
		w := ck.nswin()
		w.Send(sel("setLevel:"), int(windowLevel(2))-1) // kCGDesktopWindowLevelKey
		w.Send(sel("setAlphaValue:"), 1.0)
	})
}

func (ck *check) run() {
	defer func() {
		b, _ := json.MarshalIndent(ck.report, "", "  ")
		if err := os.WriteFile(filepath.Join(ck.out, "results.json"), b, 0o644); err != nil {
			log.Println(err)
		}
		fmt.Println(string(b))
		ck.done = true
		ck.win.Destroy()
		mygo.App.Quit()
	}()
	onMain(func() {
		w := ck.nswin()
		w.Send(sel("setLevel:"), int(windowLevel(2))-1) // under the desktop's picture: kCGDesktopWindowLevelKey
		w.Send(sel("setAlphaValue:"), 1.0)
	})
	time.Sleep(time.Second)
	var names []string
	for _, p := range ck.paths {
		names = append(names, filepath.Base(p))
	}
	ck.report["files"] = names
	mark("open")
	ck.ui(func() { ck.v.Show(ck.paths, 0, nil) })
	time.Sleep(500 * time.Millisecond)
	ck.shoot("controls")
	time.Sleep(1500 * time.Millisecond)
	ck.shoot("open-0")

	// The right arrow through every file, a view of the system's holding the
	// keyboard where there is one.
	var went []string
	for i := 1; i < len(ck.paths); i++ {
		mark("turn " + strconv.Itoa(i))
		ck.focusSystem()
		ck.press(124, "")
		time.Sleep(1200 * time.Millisecond)
		went = append(went, filepath.Base(ck.path()))
		ck.shoot("turned-" + strconv.Itoa(i))
	}
	ck.report["right arrow, the system's view holding the keyboard"] = went
	ck.report["views of the system's showing"] = ck.views()

	// Two fingers over the middle: sideways goes back a file, up and down
	// stays.
	var swiped []string
	for _, g := range []struct {
		name   string
		dx, dy float64
		back   int // arrows back first
	}{
		{"sideways back", 600, 0, 0}, {"up and down", 0, -300, 0}, {"sideways back again, a little up", 600, 30, 0},
		{"up and down", 0, -300, 0}, {"sideways on", -600, 0, 0}, {"sideways on", -600, 0, 4},
	} {
		for range g.back {
			ck.press(123, "")
			time.Sleep(800 * time.Millisecond)
		}
		at := filepath.Base(ck.path())
		mark("swipe " + g.name)
		over := ck.gesture(width/2, height/2, g.dx, g.dy)
		time.Sleep(time.Second)
		swiped = append(swiped, fmt.Sprintf("%s over %s at %s: %s", g.name, over, at, filepath.Base(ck.path())))
	}
	ck.report["swipes over the middle"] = swiped

	mark("close")
	ck.press(53, "\x1b")
	time.Sleep(1500 * time.Millisecond)
	ck.report["open after Escape"] = ck.path() != ""
	ck.report["views of the system's after closing"] = ck.views()
	ck.report["close requests of the window"] = ck.closing

	// Opened again and again, on each kind.
	for _, i := range []int{0, 2, 5, 3, 0} {
		mark("open " + strconv.Itoa(i))
		ck.ui(func() { ck.v.Show(ck.paths, i, nil) })
		time.Sleep(1500 * time.Millisecond)
		mark("close " + strconv.Itoa(i))
		ck.press(53, "\x1b")
		time.Sleep(time.Second)
	}
	ck.report["views of the system's after opening five times more"] = ck.views()
	mark("end")
}

// mark writes where the check is, between the frames mygo logs.
func mark(what string) { log.Printf("stagecheck: mark %s", what) }

func (ck *check) path() string {
	var p string
	ck.ui(func() { p = ui.Untrack(ck.v.Path) })
	return p
}

// views counts the system's views in the window.
func (ck *check) views() map[string]int {
	out := map[string]int{}
	var walk func(v id)
	walk = func(v id) {
		for _, name := range []string{"PDFView", "QLPreviewView"} {
			if objc.Send[bool](v, sel("isKindOfClass:"), class(name)) {
				out[name]++
			}
		}
		subs := v.Send(sel("subviews"))
		for i := range objc.Send[uint](subs, sel("count")) {
			walk(subs.Send(sel("objectAtIndex:"), i))
		}
	}
	onMain(func() { walk(ck.nswin().Send(sel("contentView"))) })
	return out
}

// focusSystem gives the keyboard to the deepest view of the system's that
// takes it, as a click on it would.
func (ck *check) focusSystem() {
	onMain(func() {
		var found id
		var walk func(v id)
		walk = func(v id) {
			if found != 0 {
				return
			}
			if objc.Send[bool](v, sel("isKindOfClass:"), class("PDFView")) {
				found = v
				return
			}
			subs := v.Send(sel("subviews"))
			for i := range objc.Send[uint](subs, sel("count")) {
				walk(subs.Send(sel("objectAtIndex:"), i))
			}
		}
		walk(ck.nswin().Send(sel("contentView")))
		if found != 0 {
			ck.nswin().Send(sel("makeFirstResponder:"), found)
		}
	})
}

// press sends a key to the app as the system would, for this window.
func (ck *check) press(code uint16, chars string) {
	onMain(func() {
		win := objc.Send[int](ck.nswin(), sel("windowNumber"))
		ev := keyEvent(class("NSEvent"), sel("keyEventWithType:location:modifierFlags:timestamp:windowNumber:context:characters:charactersIgnoringModifiers:isARepeat:keyCode:"),
			10, point{}, 0, 0, win, 0, str(chars), str(chars), false, code)
		// The app hands a key to its key window, and this one never is:
		// with mygo's own view holding the keyboard, the window takes it.
		// A view of the system's holding it, the app's monitor takes it
		// first, as it would.
		if r := ck.nswin().Send(sel("firstResponder")); r == 0 || objc.Send[string](r.Send(sel("className")), sel("UTF8String")) == "MyGoSurfaceView" || r == ck.nswin() {
			ck.nswin().Send(sel("sendEvent:"), ev)
			return
		}
		class("NSApplication").Send(sel("sharedApplication")).Send(sel("sendEvent:"), ev)
	})
}

// scroll is a touchpad's scroll at a point of the window, of this window.
func (ck *check) scroll(x, y, dx, dy float64, phase, momentum int64) id {
	ev := cgScroll(0, 0, 2, int32(dy), int32(dx), 0)
	defer cfRelease(ev)
	cgSetInt(ev, 88, 1) // continuous
	cgSetFloat(ev, 96, dy)
	cgSetFloat(ev, 97, dx)
	cgSetInt(ev, 99, map[int64]int64{0: 0, 1: 1, 4: 2, 8: 4}[phase])
	cgSetInt(ev, 123, map[int64]int64{0: 0, 1: 1, 4: 2, 8: 3}[momentum])
	// An event made in the program is no window's, and its place in the
	// window is its place on the screen: the one in the window is given.
	screen := objc.Send[struct{ X, Y, W, H float64 }](class("NSScreen").Send(sel("screens")).Send(sel("objectAtIndex:"), 0), sel("frame"))
	cgSetPlace(ev, point{x, screen.H - (height - y)})
	return class("NSEvent").Send(sel("eventWithCGEvent:"), ev)
}

// gesture has two fingers go by dx, dy over a point, in steps, lift, and the
// scroll go on a little by itself.
func (ck *check) gesture(x, y, dx, dy float64) string {
	const steps = 12
	// Over a view of the system's, the app hands it on, the gallery's
	// monitor first. Over mygo's own, the window: AppKit finds no window
	// for an event that has none.
	var over string
	onMain(func() {
		hit := ck.nswin().Send(sel("contentView")).Send(sel("hitTest:"), point{x, height - y})
		over = objc.Send[string](hit.Send(sel("className")), sel("UTF8String"))
	})
	send := func(ev func() id) {
		onMain(func() {
			if over == "MyGoSurfaceView" {
				ck.nswin().Send(sel("sendEvent:"), ev())
				return
			}
			class("NSApplication").Send(sel("sharedApplication")).Send(sel("sendEvent:"), ev())
		})
	}
	send(func() id { return ck.scroll(x, y, 0, 0, 1, 0) })
	for range steps {
		time.Sleep(8 * time.Millisecond)
		send(func() id { return ck.scroll(x, y, dx/steps, dy/steps, 4, 0) })
	}
	send(func() id { return ck.scroll(x, y, 0, 0, 8, 0) })
	for i, m := range []int64{1, 4, 4, 8} {
		time.Sleep(8 * time.Millisecond)
		k := math.Max(float64(3-i), 0) / 10
		send(func() id { return ck.scroll(x, y, dx/steps*k, dy/steps*k, 0, m) })
	}
	return over
}

// shoot takes a picture of the window alone, when asked to.
func (ck *check) shoot(name string) {
	if !ck.shots {
		return
	}
	var n int
	onMain(func() { n = objc.Send[int](ck.nswin(), sel("windowNumber")) })
	if err := exec.Command("screencapture", "-x", "-o", "-l", strconv.Itoa(n), filepath.Join(ck.out, name+".png")).Run(); err != nil {
		log.Println("stagecheck:", err)
	}
}
