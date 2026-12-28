package fake_test

import (
	"archive/zip"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/liustack/mywhale/app/fake"
)

// The gallery's exhibit has a Word document, a workbook and a deck, which
// open as Office opens them: a package with its types and its main part.
func TestTheExhibitHasOfficeFiles(t *testing.T) {
	w := fake.CalmIn(t.TempDir(), func() time.Time { return time.Date(2026, 12, 25, 10, 24, 0, 0, time.UTC) }, 0)
	w.Exhibit()
	main := map[string]string{".docx": "word/document.xml", ".xlsx": "xl/workbook.xml", ".pptx": "ppt/presentation.xml"}
	seen := map[string]bool{}
	for _, f := range w.Services().Artifacts.Files(fake.Main) {
		ext := filepath.Ext(f.Path)
		part, ok := main[ext]
		if !ok {
			continue
		}
		seen[ext] = true
		z, err := zip.OpenReader(f.Path)
		if err != nil {
			t.Errorf("%s is no package: %v", f.Name, err)
			continue
		}
		var names []string
		for _, e := range z.File {
			names = append(names, e.Name)
		}
		z.Close()
		for _, want := range []string{"[Content_Types].xml", "_rels/.rels", part} {
			if !slices.Contains(names, want) {
				t.Errorf("%s has no %s: %v", f.Name, want, names)
			}
		}
	}
	for ext := range main {
		if !seen[ext] {
			t.Errorf("the exhibit has no %s", ext)
		}
	}
}

// The files are files, not links to them, as those a whale hands over.
func TestTheExhibitsAreFiles(t *testing.T) {
	dir, away := t.TempDir(), t.TempDir()
	old, err := fake.Exhibits(away)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range old { // as the demo of before left them
		if err := os.Symlink(p, filepath.Join(dir, filepath.Base(p))); err != nil {
			t.Fatal(err)
		}
	}
	paths, err := fake.Exhibits(dir)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, p := range paths {
		info, err := os.Lstat(p)
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			t.Errorf("%s is %v: %v", filepath.Base(p), info, err)
		}
		seen[filepath.Ext(p)] = true
	}
	for _, ext := range []string{".png", ".heic", ".pdf", ".docx", ".pptx", ".xlsx", ".md", ".txt", ".csv", ".mp4", ".html"} {
		if !seen[ext] {
			t.Errorf("none of them is a %s", ext)
		}
	}
}
