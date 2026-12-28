package gallery

import (
	"image"
	"image/color"
	"path/filepath"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/theme"
)

// paper stands in for Quick Look's view of a document: it reads a while, in which it
// is white, and what it drew is as red as its file's name says.
type paper struct {
	standIn
	read  bool
	takes *int
}

func (p *paper) Show(path string) error { p.shows, p.read = path, false; return nil }
func (p *paper) Clear()                 { p.shows, p.read = "", false }
func (p *paper) Ready() bool            { return p.read }
func (p *paper) Picture(done func(shot)) {
	*p.takes++
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for i := range img.Pix {
		img.Pix[i] = []uint8{200, 0, 0, 255}[i%4]
	}
	done(shot{img, ui.Rect{W: width, H: height}})
}
func (p *paper) Close() { delete(p.r.views, &p.standIn) }

// offices has the room's documents in views that take a while, and gives those made,
// and how many pictures were taken of them.
func offices(r *room) (all *[]*paper, takes *int) {
	all, takes = new([]*paper), new(int)
	r.v.o.Kinds = func(path string) Kind {
		if filepath.Ext(path) != ".docx" {
			return r.kind(path)
		}
		return Kind{Name: "office", Still: picture, Paper: true, Plain: true, Live: func(s.Color) Live {
			p := &paper{standIn: standIn{r: r}, takes: takes}
			r.views[&p.standIn] = true
			*all = append(*all, p)
			return p
		}}
	}
	return all, takes
}

// reads has Quick Look be through with what its views show.
func reads(all *[]*paper) {
	for _, p := range *all {
		p.read = p.shows != ""
	}
}

// redIn reports whether the file i shows red in the window, near its right.
func (r *room) redIn(i int) bool {
	r.t.Helper()
	sit := r.v.now.Peek()
	at := ui.Untrack(func() ui.Rect { return sit.box(sit.pages[i]) })
	x := at.X + (float32(i)-sit.pos.Peek())*ui.Untrack(sit.stride)
	p := r.on(ui.Point{X: x + at.W - 50, Y: at.Y + 50})
	if p.X < 0 || p.X >= width {
		r.t.Fatalf("the file %d is not in the window, but at %v", i, p)
	}
	return like(r.Image().At(int(p.X*2), int(p.Y*2)), color.RGBA{200, 0, 0, 255})
}

// Going back, the document before shows what it showed, from the first moment it
// comes in, while its view reads it anew: it is never white.
func TestTheDocumentBeforeIsNeverWhite(t *testing.T) {
	r := enter(t, Trial{})
	all, _ := offices(r)
	sit := r.show(written(t, "一.docx", "二.docx", "三.docx", "四.docx"), 0, nil)
	reads(all)
	r.settle()
	r.do(func() { r.v.Turn(1) })
	reads(all)
	r.settle()
	r.do(func() { r.v.Turn(1) })
	reads(all)
	r.settle()
	// Fingers pull the second back in, and its view has only begun to read.
	r.post(func() { sit.pos.Jump(1.4); sit.heads() })
	r.Frame()
	if !r.redIn(1) {
		t.Error("the document before comes in white")
	}
	r.Advance(theme.SpinnerWait + time.Second)
	if !r.redIn(1) {
		t.Error("it turns white as its view keeps reading")
	}
	reads(all)
	r.Advance(time.Second)
	if c := ui.Untrack(sit.pages[1].cover.Get); c != 0 {
		t.Errorf("its picture lies over its view still, %v", c)
	}
	if len(r.views) > most {
		t.Errorf("there are %d views", len(r.views))
	}
}

// The one before the file that opened never showed: it has its turn with a view once
// the next one has left its picture, and the next one gets its view back.
func TestTheDocumentsAroundLeaveTheirPictures(t *testing.T) {
	r := enter(t, Trial{})
	all, takes := offices(r)
	sit := r.show(written(t, "一.docx", "二.docx", "三.docx"), 1, nil)
	for range 4 {
		reads(all)
		r.settle()
	}
	for i := range 3 {
		if d := sit.pages[i].drew.Peek(); d == nil || d.pic == nil {
			t.Errorf("%d left no picture", i)
		}
	}
	if len(r.views) > most || sit.pages[1].live.Peek() == nil || sit.pages[2].live.Peek() == nil {
		t.Errorf("there are %d views, the file's %v and the next one's %v", len(r.views), sit.pages[1].live.Peek(), sit.pages[2].live.Peek())
	}
	n := *takes
	r.settle()
	if *takes != n {
		t.Errorf("at rest %d more pictures are taken", *takes-n)
	}
	r.do(func() { sit.leave() })
	r.settle()
	if len(r.views) != 0 {
		t.Errorf("%d views stay behind", len(r.views))
	}
}
