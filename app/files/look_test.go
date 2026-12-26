package files

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
)

// Nothing that runs when opened is among the files to draw. Each of them is an
// ordinary document, too: a picture copied from a USB stick has the bit that
// says it runs, and is still a picture.
func TestNothingThatRunsIsToBeDrawn(t *testing.T) {
	if len(looks) == 0 {
		t.Fatal("nothing is drawn")
	}
	for ext := range looks {
		if slices.Contains(runs, ext) || !slices.Contains(papers, ext) {
			t.Errorf("%s is drawn, runs %v, a document %v", ext, slices.Contains(runs, ext), slices.Contains(papers, ext))
		}
	}
}

// The room of a picture fits, keeps its shape unless that is extreme, and is
// never larger than the picture.
func TestRoomOfAPicture(t *testing.T) {
	for _, c := range []struct{ shape, box, want Shape }{
		{Shape{1600, 1200}, Shape{320, 320}, Shape{320, 240}},
		{Shape{1179, 2556}, Shape{320, 320}, Shape{147.61, 320}}, // a phone's screen stays whole
		{Shape{200, 100}, Shape{320, 320}, Shape{200, 100}},
		{Shape{16, 16}, Shape{320, 320}, Shape{48, 48}},
		{Shape{1000, 20000}, Shape{320, 320}, Shape{144, 320}}, // the start of a long one
		{Shape{8000, 400}, Shape{320, 320}, Shape{320, 80}},
		{Shape{1600, 1200}, Shape{480, 120}, Shape{160, 120}},
	} {
		w, h := c.shape.within(c.box.W, c.box.H)
		if d := max(w-c.want.W, c.want.W-w, h-c.want.H, c.want.H-h); d > 0.01 {
			t.Errorf("%v inside %v takes %v by %v, want %v", c.shape, c.box, w, h, c.want)
		}
	}
}

// What the card keeps for good is told as the file is handed over.
func TestSurvey(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("pictures of files are made by macOS")
	}
	dir := t.TempDir()
	write := func(name string, data []byte, mode os.FileMode) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, mode); err != nil {
			t.Fatal(err)
		}
		return path
	}
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 900, 300))); err != nil {
		t.Fatal(err)
	}
	clip, err := os.ReadFile("../fake/testdata/clip.mp4")
	if err != nil {
		t.Fatal(err)
	}
	script := write("run.command", b.Bytes(), 0o700)
	link := filepath.Join(dir, "link.png")
	if err := os.Symlink(script, link); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		path  string
		shape Shape
		shows bool
	}{
		{write("a.png", b.Bytes(), 0o600), Shape{900, 300}, true},
		{write("b.mp4", clip, 0o600), Shape{640, 400}, true},
		{write("c.png", []byte("no picture"), 0o600), Shape{}, false},
		{write("d.pptx", []byte("no slides"), 0o600), Shape{}, false},
		{write("e.csv", []byte("a,b\n1,2\n"), 0o600), Shape{}, false},
		{script, Shape{}, false},
		{link, Shape{}, false},
	} {
		shape, shows := Survey(context.Background(), c.path)
		if shows != c.shows || shape != c.shape {
			t.Errorf("%s: shape %v, shows %v", filepath.Base(c.path), shape, shows)
		}
	}
}

// The album never holds more than its budget, lets go of what was not seen for
// longest, and holds one version of a file.
func TestTheAlbumHasABudget(t *testing.T) {
	var a album
	at := func(i int) frame { return frame{path: string(rune('a' + i)), w: 1, h: 1} }
	now := Sight{Known: true, Here: true, Size: 1, Modified: time.Unix(1, 0)}
	const one = budget / 8
	for i := range 20 {
		a.keep(at(i), &shot{of: now.version(), size: one})
		if _, ok := a.find(at(0), now); !ok {
			t.Fatalf("the one always looked at is gone after %d", i)
		}
		if a.size > budget || a.size != len(a.shots)*one {
			t.Fatalf("%d bytes counted for %d pictures of %d", a.size, len(a.shots), one)
		}
	}
	if _, ok := a.find(at(5), now); ok || len(a.shots) != 8 {
		t.Errorf("%d pictures are kept, an old one among them: %v", len(a.shots), ok)
	}
	next := now
	next.Modified = time.Unix(2, 0)
	if _, ok := a.find(at(0), next); ok {
		t.Error("a file that was written again has the picture it had")
	}
	a.keep(at(0), &shot{of: next.version(), size: one})
	if len(a.shots) != 8 || a.size != budget {
		t.Errorf("after a new version there are %d pictures of %d bytes", len(a.shots), a.size)
	}
}
