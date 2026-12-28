//go:build darwin

// Package unseen works the window of the real application while nobody sees it,
// and writes down what it shows: the gallery above all, whose PDFs, Office
// documents and videos are drawn by views of the system's, which a program
// that links less than the application does not show, or shows where the
// application does not. So it is no program of its own. It runs in the
// application, in a build with -tags demo and nowhere else, on the engine and
// the database as they are:
//
//	MYWHALE_UNSEEN=<folder> go run -tags demo ./cmd/mywhale -harness fake -data <a new folder>
//
// What it does is a list of steps, apart by spaces, from MYWHALE_UNSEEN_STEPS,
// or Tour:
//
//	say:<words>         you say it to the whale whose chat shows
//	do:<command>        a command of the menu, by its ID in app/commands.go
//	files:<number>      waits until the whale has handed over so many files
//	open:<name>         a click on the file named so, as the window tells of it
//	goto:<name>         turns the gallery to the file named so, one by one
//	turn:<by>           the gallery's next file, 1, or the one before, -1
//	look:<name>         a picture of the window, <name>.png, and what its views
//	                    of the system's do, into the results
//	theme:<light|dark>  the appearance
//	click:<name>        a click on what is named so, the rightmost of them, _ for a space
//	clickat:<x>,<y>     a click at a point of the window, in points from its top left
//	key:<code>          a key going down and up, by its key code (124 the right arrow)
//	type:<words>        words of small letters and _ for a space, a key each,
//	                    as they are typed
//	put:<words>         words put where the keyboard is at once, as an input method hands
//	                    them over, each _ of them a space
//	web                 what has the keyboard, and of each web page in the window
//	                    its title, whether it is muted and whether it sounds
//	paint               has web pages paint though nobody sees them, soon after
//	                    one opens: it is given up when it draws nothing for 8 seconds
//	take:<path>         a file that comes from outside, as one dropped on the Dock's icon
//	lang:<tag>          the language of the app: start it with MYGO_LOCALE, or it stays chosen
//	swipe:<x>,<y>,<dx>,<dy>  two fingers on the touchpad going dx, dy over a point
//	wheel:<x>,<y>,<dy>  a notch of a mouse's wheel, up for a positive dy
//	pinch:<x>,<y>,<by>  two fingers pinching over a point, growing it by times by
//	rawswipe:…, rawpinch:…   the same, handed to the window past the app's monitors
//	rawdrag:…           a drag handed to the view under where it begins, past the window too
//	hold:<x>,<y>,<dx>,<dy>   two fingers going dx, dy over a point, and staying down
//	lift:<x>,<y>        the fingers held down leaving the touchpad there, with no throw
//	dblat:<x>,<y>       a double click at a point
//	move:<x>,<y>        the pointer moving to a point
//	drag:<x>,<y>,<dx>,<dy>   the mouse's button held from a point and let go dx, dy from it
//	pdf                 how far the PDF that shows is scrolled and zoomed, and the text
//	                    chosen in it, into the results
//	wait:<seconds>      a while
//	shot:<name>         a picture of the window alone, <name>.png
//	film:<name>,<seconds>   pictures one after another, with when each was taken in its name
//	reel:<name>,<by>    turns the gallery by files, with pictures of it on its way
//	state               what the gallery shows, into the results
//	views               the views of the system's in the window, into the results
//	deep                all the views of the window and their layers, into the results
//	watch:<seconds>     how the system's views show, as it changes, for a while
//	ax:<name>           what the window says it shows, <name>.txt
//	windows             the windows of the app that are open and their sizes, into the results
//	on:<title>          the steps after go to the window titled so, as Skills; on:MyWhale is the first
//	close               closes the window the steps go to, as its red button does, and goes back to the first
//
// The window is one of mygo's that nobody sees (WindowOptions.Unseen): it
// starts clear and goes under the desktop's picture before it turns opaque.
// The app never comes to the front: it is an accessory, its window never
// becomes key, and no event goes to the system: they are handed to the window's
// own views, in the app. A step stops the check if the app turned active all
// the same. The pictures are of the app's own window, read from the window
// server by the app itself, which needs no leave to record the screen.
//
// Being under the desktop is where it is not as the user has it. WebKit stops
// painting a page whose window it finds covered, as Quick Look's of a Word
// file: before a picture is taken those are told to paint all the same (paint).
//
// What it cannot tell: AppKit hands a pinch the app takes from its queue to
// no window the pointer is not over, and this one is under the desktop, so
// a pinch shows only past the monitors (rawpinch). PDFView does not scroll
// for two fingers made in the program, past the monitors too; a mouse's
// wheel it does. And WebKit has a web page know that it is hidden, so what
// moves in it by itself stands still at its first frame. And the keys a page
// that has the keyboard has no use for WebKit hands back by way of the key
// window, which this is not: after a click in a page the arrows turn nothing.
// Those stay for a person to try.
package unseen

import (
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"log"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/locales"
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

	cgWindowImage func(bounds rect, list, window, options uint32) uintptr
	cgWide        func(img uintptr) uintptr
	cgHigh        func(img uintptr) uintptr
	cgRGB         func() uintptr
	cgBitmap      func(data unsafe.Pointer, w, h, bits, row uintptr, space uintptr, info uint32) uintptr
	cgDraw        func(ctx uintptr, in rect, img uintptr)

	keyEvent   func(cls id, cmd objc.SEL, kind uint, at point, mods uint, when float64, win int, ctx, chars, plain id, again bool, code uint16) id
	mouseEvent func(cls id, cmd objc.SEL, kind uint, at point, mods uint, when float64, win int, ctx id, number, clicks int, pressure float32) id
)

var load = sync.OnceFunc(func() {
	cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_GLOBAL|purego.RTLD_LAZY)
	if err != nil {
		panic(err) // CoreGraphics is on every Mac
	}
	purego.RegisterLibFunc(&cgScroll, cg, "CGEventCreateScrollWheelEvent2")
	purego.RegisterLibFunc(&cgSetInt, cg, "CGEventSetIntegerValueField")
	purego.RegisterLibFunc(&cgSetFloat, cg, "CGEventSetDoubleValueField")
	purego.RegisterLibFunc(&cgSetType, cg, "CGEventSetType")
	purego.RegisterLibFunc(&cgSetPlace, cg, "CGEventSetLocation")
	purego.RegisterLibFunc(&cgPlace, cg, "CGEventGetLocation")
	purego.RegisterLibFunc(&cfRelease, cg, "CFRelease")
	purego.RegisterLibFunc(&cgWindowImage, cg, "CGWindowListCreateImage")
	purego.RegisterLibFunc(&cgWide, cg, "CGImageGetWidth")
	purego.RegisterLibFunc(&cgHigh, cg, "CGImageGetHeight")
	purego.RegisterLibFunc(&cgRGB, cg, "CGColorSpaceCreateDeviceRGB")
	purego.RegisterLibFunc(&cgBitmap, cg, "CGBitmapContextCreate")
	purego.RegisterLibFunc(&cgDraw, cg, "CGContextDrawImage")
	purego.RegisterLibFunc(&windowLevel, purego.RTLD_DEFAULT, "CGWindowLevelForKey")
	purego.RegisterLibFunc(&keyEvent, purego.RTLD_DEFAULT, "objc_msgSend")
	purego.RegisterLibFunc(&mouseEvent, purego.RTLD_DEFAULT, "objc_msgSend")
})

type check struct {
	win    *mygo.Window // the one the steps go to
	first  *mygo.Window // the app's main one
	model  *app.Window
	sv     app.Services
	out    string
	report []string
	raw    bool // events go to the window, past the app's monitors
	over   bool // a step could not be done, and those after would tell nothing
}

// Name is what the app is called meanwhile, so that it is not the one that runs
// already, which it would bring to the front.
const Name = "MyWhale Unseen Check"

// Tour asks the pretended dsh for a file of every kind, opens one from the chat
// and looks at each, in the light and the dark appearance, and at one kind of
// each of the system's views halfway to the next file. Last it marks parts of a PDF
// and of a picture.
func Tour() []string {
	steps := strings.Fields("wait:1 say:给我看看文件 files:14 wait:8 shot:chat open:行程说明.docx wait:3 shot:opened")
	for _, look := range []string{"light", "dark"} {
		steps = append(steps, "theme:"+look, "wait:1")
		for _, f := range [][2]string{
			{"对比图-浅色.png", "png"}, {"photo.heic", "heic"}, {"runs.pdf", "pdf"}, {"film.mov", "mov"}, {"行程说明.docx", "docx"}, {"预算.xlsx", "xlsx"}, {"生词表.csv", "csv"},
			{"发布会.pptx", "pptx"}, {"断网重发.mp4", "mp4"}, {"怎么装.txt", "txt"}, {"浅草的灯笼.html", "html"}, {"五天行程.md", "md"},
		} {
			steps = append(steps, "goto:"+f[0], "wait:3", "look:"+f[1]+"-"+look)
		}
	}
	steps = append(steps, "theme:light")
	// Pulled aside and held there: the view of the system's lies where its
	// page does. Then on to the next file.
	for _, f := range [][2]string{{"runs.pdf", "pdf"}, {"film.mov", "mov"}, {"行程说明.docx", "docx"}, {"预算.xlsx", "xlsx"}, {"发布会.pptx", "pptx"}, {"断网重发.mp4", "mp4"}} {
		steps = append(steps, "goto:"+f[0], "wait:2", "hold:460,300,300,0", "wait:0.5", "look:"+f[1]+"-half", "lift:760,300", "wait:1", "goto:"+f[0], "wait:1", "reel:"+f[1]+",1", "wait:1", "shot:"+f[1]+"-next")
	}
	// Turned past, and pulled back in: the document shows as it comes.
	for _, f := range [][2]string{{"行程说明.docx", "docx"}, {"预算.xlsx", "xlsx"}, {"发布会.pptx", "pptx"}} {
		steps = append(steps, "goto:"+f[0], "wait:2", "turn:1", "wait:2", "hold:20,300,1190,0", "wait:0.05", "shot:"+f[1]+"-back", "lift:1200,300", "wait:1")
	}
	// A click on a thumbnail far from the file that shows: that file and no other.
	steps = append(steps, "goto:runs.pdf", "wait:2", "click:上一版.png", "film:pick,0.6")
	// A picture grown by a wheel, a pinch and two fingers going up, and a PDF by a pinch.
	for _, by := range [][2]string{{"wheel:620,380,3", "wheel"}, {"rawpinch:620,380,1.6", "pinch"}, {"rawswipe:620,380,0,60", "fingers"}} {
		steps = append(steps, "goto:photo.heic", "wait:1", by[0], "wait:1", "look:heic-"+by[1], "goto:runs.pdf", "wait:1")
	}
	steps = append(steps, "rawpinch:620,380,1.6", "wait:1", "pdf", "look:pdf-pinch")
	return append(steps, marking()...)
}

// marking marks parts of a PDF: a rectangle, a point, a rectangle on a page two
// fingers scrolled to, and one zoomed in. Then, out of the mode, a drag chooses the
// PDF's text again, and a picture has a part marked. In each picture the frame is
// around what was dragged over, and the small one above the field shows the same.
// Pinched smaller, the marks are as large as they were.
func marking() []string {
	return strings.Fields("goto:runs.pdf wait:1 do:standard wait:1 do:gallery-mark wait:1 " +
		"drag:320,220,200,60 wait:2 look:pdf-mark clickat:420,400 wait:2 look:pdf-mark-point " +
		"swipe:460,300,0,-900 wait:1 pdf drag:320,220,200,60 wait:2 look:pdf-mark-page " +
		"do:bigger do:bigger wait:1 drag:420,250,200,100 wait:2 look:pdf-mark-zoomed do:standard " +
		"do:gallery-mark wait:1 rawpinch:420,330,0.3 wait:1 pdf look:pdf-mark-out do:standard wait:1 drag:340,300,200,60 pdf look:pdf-chosen " +
		"goto:photo.heic wait:2 do:gallery-mark wait:1 drag:560,300,120,90 wait:2 look:heic-mark")
}

// Run works the window by steps, writes results.json and the pictures to out,
// and quits the app. Call it beside the main thread, once the window is there.
func Run(w *mygo.Window, m *app.Window, sv app.Services, out string, steps []string) {
	load()
	if err := os.MkdirAll(out, 0o755); err != nil {
		log.Println("unseen:", err)
		mygo.App.Quit()
		return
	}
	ck := &check{win: w, first: w, model: m, sv: sv, out: out}
	ck.run(steps)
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
	log.Println("unseen:", line)
	ck.report = append(ck.report, line)
}

func (ck *check) run(steps []string) {
	defer func() {
		b, _ := json.MarshalIndent(ck.report, "", "  ")
		if err := os.WriteFile(filepath.Join(ck.out, "results.json"), b, 0o644); err != nil {
			log.Println(err)
		}
		mygo.App.Quit()
	}()
	ck.sink()
	time.Sleep(2 * time.Second)
	for _, step := range steps {
		if ck.over {
			return
		}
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
					panic(fmt.Sprintf("unseen: %q: %v", step, err))
				}
				out = append(out, n)
			}
			return out
		}
		switch what {
		case "say":
			ck.speak(arg)
		case "do":
			ck.command(arg)
		case "files":
			ck.await(int(nums()[0]))
		case "open":
			ck.clickOn(locales.FilesPeekNamed(arg))
		case "goto":
			ck.goTo(arg)
		case "turn":
			n := nums()
			ck.win.Update(func() { ck.model.Gallery.Turn(int(n[0])) })
		case "look":
			ck.look(arg)
		case "theme":
			mygo.Theme.SetSource(map[string]mygo.ThemeSource{"light": mygo.ThemeLight, "dark": mygo.ThemeDark}[arg])
		case "reel":
			name, by, _ := strings.Cut(arg, ",")
			n, _ := strconv.Atoi(by)
			ck.reel(name, n)
		case "film":
			name, long, _ := strings.Cut(arg, ",")
			n, _ := strconv.ParseFloat(long, 64)
			ck.film(name, time.Duration(n*float64(time.Second)))
		case "wait":
			n := nums()
			time.Sleep(time.Duration(n[0] * float64(time.Second)))
		case "shot":
			ck.shoot(arg)
		case "click":
			ck.clickOn(strings.ReplaceAll(arg, "_", " "))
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
		case "drag":
			n := nums()
			ck.say("drag %.0f,%.0f by %.0f,%.0f over %s", n[0], n[1], n[2], n[3], ck.drag(n[0], n[1], n[2], n[3]))
		case "rawdrag":
			n := nums()
			ck.raw = true
			ck.say("drag past the monitors %.0f,%.0f by %.0f,%.0f over %s", n[0], n[1], n[2], n[3], ck.drag(n[0], n[1], n[2], n[3]))
			ck.raw = false
		case "key":
			n := nums()
			ck.press(uint16(n[0]), special[uint16(n[0])])
		case "type":
			ck.types(arg)
		case "put":
			ck.typeIn(strings.ReplaceAll(arg, "_", " "))
		case "take":
			ck.win.Update(func() { ck.model.Take([]string{arg}) })
		case "lang":
			mygo.App.SetLocale(arg)
		case "web":
			ck.web()
		case "paint":
			ck.paint()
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
		case "ax":
			ck.dumpAX(arg)
		case "windows":
			ck.windows()
		case "on":
			ck.turnTo(arg)
		case "close":
			ck.win.Close()
			ck.win = ck.first
		default:
			ck.say("STOP: no step %q", step)
			return
		}
	}
	if ck.active() {
		ck.say("STOP: the app came to the front")
	}
}

// sink puts the window the steps go to under the desktop's picture, and
// turns it opaque there.
func (ck *check) sink() {
	onMain(func() {
		w := ck.nswin()
		w.Send(sel("setLevel:"), int(windowLevel(2))-1) // kCGDesktopWindowLevelKey
		w.Send(sel("setAlphaValue:"), 1.0)
	})
}

// title is what a window is called.
func title(w *mygo.Window) (name string) {
	onMain(func() { name = text(id(w.NativeHandle()).Send(sel("title"))) })
	return name
}

// windows says which windows of the app are open.
func (ck *check) windows() {
	for _, w := range mygo.Windows() {
		b := w.Bounds()
		ck.say("window %q %dx%d", title(w), b.Width, b.Height)
	}
}

// turnTo has the steps after go to the window titled name.
func (ck *check) turnTo(name string) {
	for _, w := range mygo.Windows() {
		if title(w) == name {
			ck.win = w
			ck.sink()
			return
		}
	}
	ck.stop("no window %q", name)
}

// active reports whether the app is the one in front: it must never be.
func (ck *check) active() bool {
	var on bool
	onMain(func() { on = objc.Send[bool](class("NSApplication").Send(sel("sharedApplication")), sel("isActive")) })
	return on
}

// now is the file the gallery shows, "" while it is closed.
func (ck *check) now() (path string, zoomable bool) {
	done := make(chan struct{})
	ck.win.Update(func() {
		defer close(done)
		if g := ck.model.Gallery; g != nil && ui.Untrack(g.Showing) {
			path, zoomable = ui.Untrack(g.Path), ui.Untrack(g.Zoomable)
		}
	})
	<-done
	return path, zoomable
}

func (ck *check) state() {
	path, zoomable := ck.now()
	ck.say("gallery at %q zoomable %v", filepath.Base(path), zoomable)
}

// whale is the first there is.
func (ck *check) whale() int64 { return ck.sv.Whales.Whales()[0].ID }

// speak says words to the whale, once the engine, which is just starting,
// takes them.
func (ck *check) speak(words string) {
	var err error
	for end := time.Now().Add(patience); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if err = ck.sv.Conversations.Send(ck.whale(), chat.Draft{Text: words}); err == nil {
			ck.say("said %q", words)
			return
		}
	}
	ck.say("%q was not taken: %v", words, err)
}

// patience is how long the check waits for what the app is to do.
const patience = time.Minute

func (ck *check) await(n int) {
	for end := time.Now().Add(patience); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if got := len(ck.sv.Artifacts.Files(ck.whale())); got >= n {
			ck.say("%d files", got)
			return
		}
	}
	ck.stop("no %d files, but %d", n, len(ck.sv.Artifacts.Files(ck.whale())))
}

// command does a command of the menu.
func (ck *check) command(name string) {
	done := make(chan string, 1)
	ck.win.Update(func() {
		for _, g := range ck.model.Commands() {
			for _, c := range g.Commands {
				if c.ID != name {
					continue
				}
				if c.Ready != nil && !ui.Untrack(c.Ready) {
					done <- "is grayed"
					return
				}
				c.Do()
				done <- "done"
				return
			}
		}
		done <- "is not there"
	})
	ck.say("command %s %s", name, <-done)
}

// goTo turns the gallery to a file, as the arrows do.
func (ck *check) goTo(name string) {
	for _, by := range []int{1, -1} {
		for {
			at, _ := ck.now()
			if at == "" {
				ck.stop("no gallery to turn to %q", name)
				return
			}
			if filepath.Base(at) == name {
				return
			}
			could := make(chan bool, 1)
			ck.win.Update(func() {
				g := ck.model.Gallery
				could <- ui.Untrack(func() bool { return g.CanTurn(by) })
				g.Turn(by)
			})
			if !<-could {
				break
			}
			time.Sleep(700 * time.Millisecond) // the page settles
		}
	}
	ck.stop("no %q in the gallery", name)
}

// look takes a picture of the file that shows, and says which it is and what
// the views of the system's do.
func (ck *check) look(name string) {
	ck.state()
	ck.views()
	ck.paint()
	time.Sleep(time.Second)
	ck.shoot(name)
}

// reel turns the gallery by files, and takes pictures of it on its way.
func (ck *check) reel(name string, by int) {
	ck.paint()
	time.Sleep(time.Second) // as look has it: a page told to paint takes a while
	ck.win.Update(func() { ck.model.Gallery.Turn(by) })
	ck.film(name, 600*time.Millisecond)
}

// film takes pictures one after another for so long, each named by when it was taken.
// They are written once all are taken: writing one takes longer than most of what
// happens between two.
func (ck *check) film(name string, long time.Duration) {
	type frame struct {
		img *image.RGBA
		at  time.Duration
	}
	var taken []frame
	for start := time.Now(); time.Since(start) < long; {
		at := time.Since(start)
		img, err := ck.picture()
		if err != nil {
			ck.say("no picture %s: %v", name, err)
			return
		}
		taken = append(taken, frame{img, at})
	}
	for i, f := range taken {
		ck.write(fmt.Sprintf("%s-%02d-%03dms", name, i, f.at.Milliseconds()), f.img)
	}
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

// stop says why the check goes no further.
func (ck *check) stop(format string, args ...any) {
	ck.say("STOP: "+format, args...)
	ck.over = true
}

// seen reports whether the middle of an element is in the window: what is
// scrolled away is told of too.
func (ck *check) seen(n node) bool {
	x, y := n.frame.X+n.frame.W/2, n.frame.Y+n.frame.H/2
	b := ck.win.Bounds()
	return n.frame.W > 0 && n.frame.H > 0 && x > 0 && y > 0 && x < float64(b.Width) && y < float64(b.Height)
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
		if !strings.Contains(n.label, name) || !ck.seen(n) {
			continue
		}
		n, is := n, n.label == name
		if at == nil || is && !exact || is == exact && n.frame.X > at.frame.X {
			at, exact = &n, is
		}
	}
	if at == nil {
		ck.stop("no %q to click", name)
		return
	}
	x, y := at.frame.X+at.frame.W/2, at.frame.Y+at.frame.H/2
	ck.say("click %q (%s) at %.0f,%.0f", name, at.role, x, y)
	ck.click(x, y, 1)
}

// click is a press and a release of the mouse's button at a point of the
// window, handed to the view under it, which gets the keyboard, as the window
// hands it on: never through the window, which would make itself key and the app
// active.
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
		if hit != win.Send(sel("firstResponder")) && objc.Send[bool](hit, sel("acceptsFirstResponder")) {
			objc.Send[bool](win, sel("makeFirstResponder:"), hit)
		}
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

// drag is the mouse's button going down at a point of the window, the pointer
// going dx, dy with it held, and the button coming up. The app's monitors see
// it and the window hands it on, as it does a user's, to the view under where
// it went down: the window cannot become key, so a press leaves it where it is.
// It says what view that is. Raw, that view gets it as click hands a click.
func (ck *check) drag(x, y, dx, dy float64) string {
	const steps = 6
	var over string
	var view id
	for i := range steps + 2 {
		kind, do, f := uint(6), "mouseDragged:", float64(i)/steps
		switch i {
		case 0:
			kind, do = 1, "mouseDown:"
		case steps + 1:
			kind, do, f = 2, "mouseUp:", 1
		}
		to := point{x + dx*f, y + dy*f}
		onMain(func() {
			win := ck.nswin()
			content := win.Send(sel("contentView"))
			at := point{to.X, objc.Send[rect](content, sel("frame")).H - to.Y}
			ev := mouseEvent(class("NSEvent"), sel("mouseEventWithType:location:modifierFlags:timestamp:windowNumber:context:eventNumber:clickCount:pressure:"),
				kind, at, 0, uptime(), objc.Send[int](win, sel("windowNumber")), 0, 0, 1, 1)
			if i == 0 {
				view = content.Send(sel("hitTest:"), at)
				over = text(view.Send(sel("className")))
			}
			if ck.raw {
				view.Send(sel(do), ev)
				return
			}
			ck.send(ev, to.X, to.Y)
		})
		time.Sleep(8 * time.Millisecond)
	}
	return over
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
// and a web page, which that monitor leaves alone, take it from the window.
func (ck *check) press(code uint16, chars string) {
	onMain(func() {
		win := ck.nswin()
		n := objc.Send[int](win, sel("windowNumber"))
		for _, kind := range []uint{10, 11} {
			ev := keyEvent(class("NSEvent"), sel("keyEventWithType:location:modifierFlags:timestamp:windowNumber:context:characters:charactersIgnoringModifiers:isARepeat:keyCode:"),
				kind, point{}, 0, uptime(), n, 0, str(chars), str(chars), false, code)
			if r := win.Send(sel("firstResponder")); r == 0 || r == win || slices.Contains([]string{"MyGoSurfaceView", "MyGoWebView"}, text(r.Send(sel("className")))) {
				win.Send(sel("sendEvent:"), ev)
				continue
			}
			class("NSApplication").Send(sel("sharedApplication")).Send(sel("sendEvent:"), ev)
		}
	})
}

// typeIn types words into mygo's view, as an input method hands them to it.
func (ck *check) typeIn(words string) {
	onMain(func() {
		ck.surface().Send(sel("insertText:replacementRange:"), str(words), nowhere)
	})
	ck.say("typed %q", words)
}

// nowhere is no range of a text: what is typed goes where the caret is.
var nowhere = struct{ At, Long uint }{math.MaxInt64, 0} // NSNotFound
// special is what the keys that type no letter have for one.
var special = map[uint16]string{123: "\uf702", 124: "\uf703", 125: "\uf701", 126: "\uf700", 53: "\x1b", 49: " ", 36: "\r", 48: "\t", 51: "\x7f", 6: "z"}

// letters are the key codes of a to z on the layout of the US.
var letters = [26]uint16{0, 11, 8, 2, 14, 3, 5, 4, 34, 38, 40, 37, 46, 45, 31, 35, 12, 15, 1, 17, 32, 9, 13, 7, 16, 6}

func (ck *check) types(words string) {
	for _, r := range words {
		switch {
		case r == '_':
			ck.press(49, " ")
		case r >= 'a' && r <= 'z':
			ck.press(letters[r-'a'], string(r))
		default:
			ck.stop("no key for %q", r)
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
}

// web asks WebKit itself, not the app. What a page wants to tell is in its title.
func (ck *check) web() {
	onMain(func() {
		win := ck.nswin()
		ck.say("the keyboard is with %s", text(win.Send(sel("firstResponder")).Send(sel("className"))))
		var walk func(v id)
		walk = func(v id) {
			if objc.Send[bool](v, sel("isKindOfClass:"), class("WKWebView")) {
				ck.say("web page %q muted %v sounds %v", text(v.Send(sel("title"))), objc.Send[uint](v, sel("_mediaMutedState"))&1 != 0, objc.Send[bool](v, sel("_isPlayingAudio")))
			}
			subs := v.Send(sel("subviews"))
			for i := range objc.Send[uint](subs, sel("count")) {
				walk(subs.Send(sel("objectAtIndex:"), i))
			}
		}
		walk(win.Send(sel("contentView")))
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

// pdfAt says how far the PDF that shows is scrolled, how far it zooms, and what
// is chosen in it.
func (ck *check) pdfAt() {
	onMain(func() {
		var walk func(v id)
		walk = func(v id) {
			if text(v.Send(sel("className"))) == "PDFView" {
				clip := v.Send(sel("documentView")).Send(sel("enclosingScrollView")).Send(sel("contentView"))
				b := objc.Send[rect](clip, sel("bounds"))
				chosen := text(v.Send(sel("currentSelection")).Send(sel("string")))
				ck.say("PDF scrolled to %.0f,%.0f, scale %.3f, chosen %q", b.X, b.Y, objc.Send[float64](v, sel("scaleFactor")), chosen)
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
	img, err := ck.picture()
	if err != nil {
		ck.say("no picture %s: %v", name, err)
		return
	}
	ck.write(name, img)
}

func (ck *check) write(name string, img *image.RGBA) {
	f, err := os.Create(filepath.Join(ck.out, name+".png"))
	if err == nil {
		err = errors.Join(png.Encode(f, img), f.Close())
	}
	if err != nil {
		ck.say("no picture %s: %v", name, err)
	}
}

// picture is the window as the window server puts it together, the views of
// the system's that other processes draw too.
func (ck *check) picture() (img *image.RGBA, err error) {
	onMain(func() {
		const (
			alone  = 1 << 3 // kCGWindowListOptionIncludingWindow
			framed = 1 << 0 // kCGWindowImageBoundsIgnoreFraming
			best   = 1 << 3 // kCGWindowImageBestResolution
		)
		none := rect{point{inf, inf}, size{0, 0}} // CGRectNull: as large as the window
		cg := cgWindowImage(none, alone, uint32(objc.Send[int](ck.nswin(), sel("windowNumber"))), framed|best)
		if cg == 0 {
			err = errors.New("the window server gives none")
			return
		}
		defer cfRelease(cg)
		w, h := int(cgWide(cg)), int(cgHigh(cg))
		img = image.NewRGBA(image.Rect(0, 0, w, h))
		space := cgRGB()
		defer cfRelease(space)
		ctx := cgBitmap(unsafe.Pointer(&img.Pix[0]), uintptr(w), uintptr(h), 8, uintptr(img.Stride), space, 1) // kCGImageAlphaPremultipliedLast
		if ctx == 0 {
			err = errors.New("no bitmap to draw it in")
			return
		}
		defer cfRelease(ctx)
		cgDraw(ctx, rect{size: size{float64(w), float64(h)}}, cg)
	})
	return img, err
}

var inf = math.Inf(1)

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
				if c := l.Send(sel("backgroundColor")); c != 0 {
					line += " on " + text(class("NSColor").Send(sel("colorWithCGColor:"), c).Send(sel("description")))
				}
				if objc.Send[bool](v, sel("respondsToSelector:"), sel("backgroundColor")) {
					if c := v.Send(sel("backgroundColor")); c != 0 {
						line += " view on " + text(c.Send(sel("description")))
					}
				}
				line += " looks " + text(v.Send(sel("effectiveAppearance")).Send(sel("name")))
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
			if depth > 20 {
				return
			}
			subs := v.Send(sel("subviews"))
			if objc.Send[uint](subs, sel("count")) == 0 {
				ck.layers(v.Send(sel("layer")), depth+1)
			}
			for i := range objc.Send[uint](subs, sel("count")) {
				walk(subs.Send(sel("objectAtIndex:"), i), depth+1)
			}
		}
		walk(win.Send(sel("contentView")).Send(sel("superview")), 0)
	})
}

// layers says the layers inside one, what a view that has no views of its own
// draws in.
func (ck *check) layers(l id, depth int) {
	if l == 0 || depth > 20 {
		return
	}
	subs := l.Send(sel("sublayers"))
	for i := range objc.Send[uint](subs, sel("count")) {
		sl := subs.Send(sel("objectAtIndex:"), i)
		f := objc.Send[rect](sl, sel("frame"))
		ck.say("%slayer %s %q %.1f,%.1f %.1fx%.1f opacity %.2f hidden %v border %.1f back %v contents %v delegate %s", strings.Repeat(". ", depth), text(sl.Send(sel("className"))), text(sl.Send(sel("name"))),
			f.X, f.Y, f.W, f.H, objc.Send[float32](sl, sel("opacity")), objc.Send[bool](sl, sel("isHidden")), objc.Send[float64](sl, sel("borderWidth")), sl.Send(sel("backgroundColor")) != 0, sl.Send(sel("contents")) != 0,
			text(sl.Send(sel("delegate")).Send(sel("className"))))
		ck.layers(sl, depth+1)
	}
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
