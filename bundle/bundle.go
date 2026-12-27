// Package bundle keeps the small programs that macOS gives a permission to where
// they stay.
//
// Such a program has to stay in one place outside any application: macOS counts the
// permissions of a program inside MyWhale.app for MyWhale.app, and an update puts
// that one somewhere else while the program runs.
package bundle

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// checkLimit is how long looking at a signature may take.
const checkLimit = 30 * time.Second

// Install sees to it that dir has the very application that is at from, under the
// name it has there, and gives where it is now. One whose signature does not hold is
// not taken, and leaves the one that was there.
func Install(ctx context.Context, from, dir string) (app string, err error) {
	name := filepath.Base(from)
	want, err := digest(from)
	if err != nil {
		return "", err
	}
	to := filepath.Join(dir, name)
	have, err := digest(to)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if have == want {
		return to, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	fresh, err := os.MkdirTemp(dir, ".new-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(fresh)
	app = filepath.Join(fresh, name)
	if err := os.CopyFS(app, os.DirFS(from)); err != nil {
		return "", err
	}
	if err := verify(ctx, app); err != nil {
		return "", err
	}
	if have != "" {
		if err := os.Rename(to, filepath.Join(fresh, "old")); err != nil {
			return "", err
		}
	}
	if err := os.Rename(app, to); err != nil {
		return "", err
	}
	return to, nil
}

func verify(ctx context.Context, app string) error {
	ctx, cancel := context.WithTimeout(ctx, checkLimit)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "/usr/bin/codesign", "--verify", "--strict", "--deep", app).CombinedOutput(); err != nil {
		return fmt.Errorf("bundle: the signature of %s is broken: %w: %s", filepath.Base(app), err, bytes.TrimSpace(out))
	}
	return nil
}

// digest is one for everything in a folder.
func digest(dir string) (string, error) {
	sum := sha256.New()
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			return err
		}
		fmt.Fprintf(sum, "%s\x00%o\x00%d\x00", rel, info.Mode().Perm(), info.Size())
		_, err = io.Copy(sum, f)
		return err
	})
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}
