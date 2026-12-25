package memory_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/liustack/sqlite/search"

	"github.com/liustack/mywhale/memory"
)

func (f *fixture) search(query string) []memory.Hit {
	f.Helper()
	hits, err := f.s.Search(ctx, whale, query, 0)
	if err != nil {
		f.Fatalf("Search(%q): %v", query, err)
	}
	return hits
}

func contents(hits []memory.Hit) []string {
	var all []string
	for _, h := range hits {
		all = append(all, h.Memory.Content)
	}
	return all
}

func TestSearchChineseAndEnglish(t *testing.T) {
	f := newFixture(t)
	f.said("周报每周五发给王总")
	f.said("Deploy the staging server on Monday")
	for query, want := range map[string]string{
		"周报":             "周报每周五发给王总",
		"staging server": "Deploy the staging server on Monday",
	} {
		if got := contents(f.search(query)); !slices.Equal(got, []string{want}) {
			t.Errorf("Search(%q) = %q, want %q", query, got, want)
		}
	}
	if got := f.search(`"*`); len(got) != 0 {
		t.Errorf("punctuation found %q", contents(got))
	}
}

func TestSearchScope(t *testing.T) {
	f := newFixture(t)
	f.said("周报 mine")
	gone := f.said("周报 deleted")
	old := f.said("周报 old")
	f.write(memory.Draft{WhaleID: whale, Content: "周报 new", Quote: "周报用中文", Replaces: old.ID}, f.evidence())
	for _, d := range []memory.UserDraft{
		{Kind: memory.Fact, Content: "周报 profile"},
		{WhaleID: other, Kind: memory.Fact, Content: "周报 theirs"},
	} {
		if _, err := f.s.WriteByUser(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.s.Delete(ctx, gone.ID); err != nil {
		t.Fatal(err)
	}
	got := contents(f.search("周报"))
	slices.Sort(got)
	if want := []string{"周报 mine", "周报 new", "周报 profile"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}

	// The index follows an edit.
	if err := f.s.Edit(ctx, f.search("mine")[0].Memory.ID, "月报"); err != nil {
		t.Fatal(err)
	}
	if got := contents(f.search("月报")); !slices.Equal(got, []string{"月报"}) {
		t.Errorf("after edit got %q", got)
	}
	if got := f.search("mine"); len(got) != 0 {
		t.Errorf("old wording still found: %q", contents(got))
	}
}

func TestSearchOrder(t *testing.T) {
	f := newFixture(t)
	write := func(content string, importance int) {
		f.write(memory.Draft{WhaleID: whale, Content: content, Importance: importance}, f.evidence())
	}
	// Has both words, apart: a looser match than the phrase, however new.
	write("report on Friday, weekly", 1)
	f.clock.t = f.clock.t.Add(-90 * day)
	write("old weekly report", 1)
	write("old but vital weekly report", 5)
	f.clock.t = f.clock.t.Add(90 * day)
	write("new weekly report", 1)
	write("this weekly report is long and wordy, still a phrase", 1)

	hits := f.search("weekly report")
	want := []string{
		"old but vital weekly report", // importance outweighs a little fit
		"new weekly report",
		"old weekly report", // fits better than the long one, however old
		"this weekly report is long and wordy, still a phrase",
		"report on Friday, weekly",
	}
	if got := contents(hits); !slices.Equal(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
	if hits[0].Match != search.Phrase || hits[4].Match != search.All {
		t.Errorf("matches = %v, %v", hits[0].Match, hits[4].Match)
	}
	if two, err := f.s.Search(ctx, whale, "weekly report", 2); err != nil || len(two) != 2 {
		t.Errorf("limit 2 gave %d, %v", len(two), err)
	}
}

func TestSearchPutsTheCloserFitFirst(t *testing.T) {
	f := newFixture(t)
	write := func(content string) {
		f.write(memory.Draft{WhaleID: whale, Content: content, Importance: 1}, f.evidence())
	}
	about := "staging: deploy staging first"
	mentions := "the office plants need water on Friday, the printer is out of toner again, and somebody left the staging key on a desk"
	write(about)
	f.clock.t = f.clock.t.Add(30 * day)
	write(mentions)

	if got, want := contents(f.search("staging")), []string{about, mentions}; !slices.Equal(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

// A memory with the word as it was typed comes before one with another form of
// it, however much that matters.
func TestSearchPutsTheWordAsTypedFirst(t *testing.T) {
	f := newFixture(t)
	write := func(content string, importance int) {
		f.write(memory.Draft{WhaleID: whale, Content: content, Importance: importance}, f.evidence())
	}
	write("声音的 setting 在第二页，build 给 iOS，别的以后再说", 1)
	f.clock.t = f.clock.t.AddDate(0, 0, 60)
	write("io 的声音 settings", 5)
	for text, want := range map[string]string{"setting": "声音", "setting 声音": "声音", "iOS": "声音", "settings": "io", "io": "io"} {
		if got := contents(f.search(text)); len(got) != 2 || !strings.HasPrefix(got[0], want) {
			t.Errorf("Search(%q) = %q", text, got)
		}
	}
}

func TestNearGivesWhatSharesHalfOfTheWords(t *testing.T) {
	f := newFixture(t)
	near := func(owner int64, text string) []string {
		t.Helper()
		ms, err := f.s.Near(ctx, owner, text)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, m := range ms {
			out = append(out, m.Content)
		}
		return out
	}
	add := func(owner int64, content string) memory.Memory {
		t.Helper()
		m, err := f.s.WriteByUser(ctx, memory.UserDraft{WhaleID: owner, Kind: memory.Fact, Content: content})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	add(whale, "老客户的折扣是 88 折")
	add(whale, "我的猫是黑的")
	add(whale, "The staging server runs on port 8080")
	add(memory.Profile, "老客户的折扣是五折")
	add(other, "老客户的折扣是六折")
	gone, old := add(whale, "老客户的折扣是七折"), add(whale, "老客户的折扣是九折")
	if err := f.s.Delete(ctx, gone.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.WriteByUser(ctx, memory.UserDraft{WhaleID: whale, Kind: memory.Fact, Content: "不再打折", Replaces: old.ID}); err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string][]string{
		"老客户的折扣改成 85 折":      {"老客户的折扣是 88 折"},
		"王总的车是白的":            nil, // 的 and 是 alone
		"servers of staging": {"The staging server runs on port 8080"},
		"？！":                 nil,
	} {
		if got := near(whale, text); !slices.Equal(got, want) {
			t.Errorf("near %q: %q, want %q", text, got, want)
		}
	}
	if got := near(memory.Profile, "老客户的折扣改成 85 折"); !slices.Equal(got, []string{"老客户的折扣是五折"}) {
		t.Errorf("near in the profile: %q", got)
	}
	// Three at most, the closest of them first.
	for _, content := range []string{"灯塔 码头 仓库", "灯塔 码头 仓库 钥匙", "灯塔 码头", "灯塔 码头 钥匙"} {
		add(whale, content)
	}
	if got := near(whale, "灯塔 码头 仓库 钥匙"); len(got) != 3 || got[0] != "灯塔 码头 仓库 钥匙" || slices.Contains(got, "灯塔 码头") {
		t.Errorf("near four words: %q", got)
	}
}
