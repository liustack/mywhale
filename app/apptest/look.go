package apptest

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/golden"
)

// Match is golden.Match, quick where the picture is the one it should be. With
// the race detector each look at a pixel is noted, and golden.Match looks at them
// one by one: comparing the pictures took three times as long as drawing them.
// Here rows that are the same bytes are done with at once, and the others counted
// as golden.Match does. Whatever is too far off goes to golden.Match, to say so.
func Match(t testing.TB, tt *ui.Tester, path string, tol golden.Tolerance) {
	t.Helper()
	if os.Getenv("MYGO_UPDATE_GOLDEN") == "" && matches(tt, path, tol) {
		return
	}
	golden.Match(t, tt, path, tol)
}

func matches(tt *ui.Tester, path string, tol golden.Tolerance) bool {
	f, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	read, err := png.Decode(bytes.NewReader(f))
	if err != nil {
		return false
	}
	tt.Frame()
	want, ok := read.(*image.RGBA) // what a picture with nothing see-through is read as
	got := tt.Image()
	if !ok || want.Rect != got.Rect {
		return false
	}
	off := 0
	for y := got.Rect.Min.Y; y < got.Rect.Max.Y; y++ {
		row := image.Rect(got.Rect.Min.X, y, got.Rect.Max.X, y+1)
		a, b := want.SubImage(row).(*image.RGBA), got.SubImage(row).(*image.RGBA)
		if n := 4 * row.Dx(); !bytes.Equal(a.Pix[:n], b.Pix[:n]) {
			in, _ := golden.Diff(a, b, tol.Channel)
			off += in
		}
	}
	return off*1000 <= got.Rect.Dx()*got.Rect.Dy()*tol.PerMille
}
