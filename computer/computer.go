// Package computer looks after "MyWhale Computer Use.app", the small program that
// clicks, types and looks at the screen for whales. macOS gives the permissions to
// that one and not to mywhale, so nothing a whale runs gets hold of them.
//
// The program is built from cmd/computer. dsh starts it for the work itself and is
// told where it is. This package puts it where it stays, asks it what it may do,
// and has it ask the user. It knows nothing of whales.
package computer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	// Bundle is what the application is called.
	Bundle = "MyWhale Computer Use.app"

	executable = "Contents/MacOS/mywhale-computer"
	// checkLimit is how long looking at a signature may take.
	checkLimit = 30 * time.Second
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
//
// It has to stay in one place outside any application: macOS counts the
// permissions of a program inside MyWhale.app for MyWhale.app, and an update puts
// that one somewhere else while the helper runs.
func Install(ctx context.Context, from, dir string) (*Helper, error) {
	want, err := digest(from)
	if err != nil {
		return nil, err
	}
	to := filepath.Join(dir, Bundle)
	have, err := digest(to)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if have == want {
		return Open(to)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	fresh, err := os.MkdirTemp(dir, ".new-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(fresh)
	app := filepath.Join(fresh, Bundle)
	if err := os.CopyFS(app, os.DirFS(from)); err != nil {
		return nil, err
	}
	if err := verify(ctx, app); err != nil {
		return nil, err
	}
	if have != "" {
		if err := os.Rename(to, filepath.Join(fresh, "old")); err != nil {
			return nil, err
		}
	}
	if err := os.Rename(app, to); err != nil {
		return nil, err
	}
	return Open(to)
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

func verify(ctx context.Context, app string) error {
	ctx, cancel := context.WithTimeout(ctx, checkLimit)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "/usr/bin/codesign", "--verify", "--strict", "--deep", app).CombinedOutput(); err != nil {
		return fmt.Errorf("computer: the signature of the helper is broken: %w: %s", err, bytes.TrimSpace(out))
	}
	return nil
}

// digest is one for everything in a folder.
func digest(dir string) (string, error) {
	sum := sha256.New()
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			return err
		}
		fmt.Fprintf(sum, "%s\x00%o\x00%d\x00", rel, info.Mode().Perm(), info.Size())
		_, err = io.Copy(sum, f)
		return err
	})
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}
