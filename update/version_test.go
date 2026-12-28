package update_test

import (
	"crypto/ed25519"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/update"
)

func newKey(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return pub, priv
}

func manifest() update.Manifest {
	return update.Manifest{
		App:       "dev.test.mywhale",
		Version:   "1.1.0",
		Target:    "darwin-arm64",
		MinimumOS: "13.0",
		Published: time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC),
		Notes:     map[string]string{"en": "- Fixed a thing", "zh-Hans": "- 修好了一件事"},
		URL:       "https://example.com/mywhale-1.1.0-arm64.zip",
		Size:      42,
		SHA256:    strings.Repeat("ab", 32),
	}
}

func TestVersionsCompareByNumber(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"1.10.0", "1.9.9", true},
		{"1.0.1", "1.0.0", true},
		{"2.0.0", "1.99.99", true},
		{"1.0.0", "1.0.0", false},
		{"1.9.9", "1.10.0", false},
	} {
		got, err := update.Newer(c.a, c.b)
		if err != nil || got != c.want {
			t.Errorf("Newer(%s, %s) = %v, %v, want %v", c.a, c.b, got, err, c.want)
		}
	}
	for _, bad := range []string{"", "1.0", "v1.0.0", "1.0.0-beta.1", "1.0.x", "1.-1.0", "01.0.0"} {
		if _, err := update.Newer(bad, "1.0.0"); err == nil {
			t.Errorf("Newer(%q) accepted it, want only MAJOR.MINOR.PATCH", bad)
		}
	}
}

func TestSignedManifestOpensWithItsKey(t *testing.T) {
	pub, priv := newKey(t)
	other, _ := newKey(t)
	feed, err := update.SignManifest(manifest(), priv)
	if err != nil {
		t.Fatal(err)
	}
	// Two keys are trusted while one replaces the other.
	got, err := update.OpenManifest(feed, []ed25519.PublicKey{other, pub})
	if err != nil {
		t.Fatalf("OpenManifest: %v", err)
	}
	if !reflect.DeepEqual(got, manifest()) {
		t.Fatalf("manifest = %+v, want %+v", got, manifest())
	}
}

func TestManifestIsRefused(t *testing.T) {
	pub, priv := newKey(t)
	other, _ := newKey(t)
	feed, err := update.SignManifest(manifest(), priv)
	if err != nil {
		t.Fatal(err)
	}
	forged := manifest()
	forged.Version = "9.0.0"
	_, forger := newKey(t)
	forgedFeed, err := update.SignManifest(forged, forger)
	if err != nil {
		t.Fatal(err)
	}
	flipped := []byte(string(feed))
	i := strings.Index(string(flipped), `"manifest":"`) + len(`"manifest":"`) + 20
	if flipped[i] == 'A' {
		flipped[i] = 'B'
	} else {
		flipped[i] = 'A'
	}
	for name, c := range map[string]struct {
		feed []byte
		keys []ed25519.PublicKey
	}{
		"signed with another key": {forgedFeed, []ed25519.PublicKey{pub}},
		"no trusted key matches":  {feed, []ed25519.PublicKey{other}},
		"no keys at all":          {feed, nil},
		"changed after signing":   {flipped, []ed25519.PublicKey{pub}},
		"not a manifest":          {[]byte("<html>login</html>"), []ed25519.PublicKey{pub}},
	} {
		if _, err := update.OpenManifest(c.feed, c.keys); !errors.Is(err, update.ErrManifest) {
			t.Errorf("%s: err = %v, want ErrManifest", name, err)
		}
	}
}

func TestIncompleteManifestIsNotSigned(t *testing.T) {
	_, priv := newKey(t)
	for name, change := range map[string]func(*update.Manifest){
		"no app":       func(m *update.Manifest) { m.App = "" },
		"bad version":  func(m *update.Manifest) { m.Version = "1.1" },
		"no target":    func(m *update.Manifest) { m.Target = "" },
		"bad os":       func(m *update.Manifest) { m.MinimumOS = "" },
		"plain http":   func(m *update.Manifest) { m.URL = "http://example.com/a.zip" },
		"no size":      func(m *update.Manifest) { m.Size = 0 },
		"short digest": func(m *update.Manifest) { m.SHA256 = "abcd" },
	} {
		m := manifest()
		change(&m)
		if _, err := update.SignManifest(m, priv); err == nil {
			t.Errorf("%s: signed", name)
		}
	}
}

func TestStampCarriesTheRelease(t *testing.T) {
	a, _ := newKey(t)
	b, _ := newKey(t)
	want := update.Build{Version: "1.2.3", Feed: "https://example.com/feed.json", Keys: []ed25519.PublicKey{a, b}}
	stamp, err := want.Stamp()
	if err != nil {
		t.Fatal(err)
	}
	got, err := update.ParseStamp(stamp)
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != want.Version || got.Feed != want.Feed || len(got.Keys) != 2 || !got.Keys[1].Equal(b) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if strings.ContainsAny(stamp, " '\"") {
		t.Fatalf("stamp %q has characters that -ldflags would split at", stamp)
	}
	for _, bad := range []update.Build{
		{Version: "1.2.3", Feed: want.Feed},
		{Version: "1.2", Feed: want.Feed, Keys: want.Keys},
		{Version: "1.2.3", Feed: "http://example.com/feed.json", Keys: want.Keys},
	} {
		if _, err := bad.Stamp(); err == nil {
			t.Errorf("stamped %+v", bad)
		}
	}
	if v := update.Current().Version; v != "dev" {
		t.Errorf("a build without a stamp is version %q, want dev", v)
	}
}
