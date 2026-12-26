//go:build darwin

package main

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/ebitengine/purego/objc"
)

// ground: the gray Quick Look lays under what it shows, which of its views
// paints it, and whether the stage can have it go.
func (sp *spike) ground() {
	sp.turnTo(1)
	r := map[string]any{}
	onMain(func() {
		r["layers"] = layers(sp.ql.h.Send(sel("layer")), 0)
		r["window ground"] = srgb(objc.Send[uintptr](sp.nswin().Send(sel("backgroundColor")), sel("CGColor")))
		r["window opaque"] = objc.Send[bool](sp.nswin(), sel("isOpaque"))
		r["content view layer ground"] = srgb(objc.Send[uintptr](sp.nswin().Send(sel("contentView")).Send(sel("layer")), sel("backgroundColor")))
	})
	shot := func(name string) {
		img, path, err := sp.shot("ground-" + name)
		if err != nil {
			r[name] = err.Error()
			return
		}
		r[name+", stage"] = pt(img, 20, 300).String()
		r[name] = fmt.Sprintf("%s at the left, %s in all of it, %s", colors(crop(img, margin+stripe+2, margin+60, margin+stripe+40, height-margin-20)),
			colors(crop(img, margin+stripe, margin, width-margin, height-margin)), filepath.Base(path))
	}
	shot("as it is")
	// Every view and layer of Quick Look's, cleared of its own ground.
	onMain(func() {
		var clear func(v id)
		clear = func(v id) {
			if is(v, "NSVisualEffectView") {
				v.Send(sel("setHidden:"), true)
			}
			if objc.Send[bool](v, sel("respondsToSelector:"), sel("setDrawsBackground:")) {
				v.Send(sel("setDrawsBackground:"), false)
			}
			if objc.Send[bool](v, sel("respondsToSelector:"), sel("_setDrawsBackground:")) {
				v.Send(sel("_setDrawsBackground:"), false)
			}
			if l := v.Send(sel("layer")); l != 0 {
				l.Send(sel("setBackgroundColor:"), uintptr(0))
			}
			subs := v.Send(sel("subviews"))
			for i := range objc.Send[uint](subs, sel("count")) {
				clear(subs.Send(sel("objectAtIndex:"), i))
			}
		}
		clear(sp.ql.h)
	})
	time.Sleep(500 * time.Millisecond)
	shot("cleared")
	// What shows through where Quick Look paints nothing: the window's
	// ground, under mygo's hole, or Quick Look's own?
	onMain(func() { sp.nswin().Send(sel("setBackgroundColor:"), color(0, 1, 0)) })
	time.Sleep(300 * time.Millisecond)
	shot("window ground green")
	// The view's own layer, given the stage's ground.
	onMain(func() {
		sp.nswin().Send(sel("setBackgroundColor:"), color(0, 1, 0))
		sp.ql.h.Send(sel("setWantsLayer:"), true)
		sp.ql.h.Send(sel("layer")).Send(sel("setBackgroundColor:"), objc.Send[uintptr](color(1, 0, 1), sel("CGColor")))
	})
	time.Sleep(300 * time.Millisecond)
	shot("view's layer magenta")
	sp.report["6 ground"] = r
}

// layers notes the layers under l, with their own grounds.
func layers(l id, depth int) []string {
	if l == 0 {
		return nil
	}
	bg := srgb(objc.Send[uintptr](l, sel("backgroundColor")))
	f := objc.Send[rect](l, sel("frame"))
	out := []string{fmt.Sprintf("%*s%s %.0fx%.0f ground %s", depth*2, "", className(l), f.W, f.H, bg)}
	subs := l.Send(sel("sublayers"))
	if subs != 0 {
		for i := range objc.Send[uint](subs, sel("count")) {
			out = append(out, layers(subs.Send(sel("objectAtIndex:"), i), depth+1)...)
		}
	}
	return out
}

// srgb writes a CGColor in sRGB.
func srgb(c uintptr) string {
	if c == 0 {
		return "none"
	}
	k := class("NSColor").Send(sel("colorWithCGColor:"), c).Send(sel("colorUsingColorSpace:"), class("NSColorSpace").Send(sel("sRGBColorSpace")))
	if k == 0 {
		return "not in sRGB"
	}
	return fmt.Sprintf("#%02x%02x%02x a%.2f", int(objc.Send[float64](k, sel("redComponent"))*255+0.5), int(objc.Send[float64](k, sel("greenComponent"))*255+0.5), int(objc.Send[float64](k, sel("blueComponent"))*255+0.5), objc.Send[float64](k, sel("alphaComponent")))
}
