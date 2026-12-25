package skill_test

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/liustack/mywhale/skill"
)

func TestCreateKeepsEveryField(t *testing.T) {
	s, _ := openStore(t)
	from := skill.Source{WhaleID: blue, ThreadID: 3, FromID: 10, ToID: 14}
	c := content("weekly-report")
	c.Files = []skill.File{{Path: "references/style.md", Content: []byte("短句")}, {Path: "scripts/sum.py", Content: []byte("print(1)")}}
	k, err := s.Create(ctx, skill.New{Content: c, Everyone: true, Source: from})
	must(t, err)
	got, err := s.Skill(ctx, k.ID)
	must(t, err)
	if !reflect.DeepEqual(got, k) || !reflect.DeepEqual(got.Content, c) || got.Source != from || !got.Everyone || got.CreatedAt.IsZero() {
		t.Fatalf("got %+v\nmade %+v", got, k)
	}
	byName, err := s.ByName(ctx, "weekly-report")
	must(t, err)
	if byName.ID != k.ID {
		t.Fatalf("by name = %d", byName.ID)
	}
}

func TestContentRules(t *testing.T) {
	s, _ := openStore(t)
	file := func(paths ...string) func(*skill.Content) {
		return func(c *skill.Content) {
			for _, p := range paths {
				c.Files = append(c.Files, skill.File{Path: p, Content: []byte("x")})
			}
		}
	}
	for name, change := range map[string]func(*skill.Content){
		"name in capitals":        func(c *skill.Content) { c.Name = "Weekly" },
		"name in Chinese":         func(c *skill.Content) { c.Name = "周报" },
		"name climbs":             func(c *skill.Content) { c.Name = ".." },
		"name with slash":         func(c *skill.Content) { c.Name = "a/b" },
		"name with double hyphen": func(c *skill.Content) { c.Name = "a--b" },
		"name ends with hyphen":   func(c *skill.Content) { c.Name = "a-" },
		"name too long":           func(c *skill.Content) { c.Name = strings.Repeat("a", 65) },
		"name dsh needs":          func(c *skill.Content) { c.Name = "computer-use" },
		"no title":                func(c *skill.Content) { c.Title = " \n" },
		"no description":          func(c *skill.Content) { c.Description = "" },
		"long description":        func(c *skill.Content) { c.Description = strings.Repeat("说", 1025) },
		"control character":       func(c *skill.Content) { c.Description = "a\x00b" },
		"no body":                 func(c *skill.Content) { c.Body = "\n\n" },
		"body dsh would cut":      func(c *skill.Content) { c.Body = strings.Repeat("长", skill.MaxBody/3+1) },
		"body not text":           func(c *skill.Content) { c.Body = "\xff\xfe" },
		"file climbs":             file("../evil.md"),
		"file climbs inside":      file("references/../../evil.md"),
		"file absolute":           file("/etc/passwd"),
		"file not clean":          file("a//b"),
		"file with backslash":     file(`..\evil`),
		"file empty path":         file(""),
		"file is the folder":      file("."),
		"file hidden":             file("scripts/.env"),
		"file over the skill":     file("skill.md"),
		"files differ by case":    file("a.md", "A.md"),
		"file under a file":       file("a", "a/b"),
		"file under a file later": file("a", "a.md", "a/b"),
		"file too large":          func(c *skill.Content) { c.Files = []skill.File{{Path: "a", Content: make([]byte, skill.MaxFile+1)}} },
	} {
		c := content("ok")
		change(&c)
		if _, err := s.Create(ctx, skill.New{Content: c}); err == nil {
			t.Errorf("%s: accepted", name)
		} else {
			wantErr(t, err, skill.ErrContent)
		}
	}
	items, err := s.List(ctx)
	must(t, err)
	if len(items) != 0 {
		t.Fatalf("%d skills left behind", len(items))
	}
}

// One answer names everything wrong, so that a model can mend it in one go.
func TestCheckNamesEveryProblem(t *testing.T) {
	err := skill.Content{Name: "Bad Name", Files: []skill.File{{Path: "../x"}}}.Check()
	wantErr(t, err, skill.ErrContent)
	for _, want := range []string{"name", "title", "description", "body", "../x"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q does not mention %s", err, want)
		}
	}
}

func TestCreateFoldsAndNames(t *testing.T) {
	s, _ := openStore(t)
	c := skill.Content{Title: " 周\n报 ", Description: "one\n two", Body: "a\r\nb\n\n"}
	k := create(t, s, c)
	if k.Name != "skill-1" || k.Title != "周 报" || k.Description != "one two" || k.Body != "a\nb" {
		t.Fatalf("got %+v", k)
	}
	if k = create(t, s, c); k.Name != "skill-2" {
		t.Fatalf("second = %q", k.Name)
	}
	_, err := s.Create(ctx, skill.New{Content: content("skill-2")})
	wantErr(t, err, skill.ErrNameTaken)
}

func TestUpdateAndDelete(t *testing.T) {
	s, _ := openStore(t)
	a, b := create(t, s, content("a")), create(t, s, content("b"))
	c := content("a2")
	c.Files = []skill.File{{Path: "x.md", Content: []byte("x")}}
	got, err := s.Update(ctx, a.ID, c)
	must(t, err)
	if got.Name != "a2" || len(got.Files) != 1 || !got.UpdatedAt.After(got.CreatedAt) || !got.Everyone {
		t.Fatalf("got %+v", got)
	}
	got, err = s.Update(ctx, a.ID, content("a2"))
	must(t, err)
	if len(got.Files) != 0 {
		t.Fatalf("files = %v", got.Files)
	}
	_, err = s.Update(ctx, a.ID, content("b"))
	wantErr(t, err, skill.ErrNameTaken)
	_, err = s.Update(ctx, a.ID, skill.Content{})
	wantErr(t, err, skill.ErrContent)
	_, err = s.Update(ctx, a.ID, content(""))
	wantErr(t, err, skill.ErrContent)
	_, err = s.Update(ctx, 99, content("z"))
	wantErr(t, err, skill.ErrNotFound)

	must(t, s.Delete(ctx, b.ID))
	wantErr(t, s.Delete(ctx, b.ID), skill.ErrNotFound)
	_, err = s.Skill(ctx, b.ID)
	wantErr(t, err, skill.ErrNotFound)
	if n := create(t, s, content("b")); n.ID == b.ID {
		t.Fatal("the number of a deleted skill is used again")
	}
}

func names[T any](ks []T, name func(T) string) []string {
	var out []string
	for _, k := range ks {
		out = append(out, name(k))
	}
	return out
}

func TestListAndSearch(t *testing.T) {
	s, _ := openStore(t)
	a := content("weekly-report")
	a.Files = []skill.File{{Path: "x.md", Content: []byte("x")}}
	create(t, s, a)
	create(t, s, skill.Content{Name: "trip", Title: "订机票", Description: "Book a flight.", Body: "先查护照有效期"})
	name := func(i skill.Item) string { return i.Name }
	items, err := s.List(ctx)
	must(t, err)
	if got := names(items, name); !slices.Equal(got, []string{"trip", "weekly-report"}) || items[1].Files != 1 || items[1].Title != "周报" {
		t.Fatalf("items = %+v", items)
	}
	for query, want := range map[string][]string{
		"护照": {"trip"}, "周报": {"weekly-report"}, "flight": {"trip"}, "机票": {"trip"}, "weekly": {"weekly-report"}, "大象": nil,
	} {
		items, err := s.Search(ctx, query)
		must(t, err)
		if got := names(items, name); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", query, got, want)
		}
	}
	k, err := s.ByName(ctx, "trip")
	must(t, err)
	c := k.Content
	c.Body = "先查签证"
	_, err = s.Update(ctx, k.ID, c)
	must(t, err)
	if items, _ := s.Search(ctx, "护照"); len(items) != 0 {
		t.Fatal("finds text that is gone")
	}
	must(t, s.Delete(ctx, k.ID))
	if items, _ := s.Search(ctx, "签证"); len(items) != 0 {
		t.Fatal("finds a deleted skill")
	}
}

func TestSwitches(t *testing.T) {
	s, d := openStore(t)
	shared, private := create(t, s, content("shared")), create(t, s, content("private"))
	must(t, s.SetEveryone(ctx, private.ID, false))
	must(t, s.SetWhale(ctx, private.ID, blue, false))
	must(t, s.SetWhale(ctx, private.ID, blue, true))
	must(t, s.SetWhale(ctx, shared.ID, orange, false))
	if got, err := s.Switches(ctx, private.ID); err != nil || !maps.Equal(got, map[int64]bool{blue: true}) {
		t.Fatalf("switches = %v, %v", got, err)
	}
	of := func(w int64) []string {
		t.Helper()
		ks, err := s.ForWhale(ctx, w)
		must(t, err)
		return names(ks, func(k skill.Skill) string { return k.Name })
	}
	if got := of(blue); !slices.Equal(got, []string{"private", "shared"}) {
		t.Fatalf("blue has %v", got)
	}
	if got := of(orange); got != nil {
		t.Fatalf("orange has %v", got)
	}
	if got := of(3); !slices.Equal(got, []string{"shared"}) {
		t.Fatalf("a new whale has %v", got)
	}
	// A whale's own switch outlasts that of everyone.
	must(t, s.SetEveryone(ctx, shared.ID, false))
	must(t, s.SetEveryone(ctx, shared.ID, true))
	if got := of(orange); got != nil {
		t.Fatalf("orange has %v", got)
	}
	// Until it is taken away. From then on the whale goes with everyone.
	must(t, s.ClearWhale(ctx, shared.ID, orange))
	must(t, s.ClearWhale(ctx, shared.ID, orange))
	if got := of(orange); !slices.Equal(got, []string{"shared"}) {
		t.Fatalf("back with everyone orange has %v", got)
	}
	must(t, s.SetEveryone(ctx, shared.ID, false))
	if got := of(orange); got != nil {
		t.Fatalf("everyone has it no longer, orange has %v", got)
	}
	must(t, s.SetEveryone(ctx, shared.ID, true))
	if got, err := s.OwnSwitches(ctx, blue); err != nil || !maps.Equal(got, map[int64]bool{private.ID: true}) {
		t.Fatalf("switches of blue = %v, %v", got, err)
	}
	wantErr(t, s.ClearWhale(ctx, 99, orange), skill.ErrNotFound)
	must(t, s.SetWhale(ctx, shared.ID, orange, false))
	wantErr(t, s.SetEveryone(ctx, 99, true), skill.ErrNotFound)
	wantErr(t, s.SetWhale(ctx, 99, blue, true), skill.ErrNotFound)

	tx, err := d.BeginTx(ctx, nil)
	must(t, err)
	must(t, s.DeleteWhale(ctx, tx, orange))
	must(t, tx.Commit())
	if got := of(orange); !slices.Equal(got, []string{"shared"}) {
		t.Fatalf("after the whale is gone: %v", got)
	}
}
