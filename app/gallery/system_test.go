package gallery

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"
	s "github.com/egoist/mygo/style"
)

// ImageIO tells how large a picture is, and whether one sees through it,
// without decoding it, and decodes it as large as it is asked.
func TestMeasuringAPicture(t *testing.T) {
	load()
	dir := t.TempDir()
	write := func(name string, clear bool) string {
		img := image.NewNRGBA(image.Rect(0, 0, 300, 200))
		for i := range img.Pix {
			img.Pix[i] = 0xff
			if clear && i%4 == 3 && i < len(img.Pix)/2 {
				img.Pix[i] = 0
			}
		}
		p := filepath.Join(dir, name)
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
		return p
	}
	for _, c := range []struct {
		name  string
		clear bool
	}{{"整.png", false}, {"透.png", true}} {
		p := write(c.name, c.clear)
		m, err := measured(p)
		if err != nil {
			t.Fatal(err)
		}
		if want := (Measure{W: 300, H: 200, Pixels: 300, Dots: image.Pt(300, 200), Clear: c.clear}); m != want {
			t.Errorf("%s measured %+v, want %+v", c.name, m, want)
		}
		img, err := decoded1(p, 150)
		if err != nil {
			t.Fatal(err)
		}
		if b := img.Bounds(); b.Dx() != 150 || b.Dy() != 100 {
			t.Errorf("%s decoded at 150 pixels is %v", c.name, b)
		}
	}
	if _, err := measured(filepath.Join(dir, "没有.png")); err == nil {
		t.Error("a file that is not there measured")
	}
}

// AVFoundation tells how large a video is and how long a sound plays,
// without playing either.
func TestMeasuringWhatPlays(t *testing.T) {
	load()
	const film = "/System/Library/CoreServices/NotificationCenter.app/Contents/Resources/mac_widgets-edu_full.mov"
	if _, err := os.Stat(film); err != nil {
		t.Skip("no video of the system's here")
	}
	m, err := measureFilm(film)
	if err != nil || m.W <= 0 || m.H <= 0 {
		t.Errorf("the video measured %+v, %v", m, err)
	}
	if _, err := measureFilm("/System/Library/Sounds/Glass.aiff"); err == nil {
		t.Error("a sound measured as a video")
	}
	p, err := readSound("/System/Library/Sounds/Glass.aiff")
	if err != nil {
		t.Fatal(err)
	}
	if n := p.(*soundPage).length; n <= 0 || n > 10*time.Second {
		t.Errorf("Glass plays %v", n)
	}
	if _, err := readSound(film + ".missing"); err == nil {
		t.Error("a sound that is not there read")
	}
}

// A document lies on white paper, in the dark too: around its page Quick Look
// paints nothing, and what is behind the view would show. It does so too when the
// file is read before the view is in a window: Quick Look then lets go of the layer
// of its view, and of what that was painted with.
func TestADocumentLiesOnWhite(t *testing.T) {
	load()
	file := sample(t, "a.csv")[0]
	onMain(func() {
		v := quickLook(true)(s.RGB(30, 30, 30)).(*lookView)
		defer v.Close()
		white := func(when string) {
			layer := id(v.NativeView()).Send(sel("layer"))
			if layer == 0 || layer.Send(sel("backgroundColor")) == 0 {
				t.Fatalf("%s, it lies on nothing", when)
			}
			back := class("NSColor").Send(sel("colorWithCGColor:"), layer.Send(sel("backgroundColor")))
			for _, part := range []string{"redComponent", "greenComponent", "blueComponent", "alphaComponent"} {
				if n := objc.Send[float64](back, sel(part)); n != 1 {
					t.Errorf("%s, its %s is %g", when, part, n)
				}
			}
		}
		white("as it is made")
		if err := v.Show(file); err != nil {
			t.Fatal(err)
		}
		for end := time.Now().Add(20 * time.Second); !v.Ready(); {
			if time.Now().After(end) {
				t.Fatal("Quick Look did not read the file")
			}
			class("NSRunLoop").Send(sel("currentRunLoop")).Send(sel("runUntilDate:"), class("NSDate").Send(sel("dateWithTimeIntervalSinceNow:"), 0.02))
		}
		white("with a file read out of a window")
		place(id(v.NativeView()), rect{size: size{900, 500}})
		if b := bounds(v.view); b.size != (size{900, 500}) {
			t.Errorf("on 900 by 500 the file has %v", b.size)
		}
	})
}
