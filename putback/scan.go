package putback

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"golang.org/x/sys/unix"
)

// entry is one thing in a folder, as the disk tells of it. Any change of a file
// moves C on, which no program can set.
type entry struct {
	Mode  uint32
	Size  int64
	M, C  int64 // in nanoseconds
	Ino   uint64
	Dev   int32
	Flags uint32
	// Shut says that a folder could not be looked into.
	Shut bool
}

func (e entry) kind() uint32 { return e.Mode & unix.S_IFMT }
func (e entry) dir() bool    { return e.kind() == unix.S_IFDIR }
func (e entry) perm() uint32 { return e.Mode & 0o7777 }

func look(path string) (entry, error) {
	var st unix.Stat_t
	if err := unix.Lstat(path, &st); err != nil {
		return entry{}, &os.PathError{Op: "lstat", Path: path, Err: err}
	}
	return entry{
		Mode: uint32(st.Mode), Size: st.Size, M: unix.TimespecToNsec(st.Mtim), C: unix.TimespecToNsec(st.Ctim),
		Ino: st.Ino, Dev: st.Dev, Flags: st.Flags,
	}, nil
}

// inCloud says that only the name of a file or folder is on this computer. To read
// it is to download it.
var inCloud = func(_ string, e entry) bool { return e.Flags&unix.SF_DATALESS != 0 }

const (
	// gitDir is looked at as one thing: git writes in it all the time, and what is
	// in it is not for us to turn back.
	gitDir = ".git"
	// finderFile is written by the Finder whenever a folder is opened.
	finderFile = ".DS_Store"
	// maxEntries is the most a folder may hold to be kept.
	maxEntries = 500_000
	// scanners is how many folders are read at once.
	scanners = 4
)

var errTooMuch = errors.New("putback: the folder holds too much")

// scan gives all that is in a folder, by the paths in it. deep looks into .git too.
func scan(ctx context.Context, root string, deep bool) (map[string]entry, error) {
	var (
		mu   sync.Mutex
		out  = map[string]entry{}
		fail error
		wg   sync.WaitGroup
		busy = make(chan struct{}, scanners)
	)
	stop := func(err error) {
		mu.Lock()
		defer mu.Unlock()
		if fail == nil {
			fail = err
		}
	}
	var read func(rel string)
	read = func(rel string) {
		busy <- struct{}{}
		defer func() { <-busy }()
		if err := ctx.Err(); err != nil {
			stop(err)
			return
		}
		names, err := os.ReadDir(filepath.Join(root, rel))
		switch {
		case rel == "" && err != nil:
			stop(err)
			return
		case errors.Is(err, fs.ErrNotExist):
			mu.Lock()
			delete(out, rel) // it went while we were looking
			mu.Unlock()
			return
		case err != nil:
			mu.Lock()
			e := out[rel]
			e.Shut = true
			out[rel] = e
			mu.Unlock()
			return
		}
		got := make(map[string]entry, len(names))
		for _, n := range names {
			if n.Name() == finderFile {
				continue
			}
			path := filepath.Join(rel, n.Name())
			e, err := look(filepath.Join(root, path))
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				stop(err)
				return
			}
			if e.dir() && inCloud(path, e) {
				e.Shut = true
			}
			got[path] = e
		}
		mu.Lock()
		maps.Copy(out, got)
		full := len(out) > maxEntries
		mu.Unlock()
		if full {
			stop(errTooMuch)
			return
		}
		for path, e := range got {
			if e.dir() && !e.Shut && (deep || filepath.Base(path) != gitDir) {
				wg.Go(func() { read(path) })
			}
		}
	}
	wg.Go(func() { read("") })
	wg.Wait()
	return out, fail
}

// stamp tells one version of a file from another. A clone has the stamp of what it
// was cloned from, so it leaves out what a clone does not keep.
func (e entry) stamp() string {
	return fmt.Sprintf("%o %d %d", e.Mode&^uint32(unix.S_ISUID|unix.S_ISGID), e.Size, e.M)
}

// thing is what is at a path: a file, or a folder with all that is in it.
type thing struct {
	entry
	stamp string
	files int
	bytes int64
	last  int64 // when something in it changed
}

// at looks at a path. It goes through a folder.
func at(ctx context.Context, path string) (thing, error) {
	e, err := look(path)
	if err != nil {
		return thing{}, err
	}
	if !e.dir() {
		return thing{entry: e, stamp: e.stamp(), files: 1, bytes: e.Size, last: e.C}, nil
	}
	in, err := scan(ctx, path, true)
	if err != nil {
		return thing{}, err
	}
	out := thing{entry: e, last: e.C}
	h := sha256.New()
	for _, rel := range slices.Sorted(maps.Keys(in)) {
		x := in[rel]
		out.last = max(out.last, x.C)
		if x.dir() {
			fmt.Fprintf(h, "%q folder\n", rel)
			continue
		}
		fmt.Fprintf(h, "%q %s\n", rel, x.stamp())
		out.bytes += x.Size
		if !slices.Contains(strings.Split(rel, "/"), gitDir) && filepath.Base(path) != gitDir {
			out.files++
		}
	}
	out.stamp = "folder " + hex.EncodeToString(h.Sum(nil))
	return out, nil
}

// named says whether there is something at a path under just this name. The disk
// itself takes upper and lower case for the same.
func named(path string) bool {
	if _, err := os.Lstat(path); err != nil {
		return false
	}
	all, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		return true // there is something, that is all we know
	}
	return slices.ContainsFunc(all, func(d fs.DirEntry) bool { return d.Name() == filepath.Base(path) })
}
