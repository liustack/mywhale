//go:build darwin

package main

import (
	"fmt"
	"math"
	"time"

	"github.com/ebitengine/purego/objc"
)

// The phases of a scroll on a touchpad, as NSEvent has them.
const (
	began   = 1
	changed = 4
	ended   = 8
)

// The fields of a CGEvent that make a scroll a touchpad's.
const (
	fieldContinuous = 88
	fieldAcross     = 97 // kCGScrollWheelEventPointDeltaAxis2
	fieldDown       = 96
	fieldPhase      = 99
	fieldMomentum   = 123
	fieldWindow     = 91
	fieldWindowFor  = 92
)

// scroll is a touchpad's scroll at a point of the window. An event made in
// the program is no window's: its place on the screen is given as the one in
// the window, which is how the window finds the view under it.
func (sp *spike) scroll(x, y, dx, dy float64, phase, momentum int64) id {
	ev := cgScroll(0, 0, 2, int32(dy), int32(dx), 0)
	defer cfRelease(ev)
	cgSetInt(ev, fieldContinuous, 1)
	cgSetFloat(ev, fieldDown, dy)
	cgSetFloat(ev, fieldAcross, dx)
	// CGEvent's phases: 1 began, 2 changed, 4 ended. Its momentum's: 1
	// began, 2 goes on, 3 ended.
	cgSetInt(ev, fieldPhase, map[int64]int64{0: 0, began: 1, changed: 2, ended: 4}[phase])
	cgSetInt(ev, fieldMomentum, map[int64]int64{0: 0, began: 1, changed: 2, ended: 3}[momentum])
	screen := objc.Send[rect](class("NSScreen").Send(sel("screens")).Send(sel("objectAtIndex:"), 0), sel("frame"))
	cgSetPlace(ev, point{x, screen.H - (height - y)})
	return class("NSEvent").Send(sel("eventWithCGEvent:"), ev)
}

// dispatch hands an event to the app as AppKit does with one from the
// system: the monitor first, if it is on, and the window then, unless the
// monitor kept it. The window is told in so many words: an event made in the
// program has none.
func (sp *spike) dispatch(ev id) {
	if monitor != 0 {
		passed = false
		class("NSApplication").Send(sel("sharedApplication")).Send(sel("sendEvent:"), ev)
		if !passed {
			return
		}
	}
	if objc.Send[int](ev, sel("type")) == 22 {
		handed++
	}
	sp.nswin().Send(sel("sendEvent:"), ev)
}

// handed counts the scrolls the window got, past the monitor.
var handed int

// passed tells that the monitor gave back the event it was handed last.
var passed bool

// gesture has two fingers go by dx, dy over a point, in steps, lift, and
// the scroll go on a little by itself, as it does after a flick.
func (sp *spike) gesture(x, y, dx, dy float64) {
	const steps = 10
	onMain(func() { sp.dispatch(sp.scroll(x, y, 0, 0, began, 0)) })
	for range steps {
		time.Sleep(8 * time.Millisecond)
		onMain(func() { sp.dispatch(sp.scroll(x, y, dx/steps, dy/steps, changed, 0)) })
	}
	onMain(func() { sp.dispatch(sp.scroll(x, y, 0, 0, ended, 0)) })
	for i, m := range []int64{began, changed, changed, ended} {
		time.Sleep(8 * time.Millisecond)
		k := float64(3-i) / 10
		onMain(func() { sp.dispatch(sp.scroll(x, y, dx/steps*k, dy/steps*k, 0, m)) })
	}
	time.Sleep(150 * time.Millisecond)
}

// scrolledBy is where the scroll view inside a view of the system's is.
func scrolledBy(v id) point {
	var sv id
	var walk func(v id)
	walk = func(v id) {
		if sv != 0 {
			return
		}
		if is(v, "NSScrollView") {
			sv = v
			return
		}
		subs := v.Send(sel("subviews"))
		for i := range objc.Send[uint](subs, sel("count")) {
			walk(subs.Send(sel("objectAtIndex:"), i))
		}
	}
	walk(v)
	if sv == 0 {
		return point{math.NaN(), math.NaN()}
	}
	return objc.Send[rect](sv.Send(sel("contentView")), sel("bounds")).point
}

// swipes: do two fingers going sideways over a view of the system's reach
// the stage, and those going up and down the view?
func (sp *spike) swipes() {
	res := map[string]any{}
	for i, v := range []*view{sp.pdf, sp.ql} {
		name := []string{"pdf", "ql"}[i]
		sp.turnTo(i)
		r := map[string]any{}
		try := func(what string, dx, dy float64) {
			var before, after point
			onMain(func() { before = scrolledBy(v.h) })
			sp.onUI(func() { sp.scrolls = nil })
			onMain(func() { handed = 0 })
			sp.gesture(500, 350, dx, dy)
			var gave int
			onMain(func() { gave = handed })
			onMain(func() { after = scrolledBy(v.h) })
			var took []string
			sp.onUI(func() {
				for _, s := range sp.scrolls {
					took = append(took, fmt.Sprintf("%d:%.0f,%.0f", s.Phase, s.DX, s.DY))
				}
			})
			r[what] = map[string]any{"stage took": took, "view scrolled": fmt.Sprintf("%.0f,%.0f", after.X-before.X, after.Y-before.Y), "handed to the window": gave}
		}
		try("sideways, no monitor", -200, 0)
		try("down, no monitor", 0, -200)
		sp.watch(true)
		try("sideways", -200, 0)
		try("down", 0, -200)
		try("slanting, mostly sideways", -200, -60)
		sp.watch(false)
		res[name] = r
	}
	sp.report["2 swipes"] = res
}

// key is a key pressed, as the keyboard makes one.
func (sp *spike) key(code uint16) id {
	ev := cgKey(0, code, true)
	defer cfRelease(ev)
	return class("NSEvent").Send(sel("eventWithCGEvent:"), ev)
}

// keyboard: with a view of the system's holding the keyboard, do the
// gallery's keys still reach the gallery?
func (sp *spike) keyboard() {
	res := map[string]any{}
	keys := []struct {
		name string
		code uint16
	}{{"right", 124}, {"left", 123}, {"escape", 53}, {"space", 49}}
	for i, v := range []*view{sp.pdf, sp.ql} {
		name := []string{"pdf", "ql"}[i]
		sp.turnTo(i)
		r := map[string]any{}
		var first string
		onMain(func() {
			sp.nswin().Send(sel("makeFirstResponder:"), deepest(v.h))
			first = className(sp.nswin().Send(sel("firstResponder")))
		})
		r["first responder"] = first
		for _, k := range keys {
			for _, watched := range []bool{false, true} {
				sp.watch(watched)
				var before, after point
				var page0, page1 int
				onMain(func() { before, page0 = scrolledBy(v.h), pageOf(v.h) })
				sp.onUI(func() { sp.keys, sp.stageKey = nil, nil })
				onMain(func() { sp.dispatch(sp.key(k.code)) })
				time.Sleep(150 * time.Millisecond)
				onMain(func() { after, page1 = scrolledBy(v.h), pageOf(v.h) })
				var g, st []string
				var closes int
				sp.onUI(func() { g, st, closes = sp.keys, sp.stageKey, sp.closes; sp.closes = 0 })
				label := k.name
				if watched {
					label += ", monitor"
				}
				r[label] = map[string]any{"gallery took": g, "mygo took": st, "view scrolled": fmt.Sprintf("%.0f,%.0f", after.X-before.X, after.Y-before.Y), "page": fmt.Sprintf("%d to %d", page0, page1), "window asked to close": closes}
				sp.watch(false)
			}
			// Back where it was for the next key.
			onMain(func() { sp.nswin().Send(sel("makeFirstResponder:"), deepest(v.h)) })
		}
		res[name] = r
	}
	sp.report["3 keys"] = res
}

// deepest is the view inside v that takes the keyboard, as a click would
// give it: PDFView itself, or the first of Quick Look's that does.
func deepest(v id) id {
	if is(v, "PDFView") {
		return v
	}
	var found id
	var walk func(v id)
	walk = func(v id) {
		if found != 0 {
			return
		}
		subs := v.Send(sel("subviews"))
		for i := range objc.Send[uint](subs, sel("count")) {
			walk(subs.Send(sel("objectAtIndex:"), i))
		}
		if found == 0 && objc.Send[bool](v, sel("acceptsFirstResponder")) {
			found = v
		}
	}
	walk(v)
	if found == 0 {
		return v
	}
	return found
}

func pageOf(v id) int {
	if !is(v, "PDFView") {
		return -1
	}
	return objc.Send[int](v.Send(sel("document")), sel("indexForPage:"), v.Send(sel("currentPage")))
}

// The monitor, as the gallery would have it: the keys that are the gallery's
// go to it before the view with the keyboard, and a swipe over a view of the
// system's goes to the stage once it shows to be sideways.
var (
	monitor  id
	watching *spike
	// lock is the way the gesture under way goes: 0 not known yet, 1
	// sideways, 2 up and down. held is its start, kept back until then.
	lock int
	held id
	// over tells that the gesture started over a view of the system's.
	over bool
)

func (sp *spike) watch(on bool) {
	onMain(func() {
		if !on {
			if monitor != 0 {
				class("NSEvent").Send(sel("removeMonitor:"), monitor)
				monitor.Send(sel("release"))
				monitor = 0
			}
			return
		}
		if monitor != 0 {
			return
		}
		watching = sp
		block := objc.NewBlock(func(_ objc.Block, ev id) id { return watching.monitored(ev) })
		defer block.Release()
		const mask = 1<<10 | 1<<22 // key down, scroll wheel
		monitor = class("NSEvent").Send(sel("addLocalMonitorForEventsMatchingMask:handler:"), uint64(mask), block).Send(sel("retain"))
	})
}

func (sp *spike) monitored(ev id) id {
	// An event the system sends has its window: those the spike makes
	// have none, and are its window's.
	if w := ev.Send(sel("window")); w != 0 && w != sp.nswin() {
		return ev
	}
	passed = true
	switch objc.Send[int](ev, sel("type")) {
	case 10:
		code := objc.Send[uint16](ev, sel("keyCode"))
		name := map[uint16]string{123: "left", 124: "right", 53: "escape", 49: "space"}[code]
		if name == "" {
			return ev
		}
		sp.win.Update(func() { sp.keys = append(sp.keys, name) })
		passed = false
		return 0
	case 22:
		return sp.scrolled(ev)
	}
	return ev
}

// surface is mygo's view, which takes what is not over a view of the
// system's.
func (sp *spike) surface() id {
	subs := sp.nswin().Send(sel("contentView")).Send(sel("subviews"))
	for i := range objc.Send[uint](subs, sel("count")) {
		if v := subs.Send(sel("objectAtIndex:"), i); className(v) == "MyGoSurfaceView" {
			return v
		}
	}
	return 0
}

func (sp *spike) scrolled(ev id) id {
	content := sp.nswin().Send(sel("contentView"))
	surface := sp.surface()
	phase, momentum := objc.Send[int](ev, sel("phase")), objc.Send[int](ev, sel("momentumPhase"))
	if phase == began {
		// A gesture starts where the fingers are: over mygo's own, it
		// is mygo's all the way.
		hit := content.Send(sel("hitTest:"), objc.Send[point](ev, sel("locationInWindow")))
		lock, over = 0, hit != 0 && hit != surface
		if !over {
			return ev
		}
		if held != 0 {
			held.Send(sel("release"))
		}
		held = ev.Send(sel("retain"))
		passed = false
		return 0
	}
	if !over {
		return ev
	}
	dx, dy := objc.Send[float64](ev, sel("scrollingDeltaX")), objc.Send[float64](ev, sel("scrollingDeltaY"))
	if lock == 0 && (dx != 0 || dy != 0) {
		// mygo's slope for a swipe between pages (swipe.go).
		if math.Abs(dy) <= 0.5*math.Abs(dx) {
			lock = 1
		} else {
			lock = 2
		}
		if held != 0 {
			if lock == 1 {
				surface.Send(sel("scrollWheel:"), held)
			} else {
				// Where the gesture started, as AppKit would have sent it.
				content.Send(sel("hitTest:"), objc.Send[point](held, sel("locationInWindow"))).Send(sel("scrollWheel:"), held)
			}
			held.Send(sel("release"))
			held = 0
		}
	}
	if momentum == ended {
		over = false
	}
	if lock == 1 {
		// Sideways, with the momentum after it: the stage's.
		surface.Send(sel("scrollWheel:"), ev)
		passed = false
		return 0
	}
	return ev
}
