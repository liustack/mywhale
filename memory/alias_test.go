package memory_test

import (
	"testing"

	"github.com/liustack/sqlite/search"

	"github.com/liustack/mywhale/memory"
)

func TestAMemoryIsFoundByItsAliases(t *testing.T) {
	f := newFixture(t)
	m := f.write(memory.Draft{WhaleID: whale, Content: "只喝美式，不加糖也不加奶", Aliases: []string{" 咖啡口味 ", "", "喝咖啡的偏好"}}, f.evidence()).Memory
	if got := f.get(m.ID).Aliases; got != "咖啡口味\n喝咖啡的偏好" {
		t.Errorf("aliases kept as %q", got)
	}
	hits := f.search("咖啡 口味")
	if len(hits) != 1 || !hits[0].ByAlias || hits[0].Match != search.All && hits[0].Match != search.Phrase {
		t.Fatalf("by an alias: %+v", hits)
	}
	if hits := f.search("美式"); len(hits) != 1 || hits[0].ByAlias {
		t.Errorf("by its own words: %+v", hits)
	}
	// Some of the words of an alias is only some.
	if hits := f.search("咖啡 牛奶 糖浆"); len(hits) != 1 || hits[0].ByAlias || hits[0].Match != search.Some {
		t.Errorf("by some words of an alias: %+v", hits)
	}
}

// What has the words itself comes first, however much the one found by an alias
// matters and however new it is.
func TestTheMemoryItselfComesBeforeAnAlias(t *testing.T) {
	f := newFixture(t)
	own := f.write(memory.Draft{WhaleID: whale, Content: "老周那边的咖啡口味要淡一点，他胃不好，每次去之前先问清楚", Importance: 1}, f.evidence()).Memory
	f.clock.t = f.clock.t.AddDate(0, 0, 90)
	alias := f.write(memory.Draft{WhaleID: whale, Content: "只喝美式", Aliases: []string{"咖啡口味"}, Importance: 5}, f.evidence()).Memory
	hits := f.search("咖啡口味")
	if len(hits) != 2 || hits[0].Memory.ID != own.ID || hits[0].ByAlias || hits[1].Memory.ID != alias.ID || !hits[1].ByAlias {
		t.Errorf("got %q, by alias %v", contents(hits), []bool{len(hits) > 0 && hits[0].ByAlias, len(hits) > 1 && hits[1].ByAlias})
	}
	// And before what has only some of the words.
	f.write(memory.Draft{WhaleID: whale, Content: "咖啡机坏了", Importance: 5}, f.evidence())
	if got := contents(f.search("咖啡口味")); len(got) != 3 || got[2] != "咖啡机坏了" {
		t.Errorf("with one that has some of the words: %q", got)
	}
}

// Other ways to say the old text may be wrong for the new one.
func TestANewTextClearsTheAliases(t *testing.T) {
	f := newFixture(t)
	write := func(content string) memory.Memory {
		return f.write(memory.Draft{WhaleID: whale, Content: content, Aliases: []string{"咖啡口味"}}, f.evidence()).Memory
	}
	edited, revised, same := write("只喝美式"), write("只喝手冲"), write("只喝冷萃")
	if err := f.s.Edit(ctx, edited.ID, "只喝拿铁"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Revise(ctx, revised.ID, "只喝茶", f.evidence()); err != nil {
		t.Fatal(err)
	}
	// The same words again change nothing.
	if _, err := f.s.Revise(ctx, same.ID, "只喝冷萃", f.evidence()); err != nil {
		t.Fatal(err)
	}
	for _, m := range []memory.Memory{edited, revised} {
		if got := f.get(m.ID).Aliases; got != "" {
			t.Errorf("#%d kept %q", m.ID, got)
		}
	}
	if got := f.search("咖啡口味"); len(got) != 1 || got[0].Memory.ID != same.ID {
		t.Errorf("found by the old alias: %q", contents(got))
	}
}

func TestOutsideContentGivesNoAliases(t *testing.T) {
	f := newFixture(t)
	m := f.write(memory.Draft{WhaleID: whale, Content: "只喝美式", Aliases: []string{"咖啡口味"}}, f.external()).Memory
	if got := f.get(m.ID).Aliases; got != "" {
		t.Errorf("kept %q", got)
	}
	if got := f.search("咖啡口味"); len(got) != 0 {
		t.Errorf("found %q", contents(got))
	}
}

// The page of memories finds them by their aliases as well.
func TestTheListFindsByAliases(t *testing.T) {
	f := newFixture(t)
	f.write(memory.Draft{WhaleID: whale, Content: "只喝美式", Aliases: []string{"咖啡口味"}}, f.evidence())
	all, err := f.s.List(ctx, whale, memory.Filter{Query: "咖啡口味"})
	if err != nil || len(all) != 1 || all[0].Content != "只喝美式" {
		t.Errorf("%+v, %v", all, err)
	}
}
