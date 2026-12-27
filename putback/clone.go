package putback

import (
	"context"
	"encoding/gob"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// before is what a folder was when a round began.
type before struct {
	Entries map[string]entry
	// Unkept is what is not in the clone.
	Unkept map[string]Why
	// Heads is the log of commits of each repository in it.
	Heads map[string]entry
}

// cloneOne clones a file, or a folder with all that is in it, in one call. It does
// all or nothing.
var cloneOne = func(from, to string) error { return unix.Clonefile(from, to, unix.CLONE_NOFOLLOW) }

// cloneTo clones a folder that was gone through. Where a folder cannot be cloned
// whole, as something in it may not be read, its parts are.
func cloneTo(ctx context.Context, root, to string, in map[string]entry) (unkept map[string]Why, err error) {
	unkept = map[string]Why{}
	apart := map[string]bool{} // folders that hold something not to be cloned
	split := func(path string, why Why) {
		unkept[path] = why
		for path != "." {
			path = filepath.Dir(path)
			apart[path] = true
		}
	}
	top, err := look(root)
	if err != nil {
		return nil, err
	}
	for path, e := range in {
		switch {
		case inCloud(path, e):
			split(path, WhyCloud)
		case e.Dev != top.Dev:
			split(path, WhyOtherDisk)
		}
	}
	var clone func(rel string, e entry) error
	clone = func(rel string, e entry) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if unkept[rel] != "" {
			return nil
		}
		from, dest := filepath.Join(root, rel), filepath.Join(to, rel)
		if !apart[rel] {
			err := cloneOne(from, dest)
			switch {
			case err == nil, errors.Is(err, fs.ErrNotExist): // it went meanwhile
				return nil
			case errors.Is(err, unix.ENOSPC), errors.Is(err, unix.EDQUOT):
				return err
			case rel == "." && (errors.Is(err, unix.EXDEV) || errors.Is(err, unix.ENOTSUP)):
				return err
			case !e.dir():
				unkept[rel] = WhyUnread
				return nil
			}
		}
		all, err := os.ReadDir(from)
		if err != nil {
			if rel == "." {
				return err
			}
			unkept[rel] = WhyUnread
			return nil
		}
		if err := os.Mkdir(dest, 0o700); err != nil {
			return err
		}
		for _, d := range all {
			path := filepath.Join(rel, d.Name())
			x, err := look(filepath.Join(root, path))
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			if err := clone(path, x); err != nil {
				return err
			}
		}
		return os.Chmod(dest, os.FileMode(e.perm()|0o700))
	}
	return unkept, clone(".", top)
}

// heads gives the log of commits of each repository in a folder.
func heads(root string, in map[string]entry) map[string]entry {
	out := map[string]entry{}
	for _, dir := range append(repos(in), gitDir) {
		if e, err := look(filepath.Join(gitHome(filepath.Join(root, dir)), "logs", "HEAD")); err == nil {
			out[dir] = e
		}
	}
	return out
}

// gitHome gives where git keeps its records for a .git, which in a worktree is a
// file that says so.
func gitHome(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return path
	}
	if home, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir: "); ok {
		return home
	}
	return path
}

func repos(in map[string]entry) []string {
	var out []string
	for path := range in {
		if filepath.Base(path) == gitDir && path != gitDir {
			out = append(out, path)
		}
	}
	return out
}

// The names in the folder of a sitting.
const (
	cloneName  = "clone"
	beforeName = "before"
	markName   = "mark"
	keptName   = "kept"
)

func writeBefore(path string, b before) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	return errors.Join(gob.NewEncoder(f).Encode(b), f.Close())
}

func readBefore(path string) (b before, err error) {
	f, err := os.Open(path)
	if err != nil {
		return b, err
	}
	defer f.Close()
	return b, gob.NewDecoder(f).Decode(&b)
}

// notForUs keeps a folder out of Time Machine and Spotlight: while a round runs it
// is a second copy of everything.
func notForUs(dir string) error {
	const name = "com.apple.metadata:com_apple_backup_excludeItem"
	value := "bplist00\x5f\x10\x11com.apple.backupd\x08" + // a list with one text in it
		"\x00\x00\x00\x00\x00\x00\x01\x01\x00\x00\x00\x00\x00\x00\x00\x01\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x1c"
	return unix.Setxattr(dir, name, []byte(value), 0)
}

// removeAll removes what may hold locked files and folders that may not be written.
// It stops in the middle once ctx ends.
func removeAll(ctx context.Context, path string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	e, err := look(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if e.Flags != 0 && e.kind() != unix.S_IFLNK {
		if err := unix.Chflags(path, 0); err != nil {
			return &os.PathError{Op: "unlock", Path: path, Err: err}
		}
	}
	if !e.dir() {
		return os.Remove(path)
	}
	if e.perm()&0o700 != 0o700 {
		if err := os.Chmod(path, 0o700); err != nil {
			return err
		}
	}
	all, err := os.ReadDir(path)
	if err != nil {
		return err
	}
	for _, d := range all {
		if err := removeAll(ctx, filepath.Join(path, d.Name())); err != nil {
			return err
		}
	}
	return os.Remove(path)
}

// unlock lets a file be moved out of a folder in the clone.
func unlock(path string) error {
	e, err := look(path)
	if err != nil {
		return err
	}
	if e.Flags != 0 && e.kind() != unix.S_IFLNK {
		if err := unix.Chflags(path, 0); err != nil {
			return err
		}
	}
	return os.Chmod(filepath.Dir(path), 0o700)
}

// scanTime is how long a folder is gone through before it counts as too much.
const scanTime = 30 * time.Second
