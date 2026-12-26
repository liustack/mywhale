package view

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// There is one place that says what a page may do, and nothing of the application
// makes a page elsewhere: what the user opens cannot be kept in less well than
// what is looked at.
func TestOneWayIn(t *testing.T) {
	made := map[string][]string{}
	err := filepath.WalkDir("../..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			if d != nil && (d.Name() == "parity" || d.Name() == ".git") {
				return fs.SkipDir
			}
			return err
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		text, err := os.ReadFile(path)
		for _, call := range []string{"PageOptions{", "NewWebView(", "v.open(", ".LoadURL("} {
			for range strings.Count(string(text), call) {
				made[call] = append(made[call], filepath.Base(path))
			}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for call, want := range map[string]string{"PageOptions{": "view.go", "NewWebView(": "live.go", "v.open(": "view.go", ".LoadURL(": "live.go view.go"} {
		if got := strings.Join(made[call], " "); got != want {
			t.Errorf("%s is in %q, want %q", call, got, want)
		}
	}
}
