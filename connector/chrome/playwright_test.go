package chrome

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// inside gives the files of a package.
func inside(t *testing.T, p parcel) map[string][]byte {
	t.Helper()
	raw, err := lib.ReadFile(p.file)
	if err != nil {
		t.Fatal(err)
	}
	zip, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]byte{}
	for files := tar.NewReader(zip); ; {
		h, err := files.Next()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		if out[h.Name], err = io.ReadAll(files); err != nil {
			t.Fatal(err)
		}
	}
}

// What the app brings along is what npm has under that name, and the two belong
// together.
func TestThePackagesAreTheOnesPublished(t *testing.T) {
	versions := map[string]string{}
	var needs map[string]string
	for _, p := range parcels {
		raw, err := lib.ReadFile(p.file)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha512.Sum512(raw)
		if got := "sha512-" + base64.StdEncoding.EncodeToString(sum[:]); got != p.integrity {
			t.Errorf("%s is %s", p.file, got)
		}
		var about struct {
			Name, Version string
			Dependencies  map[string]string
		}
		if err := json.Unmarshal(inside(t, p)["package/package.json"], &about); err != nil {
			t.Fatal(err)
		}
		if about.Name != p.at {
			t.Errorf("%s holds %s", p.file, about.Name)
		}
		versions[about.Name] = about.Version
		if about.Name == "@playwright/mcp" {
			needs = about.Dependencies
		}
	}
	if len(needs) == 0 {
		t.Fatal("nothing is known of what it needs")
	}
	for name, version := range needs {
		if name != "playwright" && versions[name] != version { // playwright is for its types only
			t.Errorf("it needs %s %s, the app has %q", name, version, versions[name])
		}
	}
}

// The licenses lie beside the packages, where the release looks for them.
func TestTheLicensesAreThoseOfThePackages(t *testing.T) {
	for beside, in := range map[string]string{
		"lib/playwright-mcp/LICENSE": "package/LICENSE", "lib/playwright-core/LICENSE": "package/LICENSE", "lib/playwright-core/NOTICE": "package/NOTICE",
		"lib/playwright-core/NOTICE-THIRD-PARTY": "package/ThirdPartyNotices.txt", "lib/playwright-core/LICENSE-utilsBundle.js.txt": "package/lib/utilsBundle.js.LICENSE",
		"lib/playwright-core/LICENSE-serverRegistry.js.txt": "package/lib/serverRegistry.js.LICENSE", "lib/playwright-core/LICENSE-webp_codec.txt": "package/lib/webp_codec.LICENSE",
	} {
		p := parcels[0]
		if filepath.Dir(p.file) != filepath.Dir(beside) {
			p = parcels[1]
		}
		have, err := os.ReadFile(beside)
		if err != nil {
			t.Error(err)
		} else if want := inside(t, p)[in]; len(want) == 0 || !bytes.Equal(have, want) {
			t.Errorf("%s is not that of the package", beside)
		}
	}
}

// Whatever an earlier version left there is gone.
func TestUnpacking(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "playwright")
	old := filepath.Join(dir, "node_modules", "playwright-core", "lib", "old.js")
	if err := os.MkdirAll(filepath.Dir(old), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	script, err := unpack(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("unpacked in %v", time.Since(at))
	for _, p := range []string{script, filepath.Join(dir, "node_modules", "playwright-core", "lib", "coreBundle.js")} {
		if is, err := os.Stat(p); err != nil || is.Size() == 0 {
			t.Errorf("%s: %v", p, err)
		}
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("the old one is still there")
	}
}
