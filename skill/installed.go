package skill

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

// The skills installed on this computer lie in one folder that all agents share,
// ~/.agents/skills. Nothing in this package ever writes there. The whales read a
// copy, as dsh tells the model where a skill lies, and the way there holds the name
// of the user.

const (
	MaxDescription = 1024 // of the format, in characters
	skillFile      = "SKILL.md"

	// MaxInstalledFiles and MaxInstalledBytes bound one installed skill.
	MaxInstalledFiles = 2000
	MaxInstalledBytes = 32 << 20

	// CatalogBytes is how much the names and descriptions of all installed skills may
	// take, about 8000 tokens: a model sees them in every session, whatever it does.
	CatalogBytes = 32_000

	// placed says what each folder of the copy was made from.
	placed = ".mywhale-from.json"
)

var namePattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// reserved are the skills dsh brings along. One installed would hide them.
var reserved = []string{"computer-use", "office"}

// shorter are the lengths, in characters, descriptions are cut to until all fit.
var shorter = []int{MaxDescription, 500, 200}

// Problem is why no whale has an installed skill.
type Problem string

const (
	NoText     Problem = "no_text"    // there is no SKILL.md in the folder
	LostLink   Problem = "lost_link"  // the folder is a link that leads nowhere
	BadHead    Problem = "bad_head"   // of SKILL.md, Detail says what is wrong
	SameName   Problem = "same_name"  // another skill has the name, and that one counts
	TooBig     Problem = "too_big"    // for a copy
	Unreadable Problem = "unreadable" // Detail is the error
	NoRoom     Problem = "no_room"    // there are too many of them
)

// Installed is one skill in the folder of this computer.
type Installed struct {
	Folder      string // what it lies in there
	Name        string // what a model calls it by. That of the folder when it says none.
	Description string
	Body        string // Markdown
	// ByName: a model is not offered it. It comes when the user writes /name.
	ByName  bool
	Files   []Attached // but for SKILL.md, by path
	Left    []string   // links that lead out of the skill or nowhere, not in the copy
	Changed time.Time
	Problem Problem // empty for one that can be used
	Detail  string

	tree map[string]node
}

// Attached is a file that goes with an installed skill.
type Attached struct {
	Path   string // from the folder of the skill
	Size   int64
	Script bool
}

// ReadInstalled reads the folder of installed skills, by name of folder. One that
// is not there holds none. Of a skill that cannot be used it says why.
func ReadInstalled(dir string) ([]Installed, error) {
	es, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Installed
	for _, e := range es {
		if k, ok := readInstalled(dir, e); ok {
			out = append(out, k)
		}
	}
	nameClashes(out)
	fit(out)
	return out, nil
}

// folderOf follows an entry of a folder of skills to where it leads. ok is false
// for what is not meant to be a skill.
func folderOf(dir string, e fs.DirEntry) (root string, ok bool, err error) {
	if strings.HasPrefix(e.Name(), ".") || !e.IsDir() && e.Type() != fs.ModeSymlink {
		return "", false, nil
	}
	if root, err = filepath.EvalSymlinks(filepath.Join(dir, e.Name())); err != nil {
		return "", true, err
	}
	info, err := os.Stat(root)
	return root, err != nil || info.IsDir(), err
}

func readInstalled(dir string, e fs.DirEntry) (k Installed, ok bool) {
	k = Installed{Folder: e.Name(), Name: e.Name()}
	root, ok, err := folderOf(dir, e)
	switch {
	case !ok:
		return k, false
	case errors.Is(err, fs.ErrNotExist):
		k.Problem = LostLink
	case err != nil:
		k.fail(err)
	default:
		if err := k.gather(root); err != nil {
			k.fail(err)
		}
	}
	return k, true
}

func (k *Installed) fail(err error) {
	k.tree = nil
	if k.Problem = Unreadable; errors.Is(err, errTooBig) {
		k.Problem = TooBig
		return
	}
	k.Detail = err.Error()
}

var errTooBig = errors.New("skill: too much for a copy")

// gather reads a skill and all that goes with it from its folder, given without
// links.
func (k *Installed) gather(root string) error {
	if info, err := os.Stat(root); err == nil {
		k.Changed = info.ModTime() // when a file came or went, as at installing it
	}
	k.tree = map[string]node{}
	var text []byte
	size := int64(0)
	err := walk(root, func(p, full string, info fs.FileInfo) error {
		if len(k.tree) >= MaxInstalledFiles {
			return errTooBig
		}
		main := strings.EqualFold(p, skillFile)
		if info.Mode().Type() == fs.ModeSymlink {
			to, ok := inside(root, full)
			switch {
			case !ok:
				k.Left = append(k.Left, p)
				return nil
			case !main:
				k.tree[p] = node{mode: fs.ModeSymlink, data: []byte(to)}
				return nil
			}
		} else if !info.Mode().IsRegular() {
			return nil // a pipe or the like
		}
		if size += info.Size(); size > MaxInstalledBytes {
			return errTooBig
		}
		b, err := os.ReadFile(full)
		if err != nil {
			return err
		}
		if main {
			if info.ModTime().After(k.Changed) {
				k.Changed = info.ModTime()
			}
			text = b
			return nil
		}
		k.tree[p] = node{mode: info.Mode() & 0o100, data: b}
		k.Files = append(k.Files, Attached{Path: p, Size: info.Size(), Script: script(p, info.Mode(), b)})
		return nil
	})
	if err != nil {
		return err
	}
	if text == nil {
		k.Problem = NoText
		return nil
	}
	h, body, err := parseHead(text)
	if h.Name != "" {
		k.Name = h.Name
	}
	k.Description, k.Body, k.ByName = h.Description, body, h.byName
	if err != nil {
		k.Problem, k.Detail = BadHead, err.Error()
	}
	return nil
}

// walk goes through the files of a skill, links included and not followed. What
// git and the Finder keep there is not part of it.
func walk(root string, f func(p, full string, info fs.FileInfo) error) error {
	return filepath.WalkDir(root, func(full string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case full != root && d.Name() == ".git":
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		case d.IsDir() || d.Name() == ".DS_Store":
			return nil
		}
		info, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil // gone since
		}
		if err != nil {
			return err
		}
		p, err := filepath.Rel(root, full)
		if err != nil {
			return err
		}
		return f(p, full, info)
	})
}

// inside gives what a link in a skill is to lead to in a copy of it. ok is false
// when it leads out of the skill, or nowhere.
func inside(root, link string) (to string, ok bool) {
	real, err := filepath.EvalSymlinks(link)
	if err != nil || !within(real, root) {
		return "", false
	}
	to, err = filepath.Rel(filepath.Dir(link), real)
	return to, err == nil
}

func within(path, dir string) bool {
	return path == dir || strings.HasPrefix(path, strings.TrimSuffix(dir, "/")+"/")
}

var scripts = []string{".sh", ".bash", ".zsh", ".py", ".js", ".mjs", ".cjs", ".ts", ".rb", ".pl", ".swift", ".applescript"}

func script(p string, mode fs.FileMode, b []byte) bool {
	return mode&0o100 != 0 || bytes.HasPrefix(b, []byte("#!")) || slices.Contains(scripts, strings.ToLower(filepath.Ext(p)))
}

type skillHead struct {
	Name, Description string
	byName            bool
}

// parseHead takes a SKILL.md apart as dsh does. Of the head it keeps what a skill
// is, when to use it, and whether a model may take it by itself. Nothing else in it
// counts, least of all the tools it would like to use without a question.
func parseHead(text []byte) (h skillHead, body string, err error) {
	if !utf8.Valid(text) {
		return h, "", errors.New("SKILL.md is not UTF-8 text")
	}
	lines := strings.SplitAfter(string(text), "\n")
	fence := func(s string) bool { return strings.TrimRight(s, "\r\n") == "---" }
	end := 0
	if fence(lines[0]) {
		end = slices.IndexFunc(lines[1:], fence) + 1
	}
	if end == 0 {
		return h, string(text), errors.New("SKILL.md does not begin with a head between two lines of ---")
	}
	body = strings.TrimLeft(strings.Join(lines[end+1:], ""), "\r\n")
	var all map[string]any
	head := strings.Join(lines[1:end], "")
	if err = yaml.Unmarshal([]byte(head), &all); err != nil {
		all = nil
		if yaml.Unmarshal([]byte(quoteLines(head)), &all) != nil {
			return h, body, err
		}
	}
	h.Name, _ = all["name"].(string)
	h.Description, _ = all["description"].(string)
	h.Description = strings.Join(strings.Fields(h.Description), " ")
	name := h.Name
	if !namePattern.MatchString(name) {
		h.Name = ""
	}
	h.byName, err = on(all["disable-model-invocation"])
	switch {
	case name == "":
		return h, body, errors.New("name is missing")
	case h.Name == "":
		return h, body, fmt.Errorf("name: %q must be lower case letters, digits and single hyphens", name)
	case h.Description == "":
		return h, body, errors.New("description is missing")
	case err != nil:
		return h, body, fmt.Errorf("disable-model-invocation: %w", err)
	}
	return h, body, nil
}

var plainLine = regexp.MustCompile(`(?m)^(name|description):[ \t]+([^\s"'|>].*?)\r?$`)

// quoteLines puts the lines in quotes that many skills write without, though there
// is a colon in them.
func quoteLines(head string) string {
	return plainLine.ReplaceAllStringFunc(head, func(line string) string {
		m := plainLine.FindStringSubmatch(line)
		return m[1] + ": " + quote(m[2])
	})
}

// on reads a switch the way dsh does. A value it does not know is no switch.
func on(v any) (bool, error) {
	switch strings.ToLower(fmt.Sprint(v)) {
	case "true", "yes", "on", "1":
		return true, nil
	case "<nil>", "false", "no", "off", "0":
		return false, nil
	}
	return false, fmt.Errorf("%v is neither true nor false", v)
}

// quote gives a JSON string, which is a YAML string too.
func quote(s string) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b) // ends the line
	e.SetEscapeHTML(false)
	e.Encode(s) // a string in memory: cannot fail
	return strings.TrimSpace(b.String())
}

// nameClashes marks the skills whose name one before them has, or one that comes
// with dsh. The others keep it.
func nameClashes(all []Installed) {
	seen := slices.Clone(reserved)
	for i := range all {
		k := &all[i]
		if k.Problem != "" && k.Problem != NoRoom {
			continue
		}
		if slices.Contains(seen, k.Name) {
			k.Problem = SameName
			continue
		}
		seen = append(seen, k.Name)
	}
}

// fit writes the head each copy gets, and leaves out what there is no room for.
func fit(all []Installed) {
	var use []*Installed
	for i := range all {
		if all[i].Problem == "" {
			use = append(use, &all[i])
		}
	}
	slices.SortStableFunc(use, func(a, b *Installed) int { return b.Changed.Compare(a.Changed) })
	most := shorter[len(shorter)-1]
	for _, n := range shorter {
		all := 0
		for _, k := range use {
			all += k.line(n)
		}
		if all <= CatalogBytes {
			most = n
			break
		}
	}
	room := CatalogBytes
	for _, k := range use {
		if room -= k.line(most); room < 0 {
			k.Problem = NoRoom
			continue
		}
		k.tree[skillFile] = node{data: k.render(cut(k.Description, most))}
	}
}

// line is how many bytes a skill takes in the list a model gets.
func (k *Installed) line(most int) int {
	if k.ByName {
		return 0
	}
	return len(k.Name) + len(cut(k.Description, most)) + len("- ``: \n")
}

func cut(s string, most int) string {
	if utf8.RuneCountInString(s) <= most {
		return s
	}
	return string([]rune(s)[:most-1]) + "…"
}

func (k *Installed) render(description string) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "---\nname: %s\ndescription: %s\n", quote(k.Name), quote(description))
	if k.ByName {
		b.WriteString("disable-model-invocation: true\n")
	}
	b.WriteString("---\n\n" + k.Body)
	return b.Bytes()
}

// PlaceInstalled makes the folder at hold a copy of the skills that can be used, each
// in a folder of the same name, and gives what it did. at belongs to this package. What
// scripts have put next to themselves there stays until their skill changes. It lets
// go of the files read for all, which takes a new ReadInstalled then.
func PlaceInstalled(at string, all []Installed) (Plan, error) {
	var want []bundle
	for i := range all {
		if all[i].Problem == "" {
			want = append(want, bundle{all[i].Folder, all[i].tree})
		}
		all[i].tree = nil
	}
	return place(at, want)
}

// stamp tells one state of the files of a skill from another.
func stamp(tree map[string]node) string {
	h := sha256.New()
	for _, p := range sortedKeys(tree) {
		fmt.Fprintf(h, "%q %o %d\n", p, tree[p].mode, len(tree[p].data))
		h.Write(tree[p].data)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// StampInstalled gives something that is another as soon as anything changed in the
// folder of installed skills. It reads no file.
func StampInstalled(dir string) string {
	h := sha256.New()
	es, err := os.ReadDir(dir)
	fmt.Fprintln(h, err)
	for _, e := range es {
		root, ok, err := folderOf(dir, e)
		if !ok {
			continue
		}
		fmt.Fprintln(h, e.Name(), root, err)
		if err != nil {
			continue
		}
		n := 0
		err = walk(root, func(p, _ string, info fs.FileInfo) error {
			if n++; n > MaxInstalledFiles {
				return errTooBig
			}
			fmt.Fprintf(h, "%q %v %d %d\n", p, info.Mode(), info.Size(), info.ModTime().UnixNano())
			return nil
		})
		fmt.Fprintln(h, err)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Found is a skill that lies in a folder somebody works in.
type Found struct {
	Name, Description string
	Path              string // of its SKILL.md, from that folder
	ByName            bool   // see Installed
}

// folders are where projects keep skills: the place all agents share, then that of
// Claude Code, which is all that many have.
var folders = []string{".agents/skills", ".claude/skills"}

// InFolder finds the skills a folder of the user brings along. Of two with one name
// the first counts. unread are those that cannot be read or lie outside the folder.
func InFolder(dir string) (all []Found, unread []string) {
	top, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, nil
	}
	seen := map[string]bool{}
	for _, sub := range folders {
		at, err := filepath.EvalSymlinks(filepath.Join(dir, sub))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil || !within(at, top) {
			unread = append(unread, sub)
			continue
		}
		es, err := os.ReadDir(at)
		if err != nil {
			unread = append(unread, sub)
			continue
		}
		for _, e := range es {
			root, ok, err := folderOf(at, e)
			if !ok || seen[root] {
				continue
			}
			p := sub + "/" + e.Name()
			if err != nil || !within(root, top) {
				unread = append(unread, p)
				continue
			}
			seen[root] = true
			h, err := headOf(filepath.Join(root, skillFile), top)
			switch {
			case err != nil:
				unread = append(unread, p)
			case !slices.ContainsFunc(all, func(k Found) bool { return k.Name == h.Name }):
				all = append(all, Found{Name: h.Name, Description: h.Description, Path: p + "/" + skillFile, ByName: h.byName})
			}
		}
	}
	slices.SortStableFunc(all, func(a, b Found) int { return cmp.Compare(a.Name, b.Name) })
	return all, unread
}

// headOf reads the head of a SKILL.md that lies in top.
func headOf(path, top string) (skillHead, error) {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return skillHead{}, err
	}
	if !within(real, top) {
		return skillHead{}, errors.New("leads out of the folder")
	}
	b, err := os.ReadFile(real)
	if err != nil {
		return skillHead{}, err
	}
	h, _, err := parseHead(b)
	return h, err
}
