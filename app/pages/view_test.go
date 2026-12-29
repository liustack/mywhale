package pages_test

import (
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/app/pages"
	"github.com/liustack/mywhale/theme"
)

type running struct{}

func (running) Mute(bool)                {}
func (running) Close()                   {}
func (running) Picture() ([]byte, error) { return nil, os.ErrNotExist }

// A page over the conversation grows out of the picture on its card to where it
// ends, the first time it opens too: on its way it is never smaller than that
// picture, nor anywhere else. Its way starts once it was drawn there, for the
// first frame of a page takes long, and the way would be partly gone by then.
func TestAPageGrowsOutOfItsPictureTheFirstTime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "灯笼.html")
	if err := os.WriteFile(path, []byte("<p>灯笼</p>"), 0o644); err != nil {
		t.Fatal(err)
	}
	green := color.RGBA{0, 255, 0, 255}
	pic := image.NewRGBA(image.Rect(0, 0, 640, 400))
	draw.Draw(pic, pic.Rect, image.NewUniform(green), image.Point{}, draw.Src)
	v := pages.New(&files.Peek{Aside: func(func()) {}}, nil)
	v.Run = func(_ string, hear pages.Hear) pages.Running {
		hear.View(&ui.TestWebView{})
		return running{}
	}
	const w, h = 1000, 800
	card := ui.Rect{X: 300, Y: 400, W: 320, H: 200}
	d := ui.NewTester(func() {
		theme.Apply(ui.Current())
		ui.Box().Style(s.Width(w), s.Height(h)).Children(v.View)
	}, w, h)
	t.Cleanup(d.Close)

	v.Open(files.Opening{File: files.At(path), Picture: ui.NewBitmap(pic), From: func() (ui.Rect, bool) { return card, true }})
	for i := range 10 { // on its way: grown, it fades
		d.Frame()
		at, ok := where(d.Image(), green)
		if !ok {
			t.Fatalf("frame %d after it opened shows nothing of its picture", i+1)
		}
		if i == 0 && (abs(at.X-card.X) > 1 || abs(at.Y-card.Y) > 1 || abs(at.W-card.W) > 1 || abs(at.H-card.H) > 1) {
			t.Fatalf("the first frame shows its picture at %v, not where it grows from, %v", at, card)
		}
		if at.X > card.X+1 || at.Y > card.Y+1 || at.X+at.W < card.X+card.W-1 || at.Y+at.H < card.Y+card.H-1 {
			t.Fatalf("frame %d after it opened shows its picture at %v, out of the one at %v it grows from", i+1, at, card)
		}
		d.Advance(16 * time.Millisecond)
	}
	// Grown, it lies where the page draws, which is laid out at another size than
	// that picture: the page would fade in a little moved from it. Nothing lies
	// over it then, as in the gallery, until it drew.
	d.Advance(time.Second)
	if _, ok := where(d.Image(), green); ok {
		t.Error("the picture on the card still lies over the page as large as it is")
	}
}

// Starting a page takes the Mac a while the first time, which nothing else gets
// in the meanwhile: a page that grows out of its card starts once it grew, so
// that its way there does not stop and jump to its end.
func TestAPageStartsOnceItGrew(t *testing.T) {
	path := filepath.Join(t.TempDir(), "灯笼.html")
	if err := os.WriteFile(path, []byte("<p>灯笼</p>"), 0o644); err != nil {
		t.Fatal(err)
	}
	started := 0
	v := pages.New(&files.Peek{Aside: func(func()) {}}, nil)
	v.Run = func(string, pages.Hear) pages.Running { started++; return running{} }
	d := ui.NewTester(func() {
		theme.Apply(ui.Current())
		ui.Box().Style(s.Width(1000), s.Height(800)).Children(v.View)
	}, 1000, 800)
	t.Cleanup(d.Close)

	v.Open(files.Opening{File: files.At(path), Picture: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 640, 400))),
		From: func() (ui.Rect, bool) { return ui.Rect{X: 300, Y: 400, W: 320, H: 200}, true }})
	d.Advance(200 * time.Millisecond)
	if started != 0 {
		t.Fatal("the page started on its way out of the card")
	}
	d.Advance(time.Second)
	if started != 1 {
		t.Fatalf("the page started %d times once it grew", started)
	}
}

func abs(x float32) float32 { return max(x, -x) }

// where is the box of the pixels of the colour c in img, in points.
func where(img *image.RGBA, c color.RGBA) (ui.Rect, bool) {
	b := img.Rect
	x0, y0, x1, y1 := b.Max.X, b.Max.Y, b.Min.X-1, b.Min.Y-1
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if img.RGBAAt(x, y) == c {
				x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
			}
		}
	}
	if x1 < x0 {
		return ui.Rect{}, false
	}
	k := float32(b.Dx()) / 1000
	return ui.Rect{X: float32(x0) / k, Y: float32(y0) / k, W: float32(x1-x0+1) / k, H: float32(y1-y0+1) / k}, true
}
