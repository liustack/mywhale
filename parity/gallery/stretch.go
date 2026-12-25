package main

import (
	"time"

	"github.com/ebitengine/purego/objc"
)

// stretch tells to how many points smaller the window is to be, each 60th of
// a second for one: a step more for half of it, and back.
func (b *board) stretch(to func(by float64), end func()) {
	step := time.NewTicker(time.Second / 60)
	defer step.Stop()
	for i := 1; i <= 60; i++ {
		<-step.C
		to(float64(min(i, 60-i) * 4))
	}
	if end != nil {
		end()
	}
}

type frame struct{ X, Y, W, H float64 }

// size sets the window's frame as AppKit does while the user drags its lower
// right corner, by points in from where it was.
func (b *board) size(by float64) {
	b.win.Update(func() {
		b.now()
		f := frame{b.whole.X, b.whole.Y + by, b.whole.W - by, b.whole.H - by}
		objc.ID(b.win.NativeHandle()).Send(objc.RegisterName("setFrame:display:"), f, true)
	})
}

// now is the window's frame, and keeps the first one asked for.
func (b *board) now() frame {
	f := objc.Send[frame](objc.ID(b.win.NativeHandle()), objc.RegisterName("frame"))
	if b.whole.W == 0 {
		b.whole = f
	}
	return f
}

// corner has the mouse do a where the window's lower right corner was, by
// points in, by an event in the program's queue, for the window's edges to
// take. Events tell where they are from the window's own corner, which moves.
func (b *board) corner(by float64, a act) {
	b.win.Update(func() {
		up := 1 + by - (b.now().Y - b.whole.Y)
		b.x, b.y = float32(b.whole.W-1-by), float32(float64(b.scene.H)-up)
		app := objc.ID(objc.GetClass("NSApplication")).Send(objc.RegisterName("sharedApplication"))
		app.Send(objc.RegisterName("postEvent:atStart:"), b.event(a), false)
	})
}
