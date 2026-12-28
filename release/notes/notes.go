// Package notes holds what each version says is new, as the release puts it in
// the update information, so that the app can say it of itself without asking
// anyone.
package notes

import (
	"embed"
	"io/fs"
	"path"
	"strings"
)

//go:embed */*.md
var files embed.FS

// Of returns the notes of a version, Markdown by the tag of the language, or
// nil when it has none, as a development build.
func Of(version string) map[string]string {
	names, err := fs.Glob(files, path.Join(version, "*.md"))
	if err != nil || len(names) == 0 {
		return nil
	}
	all := map[string]string{}
	for _, name := range names {
		text, err := files.ReadFile(name)
		if err != nil {
			panic(err) // it was just listed, and it is inside the program
		}
		all[strings.TrimSuffix(path.Base(name), ".md")] = string(text)
	}
	return all
}
