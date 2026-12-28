package gallery

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// A click on a small picture shows its file at once, in the first frame of it: no
// other one passes by on the way, however far apart the two are.
func TestAClickShowsThatFileAndNoOther(t *testing.T) {
	names := make([]string, 8)
	for i := range names {
		names[i] = fmt.Sprintf("%d.hue", i)
	}
	for _, c := range []struct {
		from, to int
		grid     bool // from the overview, not the strip
	}{{0, 7, false}, {7, 0, false}, {2, 3, false}, {0, 7, true}} {
		t.Run(fmt.Sprint(c.from, " to ", c.to, " overview ", c.grid), func(t *testing.T) {
			r := enter(t, Trial{})
			sit := r.show(written(t, names...), c.from, nil)
			role := ui.RoleListItem
			if c.grid {
				role = ui.RoleButton
				r.do(r.v.ToggleOverview)
				r.settle()
			}
			cell, ok := r.AccessByRole(role, names[c.to])
			if !ok {
				t.Fatalf("no %s to click", names[c.to])
			}
			// A row of the stage, through the middle of the pictures.
			row := r.on(ui.Point{Y: ui.Untrack(sit.area).Height / 2}).Y
			shown := func() map[string]bool {
				img, out := r.Image(), map[string]bool{}
				for x := 0; x < width; x += 4 {
					at := img.RGBAAt(x*2, int(row*2))
					for _, n := range names {
						if like(at, hue(n)) {
							out[n] = true
						}
					}
				}
				return out
			}
			r.ClickAt(ui.Point{X: cell.Bounds.X + cell.Bounds.W/2, Y: cell.Bounds.Y + cell.Bounds.H/2})
			came := false
			for ms := 0; ms < 800; ms += 10 {
				if got, now := filepath.Base(ui.Untrack(r.v.Path)), shown(); got == names[c.to] && (len(now) > 1 || len(now) == 1 && !now[names[c.to]]) {
					t.Fatalf("%d ms after the click on %s the stage shows %v", ms, names[c.to], now)
				} else if now[names[c.to]] {
					came = true
				}
				time.Sleep(time.Millisecond)
				r.Advance(10 * time.Millisecond)
			}
			if !came {
				t.Errorf("%s never came", names[c.to])
			}
		})
	}
}

// The view of the system's a click goes away from keeps its file until the window
// drew the other one: it draws on its own, and would be empty until then.
func TestTheViewLeftKeepsItsFileUntilTheNextShows(t *testing.T) {
	r := enter(t, Trial{})
	r.show(written(t, "0.pdf", "1.hue", "2.hue", "3.hue", "4.hue", "5.hue", "6.hue", "7.hue"), 0, nil)
	b := r.books[0]
	if b.shows == "" {
		t.Fatal("the PDF does not show")
	}
	cell, ok := r.AccessByRole(ui.RoleListItem, "7.hue")
	if !ok {
		t.Fatal("no 7.hue to click")
	}
	before := r.frames
	r.ClickAt(ui.Point{X: cell.Bounds.X + cell.Bounds.W/2, Y: cell.Bounds.Y + cell.Bounds.H/2})
	r.settle()
	if b.shows != "" {
		t.Error("the PDF keeps its view though it is far away")
	}
	if b.cleared == before {
		t.Error("the PDF went before the window drew the picture clicked on")
	}
}
