package gallery

import (
	"testing"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// What the gallery's design rests on in AppKit and PDFKit, which no code of
// the gallery's does yet: if one of these stops holding on a new macOS, the
// design has to change. The spike in ./spike measures the rest, in a window.

// pdfWindow is a window that is never shown, holding a PDFView of two blank
// pages inside the frame that counts the keys coming up to it. The PDFView
// has the keyboard.
func pdfWindow(t *testing.T) (win, pdf id) {
	t.Helper()
	load()
	onMain(func() {
		win = class("NSWindow").Send(sel("alloc")).Send(sel("initWithContentRect:styleMask:backing:defer:"), rect{size: size{600, 400}}, uint(0), uint(2), false)
		win.Send(sel("setReleasedWhenClosed:"), false)
		frame := framed("MywhaleTestFrame", rect{size: size{600, 400}})
		win.Send(sel("setContentView:"), frame)
		frame.Send(sel("release"))
		pdf = framed("PDFView", rect{size: size{600, 400}})
		frame.Send(sel("addSubview:"), pdf)
		pdf.Send(sel("release"))
		doc := class("PDFDocument").Send(sel("alloc")).Send(sel("initWithData:"), class("NSData").Send(sel("dataWithBytes:length:"), []byte(leaflet), len(leaflet)))
		pdf.Send(sel("setDocument:"), doc)
		doc.Send(sel("release"))
		if !objc.Send[bool](win, sel("makeFirstResponder:"), pdf) {
			t.Fatal("the PDFView does not take the keyboard")
		}
	})
	t.Cleanup(func() { onMain(func() { win.Send(sel("close")); win.Send(sel("release")) }) })
	return win, pdf
}

// pressed is a key going down, as AppKit makes one.
func pressed(code uint16, chars string) id {
	// Send takes no arguments as narrow as the last two.
	var keyEvent func(cls id, cmd objc.SEL, kind uint, at point, mods uint, when float64, win int, ctx, chars, plain id, again bool, code uint16) id
	purego.RegisterLibFunc(&keyEvent, purego.RTLD_DEFAULT, "objc_msgSend")
	return keyEvent(class("NSEvent"), sel("keyEventWithType:location:modifierFlags:timestamp:windowNumber:context:characters:charactersIgnoringModifiers:isARepeat:keyCode:"),
		keyDown, point{}, 0, 0, 0, 0, str(chars), str(chars), false, code)
}

// watching puts a monitor of the app's events on, as the gallery will, which
// keeps every event it sees from going on; seen gets their types.
func watching(t *testing.T, mask uint64) *[]int {
	t.Helper()
	var seen []int
	var m id
	onMain(func() {
		block := objc.NewBlock(func(_ objc.Block, ev id) id {
			seen = append(seen, objc.Send[int](ev, sel("type")))
			return 0
		})
		defer block.Release()
		m = class("NSEvent").Send(sel("addLocalMonitorForEventsMatchingMask:handler:"), mask, block).Send(sel("retain"))
	})
	t.Cleanup(func() { onMain(func() { class("NSEvent").Send(sel("removeMonitor:"), m); m.Send(sel("release")) }) })
	return &seen
}

// A PDFView with the keyboard keeps the arrows and Space: they never come up
// to what is around it, which is why the gallery watches the keys of the app.
// A monitor sees them before any view does, with the PDFView holding the
// keyboard, and what it keeps reaches nothing.
func TestAPDFViewKeepsTheGallerysKeys(t *testing.T) {
	win, pdf := pdfWindow(t)
	keys := []struct {
		code  uint16
		chars string
	}{{123, "\uf702"}, {124, "\uf703"}, {49, " "}}
	onMain(func() {
		keysUp = 0
		for _, k := range keys {
			win.Send(sel("sendEvent:"), pressed(k.code, k.chars))
		}
		if keysUp != 0 {
			t.Errorf("%d of the arrows and Space came up from the PDFView", keysUp)
		}
		// A key it has no use for does come up.
		win.Send(sel("sendEvent:"), pressed(7, "x"))
		if keysUp != 1 {
			t.Errorf("an X came up from the PDFView %d times, want once", keysUp)
		}
	})
	seen := watching(t, 1<<keyDown)
	onMain(func() {
		at := objc.Send[rect](pdf.Send(sel("documentView")).Send(sel("enclosingScrollView")).Send(sel("contentView")), sel("bounds"))
		app := class("NSApplication").Send(sel("sharedApplication"))
		for _, k := range keys {
			app.Send(sel("sendEvent:"), pressed(k.code, k.chars))
		}
		if len(*seen) != len(keys) {
			t.Errorf("the monitor saw %d keys of %d", len(*seen), len(keys))
		}
		if now := objc.Send[rect](pdf.Send(sel("documentView")).Send(sel("enclosingScrollView")).Send(sel("contentView")), sel("bounds")); now != at {
			t.Errorf("the PDFView moved from %+v to %+v on keys the monitor kept", at, now)
		}
	})
}

// A touchpad's scroll comes to the monitor with its phase, before the view
// under the fingers: the gallery tells a swipe sideways from one up and down
// there.
func TestAMonitorSeesScrolls(t *testing.T) {
	var (
		scroll func(source uintptr, units, wheels uint32, by, across, third int32) uintptr
		setInt func(ev uintptr, field uint32, v int64)
	)
	cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		t.Fatal(err)
	}
	purego.RegisterLibFunc(&scroll, cg, "CGEventCreateScrollWheelEvent2")
	purego.RegisterLibFunc(&setInt, cg, "CGEventSetIntegerValueField")
	pdfWindow(t)
	var phases []int
	var across []float64
	var m id
	onMain(func() {
		block := objc.NewBlock(func(_ objc.Block, ev id) id {
			phases = append(phases, objc.Send[int](ev, sel("phase")))
			across = append(across, objc.Send[float64](ev, sel("scrollingDeltaX")))
			return 0
		})
		defer block.Release()
		m = class("NSEvent").Send(sel("addLocalMonitorForEventsMatchingMask:handler:"), uint64(1<<eventScroll), block).Send(sel("retain"))
	})
	t.Cleanup(func() { onMain(func() { class("NSEvent").Send(sel("removeMonitor:"), m); m.Send(sel("release")) }) })
	onMain(func() {
		app := class("NSApplication").Send(sel("sharedApplication"))
		// Made here and handed to the app, never to the system: nothing
		// moves the pointer.
		for _, step := range []struct {
			phase  int64
			across int32
		}{{1, 0}, {2, -20}, {4, 0}} {
			ev := scroll(0, 0, 2, 0, step.across, 0)
			setInt(ev, 88, 1) // continuous: a touchpad's
			setInt(ev, 99, step.phase)
			app.Send(sel("sendEvent:"), class("NSEvent").Send(sel("eventWithCGEvent:"), ev))
			letGo(ev)
		}
	})
	// NSEvent's phases: began, changed, ended.
	if want := []int{1, 4, 8}; len(phases) != 3 || phases[0] != want[0] || phases[1] != want[1] || phases[2] != want[2] || across[1] != -20 {
		t.Errorf("the monitor saw phases %v, sideways %v; want %v, and -20 in the second", phases, across, want)
	}
}

// The gallery can take a picture of a PDFView itself, as it draws in the
// app's process: no leave to record the screen is asked for.
func TestAPictureOfAPDFView(t *testing.T) {
	_, pdf := pdfWindow(t)
	onMain(func() {
		pdf.Send(sel("setBackgroundColor:"), class("NSColor").Send(sel("colorWithSRGBRed:green:blue:alpha:"), 1.0, 0.0, 1.0, 1.0))
		pdf.Send(sel("setDisplayMode:"), 0) // kPDFDisplaySinglePage: all of it, with ground beside
		pdf.Send(sel("setAutoScales:"), true)
		pdf.Send(sel("layoutDocumentView"))
		pdf.Send(sel("layoutSubtreeIfNeeded"))
		b := bounds(pdf)
		rep := pdf.Send(sel("bitmapImageRepForCachingDisplayInRect:"), b)
		pdf.Send(sel("cacheDisplayInRect:toBitmapImageRep:"), b, rep)
		white, magenta := 0, 0
		w, h := objc.Send[int](rep, sel("pixelsWide")), objc.Send[int](rep, sel("pixelsHigh"))
		for y := 0; y < h; y += 8 {
			for x := 0; x < w; x += 8 {
				c := rep.Send(sel("colorAtX:y:"), x, y).Send(sel("colorUsingColorSpace:"), class("NSColorSpace").Send(sel("sRGBColorSpace")))
				r, g, b := objc.Send[float64](c, sel("redComponent")), objc.Send[float64](c, sel("greenComponent")), objc.Send[float64](c, sel("blueComponent"))
				switch {
				case r > 0.9 && g > 0.9 && b > 0.9:
					white++
				case r > 0.8 && g < 0.5 && b > 0.8: // the bitmap's own colors move it a little
					magenta++
				}
			}
		}
		if white == 0 || magenta == 0 {
			t.Errorf("the picture has %d white points of the page and %d of the ground around it", white, magenta)
		}
	})
}
