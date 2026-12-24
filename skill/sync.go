package skill

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
)

const (
	// manifest lists the folders we wrote, so that nothing else is touched.
	manifest = ".mywhale.json"
	// staging is where a skill is put together before it takes its place. dsh
	// looks one level deep and does not see what is in it.
	staging = ".staging"
)

// passed are the names in the folder that are nobody's skill.
var passed = []string{manifest, manifest + ".new", staging, ".DS_Store"}

// Plan says how a folder differs from the skills that should be in it, by the
// names of the skills.
type Plan struct {
	Write  []string // missing or different
	Remove []string // written by us and no longer wanted
	// Unknown is what somebody else put there. It is left alone, but dsh
	// reads it: tell the user.
	Unknown []string
}

type node struct {
	mode fs.FileMode // the type and whether it can be run
	data []byte
}

// tree gives what is to be on disk for a skill, by path in its folder.
func (c Content) tree() map[string]node {
	out := map[string]node{skillFile: {data: c.render()}}
	for _, f := range c.Files {
		var mode fs.FileMode
		if bytes.HasPrefix(f.Content, []byte("#!")) {
			mode = 0o100
		}
		out[f.Path] = node{mode, f.Content}
	}
	return out
}

// render gives SKILL.md. A JSON string is a YAML string too, so whatever the
// user wrote stays a string.
func (c Content) render() []byte {
	var b bytes.Buffer
	field := func(key, value string) {
		b.WriteString(key + ": ")
		e := json.NewEncoder(&b) // ends the line
		e.SetEscapeHTML(false)
		e.Encode(value) // a string in memory: cannot fail
	}
	b.WriteString("---\n")
	field("name", c.Name)
	field("description", c.Description)
	b.WriteString("metadata:\n")
	field("  title", c.Title)
	b.WriteString("---\n\n" + c.Body + "\n")
	return b.Bytes()
}

// folder is the opened folder of a whale's skills. Every path goes through
// os.Root, which refuses to leave it, links included.
type folder struct {
	*os.Root
	ours []string
}

func openFolder(dir string) (*folder, error) {
	r, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	f := &folder{Root: r}
	b, err := r.ReadFile(manifest)
	if err == nil {
		err = json.Unmarshal(b, &f.ours)
	} else if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	if err != nil {
		r.Close()
		return nil, fmt.Errorf("skill: read the list of our folders in %s: %w", dir, err)
	}
	return f, nil
}

func (f *folder) saveOurs(names []string) error {
	slices.Sort(names)
	b, err := json.Marshal(slices.Compact(names))
	if err != nil {
		return err
	}
	if err := f.WriteFile(manifest+".new", b, 0o644); err != nil {
		return err
	}
	return f.Rename(manifest+".new", manifest)
}

// read gives what is on disk under name, or nil when nothing is.
func (f *folder) read(name string) (map[string]node, error) {
	st, err := f.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]node{}
	if !st.IsDir() {
		out["."] = node{mode: st.Mode().Type()}
		return out, nil
	}
	err = fs.WalkDir(f.FS(), name, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		n := node{mode: info.Mode().Type() | info.Mode()&0o100}
		if info.Mode().IsRegular() {
			if n.data, err = f.ReadFile(p); err != nil {
				return err
			}
		}
		out[strings.TrimPrefix(p, name+"/")] = n
		return nil
	})
	return out, err
}

func same(a, b map[string]node) bool {
	if len(a) != len(b) {
		return false
	}
	for p, n := range a {
		m, ok := b[p]
		if !ok || n.mode != m.mode || !bytes.Equal(n.data, m.data) {
			return false
		}
	}
	return true
}

func (f *folder) compare(skills []Skill) (Plan, error) {
	var p Plan
	want := map[string]bool{}
	for _, k := range skills {
		want[k.Name] = true
		have, err := f.read(k.Name)
		if err != nil {
			return Plan{}, err
		}
		if same(have, k.tree()) {
			continue
		}
		if have != nil && !slices.Contains(f.ours, k.Name) {
			return Plan{}, fmt.Errorf("%w: %s", ErrForeign, k.Name)
		}
		p.Write = append(p.Write, k.Name)
	}
	es, err := fs.ReadDir(f.FS(), ".")
	if err != nil {
		return Plan{}, err
	}
	for _, e := range es {
		switch n := e.Name(); {
		case want[n] || slices.Contains(passed, n):
		case slices.Contains(f.ours, n):
			p.Remove = append(p.Remove, n)
		default:
			p.Unknown = append(p.Unknown, n)
		}
	}
	return p, nil
}

// check gives the skills as they are to be written.
func check(skills []Skill) ([]Skill, error) {
	seen := map[string]bool{}
	out := slices.Clone(skills)
	for i := range out {
		k := &out[i]
		k.Content = k.clean()
		if err := k.Check(); err != nil {
			return nil, err
		}
		if seen[k.Name] {
			return nil, fmt.Errorf("%w: %s", ErrNameTaken, k.Name)
		}
		seen[k.Name] = true
	}
	return out, nil
}

// Compare tells what Sync would do to dir, reading what is really there. The
// folder need not exist yet.
func Compare(dir string, skills []Skill) (Plan, error) {
	skills, err := check(skills)
	if err != nil {
		return Plan{}, err
	}
	f, err := openFolder(dir)
	if errors.Is(err, fs.ErrNotExist) {
		var p Plan
		for _, k := range skills {
			p.Write = append(p.Write, k.Name)
		}
		return p, nil
	}
	if err != nil {
		return Plan{}, err
	}
	defer f.Close()
	return f.compare(skills)
}

// Sync makes dir hold exactly these skills, and gives what it did. dir belongs
// to this package and must be out of the whale's reach. A skill takes its place
// in one step, so dsh, which watches the folder, does not see half of one.
// After a crash the next Sync finishes the work.
func Sync(dir string, skills []Skill) (Plan, error) {
	skills, err := check(skills)
	if err != nil {
		return Plan{}, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Plan{}, err
	}
	f, err := openFolder(dir)
	if err != nil {
		return Plan{}, err
	}
	defer f.Close()
	p, err := f.compare(skills)
	if err != nil {
		return Plan{}, err
	}
	if err := f.RemoveAll(staging); err != nil {
		return Plan{}, err
	}
	var names []string
	for _, k := range skills {
		names = append(names, k.Name)
	}
	// Before the first change the list has what is there and what will be.
	if err := f.saveOurs(append(slices.Clone(f.ours), names...)); err != nil {
		return Plan{}, err
	}
	for _, k := range skills {
		if slices.Contains(p.Write, k.Name) {
			if err := f.put(k); err != nil {
				return Plan{}, fmt.Errorf("skill: write %s: %w", k.Name, err)
			}
		}
	}
	for _, n := range p.Remove {
		if err := f.RemoveAll(n); err != nil {
			return Plan{}, fmt.Errorf("skill: remove %s: %w", n, err)
		}
	}
	if err := f.RemoveAll(staging); err != nil {
		return Plan{}, err
	}
	if err := f.saveOurs(names); err != nil {
		return Plan{}, err
	}
	f.ours = names
	left, err := f.compare(skills)
	if err != nil {
		return Plan{}, err
	}
	if len(left.Write)+len(left.Remove) > 0 {
		return Plan{}, fmt.Errorf("skill: %s is not as it should be after writing: %+v", dir, left)
	}
	return p, nil
}

func (f *folder) put(k Skill) error {
	fresh, old := path.Join(staging, "new", k.Name), path.Join(staging, "old", k.Name)
	for p, n := range k.tree() {
		p = path.Join(fresh, p)
		if err := f.MkdirAll(path.Dir(p), 0o755); err != nil {
			return err
		}
		if err := f.WriteFile(p, n.data, 0o644|n.mode); err != nil {
			return err
		}
	}
	if err := f.MkdirAll(path.Dir(old), 0o755); err != nil {
		return err
	}
	if err := f.Rename(k.Name, old); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return f.Rename(fresh, k.Name)
}
