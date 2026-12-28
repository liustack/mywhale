package gallery

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// A picture another program is writing still is one ImageIO has not all of:
// it is not measured as whole.
func TestMeasuringAPictureBeingWritten(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 400, 300))
	for i := range img.Pix {
		img.Pix[i] = byte(i * 7)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	whole, half := filepath.Join(dir, "whole.png"), filepath.Join(dir, "half.png")
	if err := os.WriteFile(whole, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(half, b.Bytes()[:b.Len()/2], 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := measured(whole); err != nil {
		t.Errorf("a whole picture: %v", err)
	}
	if _, err := measured(half); !writing(err, half) {
		t.Errorf("half a picture measured: %v", err)
	}
}

// A file being written says so under its name, and shows once it is whole.
func TestAFileBeingWritten(t *testing.T) {
	r := enter(t, Trial{})
	sit := r.show(written(t, "图.part"), 0, nil)
	l := sit.pages[0]
	if !l.writing.Peek() || l.failed.Peek() != nil {
		t.Fatalf("a file being written: writing %v, failed %v", l.writing.Peek(), l.failed.Peek())
	}
	if !r.HasText("正在写入") {
		t.Error("the bar does not say the file is being written")
	}
	r.mu.Lock()
	r.whole = true
	r.mu.Unlock()
	r.Advance(theme.WriteLook)
	r.settle()
	if l.writing.Peek() || l.still.Peek() == nil {
		t.Errorf("once whole: writing %v, still %v", l.writing.Peek(), l.still.Peek() != nil)
	}
	if r.HasText("正在写入") {
		t.Error("the bar still says the file is being written")
	}
}

// A file that does not change is read once, the first one too: looking at
// the disk is no reason to read it again.
func TestAFileThatStaysIsReadOnce(t *testing.T) {
	r := enter(t, Trial{})
	r.show(written(t, "照片.jpg"), 0, nil)
	for range 3 {
		time.Sleep(5 * time.Millisecond) // the disk is looked at beside the window
		r.Advance(lookEvery)
		r.settle()
	}
	if got := r.pageAsks(); len(got) != 1 {
		t.Errorf("a picture that did not change was asked for %v pixels by its page, want once", got)
	}
}

// A picture that changes as it shows, zoomed in to its own size, shows as
// it is now, as sharp as it was: what was drawn of it before does not stay.
func TestAPictureThatChangesShowsAnew(t *testing.T) {
	r := enter(t, Trial{})
	paths := written(t, "照片.jpg")
	sit := r.show(paths, 0, nil)
	l := sit.pages[0]
	r.MoveTo(ui.Point{X: width / 2, Y: height / 2})
	r.Key(0, ui.KeyZ)
	r.until("the whole still", func() bool { return l.px == 3200 })
	before := l.still.Peek()
	if before == nil || l.px != 3200 {
		t.Fatalf("zoomed in to its own size: still %v, of %d pixels, want all 3200", before != nil, l.px)
	}
	if err := os.WriteFile(paths[0], []byte("22"), 0o600); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(5 * time.Second); l.still.Peek() == before; {
		if time.Now().After(end) {
			t.Fatal("the picture changed, and the gallery shows it as it was")
		}
		time.Sleep(5 * time.Millisecond) // the disk is looked at beside the window
		r.Advance(lookEvery)
	}
	r.until("the whole still again", func() bool { return l.px == 3200 })
	asked := r.pageAsks()
	if last := asked[len(asked)-1]; last != 3200 || l.px != 3200 {
		t.Errorf("changed while zoomed in, the still was asked for %v pixels and has %d, want all 3200", asked, l.px)
	}
}

// The strip shows a file as it is now: the one that shows, as it changes, and
// another that changed out of sight, as one turns to it. What showed of it
// stays until then.
func TestTheStripShowsAFileThatChangedAnew(t *testing.T) {
	r := enter(t, Trial{})
	paths := written(t, "照片.jpg", "另一张.jpg")
	sit := r.show(paths, 0, nil)
	pic := func(i int) *ui.Bitmap { return sit.thumbOf(i).Peek().pic }
	r.until("a square for each", func() bool { return pic(0) != nil && pic(1) != nil })
	r.settle()
	changes := func(i int) {
		t.Helper()
		before := pic(i)
		for end := time.Now().Add(5 * time.Second); pic(i) == before; {
			if time.Now().After(end) {
				t.Fatalf("file %d changed, and the strip shows it as it was", i)
			}
			if pic(i) == nil {
				t.Fatal("the square went empty")
			}
			time.Sleep(5 * time.Millisecond)
			r.Advance(lookEvery)
		}
	}
	for i, path := range paths {
		if err := os.WriteFile(path, []byte("22"), 0o600); err != nil {
			t.Fatal(err)
		}
		if i == 1 {
			r.Key(0, ui.KeyRight)
		}
		changes(i)
	}
	still := pic(1)
	r.Advance(lookEvery)
	r.settle()
	r.Advance(lookEvery)
	r.settle()
	if pic(1) != still {
		t.Error("the square was made again though the file did not change")
	}
}

// Where one was in a file stays as it turns away and back: the page of a
// PDF, the source of Markdown.
func TestTheGalleryKeepsWhereOneWas(t *testing.T) {
	r := enter(t, Trial{})
	paths := written(t, "文.pdf", "a.png", "b.png", "c.png", "笔记.md")
	if err := os.WriteFile(paths[4], []byte("# 标题\n\n正文\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.show(paths, 0, nil)
	b := r.books[0]
	b.at = 7
	r.Key(0, ui.KeyRight)
	r.settle()
	r.Key(0, ui.KeyLeft)
	r.settle()
	sit := r.v.now.Peek()
	if got := sit.pages[0].live.Peek().(*book).at; got != 7 {
		t.Errorf("back on the PDF, it shows page %d, want the one it was on (7)", got)
	}
	for range 4 {
		r.Key(0, ui.KeyRight)
		r.settle()
	}
	r.do(r.v.ToggleSource)
	for range 4 {
		r.Key(0, ui.KeyLeft)
		r.settle()
	}
	for range 4 {
		r.Key(0, ui.KeyRight)
		r.settle()
	}
	if !ui.Untrack(r.v.Source) {
		t.Error("back on the Markdown, it shows what it renders to, not its source as it did")
	}
}

// Option-Command-6 shows all the files, Escape goes back to the one that
// shows; Command-I tells of it.
func TestTheOverviewAndTheInfo(t *testing.T) {
	r := enter(t, Trial{})
	r.show(written(t, "甲.png", "乙.png", "丙.png"), 1, nil)
	r.Key(ui.Alt|ui.Cmd, ui.Key6)
	r.Advance(time.Second)
	if !ui.Untrack(r.v.Overview) || !r.HasText("甲.png") || !r.HasText("丙.png") {
		t.Fatal("the overview does not show all the files")
	}
	r.Key(0, ui.KeyEscape)
	r.Advance(time.Second)
	if ui.Untrack(r.v.Overview) || !r.v.Showing() || r.at() != 1 {
		t.Errorf("Escape over the overview: overview %v, gallery %v, at %d", ui.Untrack(r.v.Overview), r.v.Showing(), r.at())
	}
	r.Key(ui.Cmd, ui.KeyI)
	r.settle()
	if !ui.Untrack(r.v.ShowsInfo) || !r.HasText("大小") || !r.HasText("600 × 400") {
		t.Error("Command-I does not tell how large the picture is")
	}
	r.Key(ui.Cmd, ui.KeyI)
	r.Advance(time.Second)
	if ui.Untrack(r.v.ShowsInfo) {
		t.Error("Command-I again does not put the info away")
	}
}

// web is a page that stands in for a web page: it says whether it may run, and
// counts what fingers and keys come to it.
type web struct {
	path    string
	here    Here
	touched int
}

func (w *web) View(h Here) {
	w.here = h
	ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).OnScroll(func(ui.ScrollEvent) bool { w.touched++; return false })
}
func (w *web) Says()  { ui.Text("says " + filepath.Base(w.path)) }
func (w *web) Tools() { kit.ToolButton("arrow.clockwise", "again", func() {}) }

func (w *web) runs() bool { return w.here.Showing != nil && ui.Untrack(w.here.Showing) }

func (r *room) web(path string) Page {
	r.mu.Lock()
	defer r.mu.Unlock()
	w := &web{path: path}
	r.webs = append(r.webs, w)
	return w
}

// A web page has the stage edge to edge and what fingers do on it. The strip and
// the arrows turn from it, and it runs while it shows and lies at rest, no other
// with it.
func TestAWebPageAmongTheFiles(t *testing.T) {
	r := enter(t, Trial{})
	sit := r.show(written(t, "图.png", "页.html", "另一页.html"), 0, nil)
	r.until("both pages", func() bool { return len(r.webs) == 2 })
	mid := r.on(ui.Point{X: 300, Y: 200})
	push := func() {
		r.SendScroll(mid, ui.ScrollEvent{Phase: ui.ScrollBegan, Precise: true})
		for range 10 {
			r.Advance(8 * time.Millisecond)
			r.SendScroll(mid, ui.ScrollEvent{Phase: ui.ScrollMoved, Precise: true, DX: 60})
		}
		r.SendScroll(mid, ui.ScrollEvent{Phase: ui.ScrollEnded, Precise: true})
		r.settle()
	}
	push() // from the picture to the page
	at := map[string]*web{}
	for _, w := range r.webs {
		at[filepath.Base(w.path)] = w
	}
	one, other := at["页.html"], at["另一页.html"]
	if !one.runs() || other.runs() {
		t.Fatalf("the page that shows runs: %v. The next one: %v", one.runs(), other.runs())
	}
	if got, want := ui.Untrack(func() ui.Rect { return sit.box(sit.pages[1]) }), ui.Untrack(sit.area); got != (ui.Rect{W: want.Width, H: want.Height}) {
		t.Errorf("the page lies in %v of a stage of %v", got, want)
	}
	push()
	r.Scroll(mid, 0, 120)
	r.Advance(time.Second)
	if r.at() != 1 || one.touched == 0 {
		t.Errorf("fingers on the page turned to %d, the page heard of them %d times", r.at(), one.touched)
	}
	if !r.HasText("says 页.html") {
		t.Error("the page's head says nothing of its own")
	}
	if _, ok := r.AccessNamed("again"); !ok {
		t.Error("the page's own button is not in the head")
	}
	r.Key(0, ui.KeyRight)
	r.Advance(20 * time.Millisecond)
	if one.runs() || other.runs() {
		t.Error("a page runs on the way")
	}
	r.settle()
	if one.runs() || !other.runs() || r.at() != 2 {
		t.Errorf("at %d the page before runs: %v, this one: %v", r.at(), one.runs(), other.runs())
	}
	r.do(r.v.Hide)
	if other.runs() {
		t.Error("a page runs in a gallery that closed")
	}
}

// A web page fills the window: the strip and the field to talk in go. Escape
// brings them back first, and closes the gallery after. A file that cannot fill
// has it back too.
func TestAWebPageFillsTheWindow(t *testing.T) {
	r := enter(t, Trial{})
	sit := r.show(written(t, "图.png", "页.html"), 1, nil)
	r.until("the page", func() bool { return len(r.webs) == 1 })
	r.settle()
	fill := func() {
		t.Helper()
		if err := r.Click("铺满窗口"); err != nil {
			t.Fatal(err)
		}
		r.Advance(time.Second)
		if h := ui.Untrack(sit.area).Height; !ui.Untrack(r.v.Fills) || h != height-theme.BarHeight {
			t.Fatalf("it fills: %v, %v high", ui.Untrack(r.v.Fills), h)
		}
	}
	fill()
	r.Key(0, ui.KeyEscape)
	r.Advance(time.Second)
	if ui.Untrack(r.v.Fills) || !ui.Untrack(r.v.Showing) {
		t.Fatal("Escape does not go back to the page as it was")
	}
	fill()
	r.Key(0, ui.KeyLeft)
	r.settle()
	if ui.Untrack(r.v.Fills) || ui.Untrack(r.v.CanFill) || r.at() != 0 {
		t.Error("a picture fills the window")
	}
	if _, ok := r.AccessNamed("铺满窗口"); ok {
		t.Error("a picture has the button too")
	}
	r.Key(0, ui.KeyEscape)
	r.Advance(time.Second)
	if ui.Untrack(r.v.Showing) {
		t.Error("the next Escape does not close the gallery")
	}
}

// The field to talk in lies under the strip and the stage above both. It is of the
// file that shows.
func TestTheFieldUnderTheFile(t *testing.T) {
	r := enter(t, Trial{})
	const high = 50
	r.v.o.Talk = kit.PageTalk{Foot: func(path string, _ func()) {
		ui.Box().Style(s.Height(high)).Children(func() { ui.Text("about " + filepath.Base(path)) })
	}, Sign: func() { ui.Text("a sign") }}
	sit := r.show(written(t, "图.png", "图二.png"), 0, nil)
	if h := ui.Untrack(sit.area).Height; h != height-theme.BarHeight-theme.GalleryStrip-high {
		t.Errorf("the stage is %v high", h)
	}
	if !r.HasText("about 图.png") || !r.HasText("a sign") {
		t.Errorf("there are only %q", r.Texts())
	}
	strip, _ := r.AccessNamed("缩略图")
	if end := strip.Bounds.Y + strip.Bounds.H; end != height-high {
		t.Errorf("the strip ends at %v", end)
	}
	r.Key(0, ui.KeyRight)
	r.settle()
	if !r.HasText("about 图二.png") || r.HasText("about 图.png") {
		t.Errorf("after a turn there are %q", r.Texts())
	}
}

// A change of the language makes the whole window anew, the gallery with it,
// and lets go of its views. It opens again on the file one was at, and one that
// was closed, or on its way out, stays so.
func TestTheLanguageChangesUnderTheGallery(t *testing.T) {
	r := enter(t, Trial{})
	r.show(five(t), 0, nil)
	r.Key(0, ui.KeyRight)
	r.Advance(time.Second)
	r.SetLocale("en-US")
	r.settle()
	if !ui.Untrack(r.v.Showing) || r.at() != 1 {
		t.Fatalf("the gallery shows %v, want it at the second file still", ui.Untrack(r.v.Showing))
	}
	r.Key(0, ui.KeyRight)
	r.Advance(time.Second)
	if r.at() != 2 {
		t.Errorf("the arrow went to %d", r.at())
	}
	if len(r.views) == 0 || len(r.views) > 2*most {
		t.Errorf("%d views of the system's alive", len(r.views))
	}
	r.Key(0, ui.KeyEscape)
	r.SetLocale("zh-CN")
	r.settle()
	if r.v.now.Peek() != nil || len(r.views) != 0 {
		t.Errorf("closed as the language changed, it came back, with %d views", len(r.views))
	}
}
