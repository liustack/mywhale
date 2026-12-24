package update_test

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/liustack/mywhale/update"
)

const appID = "dev.test.mywhale"

// makeApp writes a signed app bundle of a version, with program as its
// executable. The signature is ad hoc, unless the test program itself goes in
// and the environment names a certificate.
func makeApp(t *testing.T, path, id, version, program string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(path, "Contents", "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(program)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "Contents", "MacOS", "mywhale"), b, 0o755); err != nil {
		t.Fatal(err)
	}
	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>%s</string>
<key>CFBundleExecutable</key><string>mywhale</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleShortVersionString</key><string>%s</string>
<key>CFBundleVersion</key><string>%s</string>
<key>LSUIElement</key><true/>
</dict></plist>`, id, version, version)
	if err := os.WriteFile(filepath.Join(path, "Contents", "Info.plist"), []byte(plist), 0o644); err != nil {
		t.Fatal(err)
	}
	args := []string{"--force", "--sign", "-", path}
	if s := os.Getenv(signIdentity); s != "" && program == executable(t) {
		args = []string{"--force", "--options", "runtime", "--timestamp=none", "--sign", s, path}
	}
	if out, err := exec.Command("/usr/bin/codesign", args...).CombinedOutput(); err != nil {
		t.Fatalf("codesign: %s", out)
	}
	return path
}

func executable(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return exe
}

func zipApp(t *testing.T, app string) []byte {
	t.Helper()
	out := filepath.Join(t.TempDir(), "app.zip")
	if b, err := exec.Command("/usr/bin/ditto", "-c", "-k", "--keepParent", app, out).CombinedOutput(); err != nil {
		t.Fatalf("ditto: %s", b)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// untouched accepts any signer, but still refuses a bundle changed after it
// was signed.
func untouched(ctx context.Context, current, candidate string) error {
	if out, err := exec.CommandContext(ctx, "/usr/bin/codesign", "--verify", "--deep", "--strict", candidate).CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %s", update.ErrSigner, out)
	}
	return nil
}

// server is the place updates are published at.
type server struct {
	*httptest.Server
	key ed25519.PrivateKey

	mu       sync.Mutex
	feed     []byte
	archive  []byte
	status   int
	requests map[string]int
	agents   []string
}

func newServer(t *testing.T) *server {
	t.Helper()
	_, key := newKey(t)
	s := &server{key: key, requests: map[string]int{}, status: http.StatusNotFound}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.requests[r.URL.Path]++
		s.agents = append(s.agents, r.UserAgent())
		if s.status != http.StatusOK {
			http.Error(w, "no", s.status)
			return
		}
		switch r.URL.Path {
		case "/feed.json":
			w.Write(s.feed)
		case "/app.zip":
			w.Write(s.archive)
		case "/elsewhere.zip":
			http.Redirect(w, r, "http://example.invalid/app.zip", http.StatusFound)
		case "/broken.zip":
			w.Header().Set("Content-Length", "1000000")
			w.Write(s.archive[:10])
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

// publish offers the archive as version, with changes to what is said of it.
func (s *server) publish(t *testing.T, version string, archive []byte, changes ...func(*update.Manifest)) {
	t.Helper()
	sum := sha256.Sum256(archive)
	m := update.Manifest{
		App: appID, Version: version, Target: update.Target(), MinimumOS: "13.0",
		Published: time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC), Notes: "notes of " + version,
		URL: s.URL + "/app.zip", Size: int64(len(archive)), SHA256: hex.EncodeToString(sum[:]),
	}
	for _, c := range changes {
		c(&m)
	}
	feed, err := update.SignManifest(m, s.key)
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.feed, s.archive, s.status = feed, archive, http.StatusOK
}

func (s *server) set(status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status = status
}

func (s *server) count(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests[path]
}

func (s *server) keys() []ed25519.PublicKey {
	return []ed25519.PublicKey{s.key.Public().(ed25519.PublicKey)}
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
	*server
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
	f := &fixture{server: newServer(t), clock: &clock{t: time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)}}
	f.opts = update.Options{
		Config: update.Config{
			Dir:        filepath.Join(t.TempDir(), "updates"),
			App:        small(t, "1.0.0"),
			Build:      update.Build{Version: "1.0.0", Feed: f.URL + "/feed.json", Keys: f.keys()},
			SameSigner: untouched,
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
