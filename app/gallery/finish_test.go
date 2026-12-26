package gallery

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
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
	r.mu.Lock()
	defer r.mu.Unlock()
	page := 0
	for _, px := range r.asked {
		if px != int(theme.GridCell*2) { // the strip's thumbnail aside
			page++
		}
	}
	if page != 1 {
		t.Errorf("a picture that did not change was asked for %v pixels, want once for its page", r.asked)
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
	r.mu.Lock()
	asked := append([]int(nil), r.asked...)
	r.mu.Unlock()
	if last := asked[len(asked)-1]; last != 3200 || l.px != 3200 {
		t.Errorf("changed while zoomed in, the still was asked for %v pixels and has %d, want all 3200", asked, l.px)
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

// A web page shows as a card, and opens in the app's viewer of it.
func TestAWebPageOpensInTheApp(t *testing.T) {
	r := enter(t, Trial{})
	paths := written(t, "页.html", "图.png")
	r.show(paths, 0, nil)
	r.until("the web page's card with a way to view it", func() bool { return r.HasText("查看网页") })
	if err := r.Click("查看网页"); err != nil {
		t.Fatal(err)
	}
	r.Advance(time.Second)
	if r.v.Showing() || len(r.webbed) != 1 || r.webbed[0] != paths[0] {
		t.Errorf("viewing the page: gallery open %v, the app asked to open %q", r.v.Showing(), r.webbed)
	}
}
