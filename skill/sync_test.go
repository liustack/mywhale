package skill_test

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/liustack/mywhale/skill"
)

func kit(names ...string) []skill.Skill {
	var out []skill.Skill
	for _, n := range names {
		out = append(out, skill.Skill{Content: content(n)})
	}
	return out
}

func read(t *testing.T, path ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(path...))
	must(t, err)
	return string(b)
}

func write(t *testing.T, text string, path ...string) {
	t.Helper()
	p := filepath.Join(path...)
	must(t, os.MkdirAll(filepath.Dir(p), 0o755))
	must(t, os.WriteFile(p, []byte(text), 0o644))
}

func sync(t *testing.T, dir string, ks []skill.Skill) skill.Plan {
	t.Helper()
	p, err := skill.Sync(dir, ks)
	must(t, err)
	return p
}

func wantPlan(t *testing.T, dir string, ks []skill.Skill, want skill.Plan) {
	t.Helper()
	got, err := skill.Compare(dir, ks)
	must(t, err)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("plan = %+v, want %+v", got, want)
	}
}

func TestSyncWritesWhatDshReads(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "whale", "skills")
	ks := kit("weekly-report")
	ks[0].Description = `Say "hi": <b> & {{x}} # 周报`
	ks[0].Files = []skill.File{{Path: "scripts/run.sh", Content: []byte("#!/bin/sh\necho")}, {Path: "references/a.md", Content: []byte("a")}}
	wantPlan(t, dir, ks, skill.Plan{Write: []string{"weekly-report"}})
	if p := sync(t, dir, ks); !slices.Equal(p.Write, []string{"weekly-report"}) {
		t.Fatalf("wrote %+v", p)
	}
	want := "---\nname: \"weekly-report\"\ndescription: \"Say \\\"hi\\\": <b> & {{x}} # 周报\"\nmetadata:\n  title: \"周报\"\n---\n\n先看上周的。\n"
	if got := read(t, dir, "weekly-report", "SKILL.md"); got != want {
		t.Fatalf("SKILL.md =\n%s\nwant\n%s", got, want)
	}
	if got := read(t, dir, "weekly-report", "references", "a.md"); got != "a" {
		t.Fatalf("file = %q", got)
	}
	st, err := os.Stat(filepath.Join(dir, "weekly-report", "scripts", "run.sh"))
	must(t, err)
	if st.Mode()&0o100 == 0 {
		t.Fatal("a script cannot be run")
	}
	es, err := os.ReadDir(dir)
	must(t, err)
	if len(es) != 2 || es[0].Name() != ".mywhale.json" {
		t.Fatalf("the folder holds %v", es)
	}
	wantPlan(t, dir, ks, skill.Plan{})
}

func TestCompareSeesEveryChange(t *testing.T) {
	ks := kit("a", "b")
	ks[0].Files = []skill.File{{Path: "run", Content: []byte("#!/bin/sh")}, {Path: "x.md", Content: []byte("x")}}
	for name, change := range map[string]func(dir string, ks []skill.Skill){
		"body":        func(_ string, ks []skill.Skill) { ks[0].Body = "new" },
		"description": func(_ string, ks []skill.Skill) { ks[0].Description = "new" },
		"file": func(_ string, ks []skill.Skill) {
			ks[0].Files = []skill.File{{Path: "run", Content: []byte("#!/bin/zsh")}}
		},
		"no longer runs": func(dir string, _ []skill.Skill) { must(t, os.Chmod(filepath.Join(dir, "a", "run"), 0o644)) },
		"file gone":      func(_ string, ks []skill.Skill) { ks[0].Files = nil },
		"edited on disk": func(dir string, _ []skill.Skill) { write(t, "mine now", dir, "a", "SKILL.md") },
		"added on disk":  func(dir string, _ []skill.Skill) { write(t, "more", dir, "a", "deep", "er", "z.md") },
		"gone from disk": func(dir string, _ []skill.Skill) { must(t, os.RemoveAll(filepath.Join(dir, "a"))) },
		"turned into a link": func(dir string, _ []skill.Skill) {
			must(t, os.Rename(filepath.Join(dir, "a"), filepath.Join(dir, "..", "moved")))
			must(t, os.Symlink("../moved", filepath.Join(dir, "a")))
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "skills")
			sync(t, dir, ks)
			now := slices.Clone(ks)
			change(dir, now)
			wantPlan(t, dir, now, skill.Plan{Write: []string{"a"}})
			sync(t, dir, now)
			wantPlan(t, dir, now, skill.Plan{})
		})
	}
}

func TestSyncRemovesOnlyItsOwn(t *testing.T) {
	dir := t.TempDir()
	sync(t, dir, kit("a", "b"))
	write(t, "not ours", dir, "stray", "SKILL.md")
	write(t, "not ours", dir, ".sly", "SKILL.md")
	write(t, "", dir, ".DS_Store")
	want := skill.Plan{Remove: []string{"b"}, Unknown: []string{".sly", "stray"}}
	wantPlan(t, dir, kit("a"), want)
	if got := sync(t, dir, kit("a")); !reflect.DeepEqual(got, want) {
		t.Fatalf("did %+v", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "b")); !os.IsNotExist(err) {
		t.Fatalf("b is still there: %v", err)
	}
	if got := read(t, dir, "stray", "SKILL.md"); got != "not ours" {
		t.Fatalf("stray = %q", got)
	}
	// A skill of the same name does not write over it.
	_, err := skill.Sync(dir, kit("a", "stray"))
	wantErr(t, err, skill.ErrForeign)
	if got := read(t, dir, "stray", "SKILL.md"); got != "not ours" {
		t.Fatalf("stray = %q", got)
	}
}

func TestSyncTakesBackWhatACrashLeft(t *testing.T) {
	dir := t.TempDir()
	sync(t, dir, kit("a"))
	must(t, os.Remove(filepath.Join(dir, ".mywhale.json")))
	write(t, "half", dir, ".staging", "a", "SKILL.md")
	// The same bytes are ours whoever wrote them.
	wantPlan(t, dir, kit("a"), skill.Plan{})
	sync(t, dir, kit("a"))
	if _, err := os.Stat(filepath.Join(dir, ".staging")); !os.IsNotExist(err) {
		t.Fatalf("staging is still there: %v", err)
	}
	wantPlan(t, dir, nil, skill.Plan{Remove: []string{"a"}})
}

func TestSyncRefusesBadSkills(t *testing.T) {
	dir := t.TempDir()
	bad := kit("ok", "../evil")
	_, err := skill.Sync(dir, bad)
	wantErr(t, err, skill.ErrContent)
	_, err = skill.Sync(dir, kit("a", "a"))
	wantErr(t, err, skill.ErrNameTaken)
	es, err := os.ReadDir(dir)
	must(t, err)
	if len(es) != 0 {
		t.Fatalf("left %v", es)
	}
	write(t, "{", dir, ".mywhale.json")
	if _, err = skill.Sync(dir, kit("a")); err == nil {
		t.Fatal("goes on without knowing what is its own")
	}
}
