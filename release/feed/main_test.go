package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liustack/mywhale/update"
)

func TestSignedInformationIsVerifiedAgainstTheArchive(t *testing.T) {
	dir := t.TempDir()
	pub, secret, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	file := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	seed := base64.StdEncoding.EncodeToString(secret.Seed())
	keys := file("keys.pub", base64.StdEncoding.EncodeToString(pub)+"\n")
	archive := file("app.zip", "the app")
	feed := filepath.Join(dir, "feed.json")
	notes := func(name, en, zh string) string {
		file(filepath.Join(name, "zh-Hans.md"), zh)
		return filepath.Dir(file(filepath.Join(name, "en.md"), en))
	}
	about := []string{"-feed", feed, "-archive", archive, "-version", "1.2.3", "-app", "a.b", "-target", "darwin-arm64", "-url", "https://example.com/app.zip"}
	sign := append([]string{"sign", "-minimum-os", "13.0", "-notes", notes("notes", "- better\n", "- 更好了\n")}, about...)
	verify := append([]string{"verify", "-keys", keys}, about...)

	var out bytes.Buffer
	if err := run(sign, strings.NewReader(seed), &out); err != nil {
		t.Fatalf("sign: %v", err)
	}
	if out.Len() != 0 {
		t.Fatalf("sign printed %q", out.String())
	}
	if err := run(verify, nil, &out); err != nil {
		t.Fatalf("verify: %v", err)
	}
	signed, err := os.ReadFile(feed)
	if err != nil {
		t.Fatal(err)
	}
	m, err := update.OpenManifest(signed, []ed25519.PublicKey{pub})
	if want := map[string]string{"en": "- better", "zh-Hans": "- 更好了"}; err != nil || !maps.Equal(m.Notes, want) {
		t.Fatalf("the notes are %q, %v, want %q", m.Notes, err, want)
	}

	for name, args := range map[string][]string{
		"another version": append(verify, "-version", "1.2.4"),
		"another address": append(verify, "-url", "https://example.com/other.zip"),
		"another archive": append(verify, "-archive", file("other.zip", "the apq")),
		"another key":     append(verify, "-keys", file("other.pub", base64.StdEncoding.EncodeToString(make([]byte, 32)))),
	} {
		if err := run(args, nil, &out); err == nil {
			t.Errorf("%s: verified", name)
		}
	}
	for missing, folder := range map[string]string{
		"en.md":      notes("no-english", " \n", "- 更好了\n"),
		"zh-Hans.md": filepath.Dir(file("no-chinese/en.md", "- better\n")),
	} {
		if err := run(append(sign, "-notes", folder), strings.NewReader(seed), &out); err == nil || !strings.Contains(err.Error(), filepath.Join(folder, missing)) {
			t.Errorf("signed a release that says nothing in %s: %v", missing, err)
		}
	}
	if err := run(sign, strings.NewReader("not a key"), &out); err == nil {
		t.Error("signed without a key")
	}
}
