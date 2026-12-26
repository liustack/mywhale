package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTheCreditsAreInTheApp(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	exe, text := filepath.Join(root, "mywhale.app/Contents/MacOS/mywhale"), filepath.Join(root, "mywhale.app/Contents/Resources/Acknowledgements.txt")
	for _, dir := range []string{filepath.Dir(exe), filepath.Dir(text)} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(exe, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if at := creditsFor(exe); at != "" {
		t.Errorf("没有这份文件，却说在 %s", at)
	}
	if err := os.WriteFile(text, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if at := creditsFor(exe); at != text {
		t.Errorf("找到 %q，应当是 %q", at, text)
	}
}
