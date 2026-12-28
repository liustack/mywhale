package gallery

import (
	"image/color"
	"path/filepath"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// pixel is the color the window shows at p, at the room's scale.
func (r *room) pixel(p ui.Point) color.RGBA {
	return r.Image().RGBAAt(int(p.X*2), int(p.Y*2))
}

// colorOf is a color of the theme as it is, light or dark.
func colorOf(c s.Color, dark bool) color.RGBA {
	light, black, ok := c.Pair()
	if !ok { // the same both ways
		light, black = c, c
	}
	if dark {
		light = black
	}
	return color.RGBA{light.R, light.G, light.B, light.A}
}

// cells are the files the column lists, and the names of those it marks.
func (r *room) cells() (names, marked []string, at []ui.Rect) {
	for _, a := range r.AccessAll() {
		if a.Role == ui.RoleListItem {
			names, at = append(names, a.Name), append(at, a.Bounds)
			if a.Selected {
				marked = append(marked, a.Name)
			}
		}
	}
	return names, marked, at
}

// The page lies on the app's own ground. A file of paper, a Word file or a
// page, lies on it on its white sheet, lifted by a light shadow, with a faint
// edge round it in light only. A picture and a video lie on the ground bare: no
// sheet, no shadow.
func TestEachKindLiesOnTheGroundItsWay(t *testing.T) {
	for _, dark := range []bool{false, true} {
		r := enter(t, Trial{})
		r.SetDark(dark)
		r.Advance(time.Second)
		paths := written(t, "图.png", "文稿.docx", "片.mov")
		sit := r.show(paths, 0, nil)
		ground, paper := colorOf(theme.Stage, dark), colorOf(theme.Paper, dark)
		if want := colorOf(theme.Canvas, dark); ground != want {
			t.Fatalf("the stage's ground is %v, not the app's own %v", ground, want)
		}
		for i, name := range paths {
			if i > 0 {
				r.Key(0, ui.KeyRight)
				r.settle()
				r.Advance(theme.Settle) // the pages at rest, on whole pixels
			}
			name = filepath.Base(name)
			b := ui.Untrack(func() ui.Rect { return sit.box(sit.pages[i]) })
			o := r.on(ui.Point{X: b.X, Y: b.Y})
			if got := r.pixel(r.beside()); got != ground {
				t.Errorf("dark %v, %s: the stage beside it is %v, want the ground %v", dark, name, got, ground)
			}
			below := r.pixel(ui.Point{X: o.X + b.W/2, Y: o.Y + b.H + 1.5})
			if filepath.Ext(name) == ".docx" {
				if below == ground {
					t.Errorf("dark %v, %s: no shadow under the sheet", dark, name)
				}
				// In light the white sheet on the light ground gets a faint edge, in dark the sheet stands out by itself.
				if got := r.pixel(ui.Point{X: o.X + 0.25, Y: o.Y + b.H/2}); (got == paper) == !dark {
					t.Errorf("dark %v, %s: the sheet's edge is %v, the paper %v", dark, name, got, paper)
				}
				continue
			}
			if below != ground {
				t.Errorf("dark %v, %s: under it is %v, want the bare ground %v", dark, name, below, ground)
			}
		}
	}
}

// The strip along the bottom lists every file, the one that shows marked,
// small squares in one row and no names under them. A click on one goes to
// it, and the arrows left and right turn the files, with the keyboard in the
// strip too. The stage has the whole width, and ends above the strip.
// Option-S hides it, and the stage takes its room.
func TestTheStripOfThumbnails(t *testing.T) {
	r := enter(t, Trial{})
	paths := five(t)
	sit := r.show(paths, 0, nil)
	names, marked, at := r.cells()
	if len(names) != len(paths) {
		t.Fatalf("the strip lists %q", names)
	}
	for i, p := range paths {
		if names[i] != filepath.Base(p) {
			t.Errorf("the strip lists %q, want the files in their order", names)
			break
		}
	}
	if len(marked) != 1 || marked[0] != "甲.png" {
		t.Errorf("it opened on the first, and the strip marks %q", marked)
	}
	for i := range at {
		if at[i].Y != at[0].Y || i > 0 && at[i].X <= at[i-1].X {
			t.Fatalf("the cells lie at %v, want one row, left to right", at)
		}
	}
	if at[0].H > theme.GalleryStrip || at[0].Y+at[0].H < height-theme.GalleryStrip {
		t.Errorf("a cell is %v, want it in the strip of %v along the bottom", at[0], theme.GalleryStrip)
	}
	if h := at[0].H; h > theme.GalleryThumb+2*theme.XS+0.5 {
		t.Errorf("a cell is %v high, more than its thumbnail of %v: a name under it", h, theme.GalleryThumb)
	}
	r.ClickAt(ui.Point{X: at[3].X + at[3].W/2, Y: at[3].Y + at[3].H/2})
	r.settle()
	if r.at() != 3 {
		t.Errorf("a click on the fourth went to %d", r.at())
	}
	if _, marked, _ := r.cells(); len(marked) != 1 || marked[0] != "丁.pdf" {
		t.Errorf("on the fourth, the strip marks %q", marked)
	}
	r.Key(0, ui.KeyRight)
	r.settle()
	if r.at() != 4 {
		t.Errorf("right in the strip went to %d, want 4", r.at())
	}
	r.Key(0, ui.KeyLeft)
	r.Key(0, ui.KeyLeft)
	r.settle()
	if r.at() != 2 {
		t.Errorf("left twice in the strip went to %d, want 2", r.at())
	}
	if got := ui.Untrack(sit.area); got.Width != width || got.Height != height-theme.BarHeight-theme.GalleryStrip {
		t.Errorf("with the strip, the stage is %v, want all the width and the height above the strip", got)
	}
	r.Key(ui.Alt, ui.KeyS)
	r.settle()
	if names, _, _ := r.cells(); len(names) != 0 {
		t.Errorf("Option-S left the strip listing %q", names)
	}
	if h := ui.Untrack(sit.area).Height; h != height-theme.BarHeight {
		t.Errorf("without the strip, the stage is %v high, want all %v", h, float32(height-theme.BarHeight))
	}
}

// A thumbnail as light as the page's ground in light mode, or as dark as it in
// dark mode, is told from it by a faint edge.
func TestAThumbnailHasAFaintEdgeInBothModes(t *testing.T) {
	for _, dark := range []bool{false, true} {
		r := enter(t, Trial{})
		r.SetDark(dark)
		r.show(written(t, "白.png", "黑.night", "白.png", "黑.night"), 0, nil)
		i, ground := 2, colorOf(theme.Stage, dark)
		if dark {
			i = 3
		}
		_, _, at := r.cells()
		tile := ui.Rect{X: at[i].X + theme.XS, Y: at[i].Y + theme.XS, W: theme.GalleryThumb, H: theme.GalleryThumb}
		if in := r.pixel(ui.Point{X: tile.X + tile.W/2, Y: tile.Y + tile.H/2}); in != ground {
			t.Fatalf("dark %v: the thumbnail is %v, the test wants one of the ground %v", dark, in, ground)
		}
		if edge := r.pixel(ui.Point{X: tile.X + 0.25, Y: tile.Y + tile.H/2}); edge == ground {
			t.Errorf("dark %v: the thumbnail has no edge, it is the ground's %v", dark, ground)
		}
	}
}

// The strip writes no names, so resting on a thumbnail tells its file's soon,
// and the next one's at once. A button says what it does in its icon already:
// its tip waits as long as the system's.
func TestTheStripNamesAFileSoon(t *testing.T) {
	r := enter(t, Trial{})
	paths := five(t)
	r.show(paths, 0, nil)
	r.settle()
	_, _, at := r.cells()
	rest := func(b ui.Rect) { r.MoveTo(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2}) }
	name := func(i int) string { return filepath.Base(paths[i]) }
	// The window tells of a thing's name once, and of its tip beside it.
	tip := func(says string) bool {
		n := 0
		for _, text := range r.Texts() {
			if text == says {
				n++
			}
		}
		return n > 1
	}
	const bit = 50 * time.Millisecond
	rest(at[2])
	r.Advance(theme.TipSoon - bit)
	if tip(name(2)) {
		t.Errorf("the name shows before the pointer rested %v", theme.TipSoon)
	}
	r.Advance(2 * bit)
	if !tip(name(2)) {
		t.Errorf("no name once the pointer rested %v", theme.TipSoon)
	}
	rest(at[3])
	r.Advance(bit)
	if !tip(name(3)) {
		t.Error("the next file's name does not show at once")
	}
	r.MoveTo(ui.Point{X: width / 2, Y: height / 2})
	r.Advance(5 * time.Second)

	for _, a := range r.AccessAll() {
		if a.Name == locales.FilesOpen() {
			rest(a.Bounds)
		}
	}
	r.Advance(theme.TipWait - bit)
	if tip(locales.FilesOpen()) {
		t.Errorf("a button's tip shows before the pointer rested %v", theme.TipWait)
	}
	r.Advance(2 * bit)
	if !tip(locales.FilesOpen()) {
		t.Errorf("a button has no tip once the pointer rested %v", theme.TipWait)
	}
}
