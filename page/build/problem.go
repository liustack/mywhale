package build

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"syscall"
)

// Problem is one thing that keeps a page from being whole, with what to do.
type Problem struct {
	File string // relative to the folder of the page
	Line int    // 0 when it is of no line
	Text string
}

func (p Problem) String() string {
	if p.Line > 0 {
		return fmt.Sprintf("%s:%d: %s", p.File, p.Line, p.Text)
	}
	return p.File + ": " + p.Text
}

func add(all []Problem, p Problem) []Problem {
	if slices.Contains(all, p) {
		return all
	}
	return append(all, p)
}

// why says in our own words what kept a file from being read or written. dsh
// takes the words of the system for a sign that its sandbox was in the way, and
// asks the user to let the whale out of it.
func why(err error) string {
	var plain syscall.Errno
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "is not there"
	case errors.Is(err, fs.ErrPermission), errors.Is(err, syscall.EROFS):
		return "is in a place you may not use"
	case errors.Is(err, syscall.ENOTDIR):
		return "is not there, a part of its path is no folder"
	case errors.Is(err, syscall.EISDIR):
		return "is a folder"
	case errors.Is(err, syscall.ENOSPC):
		return "does not fit, the disk is full"
	case errors.As(err, &plain):
		return "cannot be used: " + plain.Error()
	}
	return "cannot be used: " + err.Error()
}
