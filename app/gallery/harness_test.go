package gallery

import (
	"bytes"
	stdimage "image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// AppKit's views belong to the main thread. The tests run beside it and have
// it do what touches them (onMain). The tests of the stage need no window:
// it is mygo's, in a Tester, with kinds of files that stand in for the
// system's views.
func init() { runtime.LockOSThread() }

var jobs = make(chan func())

func TestMain(m *testing.M) {
	done := make(chan int)
	go func() { done <- m.Run() }()
	for {
		select {
		case code := <-done:
			os.Exit(code)
		case fn := <-jobs:
			fn()
		}
	}
}

func onMain(fn func()) {
	done := make(chan struct{})
	jobs <- func() { defer close(done); pool(fn) }
	<-done
}

// keysUp counts the keys that came up to a MywhaleTestFrame, past the views
// inside it.
var keysUp int

func init() {
	// Loaded here, as the classes of the test come before the first view.
	if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_GLOBAL|purego.RTLD_LAZY); err != nil {
		panic(err)
	}
	if _, err := objc.RegisterClass("MywhaleTestFrame", objc.GetClass("NSView"), nil, nil, []objc.MethodDef{
		{Cmd: objc.RegisterName("keyDown:"), Fn: func(id, objc.SEL, id) { keysUp++ }},
	}); err != nil {
		panic(err)
	}
}

// keyDown is NSEventTypeKeyDown.
const keyDown = 10

// sample writes a few files of every kind. The film has nothing in it a player
// could play, which the pages have to live with too.
func sample(t *testing.T, names ...string) []string {
	t.Helper()
	dir := t.TempDir()
	var out []string
	for i, n := range names {
		var data []byte
		switch filepath.Ext(n) {
		case ".png":
			var b bytes.Buffer
			if err := png.Encode(&b, stdimage.NewGray(stdimage.Rect(0, 0, 300+i, 200))); err != nil {
				t.Fatal(err)
			}
			data = b.Bytes()
		case ".pdf":
			data = []byte(leaflet)
		default:
			data = []byte("one, two\n")
		}
		p := filepath.Join(dir, n)
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		out = append(out, p)
	}
	return out
}

const leaflet = "%PDF-1.4\n1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n2 0 obj\n<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>\nendobj\n" +
	"3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] >>\nendobj\n4 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] >>\nendobj\n" +
	"trailer\n<< /Size 5 /Root 1 0 R >>\n%%EOF\n"
