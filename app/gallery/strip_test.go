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
		n, ok := r.AccessByRole(ui.RoleListItem, names[len(names)-1])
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
	if b := last(); b.X < 0 || b.X+b.W > width {
		t.Errorf("the file that shows lies from %v to %v, the strip ends at %v", b.X, b.X+b.W, width)
	}

	// And back: the first lies past no edge, where nothing would scroll to it.
	for range names[1:] {
		r.Key(0, ui.KeyLeft)
		r.settle()
	}
	n, ok := r.AccessByRole(ui.RoleListItem, names[0])
	if !ok || n.Bounds.X < 0 || n.Bounds.X+n.Bounds.W > width {
		t.Errorf("back at the first file, it lies at %v, there %v", n.Bounds, ok)
	}
}

// Fewer files than fill the strip lie in the middle of it, wherever one is in them.
func TestAFewFilesLieInTheMiddleOfTheStrip(t *testing.T) {
	names := []string{"图0.png", "图1.png", "图2.png", "图3.png"}
	r := enter(t, Trial{})
	r.show(written(t, names...), 0, nil)
	middle := func(when string) {
		t.Helper()
		first, ok := r.AccessByRole(ui.RoleListItem, names[0])
		last, ok2 := r.AccessByRole(ui.RoleListItem, names[len(names)-1])
		if !ok || !ok2 {
			t.Fatal("the strip has not all the files")
		}
		left, right := first.Bounds.X, width-(last.Bounds.X+last.Bounds.W)
		if left < theme.GalleryThumb || abs(left-right) > 1 {
			t.Errorf("%s: %v left of the first file and %v right of the last", when, left, right)
		}
	}
	middle("as it opens")
	for range names[1:] {
		r.Key(0, ui.KeyRight)
		r.settle()
	}
	middle("at the last file")
}
