package gallery

import (
	"image/color"
	"path/filepath"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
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

// The column lists every file, the one that shows marked. A click on one
// goes to it, and with the keyboard in the column the arrows up and down go
// too. Option-S hides it, and the stage takes its room.
func TestTheColumnOfThumbnails(t *testing.T) {
	r := enter(t, Trial{})
	paths := five(t)
	sit := r.show(paths, 0, nil)
	names, marked, at := r.cells()
	if len(names) != len(paths) {
		t.Fatalf("the column lists %q", names)
	}
	for i, p := range paths {
		if names[i] != filepath.Base(p) {
			t.Errorf("the column lists %q, want the files in their order", names)
			break
		}
	}
	if len(marked) != 1 || marked[0] != "甲.png" {
		t.Errorf("it opened on the first, and the column marks %q", marked)
	}
	// The name is under the thumbnail, not beside it: the cell is as tall
	// as both.
	if h := at[0].H; h < theme.GalleryThumb+2*theme.SM+theme.SizeNote {
		t.Errorf("a cell is %v high, too low for its name under a thumbnail of %v", h, theme.GalleryThumb)
	}
	r.ClickAt(ui.Point{X: at[3].X + at[3].W/2, Y: at[3].Y + at[3].H/2})
	r.settle()
	if r.at() != 3 {
		t.Errorf("a click on the fourth went to %d", r.at())
	}
	if _, marked, _ := r.cells(); len(marked) != 1 || marked[0] != "丁.pdf" {
		t.Errorf("on the fourth, the column marks %q", marked)
	}
	r.Key(0, ui.KeyDown)
	r.settle()
	if r.at() != 4 {
		t.Errorf("down in the column went to %d, want 4", r.at())
	}
	r.Key(0, ui.KeyUp)
	r.Key(0, ui.KeyUp)
	r.settle()
	if r.at() != 2 {
		t.Errorf("up twice in the column went to %d, want 2", r.at())
	}
	if w := ui.Untrack(sit.area).Width; w != width-theme.GalleryColumn {
		t.Errorf("with the column, the stage is %v wide", w)
	}
	r.Key(ui.Alt, ui.KeyS)
	r.settle()
	if names, _, _ := r.cells(); len(names) != 0 {
		t.Errorf("Option-S left the column listing %q", names)
	}
	if w := ui.Untrack(sit.area).Width; w != width {
		t.Errorf("without the column, the stage is %v wide, want all %v", w, float32(width))
	}
}
