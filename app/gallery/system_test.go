package gallery

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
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
		if want := (Measure{W: 300, H: 200, Pixels: 300, Clear: c.clear}); m != want {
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
