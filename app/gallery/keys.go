package gallery

import (
	"github.com/ebitengine/purego/objc"
)

// The keys that are the gallery's on every page, by where they are on the
// keyboard: a PDF scrolls with the arrows and Space, and a film plays and
// steps with them, so the views would keep them.
var ours = map[uint16]bool{53: true /* Escape */, 49: true /* Space */, 123: true /* Left */, 124: true /* Right */}

// monitor is AppKit's token for watching the keys, while a gallery is open.
var monitor id

// watchKeys has the gallery see the keys before the view that has the
// keyboard.
func watchKeys() {
	if monitor != 0 {
		return
	}
	block := objc.NewBlock(func(_ objc.Block, ev id) id {
		win := ev.Send(sel("window"))
		if win == 0 {
			return ev
		}
		for _, g := range galleries {
			if g.stage.Send(sel("window")) == win && g.takes(ev, win.Send(sel("firstResponder"))) {
				return 0
			}
		}
		return ev
	})
	defer block.Release()
	monitor = class("NSEvent").Send(sel("addLocalMonitorForEventsMatchingMask:handler:"), uint64(1<<keyDown), block).Send(sel("retain"))
}

func unwatchKeys() {
	if len(galleries) > 0 || monitor == 0 {
		return
	}
	class("NSEvent").Send(sel("removeMonitor:"), monitor)
	monitor.Send(sel("release"))
	monitor = 0
}

// takes gives a key of the gallery's to the window, by the way the keys a view
// leaves go, when a view in the gallery has the keyboard, and reports whether
// it did.
func (g *Gallery) takes(ev, first id) bool {
	const chords = 1<<17 | 1<<18 | 1<<19 | 1<<20 // Shift, Control, Option, Command
	if !ours[objc.Send[uint16](ev, sel("keyCode"))] || objc.Send[uint](ev, sel("modifierFlags"))&chords != 0 {
		return false
	}
	if !is(first, "NSView") || !objc.Send[bool](first, sel("isDescendantOf:"), g.stage) {
		return false
	}
	g.stage.Send(sel("keyDown:"), ev)
	return true
}
