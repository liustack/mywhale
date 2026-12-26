package gallery

import (
	"math"
	"sync"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/theme"
)

// The views of the system's take the keys and the swipes over them for
// their own, and nothing of them would reach the stage. While the gallery is
// open, a monitor of the app's events sees them first: the gallery's keys go
// to it, whatever has the keyboard, and two fingers going sideways over such
// a view go to the stage, as a swipe beside it does. Up and down stays the
// view's own. A swipe that starts beside such a view stays the stage's,
// should the view slide in under the fingers.

// The NSEvent types and phases the monitor tells apart.
const (
	eventKey     = 10
	eventScroll  = 22
	phaseBegan   = 1
	phaseEnded   = 8
	keyModifiers = 0xffff0000 &^ (1 << 16) // NSEventModifierFlagDeviceIndependentFlagsMask, Caps Lock aside
)

// The keys of the gallery the monitor takes, by key code.
var monitored = map[uint16]ui.Key{123: ui.KeyLeft, 124: ui.KeyRight, 53: ui.KeyEscape, 49: ui.KeySpace}

// watcher is the sitting the monitor watches for, and the gesture under way.
type watcher struct {
	sit     *sitting
	win     id
	forward func(uintptr) bool
	// lock is the way the gesture goes: 0 not known yet, 1 sideways, 2 up
	// and down. held is its start, kept back until that shows, and over
	// tells that it started over a view of the system's.
	lock int
	held id
	over bool
}

var (
	watchOnce sync.Once
	handler   objc.Block // the monitor's, made once for the app
	monitor   id
	watched   *watcher
)

// watch puts the monitor on for the sitting, and has stop take it off.
func (sit *sitting) watch() {
	o := sit.v.o
	if o.Window == nil || o.Forward == nil {
		return
	}
	load()
	watchOnce.Do(func() {
		handler = objc.NewBlock(func(_ objc.Block, ev id) id {
			if watched == nil {
				return ev
			}
			return watched.see(ev)
		})
	})
	watched = &watcher{sit: sit, win: id(o.Window()), forward: o.Forward}
	const mask = 1<<eventKey | 1<<eventScroll
	monitor = class("NSEvent").Send(sel("addLocalMonitorForEventsMatchingMask:handler:"), uint64(mask), handler).Send(sel("retain"))
	w := watched
	sit.stop = func() {
		if watched == w {
			watched = nil
		}
		w.letGo()
		if monitor != 0 {
			class("NSEvent").Send(sel("removeMonitor:"), monitor)
			monitor.Send(sel("release"))
			monitor = 0
		}
	}
}

func (w *watcher) letGo() {
	if w.held != 0 {
		w.held.Send(sel("release"))
		w.held = 0
	}
}

// see is the monitor: it gives back what goes on as it would, and 0 for what
// it took.
func (w *watcher) see(ev id) id {
	// Another window's events are its own. One the program made is no
	// window's (stagecheck's): it is taken for the gallery's.
	if win := ev.Send(sel("window")); win != 0 && win != w.win || w.sit.gone {
		return ev
	}
	switch objc.Send[int](ev, sel("type")) {
	case eventKey:
		return w.key(ev)
	case eventScroll:
		return w.scroll(ev)
	}
	return ev
}

func (w *watcher) key(ev id) id {
	k, ok := monitored[objc.Send[uint16](ev, sel("keyCode"))]
	if !ok || objc.Send[uint](ev, sel("modifierFlags"))&keyModifiers != 0 {
		return ev
	}
	// With mygo's own content holding the keyboard, as a field to type in
	// on a page does, the keys go there first, and on to the stage.
	if !w.system(w.win.Send(sel("firstResponder"))) {
		return ev
	}
	again := objc.Send[bool](ev, sel("isARepeat"))
	sit := w.sit
	sit.c.Post(func() {
		if !sit.gone {
			sit.key(ui.KeyEvent{Key: k, Repeat: again})
		}
	})
	return 0
}

// system reports whether a view is, or is in, a view of the system's the
// stage shows now.
func (w *watcher) system(v id) bool {
	if v == 0 {
		return false
	}
	for _, l := range w.sit.pages {
		if live := l.live.Peek(); live != nil {
			if own := id(live.NativeView()); own != 0 && objc.Send[bool](v, sel("isDescendantOf:"), own) {
				return true
			}
		}
	}
	return false
}

func (w *watcher) scroll(ev id) id {
	content := w.win.Send(sel("contentView"))
	at := objc.Send[point](ev, sel("locationInWindow"))
	phase, momentum := objc.Send[int](ev, sel("phase")), objc.Send[int](ev, sel("momentumPhase"))
	if phase == 0 && momentum == 0 {
		// A mouse's wheel: the stage's, when it turns the files.
		over := w.system(content.Send(sel("hitTest:"), at))
		if w.sit.v.o.Trial.WheelTurns && over && w.forward(uintptr(ev)) {
			return 0
		}
		if over {
			w.paged()
		}
		return ev
	}
	if phase == phaseBegan {
		// A gesture is the stage's or the view's from where the fingers
		// touch, and which way they go first.
		w.letGo()
		w.lock, w.over = 0, w.system(content.Send(sel("hitTest:"), at))
		if !w.over {
			return ev
		}
		w.held = ev.Send(sel("retain"))
		return 0
	}
	if !w.over {
		// It started beside the views, and is the stage's to its end: as
		// the pages follow the fingers, a view slides in under them, which
		// AppKit would hand the rest to.
		if w.system(content.Send(sel("hitTest:"), at)) && w.forward(uintptr(ev)) {
			return 0
		}
		return ev
	}
	dx, dy := objc.Send[float64](ev, sel("scrollingDeltaX")), objc.Send[float64](ev, sel("scrollingDeltaY"))
	if w.lock == 0 && (dx != 0 || dy != 0) {
		w.lock = 2
		if math.Abs(dy) <= float64(theme.SwipeSlope)*math.Abs(dx) && !w.slides(dx) {
			w.lock = 1
		}
		if held := w.held; held != 0 {
			if w.lock == 1 {
				w.forward(uintptr(held))
			} else if v := content.Send(sel("hitTest:"), objc.Send[point](held, sel("locationInWindow"))); v != 0 {
				v.Send(sel("scrollWheel:"), held) // as AppKit would have sent it
			}
			w.letGo()
		}
	}
	if momentum == phaseEnded {
		w.over = false // the stage took the momentum after the fingers too
	}
	if w.lock == 1 && w.forward(uintptr(ev)) {
		return 0
	}
	if w.lock == 2 {
		w.paged()
	}
	return ev
}

// slides reports whether the view that shows scrolls sideways itself, the
// way fingers going dx move it: it is zoomed in, and not at that edge yet.
// The gesture is the view's then, as it is from the edge on.
func (w *watcher) slides(dx float64) bool {
	l := w.sit.pages[w.sit.at.Peek()]
	if l == nil {
		return false
	}
	v, ok := l.live.Peek().(Sideways)
	return ok && v.Slides(dx)
}

// paged tells the stage the pages of the view that shows scroll.
func (w *watcher) paged() {
	sit := w.sit
	sit.c.Post(func() {
		if !sit.gone {
			sit.paged()
		}
	})
}
