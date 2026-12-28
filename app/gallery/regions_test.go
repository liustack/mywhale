package gallery

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
)

// quarters is a picture of four colors, 400 by 200.
func quarters(t *testing.T, path string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 400, 200))
	for y := range 200 {
		for x := range 400 {
			img.Set(x, y, []color.RGBA{{255, 0, 0, 255}, {0, 255, 0, 255}, {0, 0, 255, 255}, {255, 255, 0, 255}}[x/200+y/100*2])
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func like(a color.Color, b color.RGBA) bool {
	r, g, bl, _ := a.RGBA()
	d := func(x uint32, y uint8) bool { v := int(x>>8) - int(y); return v < 40 && v > -40 }
	return d(r, b.R) && d(g, b.G) && d(bl, b.B)
}

// The picture that goes along is of the part that was marked, from the file's own
// pixels, and of what is around a point.
func TestThePictureOfAPart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "四色.png")
	quarters(t, path)
	if m, err := measured(path); err != nil || m.Dots != image.Pt(400, 200) {
		t.Fatalf("measured %+v, %v", m, err)
	}
	img, err := cropPicture(path, kit.Patch{X: 210, Y: 110, W: 60, H: 40, Width: 400, Height: 200})
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 60 || b.Dy() != 40 || !like(img.At(2, 2), color.RGBA{255, 255, 0, 255}) || !like(img.At(57, 37), color.RGBA{255, 255, 0, 255}) {
		t.Errorf("it is %v, %v", img.Bounds(), img.At(2, 2))
	}
	img, err = cropPicture(path, kit.Patch{X: 200, Y: 100, Width: 400, Height: 200})
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 120 || b.Dy() != 120 || !like(img.At(5, 5), color.RGBA{255, 0, 0, 255}) || !like(img.At(115, 115), color.RGBA{255, 255, 0, 255}) {
		t.Errorf("around a point it is %v", b)
	}
}

// sheetOf is a PDF of two pages, the second turned: each has a red square of 100,
// whose lower left corner is 50 from the left and 600 from the bottom.
func sheetOf(turn string) string {
	draw := "1 0 0 rg 50 600 100 100 re f"
	return "%PDF-1.4\n1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n2 0 obj\n<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>\nendobj\n" +
		"3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 5 0 R >>\nendobj\n" +
		"4 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [10 20 622 812] /CropBox [10 20 622 812] /Rotate " + turn + " /Contents 5 0 R >>\nendobj\n" +
		"5 0 obj\n<< /Length 29 >>\nstream\n" + draw + "\nendstream\nendobj\ntrailer\n<< /Size 6 /Root 1 0 R >>\n%%EOF\n"
}

// Where a part of a page is counts from the top left of the page as it shows,
// turned or not, in the picture of it and in the view alike.
func TestAPartOfAPage(t *testing.T) {
	red := color.RGBA{255, 0, 0, 255}
	for turn, want := range map[string]kit.Patch{
		// The square's box, 40 to 140 across and 580 to 680 up a page of 612 by 792.
		"0":   {X: 40, Y: 112, W: 100, H: 100, Width: 612, Height: 792, Page: 2},
		"90":  {X: 580, Y: 40, W: 100, H: 100, Width: 792, Height: 612, Page: 2},
		"180": {X: 472, Y: 580, W: 100, H: 100, Width: 612, Height: 792, Page: 2},
		"270": {X: 112, Y: 472, W: 100, H: 100, Width: 792, Height: 612, Page: 2},
	} {
		path := filepath.Join(t.TempDir(), "页.pdf")
		if err := os.WriteFile(path, []byte(sheetOf(turn)), 0o600); err != nil {
			t.Fatal(err)
		}
		img, err := cropPage(path, want)
		if err != nil {
			t.Fatalf("%s: %v", turn, err)
		}
		b := img.Bounds()
		if b.Dx() < 298 || b.Dx() > 302 || !like(img.At(5, 5), red) || !like(img.At(b.Dx()-6, b.Dy()-6), red) {
			t.Errorf("%s: it is %v with %v and %v in its corners", turn, b, img.At(5, 5), img.At(b.Dx()-6, b.Dy()-6))
		}
		onMain(func() {
			p := newPDF(s.RGB(255, 255, 255)).(*paperView)
			defer p.Close()
			place(p.view, rect{size: size{600, 700}})
			if err := p.Show(path); err != nil {
				t.Error(err)
				return
			}
			p.view.Send(sel("layoutDocumentView"))
			p.GoTo(want)
			page := p.pageOf(2)
			on := objc.Send[rect](p.view, sel("convertRect:fromPage:"), turningOf(page).rect(float64(want.X), float64(want.Y), 100, 100), page)
			a, z := ui.Point{X: float32(on.X), Y: float32(700 - on.Y - on.H)}, ui.Point{X: float32(on.X + on.W), Y: float32(700 - on.Y)}
			got, ok := p.Under(z, a) // drawn from any corner
			off := func(a, b int) bool { return a-b > 1 || b-a > 1 }
			if !ok || got.Page != 2 || got.Width != want.Width || off(got.X, want.X) || off(got.Y, want.Y) || off(got.W, want.W) || off(got.H, want.H) {
				t.Errorf("%s: under it is %+v, %v, want %+v", turn, got, ok, want)
			}
		})
	}
}

// inked is where the ink of the marks shows in a PDF's view, from its top left, in
// its points.
func inked(p *paperView, ink color.RGBA) (at image.Rectangle) {
	b := bounds(p.view)
	rep := p.view.Send(sel("bitmapImageRepForCachingDisplayInRect:"), b)
	p.view.Send(sel("cacheDisplayInRect:toBitmapImageRep:"), b, rep)
	img := pixels(uintptr(rep.Send(sel("CGImage"))))
	k := float64(img.Bounds().Dx()) / b.W
	for y := range img.Bounds().Dy() {
		for x := range img.Bounds().Dx() {
			if like(img.At(x, y), ink) {
				at = at.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	in := func(v int) int { return int(math.Round(float64(v) / k)) }
	return image.Rect(in(at.Min.X), in(at.Min.Y), in(at.Max.X), in(at.Max.Y))
}

// The marks on a PDF are as large however far the pages are zoomed, on their parts
// of them, and go with the document, which has nothing of them itself.
func TestTheMarksOfAPDFStayAsLarge(t *testing.T) {
	path := filepath.Join(t.TempDir(), "页.pdf")
	if err := os.WriteFile(path, []byte(sheetOf("0")), 0o600); err != nil {
		t.Fatal(err)
	}
	load()
	inks := inks{edge: s.RGB(0, 100, 255), on: s.RGB(255, 255, 255), figures: 11}
	near := func(a, b float64) bool { return math.Abs(a-b) <= 1.5 }
	onMain(func() {
		p := newPDF(inks.on).(*paperView)
		defer p.Close()
		place(p.view, rect{size: size{600, 700}})
		if err := p.Show(path); err != nil {
			t.Error(err) // not Fatal: this is the main thread
			return
		}
		p.view.Send(sel("layoutDocumentView"))
		spot := kit.Patch{X: 100, Y: 100, Width: 612, Height: 792, Page: 1}
		part := kit.Patch{X: 100, Y: 100, W: 60, H: 40, Width: 612, Height: 792, Page: 1}
		look := func(when string, m mark) {
			t.Helper()
			p.GoTo(m.patch)
			got := inked(p, color.RGBA{0, 100, 255, 255})
			r := objc.Send[rect](p.view, sel("convertRect:fromPage:"), turningOf(p.pageOf(1)).rect(float64(m.patch.X), float64(m.patch.Y), float64(m.patch.W), float64(m.patch.H)), p.pageOf(1))
			x, y := r.X, 700-r.Y-r.H
			want := rect{point{x - 9, y - 9}, size{18, 18}}
			if m.patch.W > 0 {
				want.W, want.H = 9+r.W, 9+r.H
			}
			// What is past the view's edge is cut.
			if !near(float64(got.Min.X), max(want.X, 0)) || !near(float64(got.Min.Y), max(want.Y, 0)) || !near(float64(got.Max.X), want.X+want.W) || !near(float64(got.Max.Y), want.Y+want.H) {
				t.Errorf("%s the ink of number %d is at %v, want %+v", when, m.n, got, want)
			}
		}
		for _, m := range []mark{{2, spot}, {1, part}} {
			p.Mark([]mark{m}, inks)
			look("fitted", m)
			p.ZoomBy(1)
			p.ZoomBy(1)
			look("zoomed in", m)
			p.ZoomBy(0)
			look("back", m)
			place(p.view, rect{size: size{450, 700}})
			p.view.Send(sel("layoutDocumentView"))
			look("in a narrow window", m)
			place(p.view, rect{size: size{600, 700}})
		}
		if err := p.Show(path); err != nil {
			t.Error(err) // not Fatal: this is the main thread
			return
		}
		look("as the file changed", mark{1, part})
		if n := objc.Send[int](p.pageOf(1).Send(sel("annotations")), sel("count")); n != 0 {
			t.Errorf("the document has %d marks in it", n)
		}
		p.Mark(nil, inks)
		if got := inked(p, color.RGBA{0, 100, 255, 255}); !got.Empty() {
			t.Errorf("ink is left at %v", got)
		}
	})
}

// talking gives the room a whale to talk to, and holds what is above the field.
func (r *room) talking() *ui.Signal[[]kit.Pointed] {
	all := ui.NewSignalFunc([]kit.Pointed(nil), nil)
	r.v.o.Talk = kit.PageTalk{Foot: func(string, func()) {}, CanPoint: func(string) bool { return true },
		Point:  func(_ string, p kit.Pointed) { all.Set(append(all.Peek()[:len(all.Peek()):len(all.Peek())], p)) },
		Points: func(string) []kit.Pointed { return all.Get() }}
	return all
}

// A drag marks a part of a picture, in the pixels of the file however it is zoomed,
// and a click a point. Escape ends it before it closes anything.
func TestMarkingAPartOfAPicture(t *testing.T) {
	r := enter(t, Trial{})
	all := r.talking()
	path := filepath.Join(t.TempDir(), "四色.png")
	quarters(t, path)
	r.v.o.Kinds = System
	sit := r.show([]string{path}, 0, nil)
	box := ui.Untrack(func() ui.Rect { return sit.box(sit.pages[0]) })
	at := func(x, y float32) ui.Point { return r.on(ui.Point{X: box.X + box.W*x, Y: box.Y + box.H*y}) }
	r.Drag(at(0.5, 0.5), at(0.75, 1))
	r.settle()
	if len(all.Peek()) != 0 {
		t.Fatal("a drag marks without being asked")
	}
	if err := r.Click("圈一处"); err != nil {
		t.Fatalf("%v, there are %q", err, r.Texts())
	}
	r.settle()
	r.Drag(at(0.5, 0.5), at(0.75, 1.4)) // past the edge
	r.until("the mark", func() bool { return len(all.Peek()) == 1 })
	info, _ := os.Stat(path)
	p := all.Peek()[0]
	if a := *p.Patch; a.X != 200 || a.Y != 100 || a.W != 100 || a.H != 100 || a.Width != 400 || a.Height != 200 || a.Page != 0 || a.Size != info.Size() || !a.Changed.Equal(info.ModTime()) || p.Path != path || p.Why != "" {
		t.Errorf("marked %+v of %q, %v", a, p.Path, p.Why)
	}
	f, err := os.Open(p.Patch.Crop)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	defer os.RemoveAll(filepath.Dir(p.Patch.Crop))
	if img, err := png.Decode(f); err != nil || !like(img.At(50, 50), color.RGBA{255, 255, 0, 255}) {
		t.Errorf("the picture of it is %v", err)
	}
	r.ClickAt(at(0.25, 0.25))
	r.until("the point", func() bool { return len(all.Peek()) == 2 })
	defer os.RemoveAll(filepath.Dir(all.Peek()[1].Patch.Crop))
	if a := all.Peek()[1].Patch; a.X != 100 || a.Y != 50 || a.W != 0 || a.H != 0 {
		t.Errorf("the point is %+v", a)
	}
	r.ClickAt(r.beside())
	r.settle()
	if len(all.Peek()) != 2 {
		t.Error("a click beside the picture is a point in it")
	}
	// Zoomed in, the same place is the same pixels.
	r.do(func() { sit.zoomTo(sit.pages[0], 2, sit.middle(sit.pages[0]), true) })
	r.settle()
	r.Drag(at(0.5, 0.5), at(0.75, 0.75))
	r.until("the third", func() bool { return len(all.Peek()) == 3 })
	defer os.RemoveAll(filepath.Dir(all.Peek()[2].Patch.Crop))
	if a := all.Peek()[2].Patch; a.X != 200 || a.Y != 100 || a.W != 50 || a.H != 25 {
		t.Errorf("zoomed in it is %+v", a)
	}
	if !slices.Contains(r.Texts(), "3") {
		t.Errorf("the third has no number, there are %q", r.Texts())
	}
	r.Key(0, ui.KeyEscape)
	r.settle()
	if ui.Untrack(r.v.Marking) || !ui.Untrack(r.v.Showing) {
		t.Error("Escape does not end the marking alone")
	}
}

// What was marked shows again in the file as it was, and in one that changed since
// nothing does.
func TestGoingBackToAPartOfAPicture(t *testing.T) {
	r := enter(t, Trial{})
	r.talking()
	r.v.o.Kinds = System
	path := filepath.Join(t.TempDir(), "四色.png")
	quarters(t, path)
	info, _ := os.Stat(path)
	p := kit.Pointed{Path: path, Patch: &kit.Patch{X: 10, Y: 10, W: 50, H: 50, Width: 400, Height: 200, Size: info.Size(), Changed: info.ModTime()}}
	r.post(func() { r.v.Reach(path, p) })
	sit := r.show([]string{path}, 0, nil)
	r.settle()
	if got := ui.Untrack(func() []mark { return sit.marks(0) }); len(got) != 1 || got[0].n != 0 || got[0].patch.W != 50 {
		t.Errorf("marked is %+v", got)
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	r.do(func() { sit.seen.Set(visited{}); r.v.Reach(path, p) })
	r.settle()
	if got := ui.Untrack(func() []mark { return sit.marks(0) }); len(got) != 0 {
		t.Errorf("in a picture that changed %+v is marked", got)
	}
}

// Kinds the system's views draw, that tell nothing of where things are in them, are
// not offered.
func TestWhatCannotBeMarkedIsNotOffered(t *testing.T) {
	r := enter(t, Trial{})
	r.talking()
	r.show(written(t, "图.pdf", "文.docx", "片.mov", "表.csv"), 0, nil)
	for range 4 {
		if ui.Untrack(r.v.CanMark) {
			t.Errorf("file %d can be marked", r.at())
		}
		if _, ok := r.AccessNamed("圈一处"); ok {
			t.Errorf("file %d has the button", r.at())
		}
		r.Key(0, ui.KeyRight)
		r.settle()
	}
	if k := System("a.docx"); k.Crop != nil {
		t.Error("an Office document can")
	}
}

// pages stands in for PDFKit's view: every point of it is on its third page.
type pages struct {
	standIn
	from, to ui.Point
	marks    []mark
	went     []kit.Patch
	pushed   float32
}

func (p *pages) Under(a, b ui.Point) (kit.Patch, bool) {
	p.from, p.to = a, b
	return kit.Patch{X: 1, Y: 2, W: 3, H: 4, Width: 100, Height: 200, Page: 3}, true
}
func (p *pages) Mark(all []mark, _ inks) { p.marks = all }
func (p *pages) GoTo(to kit.Patch)       { p.went = append(p.went, to) }
func (p *pages) Push(_, dy float32)      { p.pushed += dy }

// On pages the system's view tells what a drag is over, from its own corner, and
// shows the marks. Two fingers scroll it still.
func TestMarkingAPartOfAPageOnTheStage(t *testing.T) {
	r := enter(t, Trial{})
	all := r.talking()
	var v *pages
	r.v.o.Kinds = func(string) Kind {
		return Kind{Name: "pages", Measure: func(string) (Measure, error) { return Measure{W: 612, H: 792, Pages: 3, Tall: 3 * 792}, nil }, Place: column, Still: picture, Paper: true,
			Crop: func(string, kit.Patch) (image.Image, error) { return image.NewRGBA(image.Rect(0, 0, 3, 4)), nil },
			Live: func(s.Color) Live { v = &pages{standIn: standIn{r: r}}; return v }}
	}
	path := written(t, "合同.pdf")[0]
	sit := r.show([]string{path}, 0, nil)
	r.post(r.v.ToggleMarking)
	r.settle()
	box := ui.Untrack(func() ui.Rect { return sit.box(sit.pages[0]) })
	r.Drag(r.on(ui.Point{X: box.X + 10, Y: box.Y + 20}), r.on(ui.Point{X: box.X + 110, Y: box.Y + 90}))
	r.until("the mark", func() bool { return len(all.Peek()) == 1 })
	r.settle()
	defer os.RemoveAll(filepath.Dir(all.Peek()[0].Patch.Crop))
	if abs(v.from.X-10) > 0.01 || abs(v.from.Y-20) > 0.01 || abs(v.to.X-110) > 0.01 || abs(v.to.Y-90) > 0.01 {
		t.Errorf("the view was asked from %v to %v", v.from, v.to)
	}
	if p := all.Peek()[0]; p.Where != "第 3 页" || p.Patch.Page != 3 {
		t.Errorf("it is in %q, %+v", p.Where, p.Patch)
	}
	if len(v.marks) != 1 || v.marks[0].n != 1 || v.marks[0].patch.Page != 3 {
		t.Errorf("the view shows %+v", v.marks)
	}
	r.Scroll(r.on(ui.Point{X: box.X + 50, Y: box.Y + 50}), 0, 30)
	if v.pushed == 0 {
		t.Error("two fingers do not scroll the pages")
	}
	r.post(func() { r.v.Reach(path, all.Peek()[0]) })
	r.settle()
	if len(v.went) != 1 || len(v.marks) != 1 {
		t.Errorf("went to %+v, and it shows %+v", v.went, v.marks)
	}
}
