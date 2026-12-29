package app_test

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/theme"
)

// poster is a page like the posters whales make: a picture of 16:10 as large as
// it fits, in the middle, on a dark ground. It is drawn w×h points large, two
// pixels a point, as the page lays it out in a window of that size.
func poster(w, h float32) *image.RGBA {
	im := image.NewRGBA(image.Rect(0, 0, int(w*2), int(h*2)))
	draw.Draw(im, im.Rect, image.NewUniform(color.RGBA{20, 40, 50, 255}), image.Point{}, draw.Src)
	sw := min(w, h*1.6)
	ox, oy, k := (w-sw)/2, (h-sw/1.6)/2, sw/1280
	fill := func(x0, y0, x1, y1 float32, c color.RGBA) {
		r := image.Rect(int((ox+x0*k)*2), int((oy+y0*k)*2), int((ox+x1*k)*2), int((oy+y1*k)*2))
		draw.Draw(im, r, image.NewUniform(c), image.Point{}, draw.Src)
	}
	fill(0, 0, 1280, 800, color.RGBA{255, 240, 210, 255})
	fill(100, 100, 300, 300, color.RGBA{230, 0, 0, 255})
	fill(980, 500, 1180, 700, color.RGBA{0, 0, 230, 255})
	return im
}

// hole is where the page is placed in the window.
func (v *viewing) hole(t *testing.T, web *ui.TestWebView) ui.Rect {
	t.Helper()
	in := func(x, y float32) bool { return v.WebViewAt(ui.Point{X: x, Y: y}) == ui.NativeWebView(web) }
	for y := float32(0); y < theme.WindowHeight; y += 4 {
		for x := float32(0); x < theme.WindowWidth; x += 4 {
			if !in(x, y) {
				continue
			}
			for in(x-0.5, y) {
				x -= 0.5
			}
			for in(x, y-0.5) {
				y -= 0.5
			}
			r := ui.Rect{X: x, Y: y}
			for in(r.X+r.W, y) {
				r.W += 0.5
			}
			for in(x, r.Y+r.H) {
				r.H += 0.5
			}
			return r
		}
	}
	t.Fatal("the page is placed nowhere")
	return ui.Rect{}
}

// within is the part of the window's picture in r.
func (v *viewing) within(r ui.Rect) *image.RGBA {
	img := v.Image()
	out := image.NewRGBA(image.Rect(0, 0, int(r.W*2), int(r.H*2)))
	draw.Draw(out, out.Rect, img, image.Pt(int(r.X*2), int(r.Y*2)), draw.Src)
	return out
}

// A web page in the gallery comes in where it draws itself. Before it drew,
// what lies over it is a picture of it as large as it is laid out now, or
// nothing: never one of another size, which would show it a little larger and
// moved, and fade into it twice. Once it drew, the app keeps such a picture, for
// the next time it comes in.
func TestAGalleryPageComesInWhereItDraws(t *testing.T) {
	v := atLantern(t, setup{gallery: true}, nil) // the app's picture of it is of a window of 1280×800
	opens := func() (*ui.TestWebView, ui.Rect) {
		t.Helper()
		if err := v.Click("快速查看 " + lantern); err != nil {
			t.Fatal(err)
		}
		v.waitFor(t, "网页跑起来", func() bool { return len(v.ran) > 0 && v.last().closed == 0 })
		web := &ui.TestWebView{} // nothing drawn yet
		v.last().hear.View(web)
		v.Advance(100 * time.Millisecond) // the stage came in, the page has not drawn
		return web, v.hole(t, web)
	}
	web, at := opens()
	light, _, _ := theme.Canvas.Pair()
	ground := color.RGBA{light.R, light.G, light.B, light.A}
	blank := image.NewRGBA(image.Rect(0, 0, int(at.W*2), int(at.H*2)))
	draw.Draw(blank, blank.Rect, image.NewUniform(ground), image.Point{}, draw.Src)
	if d := differ(v.within(at), blank); d > 0.001 {
		t.Errorf("the first time, before the page drew, %.1f%% of it showed a picture of it as another window had it", d*100)
	}
	page := poster(at.W, at.H)
	var b bytes.Buffer
	if err := png.Encode(&b, page); err != nil {
		t.Fatal(err)
	}
	web.Page, v.last().picture = page, b.Bytes()
	v.last().hear.Drawn()
	v.Advance(settle)
	drawn := v.within(at)
	v.press(0, ui.KeyEscape)
	v.Advance(settle)

	web, again := opens()
	if again != at {
		t.Fatalf("the page is placed at %v, and was at %v", again, at)
	}
	if d := differ(v.within(at), drawn); d > 0.001 {
		t.Errorf("the second time, before the page drew, %.1f%% of it was not as it draws", d*100)
	}
	web.Page = page
	v.last().hear.Drawn()
	for i := range 12 {
		v.Advance(16 * time.Millisecond)
		if d := differ(v.within(at), drawn); d > 0.001 {
			t.Errorf("%d ms after it drew, %.1f%% of the page was not as it draws", (i+1)*16, d*100)
		}
	}
	v.tidy(t)
}
