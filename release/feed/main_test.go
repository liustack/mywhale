package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSignedInformationIsVerifiedAgainstTheArchive(t *testing.T) {
	dir := t.TempDir()
	pub, secret, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	file := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	seed := base64.StdEncoding.EncodeToString(secret.Seed())
	keys := file("keys.pub", base64.StdEncoding.EncodeToString(pub)+"\n")
	archive := file("app.zip", "the app")
	feed := filepath.Join(dir, "feed.json")
	about := []string{"-feed", feed, "-archive", archive, "-version", "1.2.3", "-app", "a.b", "-target", "darwin-arm64", "-url", "https://example.com/app.zip"}
	sign := append([]string{"sign", "-minimum-os", "13.0", "-notes", file("notes.md", "- better\n")}, about...)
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
	if err := run(append(sign, "-notes", file("empty.md", " \n")), strings.NewReader(seed), &out); err == nil {
		t.Error("signed a release that says nothing about itself")
	}
	if err := run(sign, strings.NewReader("not a key"), &out); err == nil {
		t.Error("signed without a key")
	}
}
