// Package updatetest publishes updates for tests, on a server of its own, so
// that nothing goes out to the network.
package updatetest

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
	"sync"
	"testing"
	"time"

	"github.com/liustack/mywhale/update"
)

// AppID is the identifier of the app that Server publishes.
const AppID = "dev.test.mywhale"

// App writes a signed app bundle of a version, with program as its executable.
// The signature is ad hoc, unless sign has other arguments for codesign.
func App(t testing.TB, path, id, version, program string, sign ...string) string {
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
	if len(sign) == 0 {
		sign = []string{"--sign", "-"}
	}
	if out, err := exec.Command("/usr/bin/codesign", append(append([]string{"--force"}, sign...), path)...).CombinedOutput(); err != nil {
		t.Fatalf("codesign: %s", out)
	}
	return path
}

// Zip packs an app the way a release does.
func Zip(t testing.TB, app string) []byte {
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

// Untouched accepts any signer, but still refuses a bundle changed after it
// was signed.
func Untouched(ctx context.Context, current, candidate string) error {
	if out, err := exec.CommandContext(ctx, "/usr/bin/codesign", "--verify", "--deep", "--strict", candidate).CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %s", update.ErrSigner, out)
	}
	return nil
}

// Server is the place updates are published at.
type Server struct {
	*httptest.Server
	Key ed25519.PrivateKey

	mu       sync.Mutex
	feed     []byte
	Archive  []byte
	status   int
	requests map[string]int
	Agents   []string // of every request
}

// NewServer has nothing published yet and knows no updates.
func NewServer(t testing.TB) *Server {
	t.Helper()
	_, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Key: key, requests: map[string]int{}, status: http.StatusNotFound}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.requests[r.URL.Path]++
		s.Agents = append(s.Agents, r.UserAgent())
		if s.status != http.StatusOK {
			http.Error(w, "no", s.status)
			return
		}
		switch r.URL.Path {
		case "/feed.json":
			w.Write(s.feed)
		case "/app.zip":
			w.Write(s.Archive)
		case "/elsewhere.zip":
			http.Redirect(w, r, "http://example.invalid/app.zip", http.StatusFound)
		case "/broken.zip":
			w.Header().Set("Content-Length", "1000000")
			w.Write(s.Archive[:10])
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

// Publish offers the archive as version, with changes to what is said of it.
func (s *Server) Publish(t testing.TB, version string, archive []byte, changes ...func(*update.Manifest)) {
	t.Helper()
	sum := sha256.Sum256(archive)
	m := update.Manifest{
		App: AppID, Version: version, Target: update.Target(), MinimumOS: "13.0",
		Published: time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC), Notes: map[string]string{"en": "notes of " + version, "zh-Hans": version + " 的说明"},
		URL: s.URL + "/app.zip", Size: int64(len(archive)), SHA256: hex.EncodeToString(sum[:]),
	}
	for _, c := range changes {
		c(&m)
	}
	feed, err := update.SignManifest(m, s.Key)
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.feed, s.Archive, s.status = feed, archive, http.StatusOK
}

// SetStatus answers every request with this from now on.
func (s *Server) SetStatus(status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status = status
}

// Count is how often a path was asked for.
func (s *Server) Count(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests[path]
}

// Keys are what an app checks this server by.
func (s *Server) Keys() []ed25519.PublicKey {
	return []ed25519.PublicKey{s.Key.Public().(ed25519.PublicKey)}
}
