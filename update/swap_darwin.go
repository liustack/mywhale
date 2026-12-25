package update

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// exchange swaps two bundles in one step of the file system: at any moment,
// also after a power cut, each path holds one of them whole.
func exchange(a, b string) error {
	if err := unix.RenamexNp(a, b, unix.RENAME_SWAP); err != nil {
		return &os.LinkError{Op: "exchange", Old: a, New: b, Err: err}
	}
	// The swap has happened, so this must not look like a failure of it. When
	// it is lost in a power cut, both paths are as they were.
	_ = syncDir(filepath.Dir(a))
	_ = syncDir(filepath.Dir(b))
	return nil
}

func systemVersion() (string, error) { return unix.Sysctl("kern.osproductversion") }
