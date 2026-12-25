package update_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/liustack/mywhale/update"
	"github.com/liustack/mywhale/update/updatetest"
)

const appID = updatetest.AppID

// makeApp is updatetest.App, signed with the certificate that the environment
// names when the test program itself goes in.
func makeApp(t *testing.T, path, id, version, program string) string {
	t.Helper()
	if s := os.Getenv(signIdentity); s != "" && program == executable(t) {
		return updatetest.App(t, path, id, version, program, "--options", "runtime", "--timestamp=none", "--sign", s)
	}
	return updatetest.App(t, path, id, version, program)
}

func executable(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return exe
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// small is an app that does nothing, for tests that never start it.
func small(t *testing.T, version string) string {
	t.Helper()
	return makeApp(t, filepath.Join(t.TempDir(), "mywhale.app"), appID, version, "/usr/bin/true")
}

type fixture struct {
	*updatetest.Server
	*clock
	opts update.Options
	quit int
	busy string
	held int

	hosts []string // every host a request was made to
}

// RoundTrip notes where requests go and lets only those to the test server
// through.
func (f *fixture) RoundTrip(r *http.Request) (*http.Response, error) {
	f.hosts = append(f.hosts, r.URL.Host)
	return f.Client().Transport.RoundTrip(r)
}

// installed is a user with version 1.0.0 on the disk and nothing published.
func installed(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{Server: updatetest.NewServer(t), clock: &clock{t: time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)}}
	f.opts = update.Options{
		Config: update.Config{
			Dir:        filepath.Join(t.TempDir(), "updates"),
			App:        small(t, "1.0.0"),
			Build:      update.Build{Version: "1.0.0", Feed: f.URL + "/feed.json", Keys: f.Keys()},
			SameSigner: updatetest.Untouched,
		},
		Client: &http.Client{Transport: f},
		Now:    f.now,
		OS:     "15.2",
		Hold: func() (func(), string) {
			if f.busy != "" {
				return nil, f.busy
			}
			f.held++
			return func() { f.held-- }, ""
		},
		Quit: func() { f.quit++ },
	}
	return f
}

func (f *fixture) start(t *testing.T) *update.Updater {
	t.Helper()
	u, err := update.New(f.opts)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return u
}

func want(t *testing.T, u *update.Updater, phase update.Phase, version string) update.Status {
	t.Helper()
	s := u.Status()
	if s.Phase != phase || s.Version != version {
		t.Fatalf("status = %s %q (err %v), want %s %q", s.Phase, s.Version, s.Err, phase, version)
	}
	return s
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(40 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func read(path string) string {
	b, _ := os.ReadFile(path)
	return strings.TrimSpace(string(b))
}
