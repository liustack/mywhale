//go:build darwin

package main

import (
	"fmt"
	stdimage "image"
	_ "image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/ebitengine/purego/objc"
)

// shot takes a picture of the window as the window server shows it, of this
// window alone.
func (sp *spike) shot(name string) (stdimage.Image, string, error) {
	var n int
	onMain(func() { n = objc.Send[int](sp.nswin(), sel("windowNumber")) })
	path := filepath.Join(sp.out, name+".png")
	if out, err := exec.Command("screencapture", "-x", "-o", fmt.Sprintf("-l%d", n), path).CombinedOutput(); err != nil {
		return nil, path, fmt.Errorf("screencapture: %v %s", err, out)
	}
	img, err := readPNG(path)
	return img, path, err
}

func readPNG(path string) (stdimage.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := stdimage.Decode(f)
	return img, err
}

type rgb struct{ R, G, B uint8 }

func (c rgb) String() string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

func at(img stdimage.Image, x, y int) rgb {
	r, g, b, _ := img.At(x, y).RGBA()
	return rgb{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8)}
}

// scale is how many pixels of a picture of the window there are to a point.
func scale(img stdimage.Image) float64 { return float64(img.Bounds().Dx()) / width }

// pt is the color at a point of the window, from its top left.
func pt(img stdimage.Image, x, y float64) rgb {
	k := scale(img)
	return at(img, int(x*k), int(y*k))
}

// inWindow is a point of the window, from its top left, as AppKit has it
// in the window: from the bottom left.
func inWindow(x, y float64) point { return point{x, height - y} }

// hit is the view AppKit finds at a point of the window.
func (sp *spike) hit(x, y float64) id {
	var v id
	onMain(func() {
		content := sp.nswin().Send(sel("contentView"))
		v = content.Send(sel("hitTest:"), inWindow(x, y))
	})
	return v
}

func (sp *spike) mouse(kind int, x, y float64) id {
	return objc.Send[id](class("NSEvent"), sel("mouseEventWithType:location:modifierFlags:timestamp:windowNumber:context:eventNumber:clickCount:pressure:"),
		kind, inWindow(x, y), uint(0), uptime(), objc.Send[int](sp.nswin(), sel("windowNumber")), id(0), 0, 1, float32(1))
}

func uptime() float64 {
	return objc.Send[float64](class("NSProcessInfo").Send(sel("processInfo")), sel("systemUptime"))
}

// click presses and lets go at a point of the window, on the view AppKit
// finds there: what the window does with a press, the view does.
func (sp *spike) click(x, y float64) {
	onMain(func() {
		v := sp.nswin().Send(sel("contentView")).Send(sel("hitTest:"), inWindow(x, y))
		v.Send(sel("mouseDown:"), sp.mouse(1, x, y))
		v.Send(sel("mouseUp:"), sp.mouse(2, x, y))
	})
	time.Sleep(100 * time.Millisecond)
}

// turnTo shows page i at once.
func (sp *spike) turnTo(i int) {
	sp.onUI(func() { sp.x.Jump(float32(-i * width)) })
	time.Sleep(600 * time.Millisecond)
}

// The overlay, the bar each view of the system's has painted over it.
const barX, barY = margin + stripe + barLeft + barWidth/2, margin + barTop + barHeight/2

// overlay: does what mygo paints over the system's views show, and take
// clicks there, while the view takes them elsewhere?
func (sp *spike) overlay() {
	res := map[string]any{}
	for i, name := range []string{"pdf", "ql"} {
		sp.turnTo(i)
		r := map[string]any{}
		img, path, err := sp.shot("overlay-" + name)
		if err != nil {
			r["shot"] = err.Error()
		} else {
			r["shot"] = path
			r["bar color"] = pt(img, barX, barY).String()
			r["view color"] = pt(img, 500, 350).String()
		}
		r["hit on bar"] = className(sp.hit(barX, barY))
		r["hit on view"] = className(sp.hit(500, 350))
		before := sp.clicks
		sp.click(barX, barY)
		r["bar clicked"] = sp.clicks - before
		before = sp.clicks
		sp.click(500, 350)
		r["view clicked through to the bar"] = sp.clicks - before
		res[name] = r
	}
	sp.report["1 overlay"] = res
}

// pictures: can the gallery take a picture of the system's views itself,
// without the window server, which asks the user for leave to record?
func (sp *spike) pictures() {
	res := map[string]any{}
	for i, v := range []*view{sp.pdf, sp.ql} {
		name := []string{"pdf", "ql"}[i]
		sp.turnTo(i)
		r := map[string]any{}
		path := filepath.Join(sp.out, "cached-"+name+".png")
		onMain(func() {
			b := objc.Send[rect](v.h, sel("bounds"))
			rep := v.h.Send(sel("bitmapImageRepForCachingDisplayInRect:"), b)
			v.h.Send(sel("cacheDisplayInRect:toBitmapImageRep:"), b, rep)
			data := rep.Send(sel("representationUsingType:properties:"), 4, class("NSDictionary").Send(sel("dictionary")))
			data.Send(sel("writeToFile:atomically:"), str(path), true)
		})
		if img, err := readPNG(path); err != nil {
			r["cacheDisplay"] = err.Error()
		} else {
			r["cacheDisplay"] = path
			r["cacheDisplay colors"] = colors(img)
		}
		if img, p, err := sp.shot("window-" + name); err == nil {
			r["window"] = p
			r["window colors in the view"] = colors(crop(img, margin+stripe, margin, width-margin, height-margin))
			// Quick Look's own ground, beside what it shows.
			r["window colors at the view's left"] = colors(crop(img, margin+stripe+2, margin+60, margin+stripe+40, height-margin-20))
		}
		if name == "ql" {
			onMain(func() { r["what quick look shows in"] = frames(v.h, v.h) })
		}
		res[name] = r
	}
	sp.report["5 pictures"] = res
}

// colors counts the colors of a picture, the most common few with how much
// of it each covers.
func colors(img stdimage.Image) string {
	n := map[rgb]int{}
	b := img.Bounds()
	total := 0
	for y := b.Min.Y; y < b.Max.Y; y += 2 {
		for x := b.Min.X; x < b.Max.X; x += 2 {
			r, g, bb, a := img.At(x, y).RGBA()
			if a == 0 {
				n[rgb{1, 2, 3}]++ // clear
			} else {
				n[rgb{uint8(r >> 8), uint8(g >> 8), uint8(bb >> 8)}]++
			}
			total++
		}
	}
	type kv struct {
		c rgb
		n int
	}
	var top []kv
	for c, k := range n {
		top = append(top, kv{c, k})
	}
	for i := range top {
		for j := i + 1; j < len(top); j++ {
			if top[j].n > top[i].n {
				top[i], top[j] = top[j], top[i]
			}
		}
	}
	var parts []string
	for i := 0; i < len(top) && i < 4; i++ {
		name := top[i].c.String()
		if top[i].c == (rgb{1, 2, 3}) {
			name = "clear"
		}
		parts = append(parts, fmt.Sprintf("%s %.0f%%", name, 100*float64(top[i].n)/float64(total)))
	}
	return fmt.Sprintf("%d colors: %s", len(n), strings.Join(parts, ", "))
}

// crop is the part of a picture of the window between two points.
func crop(img stdimage.Image, x0, y0, x1, y1 float64) stdimage.Image {
	k := scale(img)
	type sub interface {
		SubImage(stdimage.Rectangle) stdimage.Image
	}
	return img.(sub).SubImage(stdimage.Rect(int(x0*k), int(y0*k), int(x1*k), int(y1*k)))
}

// frames notes where each view in v is, in v.
func frames(v, in id) []string {
	f := objc.Send[rect](v.Send(sel("superview")), sel("convertRect:toView:"), objc.Send[rect](v, sel("frame")), in)
	out := []string{fmt.Sprintf("%s %.0f,%.0f %.0fx%.0f", className(v), f.X, f.Y, f.W, f.H)}
	subs := v.Send(sel("subviews"))
	for i := range objc.Send[uint](subs, sel("count")) {
		out = append(out, frames(subs.Send(sel("objectAtIndex:"), i), in)...)
	}
	return out
}
