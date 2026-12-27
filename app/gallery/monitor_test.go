package gallery

import (
	"sync"
	"testing"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/theme"
)

// A scroll of the touchpad's, as the monitor reads an NSEvent: at a point of
// the window, in its phase of the fingers or of the throw after them.
type madeScroll struct {
	at              point
	phase, momentum int
	dx, dy          float64
}

var (
	madeOnce   sync.Once
	cgScroll   func(source uintptr, units, wheels uint32, by, across, third int32) uintptr
	cgSetInt   func(ev uintptr, field uint32, v int64)
	cgSetFloat func(ev uintptr, field uint32, v float64)
	cgSetPlace func(ev uintptr, at point)
)

// scrollOf is the NSEvent of a scroll, made here and never handed to the
// system: no window's, as the gallery takes those of the program. The
// window of the test lies at the bottom left of the screen, so that its
// points are the screen's.
func scrollOf(e madeScroll) id {
	madeOnce.Do(func() {
		cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			panic(err)
		}
		purego.RegisterLibFunc(&cgScroll, cg, "CGEventCreateScrollWheelEvent2")
		purego.RegisterLibFunc(&cgSetInt, cg, "CGEventSetIntegerValueField")
		purego.RegisterLibFunc(&cgSetFloat, cg, "CGEventSetDoubleValueField")
		purego.RegisterLibFunc(&cgSetPlace, cg, "CGEventSetLocation")
	})
	ev := cgScroll(0, 0, 2, 0, 0, 0)
	defer letGo(ev)
	cgSetInt(ev, 88, 1)      // continuous: a touchpad's
	cgSetFloat(ev, 96, e.dy) // the point deltas, up and down, and sideways
	cgSetFloat(ev, 97, e.dx)
	cgSetInt(ev, 99, map[int]int64{0: 0, phaseBegan: 1, phaseChanged: 2, phaseEnded: 4}[e.phase])
	cgSetInt(ev, 123, map[int]int64{0: 0, phaseBegan: 1, phaseChanged: 2, phaseEnded: 3}[e.momentum])
	// CoreGraphics counts from the top of the main screen, AppKit from its
	// bottom.
	high := objc.Send[rect](class("NSScreen").Send(sel("screens")).Send(sel("firstObject")), sel("frame")).H
	cgSetPlace(ev, point{e.at.X, high - e.at.Y})
	return class("NSEvent").Send(sel("eventWithCGEvent:"), ev)
}

// The phases of NSEvent the made-up scrolls go through, past began and
// ended.
const phaseChanged = 4

// The rest of two fingers' swipe that started beside the views of the
// system's is the stage's, though one of them slides in under the fingers as
// the pages follow them: AppKit hands what comes after to the view under the
// pointer, and the stage would never hear that they let go. The pages would
// stay where the fingers left them, halfway to a PDF, a document or a video.
// A swipe that starts over such a view sideways is the stage's from its
// start, as before.
func TestASwipeStaysWhereItStarted(t *testing.T) {
	load()
	ground, _, _ := theme.Stage.Pair()
	kinds := map[string]Kind{"pdf": pdfs, "document": documents, "film": films}
	for name, k := range kinds {
		t.Run(name, func(t *testing.T) {
			var (
				win, content, view id
				live               Live
			)
			onMain(func() {
				win = class("NSWindow").Send(sel("alloc")).Send(sel("initWithContentRect:styleMask:backing:defer:"), rect{size: size{600, 400}}, uint(0), uint(2), false)
				win.Send(sel("setReleasedWhenClosed:"), false)
				content = win.Send(sel("contentView")) // mygo's surface, as far as hit tests go
				live = k.Live(ground)
				view = id(live.NativeView())
				place(view, rect{point{600, 0}, size{600, 400}}) // the next page, beside the window
				content.Send(sel("addSubview:"), view)
			})
			t.Cleanup(func() {
				onMain(func() {
					live.Close()
					win.Send(sel("close"))
					win.Send(sel("release"))
				})
			})
			sit := &sitting{at: ui.NewSignal(0), pages: map[int]*leaf{1: {i: 1, kind: k, live: ui.NewSignal(live)}}}
			var forwarded []id
			w := &watcher{sit: sit, win: win, forward: func(ev uintptr) bool { forwarded = append(forwarded, id(ev)); return true }}

			// reaches reports whether the stage hears of ev: the monitor
			// hands it on, or gives it back to AppKit, which sends it to
			// the view under the pointer, mygo's surface or the system's.
			reaches := func(e madeScroll) (ok bool, to string) {
				onMain(func() {
					ev := scrollOf(e)
					if got := objc.Send[point](ev, sel("locationInWindow")); got != e.at || ev.Send(sel("window")) != 0 {
						t.Errorf("the scroll made at %v is at %v of window %v", e.at, got, ev.Send(sel("window")))
					}
					n := len(forwarded)
					back := w.see(ev)
					handed := len(forwarded) > n
					switch {
					case handed && back != 0:
						ok, to = false, "both the stage and AppKit"
					case handed:
						ok, to = true, "the stage"
					case back == 0:
						ok, to = false, "nobody"
					default:
						hit := content.Send(sel("hitTest:"), e.at)
						ok = hit == content
						to = objc.Send[string](hit.Send(sel("className")), sel("UTF8String"))
					}
				})
				return ok, to
			}
			at := point{450, 200}
			swipe := func(e madeScroll, step string) {
				t.Helper()
				e.at = at
				if ok, to := reaches(e); !ok {
					t.Errorf("%s went to %s, not the stage", step, to)
				}
			}
			swipe(madeScroll{phase: phaseBegan}, "the fingers touching beside the view")
			swipe(madeScroll{phase: phaseChanged, dx: -40}, "the first move")
			// The pages follow the fingers: the view slides in under them.
			onMain(func() { place(view, rect{point{300, 0}, size{600, 400}}) })
			swipe(madeScroll{phase: phaseChanged, dx: -40}, "a move once the view is under the fingers")
			swipe(madeScroll{phase: phaseEnded}, "the fingers letting go")
			swipe(madeScroll{momentum: phaseBegan, dx: -20}, "the throw")
			swipe(madeScroll{momentum: phaseChanged, dx: -10}, "the throw going on")
			swipe(madeScroll{momentum: phaseEnded}, "the throw ending")

			// Over the view, sideways: the stage's from the start, the touch
			// kept back until the way they go shows.
			n := len(forwarded)
			for _, e := range []madeScroll{{phase: phaseBegan}, {phase: phaseChanged, dx: -40}, {phase: phaseEnded}} {
				e.at = at
				onMain(func() {
					ev := scrollOf(e)
					if back := w.see(ev); back != 0 {
						t.Errorf("a swipe over the view: phase %d went to AppKit", e.phase)
					}
				})
			}
			if got := len(forwarded) - n; got != 3 {
				t.Errorf("a swipe sideways over the view: %d of its 3 events went to the stage", got)
			}
		})
	}
}
