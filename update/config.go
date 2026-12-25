package update

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

var (
	// ErrDevBuild means the program did not come from the release script.
	ErrDevBuild = errors.New("update: this is a development build")
	// ErrPlace means the app cannot be replaced where it is: opened from the
	// disk image, or in a folder the user may not write to. Moving it to
	// Applications solves it.
	ErrPlace = errors.New("update: the app cannot be replaced where it is")
)

// Config says which app is kept up to date and where the updater keeps its
// files. The app, the helper and the version after it must agree on it.
type Config struct {
	Dir   string // the updater's own folder, in the app's data folder
	App   string // the bundle to replace, by default the one this program runs from
	Build Build  // by default Current()

	// SameSigner decides who may replace whom, by default the function of
	// that name. Only tests, which have no certificate, set another.
	SameSigner func(ctx context.Context, current, candidate string) error
	// Open starts an app, by default through macOS as a double click does.
	Open func(app string) error

	QuitTimeout  time.Duration // how long the helper waits for the app to quit, by default 2 minutes
	StartTimeout time.Duration // how long a new version may take to call Begin, by default 1 minute
}

func (c Config) withDefaults() Config {
	if c.App == "" {
		c.App = runningBundle()
	}
	if c.Build.Version == "" {
		c.Build = Current()
	}
	if c.SameSigner == nil {
		c.SameSigner = SameSigner
	}
	if c.Open == nil {
		c.Open = openApp
	}
	if c.QuitTimeout == 0 {
		c.QuitTimeout = 2 * time.Minute
	}
	if c.StartTimeout == 0 {
		c.StartTimeout = time.Minute
	}
	return c
}

// Target names the kind of machine this program was built for.
func Target() string { return runtime.GOOS + "-" + runtime.GOARCH }

// runningBundle returns the app bundle the program runs from, or "".
func runningBundle() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	macOS := filepath.Dir(exe)
	app := filepath.Dir(filepath.Dir(macOS))
	if !strings.HasSuffix(macOS, ".app/Contents/MacOS") {
		return ""
	}
	return app
}

func openApp(app string) error {
	if out, err := exec.Command("/usr/bin/open", app).CombinedOutput(); err != nil {
		return fmt.Errorf("update: open: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// replaceable reports why the app cannot be updated, before anybody is
// offered something that will not work.
func (c Config) replaceable() error {
	if !c.Build.Released() {
		return ErrDevBuild
	}
	if c.App == "" {
		return fmt.Errorf("%w: it is not an app bundle", ErrPlace)
	}
	if strings.Contains(c.App, "/AppTranslocation/") {
		return fmt.Errorf("%w: macOS runs it from a read-only copy", ErrPlace)
	}
	// Exchanging two bundles changes both folders and both bundles.
	for _, p := range []string{filepath.Dir(c.App), c.App} {
		if err := unix.Access(p, unix.W_OK); err != nil {
			return fmt.Errorf("%w: %s: %w", ErrPlace, p, err)
		}
	}
	if err := os.MkdirAll(c.Dir, 0o700); err != nil {
		return fmt.Errorf("update: %w", err)
	}
	var app, dir unix.Stat_t
	if err := errors.Join(unix.Stat(c.App, &app), unix.Stat(c.Dir, &dir)); err != nil {
		return fmt.Errorf("update: %w", err)
	}
	if app.Dev != dir.Dev {
		return fmt.Errorf("%w: it is on another disk than its data", ErrPlace)
	}
	return nil
}

// stagedDir holds the one version that waits. During a swap it holds the
// version that was replaced.
func (c Config) stagedDir() string { return filepath.Join(c.Dir, "staged") }

func (c Config) stagedApp(version string) string {
	return filepath.Join(c.stagedDir(), version, filepath.Base(c.App))
}

// check makes sure that the bundle candidate is what m announces and may
// replace the installed app.
func (c Config) check(ctx context.Context, candidate string, m Manifest) error {
	now, err := readBundle(ctx, c.App)
	if err != nil {
		return err
	}
	// The signature first: nothing else in an unsigned bundle means anything.
	if err := c.SameSigner(ctx, c.App, candidate); err != nil {
		return err
	}
	next, err := readBundle(ctx, candidate)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrArchive, err)
	}
	if next.ID != now.ID || next.ID != m.App {
		return fmt.Errorf("%w: it holds the app %s", ErrArchive, next.ID)
	}
	if next.Version != m.Version {
		return fmt.Errorf("%w: it holds version %s, announced was %s", ErrArchive, next.Version, m.Version)
	}
	if newer, err := Newer(next.Version, now.Version); err != nil || !newer {
		return fmt.Errorf("%w: version %s is not newer than the installed %s", ErrArchive, next.Version, now.Version)
	}
	return nil
}

const helperFlag = "--mywhale-update-helper"

// startHelper starts the helper and returns once it holds the helper lock.
// It goes to work when this process has ended: the pipe to its standard input
// closes then, however the process ends.
func (c Config) startHelper() (*exec.Cmd, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("update: %w", err)
	}
	log, err := os.OpenFile(filepath.Join(c.Dir, "helper.log"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("update: %w", err)
	}
	defer log.Close()
	cmd := exec.Command(exe, helperFlag)
	cmd.Dir = "/"
	cmd.Stderr = log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // it outlives the app
	if _, err := cmd.StdinPipe(); err != nil {
		return nil, fmt.Errorf("update: %w", err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("update: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("update: start the helper: %w", err)
	}
	ready := make(chan error, 1)
	go func() {
		line, err := bufio.NewReader(out).ReadString('\n')
		if line != helperReady {
			err = fmt.Errorf("update: the helper did not start, see %s: %w", log.Name(), errors.Join(err, errors.New("no answer")))
		} else {
			err = nil
		}
		ready <- err
	}()
	select {
	case err = <-ready:
	case <-time.After(20 * time.Second):
		err = errors.New("update: the helper did not start in time")
	}
	if err != nil {
		cmd.Process.Kill()
		cmd.Wait()
		return nil, err
	}
	return cmd, nil
}

const helperReady = "ready\n"

// lockHelper makes this process the helper. ok is false while another is.
func (c Config) lockHelper() (lock *os.File, ok bool, err error) {
	if err := os.MkdirAll(c.Dir, 0o700); err != nil {
		return nil, false, fmt.Errorf("update: %w", err)
	}
	f, err := os.OpenFile(filepath.Join(c.Dir, "helper.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, false, fmt.Errorf("update: %w", err)
	}
	if err := flock(f, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("update: %w", err)
	}
	return f, true, nil
}

func (c Config) helperRuns() (bool, error) {
	lock, ok, err := c.lockHelper()
	if ok {
		lock.Close()
	}
	return !ok, err
}

// waitEnd returns nil once r ends.
func waitEnd(r io.Reader, timeout time.Duration) error {
	end := make(chan struct{})
	go func() {
		io.Copy(io.Discard, r)
		close(end)
	}()
	select {
	case <-end:
		return nil
	case <-time.After(timeout):
		return ErrDidNotQuit
	}
}

func running(pid int) bool { return pid > 1 && !errors.Is(unix.Kill(pid, 0), unix.ESRCH) }
