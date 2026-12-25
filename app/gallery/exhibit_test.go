package gallery

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"
	"github.com/liustack/mywhale/app/fake"
)

// The files the demo puts out for trying the gallery are of every kind, all on
// the disk, and each shows in the system's view of its kind, with its still.
func TestTheExhibit(t *testing.T) {
	w := fake.CalmIn(t.TempDir(), func() time.Time { return time.Date(2026, 12, 25, 10, 24, 0, 0, time.UTC) }, 0)
	before := len(w.Services().Artifacts.Files(fake.Main))
	w.Exhibit()
	fs := w.Services().Artifacts.Files(fake.Main)
	var paths, tables []string
	kinds := map[kind]int{}
	for _, f := range fs[:len(fs)-before] {
		if _, err := os.Stat(f.Path); err != nil {
			t.Errorf("%s is not there: %v", f.Name, err)
		}
		paths = append(paths, f.Path)
		kinds[kindOf(f.Path)]++
		tables = append(tables, filepath.Ext(f.Path))
	}
	if kinds[image] < 3 || kinds[paper] == 0 || !slices.Contains(tables, ".csv") || !slices.Contains(tables, ".md") {
		t.Fatalf("the exhibit is %q, want three pictures, a PDF, a table and a text", paths)
	}
	if kinds[film] == 0 {
		t.Log("this Mac has none of the films, the exhibit goes without")
	}
	h := hang(t, paths, 0)
	for i, path := range paths {
		if i > 0 {
			h.turn(1)
		}
		it := h.g.items[i]
		if it.kind == paper {
			onMain(func() {
				if n := objc.Send[int](it.doc, sel("pageCount")); n < 2 {
					t.Errorf("%s has %d pages, want several", filepath.Base(path), n)
				}
			})
			continue
		}
		h.until("the still of "+filepath.Base(path), func() bool { return it.still != 0 })
	}
}
