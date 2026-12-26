// Package workdir finds the folder of the whale that runs a command, and keeps
// what the command writes in there. The sandbox does not do that: most users
// have none.
package workdir

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Env names the folder that holds the working folders of all whales. All of them
// share one dsh and with it its environment, so it cannot name a single one.
const Env = "MYWHALE_WHALES"

var (
	ErrAway    = errors.New("workdir: not run from the working folder of a whale")
	ErrOutside = errors.New("workdir: outside of the working folder")
	ErrFolder  = errors.New("workdir: this is a folder")
)

// Dir is the working folder of one whale, without links on the way to it.
type Dir string

// Find gives the folder a command may write in, that is the one of the whale
// whose folder it runs in. whales is what Env says. Without it, as in a terminal
// of a developer, it is cwd.
func Find(whales, cwd string) (Dir, error) {
	here, err := filepath.EvalSymlinks(cwd)
	if err != nil || whales == "" {
		return Dir(here), err
	}
	all, err := filepath.EvalSymlinks(whales)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(all, here)
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return "", ErrAway
	}
	own, _, _ := strings.Cut(rel, string(filepath.Separator))
	return Dir(filepath.Join(all, own)), nil
}

// File gives the real place of a file that is to be written, which is in d also
// with all links followed. The folder it goes in has to exist.
func (d Dir) File(path string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	at := filepath.Join(dir, filepath.Base(path))
	info, err := os.Lstat(at)
	if err == nil && info.Mode()&os.ModeSymlink != 0 {
		if at, err = filepath.EvalSymlinks(at); err != nil {
			return "", err
		}
		info, err = os.Lstat(at)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if rel, err := filepath.Rel(string(d), at); err != nil || !filepath.IsLocal(rel) {
		return "", ErrOutside
	}
	if info != nil && info.IsDir() {
		return "", ErrFolder
	}
	return at, nil
}
