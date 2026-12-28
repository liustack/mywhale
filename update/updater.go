package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	// ErrNetwork means the feed or the archive could not be fetched.
	ErrNetwork = errors.New("update: could not reach the update server")
	// ErrArchive means what was downloaded is not what was announced.
	ErrArchive = errors.New("update: the download is not what was announced")
	// ErrNotReady means there is no version waiting to be installed.
	ErrNotReady = errors.New("update: no version is waiting")
	// ErrDidNotQuit means the app was still there when the helper wanted to
	// replace it. Nothing was replaced.
	ErrDidNotQuit = errors.New("update: the app did not quit in time")
)

const (
	checkEvery = 24 * time.Hour
	retryFirst = time.Hour // doubled at each failure in a row, up to checkEvery
	tickEvery  = 30 * time.Second
	stallAfter = time.Minute // a transfer that brings nothing for so long is given up
	maxFeed    = 1 << 20
)

// Phase says what the updater is doing.
type Phase string

const (
	Idle        Phase = "idle" // nothing newer that the user wants to hear of
	Checking    Phase = "checking"
	Downloading Phase = "downloading"
	Ready       Phase = "ready"      // a version waits, the user decides
	Waiting     Phase = "waiting"    // the user said restart, and something still runs
	Restarting  Phase = "restarting" // the app is about to quit
	Off         Phase = "off"        // this app cannot update itself, Err says why
)

// Status is everything an interface shows about updates.
type Status struct {
	Phase             Phase
	Version           string            // the version being downloaded or waiting
	Notes             map[string]string // what is new in it, as in Manifest. Not to be changed
	Downloaded, Total int64
	Postponed         bool      // it waits, but the user does not want to be asked now
	WaitingFor        string    // what still runs, in the words of Options.Hold
	NeedsOS           string    // a newer version exists and needs this macOS
	Automatic         bool      // the user wants updates looked for in the background
	LastCheck         time.Time // last time the server answered
	NextCheck         time.Time
	Err               error // the last check or installation failed
}

// Options are what an Updater needs from its caller.
type Options struct {
	Config
	// Client makes the requests. One that follows the system's proxy settings
	// belongs here. Its CheckRedirect is replaced.
	Client *http.Client
	Now    func() time.Time // by default time.Now
	OS     string           // version of macOS, by default the one running

	// Hold is asked right before the app quits. When something is running
	// that must not be cut off it names it, and is asked again later. When
	// nothing is, it stops anything new from starting and returns a function
	// that allows it again, called if the app does not quit after all.
	Hold func() (release func(), busy string)
	// Quit ends the app in the usual way. It may return before that.
	Quit func()
}

// Updater looks for new versions and installs them.
type Updater struct {
	o   Options
	off error // why this app cannot update itself

	work sync.Mutex // one check, download or installation at a time

	mu     sync.Mutex
	status Status
	wanted bool // the user said restart

	deliver sync.Mutex // subscribers hear of one change at a time, in order
	subs    map[int]func(Status)
	nextSub int
}

// New returns the updater of the running app. A version downloaded earlier
// is there at once.
func New(o Options) (*Updater, error) {
	o.Config = o.Config.withDefaults()
	if o.Client == nil {
		o.Client = http.DefaultClient
	}
	client := *o.Client
	client.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		return checkURL(r.URL.String())
	}
	o.Client = &client
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.OS == "" {
		v, err := systemVersion()
		if err != nil {
			return nil, fmt.Errorf("update: read the version of the system: %w", err)
		}
		o.OS = v
	}
	u := &Updater{o: o, subs: map[int]func(Status){}}
	s, err := o.load()
	if err != nil {
		return nil, err
	}
	u.status = Status{Phase: Idle, Automatic: !s.ManualOnly, LastCheck: s.LastCheck, NextCheck: s.NextCheck}
	if u.off = o.replaceable(); u.off != nil {
		u.status.Phase, u.status.Err = Off, u.off
		return u, nil
	}
	if s.InstallError != "" {
		u.status.Err = errors.New(s.InstallError)
		if _, err := o.change(func(s *state) { s.InstallError = "" }); err != nil {
			return nil, err
		}
	}
	if s.Staged != nil {
		m, err := OpenManifest(s.Staged.Feed, o.Build.Keys)
		newer := false
		if err == nil {
			newer, err = Newer(m.Version, o.Build.Version)
		}
		if err != nil || !newer {
			// The user put this or a later version here by hand.
			if err := u.drop(); err != nil {
				return nil, err
			}
			return u, nil
		}
		u.status.ready(m, s.PostponedUntil.After(o.Now()))
	}
	return u, nil
}

func (s *Status) ready(m Manifest, postponed bool) {
	s.Phase, s.Version, s.Notes, s.Postponed = Ready, m.Version, m.Notes, postponed
}

func (s *Status) idle() {
	s.Phase, s.Version, s.Notes, s.Postponed, s.WaitingFor = Idle, "", nil, false, ""
	s.Downloaded, s.Total = 0, 0
}

// Status returns the current status.
func (u *Updater) Status() Status {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.status
}

// Subscribe calls fn with the status now and after every change, until
// cancel is called. fn must not call the Updater, it hands the status on.
func (u *Updater) Subscribe(fn func(Status)) (cancel func()) {
	u.deliver.Lock()
	defer u.deliver.Unlock()
	id := u.nextSub
	u.nextSub++
	u.subs[id] = fn
	fn(u.Status())
	return func() {
		u.deliver.Lock()
		defer u.deliver.Unlock()
		delete(u.subs, id)
	}
}

func (u *Updater) set(fn func(*Status)) {
	u.mu.Lock()
	fn(&u.status)
	u.mu.Unlock()
	u.deliver.Lock()
	defer u.deliver.Unlock()
	s := u.Status()
	for _, fn := range u.subs {
		fn(s)
	}
}

// Run does what is due every half minute until ctx ends. It goes by the
// clock on the wall, so a computer that slept for a day checks soon after it
// wakes.
func (u *Updater) Run(ctx context.Context) {
	t := time.NewTicker(tickEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			u.Tick(ctx)
		}
	}
}

// Tick does what is due now: it installs when the user said so and nothing
// runs any more, and otherwise looks for a new version when it is time. The
// caller may call it when a piece of work ends, so that a restart that waits
// for it does not wait longer.
func (u *Updater) Tick(ctx context.Context) {
	if u.off != nil {
		return
	}
	now := u.o.Now()
	u.mu.Lock()
	s, wanted := u.status, u.wanted
	u.mu.Unlock()
	if wanted {
		// The error is in the status.
		_ = u.install(ctx)
		return
	}
	if s.Postponed {
		if st, err := u.o.load(); err == nil && !st.PostponedUntil.After(now) {
			u.set(func(s *Status) { s.Postponed = false })
		}
	}
	if s.Automatic && !now.Before(s.NextCheck) {
		_ = u.look(ctx, false)
	}
}

// Check looks for a new version now, because the user asked. A version the
// user skipped, or one that was taken back, is offered again.
func (u *Updater) Check(ctx context.Context) error {
	if u.off != nil {
		return u.off
	}
	return u.look(ctx, true)
}

// look asks the feed and downloads what is new.
func (u *Updater) look(ctx context.Context, asked bool) error {
	if !u.work.TryLock() {
		return nil // under way, the status shows it
	}
	defer u.work.Unlock()
	before := u.Status()
	if before.Phase == Waiting || before.Phase == Restarting {
		return nil
	}
	if before.Phase == Idle {
		u.set(func(s *Status) { s.Phase = Checking })
	}
	feed, m, err := u.fetchFeed(ctx)
	if err == nil {
		err = u.take(ctx, feed, m, asked)
	}

	now := u.o.Now()
	st, stateErr := u.o.change(func(s *state) {
		if ctx.Err() != nil {
			return // the app is quitting, which says nothing about the server
		}
		if err != nil {
			s.Failures++
			wait := checkEvery
			if n := s.Failures - 1; n < 5 {
				wait = retryFirst << n
			}
			s.NextCheck = now.Add(wait)
			return
		}
		s.Failures, s.LastCheck, s.NextCheck = 0, now, now.Add(checkEvery)
	})
	err = errors.Join(err, stateErr)
	next := st.NextCheck
	if stateErr != nil {
		next = now.Add(checkEvery) // a disk that is full must not make it ask twice a minute
	}
	u.set(func(s *Status) {
		if s.Phase == Checking || s.Phase == Downloading {
			s.idle()
			if before.Phase == Ready && st.Staged != nil {
				// What waited before still does.
				s.Phase, s.Version, s.Notes, s.Postponed = Ready, before.Version, before.Notes, before.Postponed
			}
		}
		s.Err, s.NextCheck = err, next
		if stateErr == nil {
			s.LastCheck = st.LastCheck
		}
	})
	return err
}

func (u *Updater) fetchFeed(ctx context.Context) ([]byte, Manifest, error) {
	body, cancel, err := u.get(ctx, u.o.Build.Feed)
	if err != nil {
		return nil, Manifest{}, err
	}
	defer cancel()
	feed, err := io.ReadAll(io.LimitReader(body, maxFeed))
	if err != nil {
		return nil, Manifest{}, fmt.Errorf("%w: %w", ErrNetwork, err)
	}
	m, err := OpenManifest(feed, u.o.Build.Keys)
	if err != nil {
		return nil, Manifest{}, err
	}
	app, err := readBundle(ctx, u.o.App)
	if err != nil {
		return nil, Manifest{}, err
	}
	if m.App != app.ID || m.Target != Target() {
		return nil, Manifest{}, fmt.Errorf("%w: it is about %s for %s", ErrManifest, m.App, m.Target)
	}
	return feed, m, nil
}

// take decides whether m is wanted, and makes it the version that waits.
func (u *Updater) take(ctx context.Context, feed []byte, m Manifest, asked bool) error {
	newer, err := Newer(m.Version, u.o.Build.Version)
	if err != nil {
		return err
	}
	st, err := u.o.load()
	if err != nil {
		return err
	}
	if newer && !asked {
		if m.Version == st.Skipped {
			newer = false
		}
		if st.Undone != nil {
			after, err := Newer(m.Version, st.Undone.Version)
			if err != nil {
				return err
			}
			newer = newer && after
		}
	}
	tooOld := false
	if newer {
		if tooOld, err = olderOS(u.o.OS, m.MinimumOS); err != nil {
			return err
		}
	}
	u.set(func(s *Status) {
		s.NeedsOS = ""
		if tooOld {
			s.NeedsOS = m.MinimumOS
		}
	})
	if !newer || tooOld {
		return nil
	}
	if st.Staged == nil || st.Staged.Version != m.Version {
		u.set(func(s *Status) {
			s.Phase, s.Version, s.Notes, s.Downloaded, s.Total = Downloading, m.Version, m.Notes, 0, m.Size
		})
		if err := u.stage(ctx, feed, m); err != nil {
			return err
		}
	}
	u.set(func(s *Status) { s.ready(m, st.PostponedUntil.After(u.o.Now())) })
	return nil
}

// stage downloads m, checks it and puts it where versions wait.
func (u *Updater) stage(ctx context.Context, feed []byte, m Manifest) error {
	work := filepath.Join(u.o.Dir, "incoming")
	if err := os.RemoveAll(work); err != nil {
		return fmt.Errorf("update: %w", err)
	}
	if err := os.MkdirAll(work, 0o700); err != nil {
		return fmt.Errorf("update: %w", err)
	}
	defer os.RemoveAll(work)
	archive := filepath.Join(work, "app.zip")
	if err := u.download(ctx, m, archive); err != nil {
		return err
	}

	unpacked := filepath.Join(work, "app")
	if out, err := exec.CommandContext(ctx, "/usr/bin/ditto", "-x", "-k", archive, unpacked).CombinedOutput(); err != nil {
		// The archive is the one that was signed, so this is about the disk.
		return fmt.Errorf("update: unpack the download: %s", strings.TrimSpace(string(out)))
	}
	entries, err := os.ReadDir(unpacked)
	if err != nil {
		return fmt.Errorf("update: %w", err)
	}
	if len(entries) != 1 || !entries[0].IsDir() || !strings.HasSuffix(entries[0].Name(), ".app") {
		return fmt.Errorf("%w: it does not hold one app", ErrArchive)
	}
	// The user may have given the app another name. The new one takes it.
	app := filepath.Join(unpacked, filepath.Base(u.o.App))
	if from := filepath.Join(unpacked, entries[0].Name()); from != app {
		if err := os.Rename(from, app); err != nil {
			return fmt.Errorf("update: %w", err)
		}
	}
	if err := u.o.check(ctx, app, m); err != nil {
		return err
	}
	// All of it on the disk before anything says so. A power cut must not
	// leave a bundle with holes.
	if err := syncTree(unpacked); err != nil {
		return fmt.Errorf("update: %w", err)
	}

	if err := u.drop(); err != nil {
		return err
	}
	if err := os.MkdirAll(u.o.stagedDir(), 0o700); err != nil {
		return fmt.Errorf("update: %w", err)
	}
	if err := os.Rename(unpacked, filepath.Join(u.o.stagedDir(), m.Version)); err != nil {
		return fmt.Errorf("update: %w", err)
	}
	_, err = u.o.change(func(s *state) { s.Staged = &staged{Version: m.Version, Feed: feed} })
	return err
}

// drop forgets the version that waits.
func (u *Updater) drop() error {
	if _, err := u.o.change(func(s *state) { s.Staged = nil }); err != nil {
		return err
	}
	if err := os.RemoveAll(u.o.stagedDir()); err != nil {
		return fmt.Errorf("update: %w", err)
	}
	return nil
}

func syncTree(dir string) error {
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.Type()&fs.ModeSymlink != 0 {
			return err
		}
		return syncDir(p)
	})
}

func (u *Updater) download(ctx context.Context, m Manifest, path string) error {
	body, cancel, err := u.get(ctx, m.URL)
	if err != nil {
		return err
	}
	defer cancel()
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("update: %w", err)
	}
	sum := sha256.New()
	progress := &progress{u: u}
	// One byte more than announced is enough to know that it is too long.
	n, err := io.Copy(io.MultiWriter(f, sum, progress), io.LimitReader(body, m.Size+1))
	closeErr := f.Close()
	var pathErr *fs.PathError
	switch {
	case errors.As(err, &pathErr) || err == nil && closeErr != nil:
		return fmt.Errorf("update: write the download: %w", errors.Join(err, closeErr))
	case err != nil:
		return fmt.Errorf("%w: %w", ErrNetwork, err)
	case n != m.Size:
		return fmt.Errorf("%w: it is not %d bytes long", ErrArchive, m.Size)
	case hex.EncodeToString(sum.Sum(nil)) != strings.ToLower(m.SHA256):
		return fmt.Errorf("%w: its SHA-256 differs", ErrArchive)
	}
	u.set(func(s *Status) { s.Downloaded = n })
	return nil
}

// progress reports how far the download is, a few times a second.
type progress struct {
	u    *Updater
	n    int64
	last time.Time
}

func (p *progress) Write(b []byte) (int, error) {
	p.n += int64(len(b))
	if now := time.Now(); now.Sub(p.last) > 200*time.Millisecond {
		p.last = now
		p.u.set(func(s *Status) { s.Downloaded = p.n })
	}
	return len(b), nil
}

// get fetches an address. A transfer that stands still is given up, however
// long the whole of it takes.
func (u *Updater) get(ctx context.Context, address string) (io.Reader, func(), error) {
	if err := checkURL(address); err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	stalled := time.AfterFunc(stallAfter, func() { cancel(errors.New("no answer for a minute")) })
	stop := func() {
		stalled.Stop()
		cancel(nil)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		stop()
		return nil, nil, fmt.Errorf("update: %w", err)
	}
	// Nothing about the user: no version, no system, no identifier.
	req.Header.Set("User-Agent", "mywhale")
	resp, err := u.o.Client.Do(req)
	if err != nil {
		if cause := context.Cause(ctx); cause != nil {
			err = cause
		}
		stop()
		return nil, nil, fmt.Errorf("%w: %w", ErrNetwork, err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		stop()
		return nil, nil, fmt.Errorf("%w: it answered %s", ErrNetwork, resp.Status)
	}
	return &watched{resp.Body, stalled}, func() { resp.Body.Close(); stop() }, nil
}

type watched struct {
	r       io.Reader
	stalled *time.Timer
}

func (w *watched) Read(b []byte) (int, error) {
	n, err := w.r.Read(b)
	if n > 0 {
		w.stalled.Reset(stallAfter)
	}
	return n, err
}

// Restart installs the version that waits and opens it, as soon as nothing
// is running. Until then the status is Waiting and CancelRestart takes it
// back.
func (u *Updater) Restart(ctx context.Context) error {
	u.mu.Lock()
	if u.status.Phase != Ready {
		waiting := u.status.Phase == Waiting || u.status.Phase == Restarting
		u.mu.Unlock()
		if waiting {
			return nil
		}
		return ErrNotReady
	}
	u.wanted = true
	u.mu.Unlock()
	return u.install(ctx)
}

// CancelRestart takes back a Restart that still waits. The version stays
// ready.
func (u *Updater) CancelRestart() {
	u.work.Lock() // an installation that has begun is past this
	defer u.work.Unlock()
	u.set(func(s *Status) {
		if s.Phase == Waiting {
			u.wanted = false
			s.Phase, s.WaitingFor = Ready, ""
		}
	})
}

// InstallAtLaunch installs a version that was waiting when the app was
// opened, unless the user postponed it or turned automatic updates off. It
// is called before the app shows a window. When it returns true the app is
// about to be replaced and Quit has been called.
func (u *Updater) InstallAtLaunch(ctx context.Context) bool {
	s := u.Status()
	if s.Phase != Ready || s.Postponed || !s.Automatic {
		return false
	}
	if err := u.Restart(ctx); err != nil {
		return false
	}
	return u.Status().Phase == Restarting
}

// install replaces the app if nothing runs. It returns as soon as the helper
// has taken over and Quit was called.
func (u *Updater) install(ctx context.Context) error {
	if !u.work.TryLock() {
		return nil // looking for a newer one, the next Tick comes back to this
	}
	defer u.work.Unlock()
	u.mu.Lock()
	wanted, phase := u.wanted, u.status.Phase
	u.mu.Unlock()
	if !wanted || phase != Ready && phase != Waiting {
		return nil
	}

	st, err := u.o.load()
	if err == nil && st.Staged == nil {
		err = ErrNotReady
	}
	var m Manifest
	if err == nil {
		if m, err = OpenManifest(st.Staged.Feed, u.o.Build.Keys); err == nil {
			err = u.o.check(ctx, u.o.stagedApp(m.Version), m)
		}
	}
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// What waits is no good. It is downloaded again at the next Tick.
		now := u.o.Now()
		_, stateErr := u.o.change(func(s *state) { s.NextCheck = now })
		err = errors.Join(err, stateErr, u.drop())
		u.giveUp(err, func(s *Status) { s.idle(); s.NextCheck = now })
		return err
	}

	release, busy := u.o.Hold()
	if busy != "" {
		u.set(func(s *Status) { s.Phase, s.WaitingFor = Waiting, busy })
		return nil
	}
	_, err = u.o.change(func(s *state) {
		s.Swap = &swap{From: u.o.Build.Version, To: m.Version, Step: stepQuitting}
	})
	var helper *exec.Cmd
	if err == nil {
		if helper, err = u.o.startHelper(); err != nil {
			_, stateErr := u.o.change(func(s *state) { s.Swap = nil })
			err = errors.Join(err, stateErr)
		}
	}
	if err != nil {
		release()
		u.giveUp(err, func(s *Status) { s.Phase, s.WaitingFor = Ready, "" })
		return err
	}
	u.set(func(s *Status) { s.Phase, s.WaitingFor, s.Err = Restarting, "", nil })
	go func() {
		// The helper ends before this process only when it gave up waiting.
		helper.Wait()
		release()
		u.giveUp(ErrDidNotQuit, func(s *Status) { s.Phase = Ready })
	}()
	u.o.Quit()
	return nil
}

func (u *Updater) giveUp(err error, fn func(*Status)) {
	u.set(func(s *Status) {
		u.wanted = false
		fn(s)
		s.Err = err
	})
}

// Postpone keeps the version that waits and stops asking about it until the
// given time.
func (u *Updater) Postpone(until time.Time) error {
	if u.Status().Phase != Ready {
		return ErrNotReady
	}
	if _, err := u.o.change(func(s *state) { s.PostponedUntil = until }); err != nil {
		return err
	}
	u.set(func(s *Status) { s.Postponed = until.After(u.o.Now()) })
	return nil
}

// Skip drops the version that waits. The next one is offered again.
func (u *Updater) Skip() error {
	u.work.Lock()
	defer u.work.Unlock()
	s := u.Status()
	if s.Phase != Ready {
		return ErrNotReady
	}
	if _, err := u.o.change(func(st *state) { st.Skipped = s.Version }); err != nil {
		return err
	}
	if err := u.drop(); err != nil {
		return err
	}
	u.set((*Status).idle)
	return nil
}

// SetAutomatic turns looking for new versions in the background on or off.
func (u *Updater) SetAutomatic(on bool) error {
	if _, err := u.o.change(func(s *state) { s.ManualOnly = !on }); err != nil {
		return err
	}
	u.set(func(s *Status) { s.Automatic = on })
	return nil
}
