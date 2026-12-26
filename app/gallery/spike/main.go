//go:build darwin

// Command spike puts a PDFView and a QLPreviewView on a stage mygo draws, in a
// window nobody sees, and measures what the design of the gallery rests on:
// whether what mygo paints over them shows and takes clicks, whether swipes
// and keys over them reach the gallery, whether they move in the frame mygo's
// paint does, whether a picture can be taken of them, and the gray Quick Look
// seems to put around a document.
//
//	go run ./app/gallery/spike -out <folder> [-pdf a.pdf] [-doc a.docx] [-dark] [-steps overlay,film]
//	swiftc -O -o /tmp/film app/gallery/spike/film/main.swift   # to film every frame:
//	go run ./app/gallery/spike -out <folder> -steps film -film /tmp/film
//
// It writes results.json and the pictures it read into the folder. Only for
// developing the gallery. The window starts clear and goes under the desktop's
// picture before it turns opaque: nobody sees it, the app never comes to the
// front, and the events it measures with go to its own queue, not to the
// system. Pictures of the window need the terminal to have leave to record
// the screen. It needs a mygo that draws windows nobody sees (WindowOptions.Unseen).
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/native" // lets the window show views of the system's
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/theme"
)

// Where things are, which the measures read the pictures by. They are what
// is measured with, not how the gallery will look.
const (
	width, height = 900, 600
	pages         = 3
	margin        = 40 // round each page's view
	stripe        = 8  // a bar mygo paints at the left edge of each view
	// The bar laid over each view of the system's, from its top left.
	barLeft, barTop, barWidth, barHeight = 20, 20, 120, 40
)

type spike struct {
	out      string
	win      *mygo.Window
	x        *ui.Animated // how far the pages moved left
	pdf, ql  *view
	clicks   int
	closes   int // the window was asked to close
	done     bool
	scrolls  []scrolled // the stage took
	keys     []string   // the gallery took, from the monitor
	stageKey []string   // mygo's content took, the window's way
	report   map[string]any
	steps    string
	recorder string // the film program, to film every frame
}

type scrolled struct {
	Phase    ui.ScrollPhase
	DX, DY   float32
	Momentum bool
}

func main() {
	out := flag.String("out", "", "the folder the pictures and results go to")
	pdf := flag.String("pdf", "/System/Library/ProductDocuments/ProductGuides/ENERGY STAR.pdf", "a PDF")
	doc := flag.String("doc", "/Applications/Numbers.app/Contents/Resources/FontTemplate.xlsx", "a document Quick Look shows")
	style := flag.Int("ql-style", 0, "QLPreviewView's style: 0 normal, 1 compact")
	dark := flag.Bool("dark", false, "in the dark appearance")
	recorder := flag.String("film", "", "the film program built from film/main.swift, to film every frame of the slides")
	steps := flag.String("steps", "overlay,pictures,swipes,keyboard,film", "what to measure: overlay, pictures, swipes, keyboard, film, ground")
	flag.Parse()
	if *out == "" {
		log.Fatal("spike: -out is needed")
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	load()
	sp := &spike{out: *out, report: map[string]any{}, steps: *steps, recorder: *recorder}

	// Never in front of the user's apps: a plain executable would bring
	// itself there as it starts.
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	mygo.App.WhenReady(func() {
		if *dark {
			mygo.Theme.SetSource(mygo.ThemeDark)
		}
		sp.pdf, sp.ql = &view{newPDF(*pdf)}, &view{newQL(*doc, *style)}
		sp.win = mygo.NewWindow(mygo.WindowOptions{Unseen: true, Width: width, Height: height, Content: ui.View(sp.view)})
		// The panel AppKit makes of a window nobody sees closes at an Escape
		// nothing else took: counted, not closed.
		sp.win.OnClose(func(e *mygo.CloseEvent) {
			if !e.Quitting && !sp.done {
				e.PreventDefault()
				sp.closes++
			}
		})
		go sp.run()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
	log.Println("spike: the app ended")
}

func (sp *spike) view() {
	sp.x = ui.NewAnimated(0, ui.Animation{Duration: time.Second, Ease: ui.Linear})
	ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Canvas)).
		OnScroll(func(ev ui.ScrollEvent) bool {
			sp.scrolls = append(sp.scrolls, scrolled{ev.Phase, ev.DX, ev.DY, ev.Momentum})
			return true
		}).
		OnKey(func(k ui.KeyEvent) bool {
			sp.stageKey = append(sp.stageKey, fmt.Sprint(k.Key))
			return false
		}).
		Children(func() {
			ui.Row().Style(s.Width(pages*width), s.Height(s.Fill), ui.LivePose(ui.AnimatedPose{X: sp.x})).Children(func() {
				sp.page(sp.pdf)
				sp.page(sp.ql)
				sp.page(nil)
			})
		})
}

// page is one of the pages: the view of the system's, or one mygo paints.
func (sp *spike) page(v *view) {
	ui.Row().Style(s.Width(width), s.Height(s.Fill), s.Padding(margin)).Children(func() {
		ui.Box().Style(s.Width(stripe), s.Height(s.Fill), s.Background(theme.Accent))
		if v == nil {
			ui.Box().Style(s.Grow(1), s.Height(s.Fill), s.Background(theme.Group))
			return
		}
		ui.NativeView(v).Style(s.Grow(1), s.Height(s.Fill)).Children(func() {
			// What the gallery lays over the system's views: its bar.
			ui.Box().Style(s.Position(s.Absolute), s.Top(barTop), s.Left(barLeft), s.Width(barWidth), s.Height(barHeight), s.Background(theme.Accent)).
				OnClick(func() { sp.clicks++ })
		})
	})
}

// newPDF makes a PDFView showing a file, on a background no page has.
func newPDF(path string) id {
	v := class("PDFView").Send(sel("alloc")).Send(sel("initWithFrame:"), rect{size: size{400, 300}})
	doc := class("PDFDocument").Send(sel("alloc")).Send(sel("initWithURL:"), class("NSURL").Send(sel("fileURLWithPath:"), str(path)))
	v.Send(sel("setDisplayMode:"), 1) // kPDFDisplaySinglePageContinuous
	v.Send(sel("setAutoScales:"), true)
	v.Send(sel("setBackgroundColor:"), color(1, 0, 1))
	v.Send(sel("setDocument:"), doc)
	doc.Send(sel("release"))
	return v
}

func newQL(path string, style int) id {
	v := class("QLPreviewView").Send(sel("alloc")).Send(sel("initWithFrame:style:"), rect{size: size{400, 300}}, style)
	v.Send(sel("setShouldCloseWithWindow:"), false)
	v.Send(sel("setPreviewItem:"), class("NSURL").Send(sel("fileURLWithPath:"), str(path)))
	return v
}

// main runs fn on the main thread, which AppKit's views belong to.
func onMain(fn func()) {
	mygo.RunOnMain(func() {
		p := class("NSAutoreleasePool").Send(sel("alloc")).Send(sel("init"))
		defer p.Send(sel("drain"))
		fn()
	})
}

// onUI runs fn on the UI thread, and waits for it.
func (sp *spike) onUI(fn func()) {
	done := make(chan struct{})
	sp.win.Update(func() { defer close(done); fn() })
	<-done
}

func (sp *spike) nswin() id { return id(sp.win.NativeHandle()) }

func (sp *spike) run() {
	defer func() {
		b, _ := json.MarshalIndent(sp.report, "", "  ")
		if err := os.WriteFile(filepath.Join(sp.out, "results.json"), b, 0o644); err != nil {
			log.Println(err)
		}
		fmt.Println(string(b))
		sp.done = true
		sp.win.Destroy()
		mygo.App.Quit()
	}()
	if err := sp.away(); err != nil {
		sp.report["away"] = err.Error()
		return
	}
	time.Sleep(2500 * time.Millisecond) // Quick Look takes its time
	sp.tree("page 0")
	sp.turnTo(1)
	sp.tree("page 1")
	// WebKit draws nothing in a window it finds out of sight, as this one
	// is, under the desktop: Quick Look's web view is told to draw anyway,
	// as mygo tells its own in a window nobody sees.
	onMain(func() { sp.report["web views drawing"] = awake(sp.ql.h) })
	time.Sleep(2 * time.Second)
	for _, step := range []struct {
		name string
		fn   func()
	}{{"overlay", sp.overlay}, {"pictures", sp.pictures}, {"swipes", sp.swipes}, {"keyboard", sp.keyboard}, {"film", sp.film}, {"ground", sp.ground}} {
		if !strings.Contains(sp.steps, step.name) {
			continue
		}
		log.Println("spike:", step.name)
		step.fn()
	}
}

// away puts the window, still clear, under the desktop's picture, which covers
// every screen, and only then makes it opaque: the window server pictures a
// window with its opacity, and nobody can see this one there.
func (sp *spike) away() error {
	var err error
	onMain(func() {
		w := sp.nswin()
		w.Send(sel("setLevel:"), desktopLevel()-1)
		if got := objc.Send[int](w, sel("level")); got >= desktopLevel() {
			err = fmt.Errorf("the window is at level %d, not under the desktop's %d", got, desktopLevel())
			return
		}
		w.Send(sel("setAlphaValue:"), 1.0)
	})
	return err
}

// tree notes the views the window holds.
func (sp *spike) tree(name string) {
	var lines []string
	var walk func(v id, depth int)
	walk = func(v id, depth int) {
		f := objc.Send[rect](v, sel("frame"))
		lines = append(lines, fmt.Sprintf("%*s%s %.0f,%.0f %.0fx%.0f", depth*2, "", className(v), f.X, f.Y, f.W, f.H))
		subs := v.Send(sel("subviews"))
		for i := range objc.Send[uint](subs, sel("count")) {
			walk(subs.Send(sel("objectAtIndex:"), i), depth+1)
		}
	}
	onMain(func() {
		walk(sp.nswin().Send(sel("contentView")), 0)
		w := sp.nswin()
		for _, v := range []*view{sp.pdf, sp.ql} {
			lines = append(lines, fmt.Sprintf("%s %#x in %s, window %#x, frame %+v", className(v.h), uintptr(v.h), className(v.h.Send(sel("superview"))), uintptr(v.h.Send(sel("window"))), objc.Send[rect](v.h, sel("frame"))))
		}
		lines = append(lines, fmt.Sprintf("window %s alpha %.2f occlusion %d visible %v level %d frame %+v", className(w), objc.Send[float64](w, sel("alphaValue")), objc.Send[int](w, sel("occlusionState")), objc.Send[bool](w, sel("isVisible")), objc.Send[int](w, sel("level")), objc.Send[rect](w, sel("frame"))))
	})
	sp.report["tree "+name] = lines
}
