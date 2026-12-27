// Package computer looks after "MyWhale Computer Use.app", the small program that
// clicks, types and looks at the screen for whales. macOS gives the permissions to
// that one and not to mywhale, so nothing a whale runs gets hold of them.
//
// The program is built from cmd/computer. dsh starts it for the work itself and is
// told where it is. This package puts it where it stays, asks it what it may do,
// and has it ask the user. It knows nothing of whales.
package computer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/liustack/mywhale/bundle"
)

const (
	// Bundle is what the application is called.
	Bundle = "MyWhale Computer Use.app"

	executable = "Contents/MacOS/mywhale-computer"
)

// Scope says which applications may be controlled.
type Scope string

const (
	All Scope = "all"
	// Some: the user picked applications, which macOS offers since 27.3. Others are
	// out of reach, and so are mouse and keyboard.
	Some Scope = "some"
	None Scope = "none"
)

// Access is what macOS lets the helper do.
type Access struct {
	Control Scope
	Screen  bool
}

// Permission is one that macOS has the user give in System Settings.
type Permission string

const (
	Accessibility   Permission = "accessibility"
	ScreenRecording Permission = "screenRecording"
)

// Guide is what the card next to System Settings says. {application} stands for
// the name of the helper.
type Guide struct {
	Instruction string
	Back        string // the button that leads back
	Finder      string // the button that shows the helper in the Finder
	Moved       string // when the helper is not where it was
	Shut        string // when System Settings did not open
}

// Helper is an installed one.
type Helper struct {
	app, harness, key string
}

// Install sees to it that the helper in dir is the one in from, and opens it.
func Install(ctx context.Context, from, dir string) (*Helper, error) {
	app, err := bundle.Install(ctx, from, dir)
	if err != nil {
		return nil, err
	}
	return Open(app)
}

// Open takes a helper as it is.
func Open(app string) (*Helper, error) {
	// macOS names a running program by its real path, see Renew.
	app, err := filepath.EvalSymlinks(app)
	if err != nil {
		return nil, err
	}
	h := &Helper{app: app}
	program, err := os.ReadFile(h.Path())
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(program)
	h.key = hex.EncodeToString(sum[:]) // as dsh calls it
	out, err := exec.Command("/usr/bin/plutil", "-extract", "MyWhaleHarnessVersion", "raw", "-o", "-", filepath.Join(app, "Contents", "Info.plist")).Output()
	if err != nil {
		return nil, fmt.Errorf("computer: %s does not say which dsh it is for: %w", app, err)
	}
	h.harness = strings.TrimSpace(string(out))
	return h, nil
}

// Path is the program itself, as dsh wants it.
func (h *Helper) Path() string { return filepath.Join(h.app, executable) }

// Harness is the version of dsh the helper is made for. No other one can be
// relied on to understand it.
func (h *Helper) Harness() string { return h.harness }
