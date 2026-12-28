package gallery

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/liustack/mywhale/theme"
)

// The strip holds more files than fit. Two fingers move it sideways, and the file
// that shows is brought into it whole.
func TestTheStripScrollsSideways(t *testing.T) {
	r := enter(t, Trial{})
	names := make([]string, 30)
	for i := range names {
		names[i] = fmt.Sprintf("图%02d.png", i)
	}
	r.show(written(t, names...), 0, nil)
	strip, ok := r.AccessNamed("缩略图")
	if !ok {
		t.Fatal("no strip")
	}
	last := func() ui.Rect {
		t.Helper()
		n, ok := r.AccessNamed(names[len(names)-1])
		if !ok {
			t.Fatal("the last file is not in the strip")
		}
		return n.Bounds
	}
	before := last()
	if before.X < width {
		t.Fatalf("the last of %d files is at %v, it was to lie past the edge at %v", len(names), before.X, width)
	}
	mid := ui.Point{X: strip.Bounds.X + strip.Bounds.W/2, Y: strip.Bounds.Y + strip.Bounds.H/2}
	r.SendScroll(mid, ui.ScrollEvent{Phase: ui.ScrollBegan, Precise: true})
	for range 10 {
		r.SendScroll(mid, ui.ScrollEvent{Phase: ui.ScrollMoved, Precise: true, DX: 60})
	}
	r.SendScroll(mid, ui.ScrollEvent{Phase: ui.ScrollEnded, Precise: true})
	r.settle()
	if after := last(); after.X >= before.X {
		t.Errorf("two fingers moved the strip from %v to %v", before.X, after.X)
	}

	for range names[1:] {
		r.Key(0, ui.KeyRight)
		r.settle()
	}
	if b := last(); b.X < 0 || b.X+theme.GalleryThumb > width {
		t.Errorf("the file that shows lies from %v to %v, the strip ends at %v", b.X, b.X+theme.GalleryThumb, width)
	}
}
