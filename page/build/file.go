package build

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/liustack/mywhale/whale/workdir"
)

// maxTold is how many problems are told at a time. Most of what follows comes
// from the first ones.
const maxTold = 20

// File builds the page at source into the file product, which has to be in the
// working folder, and gives what to say of it. Nothing is written unless all of
// the page is in it.
func File(source, product string, own workdir.Dir) (said string, ok bool) {
	not := func(text string, args ...any) (string, bool) {
		return "Not built, nothing was written. " + fmt.Sprintf(text, args...) + "\n", false
	}
	for _, path := range []string{source, product} {
		if e := ext(path); e != ".html" && e != ".htm" {
			return not("%s is no .html file. Give the page you wrote and the file to make of it.", path)
		}
	}
	to, err := own.File(product)
	switch {
	case errors.Is(err, workdir.ErrOutside):
		return not("%s is outside of your working folder, %s. Write it in there, and hand it over with present.", product, own)
	case errors.Is(err, workdir.ErrFolder):
		return not("%s is a folder. Give the file to make.", product)
	case errors.Is(err, os.ErrNotExist):
		return not("The folder for %s is not there. Make it first.", product)
	case err != nil:
		return not("%s %s.", product, why(err))
	}
	path, err := filepath.Abs(source)
	if err != nil {
		return not("%s %s.", source, why(err))
	}
	was, err := os.Stat(path)
	if err != nil {
		return not("%s %s.", source, why(err))
	}
	if now, err := os.Stat(to); err == nil && os.SameFile(was, now) {
		return not("%s is the page itself, and you will need that to change it later. Give the finished file another name.", product)
	}
	r := Page(path)
	if len(r.Problems) > 0 {
		slices.SortStableFunc(r.Problems, func(a, b Problem) int {
			return cmp.Or(cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line))
		})
		var b strings.Builder
		b.WriteString("Not built, nothing was written. Mend this and build again:\n")
		for i, p := range r.Problems {
			if i == maxTold {
				fmt.Fprintf(&b, "- and %d more\n", len(r.Problems)-i)
				break
			}
			fmt.Fprintf(&b, "- %s\n", p)
		}
		return b.String(), false
	}
	if err := replace(to, r.Page); err != nil {
		return not("%s %s.", product, why(err))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Built %s, %s, with everything in it.\n", to, size(len(r.Page)))
	if len(r.Libraries) > 0 {
		fmt.Fprintf(&b, "Libraries: %s.\n", strings.Join(r.Libraries, ", "))
	}
	for i, p := range r.Notes {
		if i == maxTold {
			break
		}
		fmt.Fprintf(&b, "Note: %s\n", p)
	}
	b.WriteString("The user has not got it yet. Look at it with page_check, then hand it over with present.\n")
	return b.String(), true
}

// replace puts a file there whole or not at all.
func replace(path string, content []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".mywhale-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(content)
	if err := errors.Join(err, f.Chmod(0o644), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func size(n int) string {
	if n < 1_000_000 {
		return fmt.Sprintf("%d KB", (n+999)/1000)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/1_000_000)
}
