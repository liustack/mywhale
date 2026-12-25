package whale_test

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/whale"
)

func TestSearchFindsCamelCaseNamesInADatabaseFromBefore(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "w.db")
	before := slices.DeleteFunc(slices.Clone(whale.Migrations), func(m db.Migration) bool { return m.ID == "whale/0009-search-camelcase" })
	old, _, err := db.OpenUpgrading(ctx, file, dir, before...)
	must(t, err)
	s := whale.NewStore(old, time.Now)
	w := newWhale(t, s, "a")
	say(t, s, w.ID, "改一下 NewDetectorConfig 的默认值")
	say(t, s, w.ID, "明天去北京开会")
	var indexed int
	must(t, old.QueryRow(`SELECT count(*) FROM message_search_docsize`).Scan(&indexed))
	must(t, old.Close())

	d, up, err := db.OpenUpgrading(ctx, file, dir, whale.Migrations...)
	must(t, err)
	defer d.Close()
	if up.Backup == "" {
		t.Fatal("the index was made again without a backup")
	}
	s = whale.NewStore(d, time.Now)
	rs := find(t, s, whale.SearchQuery{Text: "detector"})
	if len(rs) != 1 {
		t.Fatalf("detector found %d messages, want 1", len(rs))
	}
	var marked []string
	for _, p := range rs[0].Snippet {
		if p.Hit {
			marked = append(marked, p.Text)
		}
	}
	if !slices.Equal(marked, []string{"Detector"}) {
		t.Errorf("marked %q, want Detector", marked)
	}
	if got := found(t, s, "北京"); !slices.Equal(got, []string{"明天去北京开会"}) {
		t.Errorf("北京 found %q", got)
	}
	var after int
	must(t, d.QueryRow(`SELECT count(*) FROM message_search_docsize`).Scan(&after))
	if after != indexed {
		t.Errorf("%d messages indexed, there were %d", after, indexed)
	}
	// The triggers write the new index.
	say(t, s, w.ID, "parseHTTPRequest 也要改")
	if got := found(t, s, "request"); len(got) != 1 {
		t.Errorf("request found %q", got)
	}
	checkIndex(t, d)
}
