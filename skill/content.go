package skill

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxName        = 64 // of the format
	maxTitle       = 60
	MaxDescription = 1024 // of the format, in characters

	// MaxBody is in bytes. dsh cuts a tool result at about 50000 bytes, and
	// the skill text is one, so a longer body would reach the model in part.
	MaxBody = 40_000

	MaxFile   = 1 << 20 // bytes in one file
	maxFiles  = 64
	maxAll    = 4 << 20 // bytes in all files
	skillFile = "SKILL.md"
)

var namePattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// reserved are the skills dsh brings along. One of ours would hide them.
var reserved = []string{"computer-use", "office"}

// File goes with a skill: a script, a reference, a template.
type File struct {
	Path    string // from the folder of the skill, with slashes
	Content []byte
}

// Content is what a skill says.
type Content struct {
	// Name is what the model calls the skill by, in lower case letters,
	// digits and hyphens.
	Name string
	// Title is what the user sees, in any language.
	Title string
	// Description tells the model what the skill does and when to use it. It
	// is all the model knows before it opens the skill.
	Description string
	Body        string // Markdown
	Files       []File // by path
}

// clean folds what may vary without meaning anything.
func (c Content) clean() Content {
	c.Name = strings.TrimSpace(c.Name)
	c.Title = strings.Join(strings.Fields(c.Title), " ")
	c.Description = strings.Join(strings.Fields(c.Description), " ")
	c.Body = strings.TrimSpace(strings.ReplaceAll(c.Body, "\r\n", "\n"))
	c.Files = slices.Clone(c.Files)
	slices.SortFunc(c.Files, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	return c
}

// Check tells whether this can be a skill. The error is an ErrContent and
// names every problem, so that a model can mend them in one go.
func (c Content) Check() error {
	c = c.clean()
	var bad []string
	say := func(format string, args ...any) { bad = append(bad, fmt.Sprintf(format, args...)) }
	switch {
	case len(c.Name) > maxName || !namePattern.MatchString(c.Name):
		say("name %q must be lower case letters, digits and single hyphens, at most %d", c.Name, maxName)
	case slices.Contains(reserved, c.Name):
		say("name %q belongs to a skill that comes with dsh", c.Name)
	}
	text := func(what, s string, limit int) {
		switch n := utf8.RuneCountInString(s); {
		case n == 0:
			say("%s is empty", what)
		case n > limit:
			say("%s has %d characters, at most %d", what, n, limit)
		case !printable(s):
			say("%s holds characters that are not text", what)
		}
	}
	text("title", c.Title, maxTitle)
	text("description", c.Description, MaxDescription)
	switch {
	case c.Body == "":
		say("body is empty")
	case len(c.Body) > MaxBody:
		say("body has %d bytes, at most %d: move details into files", len(c.Body), MaxBody)
	case !printable(c.Body):
		say("body holds characters that are not text")
	}
	checkFiles(c.Files, say)
	if len(bad) > 0 {
		return fmt.Errorf("%w: %s", ErrContent, strings.Join(bad, ". "))
	}
	return nil
}

func printable(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool {
		return unicode.IsControl(r) && r != '\n' && r != '\t'
	})
}

func checkFiles(files []File, say func(string, ...any)) {
	if len(files) > maxFiles {
		say("%d files, at most %d", len(files), maxFiles)
	}
	// The disk of a Mac does not tell upper from lower case.
	seen := map[string]bool{strings.ToLower(skillFile): true}
	all := 0
	for _, f := range files {
		if err := checkPath(f.Path); err != nil {
			say("file %q %v", f.Path, err)
			continue
		}
		key := strings.ToLower(f.Path)
		if seen[key] {
			say("file %q is there twice", f.Path)
		}
		seen[key] = true
		if len(f.Content) > MaxFile {
			say("file %q has %d bytes, at most %d", f.Path, len(f.Content), MaxFile)
		}
		all += len(f.Content)
	}
	for _, f := range files {
		for dir := path.Dir(strings.ToLower(f.Path)); dir != "." && dir != "/" && dir != ".."; dir = path.Dir(dir) {
			if seen[dir] {
				say("file %q lies under another file", f.Path)
			}
		}
	}
	if all > maxAll {
		say("the files have %d bytes, at most %d", all, maxAll)
	}
}

// checkPath keeps a file inside the folder of its skill.
func checkPath(p string) error {
	switch {
	case p == "" || p == "." || !filepath.IsLocal(p) || path.Clean(p) != p || strings.Contains(p, `\`):
		return errors.New("must be a plain path inside the skill")
	case !printable(p) || strings.ContainsAny(p, "\n\t"):
		return errors.New("holds characters that are not text")
	}
	for part := range strings.SplitSeq(p, "/") {
		if strings.HasPrefix(part, ".") {
			return errors.New("is hidden")
		}
	}
	return nil
}
