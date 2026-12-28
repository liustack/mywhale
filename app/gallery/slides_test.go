package gallery

import (
	"archive/zip"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/theme"
)

// The slides' own size is what the presentation says, and that of a new one where it
// says none we can read.
func TestMeasuringSlides(t *testing.T) {
	dir := t.TempDir()
	deck := func(name, xml string) string {
		p := filepath.Join(dir, name)
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		z := zip.NewWriter(f)
		w, err := z.Create("ppt/presentation.xml")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(xml)); err != nil {
			t.Fatal(err)
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		return p
	}
	old := filepath.Join(dir, "旧.ppt")
	if err := os.WriteFile(old, []byte("\xd0\xcf\x11\xe0"), 0o600); err != nil {
		t.Fatal(err)
	}
	const head = `<p:presentation xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">`
	for path, want := range map[string][2]float32{
		deck("四比三.pptx", head+`<p:sldIdLst/><p:sldSz cx="9144000" cy="6858000"/></p:presentation>`): {720, 540},
		deck("没写.pptx", head+`</p:presentation>`):                                                   {960, 540},
		old: {960, 540},
	} {
		if m, err := measureSlides(path); err != nil || m.W != want[0] || m.H != want[1] {
			t.Errorf("%s is %gx%g, %v, want %v", filepath.Base(path), m.W, m.H, err, want)
		}
	}
}

// A slide of any size PowerPoint offers ends on whole points in its sheet, at the
// right and at the bottom, and the sheet is a little smaller than the frame at most.
func TestASlideEndsOnWholePoints(t *testing.T) {
	for _, m := range []Measure{{W: 960, H: 540}, {W: 720, H: 540}, {W: 720, H: 450}, {W: 780, H: 540}, {W: 720, H: 405}, {W: 540, H: 720}} {
		for w := float32(420); w < 1500; w += 37.5 {
			for h := float32(300); h < 1000; h += 21.5 {
				f := ui.Rect{X: 24, Y: 24, W: w, H: h}
				at := slidesIn(m, f)
				vw, vh := float64(at.W-2*theme.Hairline), float64(at.H-2*theme.Hairline)
				k := min(vw/float64(m.W), vh/float64(m.H))
				for _, side := range []float64{float64(float64(m.W) * k), float64(float64(m.H) * k)} {
					if over := math.Ceil(side) - side; over > 1e-6 {
						t.Fatalf("a slide of %gx%g in %v ends %g before a point, in %v", m.W, m.H, f, over, at)
					}
				}
				if at.X < f.X || at.Y < f.Y || at.W > f.W || at.H > f.H || f.W-at.W > slideGive+2 || f.H-at.H > slideGive+2 {
					t.Fatalf("the sheet is at %v in %v", at, f)
				}
				if x, y := math.Mod(float64(at.X), 1), math.Mod(float64(at.Y), 1); x != 0 || y != 0 {
					t.Fatalf("the sheet begins between two points, %v", at)
				}
			}
		}
	}
	if at := slidesIn(Measure{W: 960, H: 540}, ui.Rect{X: 24, Y: 24, W: 1192, H: 580}); at.H != 577 {
		t.Errorf("the sheet is %g high, want 577", at.H)
	}
}
