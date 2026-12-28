package computer_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The card that says what to click in System Settings lies over none of its
// windows while the screen has a place for it, and stays where the user put it.
func TestTheCardStaysOffSystemSettings(t *testing.T) {
	swift, err := exec.LookPath("swiftc")
	if err != nil {
		t.Skip("no swiftc")
	}
	dir := t.TempDir()
	main := filepath.Join(dir, "main.swift")
	if err := os.WriteFile(main, []byte(`import CoreGraphics
let screen = CGRect(x: 0, y: 0, width: 1512, height: 950)
let sizes = [644, 504, 424, 364, 324].enumerated().map { CGSize(width: $1, height: 152 + 20 * $0) }
func show(_ name: String, _ f: CGRect) { print(name, f.minX, f.minY, f.width, f.height) }
func spot(_ name: String, _ settings: CGRect, _ opened: [CGRect] = []) {
    show(name, GuideSpot.frame(settings: settings, opened: opened, visible: screen, sizes: sizes))
}
let low = CGRect(x: 400, y: 300, width: 715, height: 600), tall = CGRect(x: 398, y: 100, width: 715, height: 800)
spot("below", low)
spot("above", CGRect(x: 400, y: 50, width: 715, height: 600))
spot("narrow", tall)
spot("sheet", low, [CGRect(x: 557, y: 200, width: 400, height: 500)])
spot("crowded", screen)
spot("dialog", screen, [CGRect(x: 556, y: 700, width: 400, height: 200)])
show("kept", GuideSpot.frame(settings: low, kept: CGSize(width: -200, height: 50), size: sizes[3], visible: screen))
show("held", GuideSpot.frame(settings: low, kept: CGSize(width: -900, height: 900), size: sizes[3], visible: screen))
`), 0o600); err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(dir, "spot")
	if out, err := exec.Command(swift, "-o", program, "../cmd/computer/GuideSpot.swift", main).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	out, err := exec.Command(program).Output()
	if err != nil {
		t.Fatal(err)
	}
	// Below the window when there is room, else above it. Beside it and narrower
	// when the window is as tall as the screen. Off a sheet that reaches below the
	// window. On the top of a window that fills the screen, and off what it opens.
	want := `below 435.5 144.0 644.0 152.0
above 435.5 654.0 644.0 152.0
narrow 1117.0 394.0 364.0 212.0
sheet 1119.0 494.0 364.0 212.0
crowded 434.0 786.0 644.0 152.0
dialog 856.0 399.0 644.0 152.0
kept 200.0 350.0 364.0 212.0
held 12.0 726.0 364.0 212.0`
	if got := strings.TrimSpace(string(out)); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}
