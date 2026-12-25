package gallery

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	_ "github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/theme"
)

// stand is a gallery without the system's views, which notes what it is told.
type stand struct {
	host   Host
	paths  []string
	at     int
	turns  []int
	closed int
}

func (d *stand) NativeView() uintptr { return 0 }
func (d *stand) Turn(by int)         { d.turns = append(d.turns, by); d.at += by; d.host.Turned(d.at) }
func (d *stand) Close()              { d.closed++ }

type room struct {
	*ui.Tester
	c    *ui.Context
	v    *Viewer
	made []*stand
}

func enter(t *testing.T) *room {
	t.Helper()
	r := &room{v: NewViewer()}
	r.v.open = func(paths []string, at int, h Host) turner {
		d := &stand{host: h, paths: paths, at: at}
		r.made = append(r.made, d)
		return d
	}
	r.Tester = ui.NewTester(func() {
		r.c = ui.Current()
		theme.Apply(r.c)
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative)).Children(func() {
			ui.Text("the talk")
			r.v.View()
		})
	}, 600, 400)
	r.SetLocale("zh-CN")
	r.Advance(time.Second)
	t.Cleanup(r.Close)
	return r
}

// do runs fn as a handler of the window does.
func (r *room) do(fn func()) {
	r.c.Post(fn)
	r.Advance(time.Second)
}

func (r *room) open(paths []string, at int) *stand {
	r.do(func() { r.v.Show(paths, at) })
	return r.made[len(r.made)-1]
}

func TestKeysOfTheViewer(t *testing.T) {
	r := enter(t)
	paths := three(t)
	for _, key := range []ui.Key{ui.KeyEscape, ui.KeySpace} {
		d := r.open(paths, 0)
		r.Key(0, ui.KeyRight)
		r.Key(0, ui.KeyRight)
		r.Key(0, ui.KeyLeft)
		if want := []int{1, 1, -1}; !slices.Equal(d.turns, want) {
			t.Errorf("the arrows turned %v, want %v", d.turns, want)
		}
		r.Key(0, key)
		if d.closed != 0 {
			t.Error("it is gone before it faded")
		}
		r.Key(0, key)
		r.Advance(time.Second)
		if d.closed != 1 || r.v.now.Peek() != nil {
			t.Errorf("the key %v closed it %d times, want once", key, d.closed)
		}
	}
}

func TestAClickBesideCloses(t *testing.T) {
	r := enter(t)
	d := r.open(three(t), 0)
	r.ClickAt(ui.Point{X: 300, Y: 300})
	r.Advance(time.Second)
	if d.closed != 1 {
		t.Errorf("a click beside the file closed it %d times, want once", d.closed)
	}
}

// The window goes, or shows another whale, with the gallery open.
func TestTheViewerGoesWithItsPlace(t *testing.T) {
	r := enter(t)
	d := r.open(three(t), 0)
	next := r.open(three(t), 1)
	if d.closed != 1 || next.closed != 0 {
		t.Errorf("opened on others, the first closed %d times and the second %d", d.closed, next.closed)
	}
	r.Close()
	if next.closed != 1 {
		t.Errorf("the window went, and it closed %d times", next.closed)
	}
}

func three(t *testing.T) []string { return written(t, "甲.png", "乙.pdf", "丙.csv") }

func written(t *testing.T, names ...string) []string {
	t.Helper()
	dir, out := t.TempDir(), []string(nil)
	for _, n := range names {
		p := filepath.Join(dir, n)
		if err := os.WriteFile(p, []byte("1"), 0o600); err != nil {
			t.Fatal(err)
		}
		out = append(out, p)
	}
	return out
}

// A file that goes while it shows is told of in the words the quick look has
// for it, and one that comes back shows again.
func TestAFileThatGoesWhileItShows(t *testing.T) {
	r := enter(t)
	paths := three(t)
	d := r.open(paths, 0)
	const said = "找不到「甲.png」"
	told := func(want bool) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); r.HasText(said) != want; {
			if time.Now().After(end) {
				t.Fatalf("says %q: %v, want %v", said, !want, want)
			}
			time.Sleep(5 * time.Millisecond) // the disk is looked at beside the window
			r.Advance(looks)
		}
	}
	told(false)
	if err := os.Remove(paths[0]); err != nil {
		t.Fatal(err)
	}
	told(true)
	r.Key(0, ui.KeyRight)
	told(false)
	if d.at != 1 {
		t.Errorf("the arrow went to %d", d.at)
	}
}

// What would run never gets here: the files come by the way of the quick look,
// which leaves it out.
func TestWhatRunsIsNotInTheGallery(t *testing.T) {
	r := enter(t)
	paths := written(t, "a.png", "setup.command", "b.csv", "tool.pkg")
	peek := &files.Peek{Aside: func(f func()) { f() }, Show: func(p []string, at int, _ func(int) (ui.Rect, bool)) error {
		r.v.Show(p, at)
		return nil
	}}
	var all []files.File
	for _, p := range paths {
		all = append(all, files.At(p))
	}
	look := func(i int) {
		r.do(func() { peek.Look(all[i], all, ui.Element{}) })
	}
	look(1)
	look(3)
	if len(r.made) != 0 {
		t.Fatalf("a file that runs opened the gallery on %q", r.made[0].paths)
	}
	look(2)
	if want := []string{paths[0], paths[2]}; len(r.made) != 1 || !slices.Equal(r.made[0].paths, want) || r.made[0].at != 1 {
		t.Errorf("the gallery has %+v, want %q", r.made, want)
	}
}
