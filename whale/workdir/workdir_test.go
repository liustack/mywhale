package workdir_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/liustack/mywhale/whale/workdir"
)

func folders(t *testing.T, names ...string) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		if err := os.MkdirAll(filepath.Join(root, n), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func link(t *testing.T, to, at string) {
	t.Helper()
	if err := os.Symlink(to, at); err != nil {
		t.Fatal(err)
	}
}

func TestFindsTheFolderOfTheWhaleThatRuns(t *testing.T) {
	root := folders(t, "whales/3/tasks/7", "elsewhere", "whales-2")
	link(t, filepath.Join(root, "whales"), filepath.Join(root, "link"))
	whales, own := filepath.Join(root, "whales"), workdir.Dir(filepath.Join(root, "whales", "3"))
	for _, c := range []struct {
		name, whales, cwd string
		want              workdir.Dir
		err               error
	}{
		{"its own folder", whales, "whales/3", own, nil},
		{"the folder of a task", whales, "whales/3/tasks/7", own, nil},
		{"through a link", filepath.Join(root, "link"), "whales/3", own, nil},
		{"where all of them are", whales, "whales", "", workdir.ErrAway},
		{"elsewhere", whales, "elsewhere", "", workdir.ErrAway},
		{"a name that begins the same", whales, "whales-2", "", workdir.ErrAway},
		{"nothing said", "", "elsewhere", workdir.Dir(filepath.Join(root, "elsewhere")), nil},
	} {
		if got, err := workdir.Find(c.whales, filepath.Join(root, c.cwd)); got != c.want || !errors.Is(err, c.err) {
			t.Errorf("%s: %q, %v, want %q, %v", c.name, got, err, c.want, c.err)
		}
	}
}

func TestNothingIsWrittenOutside(t *testing.T) {
	root := folders(t, "work/sub", "work-2", "out")
	work := filepath.Join(root, "work")
	link(t, filepath.Join(root, "out"), filepath.Join(work, "way-out"))
	link(t, filepath.Join(root, "out", "a.html"), filepath.Join(work, "a-link.html"))
	link(t, filepath.Join(work, "sub"), filepath.Join(work, "way-in"))
	if err := os.WriteFile(filepath.Join(root, "out", "a.html"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	d, err := workdir.Find("", work)
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]error{
		"a.html":                     nil,
		"sub/a.html":                 nil,
		"way-in/a.html":              nil,
		"sub/../a.html":              nil,
		"../out/a.html":              workdir.ErrOutside,
		"../work-2/a.html":           workdir.ErrOutside,
		"way-out/a.html":             workdir.ErrOutside,
		"way-out/new.html":           workdir.ErrOutside,
		"a-link.html":                workdir.ErrOutside,
		"sub":                        workdir.ErrFolder,
		"not-there/a.html":           fs.ErrNotExist,
		filepath.Join("..", "work"):  workdir.ErrFolder,
		"sub/../../out/../out/b.htm": workdir.ErrOutside,
	} {
		at, err := d.File(filepath.Join(work, path))
		if !errors.Is(err, want) {
			t.Errorf("%s: %q, %v, want %v", path, at, err, want)
		}
		if err == nil && filepath.Base(at) != "a.html" {
			t.Errorf("%s is at %s", path, at)
		}
	}
	// The name is put onto the folder by hand, so that no cleaning hides the dots.
	if _, err := d.File(work + "/sub/../../out/a.html"); !errors.Is(err, workdir.ErrOutside) {
		t.Errorf("dots in the path: %v", err)
	}
}
