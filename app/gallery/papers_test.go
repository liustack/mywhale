package gallery

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// A PDF is as wide as the frame, no more than theme.PDFMost of its size, as
// tall as its pages and their gaps, the frame's height at most.
func TestAPDFLiesInAColumn(t *testing.T) {
	f := ui.Rect{X: 24, Y: 52, W: 952, H: 560}
	near := func(a, b float32) bool { return a-b < 0.01 && b-a < 0.01 }
	for _, c := range []struct {
		name string
		m    Measure
		want ui.Rect
	}{
		{"a page on its side, whole", Measure{W: 792, H: 612, Pages: 1, Tall: 612}, ui.Rect{X: 24 + (952-792*560.0/612)/2, Y: 52, W: 792 * 560.0 / 612, H: 560}},
		{"a small page, no larger than its most", Measure{W: 300, H: 200, Pages: 1, Tall: 200}, ui.Rect{X: 24 + (952-375.0)/2, Y: 52 + (560-250.0)/2, W: 375, H: 250}},
		{"pages as wide as they may be, the frame's height", Measure{W: 612, H: 792, Pages: 3, Tall: 3 * 792}, ui.Rect{X: 24 + (952-765.0)/2, Y: 52, W: 765, H: 560}},
		{"two short pages and their gaps", Measure{W: 400, H: 100, Pages: 2, Tall: 200}, ui.Rect{X: 24 + (952-500.0)/2, Y: 52 + (560-(200+2*theme.PageGap)*1.25)/2, W: 500, H: (200 + 2*theme.PageGap) * 1.25}},
	} {
		got := column(c.m, f)
		if !near(got.X, c.want.X) || !near(got.Y, c.want.Y) || !near(got.W, c.want.W) || !near(got.H, c.want.H) {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

// PDFKit tells how many pages a PDF has and how large they are, and draws
// the first.
func TestMeasuringAPDF(t *testing.T) {
	dir := t.TempDir()
	two := filepath.Join(dir, "two.pdf")
	if err := os.WriteFile(two, []byte(leaflet), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := measurePDF(two)
	if err != nil {
		t.Fatal(err)
	}
	if m.W != 612 || m.H != 792 || m.Pages != 2 || m.Tall != 2*792 {
		t.Errorf("measured %+v", m)
	}
	img, err := firstPage(two, 396)
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dy() != 396 || b.Dx() < 304 || b.Dx() > 307 {
		t.Errorf("the first page is drawn %v, want 306 by 396", b)
	}
	bad := filepath.Join(dir, "bad.pdf")
	if err := os.WriteFile(bad, []byte("not a PDF"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := measurePDF(bad); err == nil {
		t.Error("a file that is no PDF measured")
	}
	if k := System("a.pdf"); k.Measure == nil || k.Place == nil || !k.Paper {
		t.Error("a PDF is not measured and laid in its column")
	}
	if k := System("a.docx"); !k.Plain {
		t.Error("an Office document comes in over its still, not its bare paper")
	}
}

// A PDF on the stage: its box is its column, its still where its first page
// is; Command-F finds in it, the zoom keys zoom it, and as its pages scroll
// the note of which page shows comes and goes.
func TestAPDFOnTheStage(t *testing.T) {
	r := enter(t, Trial{})
	sit := r.show(written(t, "文.pdf", "信.docx"), 0, nil)
	l := sit.pages[0]
	if len(r.books) == 0 || l.live.Peek() == nil {
		t.Fatal("the PDF has no view")
	}
	b := r.books[0]
	m := l.size.Peek()
	if got, want := ui.Untrack(func() ui.Rect { return sit.box(l) }), column(m, ui.Untrack(sit.frame)); got != want {
		t.Errorf("the PDF's box is %+v, not its column %+v", got, want)
	}
	if _, ok := sit.papers(l); ok {
		t.Error("a PDF of pages lies on one sheet")
	}

	if !ui.Untrack(r.v.CanSearch) {
		t.Fatal("a PDF does not find in itself")
	}
	r.Key(ui.Cmd, ui.KeyF)
	r.Advance(time.Second)
	if !l.finding.Peek() {
		t.Fatal("Command-F did not bring the find bar")
	}
	r.Type("鲸")
	r.Advance(time.Second)
	r.Key(0, ui.KeyEnter)
	r.Key(ui.Shift, ui.KeyEnter)
	r.Key(ui.Cmd, ui.KeyG)
	r.Key(ui.Cmd|ui.Shift, ui.KeyG)
	r.Advance(time.Second)
	if want := []string{"鲸 0", "鲸 1", "鲸 -1", "鲸 1", "鲸 -1"}; !slices.Equal(b.finds, want) {
		t.Errorf("the view was asked to find %q, want %q", b.finds, want)
	}
	if _, ok := r.AccessByRole(ui.RoleButton, locales.CommonDone()); !ok || !r.HasText(locales.FindPlace(1, 3)) {
		t.Error("the bar does not say which of how many it found")
	}
	arrow := func() ui.Rect { a, _ := r.AccessByRole(ui.RoleButton, locales.FindNext()); return a.Bounds }
	was := arrow()
	r.Type("鱼")
	r.Advance(time.Second)
	if now := arrow(); now != was {
		t.Errorf("the arrows went from %+v to %+v as what the bar says changed", was, now)
	}
	r.Key(0, ui.KeyEscape) // the field's: the bar goes, and the gallery stays
	r.Advance(time.Second)
	if !r.v.Showing() || l.finding.Peek() || b.ends == 0 {
		t.Errorf("Escape in the find bar: gallery open %v, bar out %v, let go of what it found %d times", r.v.Showing(), l.finding.Peek(), b.ends)
	}

	if !ui.Untrack(r.v.Zoomable) {
		t.Fatal("a PDF does not zoom")
	}
	r.Key(ui.Cmd, ui.KeyEqual)
	r.Key(ui.Cmd, ui.KeyMinus)
	r.Key(ui.Cmd, ui.Key0)
	r.Key(0, ui.KeyZ)
	r.Advance(time.Second)
	if want := []int{1, -1, 0}; !slices.Equal(b.zooms, want) || b.actual != 1 {
		t.Errorf("the view was asked to zoom %v and to its own size %d times, want %v and once", b.zooms, b.actual, want)
	}

	r.post(sit.paged)
	r.Advance(theme.ControlsIn * 2)
	if got := sit.pageAt.Peek(); got != [2]int{2, 3} || sit.pageShown.Peek() != 1 {
		t.Errorf("as the pages scroll, the note says %v and shows %v", got, sit.pageShown.Peek())
	}
	if !r.HasText("第 2 / 3 页") {
		t.Error("the note of the page does not show")
	}
	r.Advance(theme.ControlsRest + theme.ControlsOut + time.Second)
	if got := sit.pageShown.Peek(); got != 0 {
		t.Errorf("a while after the pages stop, the note still shows %v", got)
	}

	// An Office document comes in over its bare paper: no still is made
	// for its page, which Quick Look's would not line up with.
	r.Key(0, ui.KeyRight)
	r.settle()
	o := sit.pages[1]
	if o.live.Peek() == nil {
		t.Fatal("the document has no view")
	}
	if o.still.Peek() != nil {
		t.Error("the Office document's page has a still")
	}
	if ui.Untrack(r.v.CanSearch) || ui.Untrack(r.v.Zoomable) {
		t.Error("Quick Look's view finds or zooms")
	}
}

// The pages of a PDF of several pages lie on the ground each with the
// light shadow of paper. One page lies on the sheet the stage gives it,
// lifted already, and has none of its own.
func TestThePagesOfAPDFLieAsPaper(t *testing.T) {
	load()
	dir := t.TempDir()
	one := "%PDF-1.4\n1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n" +
		"3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] >>\nendobj\ntrailer\n<< /Size 4 /Root 1 0 R >>\n%%EOF\n"
	for name, want := range map[string]bool{"two.pdf": true, "one.pdf": false} {
		data := leaflet
		if name == "one.pdf" {
			data = one
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		onMain(func() {
			p := newPDF(s.RGB(255, 255, 255)).(*paperView)
			defer p.Close()
			if err := p.Show(path); err != nil {
				t.Fatal(err)
			}
			if got := objc.Send[bool](p.view, sel("pageShadowsEnabled")); got != want {
				t.Errorf("%s: the pages' shadows are on %v, want %v", name, got, want)
			}
		})
	}
}
