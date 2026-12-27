package chrome

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"embed"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// lib holds the two packages Playwright is made of, as their authors published
// them, so that nobody waits for a download and no other version ever runs. Which
// ones is a decision: a new one can change what whales can do.
//
//go:embed lib/*/*.tgz
var lib embed.FS

// parcel is one of the packages.
type parcel struct {
	file      string // in lib
	at        string // below node_modules
	integrity string // as npm lists it
}

var parcels = []parcel{
	{"lib/playwright-mcp/playwright-mcp-0.0.88.tgz", "@playwright/mcp", "sha512-NvUihuqaANa3zfMz3wS5NmbqfgH+ZPEYOkdydz6fIeQaKXgzIZrxEE9tSjUl3JPeuLVwbo0s5LLPWPEDGjz3qQ=="},
	{"lib/playwright-core/playwright-core-1.67.0-alpha-2026-12-17.tgz", "playwright-core", "sha512-LymChEMSLzy078m76/4pJppfkzZvLmxzh/B0HGxWD/c5sKZgFidW+FWrKTZLhgws1l+83xIWSbbBuKeoZ9bzgA=="},
}

// unpack lays the packages out below a folder of their own in dir, and gives the
// script to run. What an earlier run of the app left there goes first: it may be
// another version, or not all of it.
func unpack(dir string) (script string, err error) {
	if err := os.RemoveAll(dir); err != nil {
		return "", err
	}
	for _, p := range parcels {
		if err := p.unpack(filepath.Join(dir, "node_modules", filepath.FromSlash(p.at))); err != nil {
			return "", fmt.Errorf("chrome: unpacking %s: %w", p.at, err)
		}
	}
	return filepath.Join(dir, "node_modules", "@playwright", "mcp", "cli.js"), nil
}

func (p parcel) unpack(to string) error {
	raw, err := lib.ReadFile(p.file)
	if err != nil {
		return err
	}
	zip, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	for files := tar.NewReader(zip); ; {
		h, err := files.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name, ok := strings.CutPrefix(path.Clean(h.Name), "package/")
		if !ok || h.Typeflag != tar.TypeReg || !filepath.IsLocal(name) {
			return fmt.Errorf("%s is not a file of the package", h.Name)
		}
		if strings.HasPrefix(name, "types/") { // for those who write programs with it
			continue
		}
		at := filepath.Join(to, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
			return err
		}
		b, err := io.ReadAll(files)
		if err != nil {
			return err
		}
		if err := os.WriteFile(at, b, 0o600); err != nil {
			return err
		}
	}
}
