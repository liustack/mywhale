package whale_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/whale"
)

// The index was made by other rules once, and is made again when the
// application is updated.
func TestSearchInADatabaseFromBefore(t *testing.T) {
	for name, missing := range map[string][]string{
		"no camelCase": {"whale/0009-search-camelcase", "whale/0015-search-stem"},
		"no stems":     {"whale/0015-search-stem"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, "w.db")
			before := slices.DeleteFunc(slices.Clone(whale.Migrations), func(m db.Migration) bool { return slices.Contains(missing, m.ID) })
			old, _, err := db.OpenUpgrading(ctx, file, dir, before...)
			must(t, err)
			s := whale.NewStore(old, time.Now)
			w := newWhale(t, s, "a")
			say(t, s, w.ID, "改一下 NewDetectorConfig 的默认值")
			say(t, s, w.ID, "明天去北京开会")
			say(t, s, w.ID, "他宣布什么时候出发，布什没说")
			reply(t, s, w.ID, "we decided to ship two books")
			chinese := []string{"北京", "布什", "默认值", "明天 出发", "什么时候"}
			was := map[string][]string{}
			for _, q := range chinese {
				was[q] = found(t, s, q)
			}
			if got := found(t, s, "decide"); got != nil {
				t.Fatalf("decide found %q before the upgrade", got)
			}
			var indexed int
			must(t, old.QueryRow(`SELECT count(*) FROM message_search_docsize`).Scan(&indexed))
			must(t, old.Close())

			d, up, err := db.OpenUpgrading(ctx, file, dir, whale.Migrations...)
			must(t, err)
			if up.Backup == "" {
				t.Fatal("the index was made again without a backup")
			}
			s = whale.NewStore(d, time.Now)
			for text, want := range map[string]string{
				"detector": "改一下 New[Detector]Config 的默认值", "decide": "we [decided] to ship two books", "book": "we decided to ship two [books]",
			} {
				rs := find(t, s, whale.SearchQuery{Text: text})
				if len(rs) != 1 {
					t.Fatalf("%s found %d messages, want 1", text, len(rs))
				}
				var marked strings.Builder
				for _, p := range rs[0].Snippet {
					if p.Hit {
						p.Text = "[" + p.Text + "]"
					}
					marked.WriteString(p.Text)
				}
				if marked.String() != want {
					t.Errorf("%s: %q, want %q", text, marked.String(), want)
				}
			}
			for _, q := range chinese {
				if got := found(t, s, q); len(got) == 0 || !slices.Equal(got, was[q]) {
					t.Errorf("%s found %q, before the upgrade %q", q, got, was[q])
				}
			}
			var after int
			must(t, d.QueryRow(`SELECT count(*) FROM message_search_docsize`).Scan(&after))
			if after != indexed || indexed != 4 {
				t.Errorf("%d messages indexed, there were %d", after, indexed)
			}
			// The triggers write the new index.
			say(t, s, w.ID, "parseHTTPRequests 也要改")
			if got := found(t, s, "request"); len(got) != 1 {
				t.Errorf("request found %q", got)
			}
			checkIndex(t, d)
			must(t, d.Close())

			d, up, err = db.OpenUpgrading(ctx, file, dir, whale.Migrations...)
			must(t, err)
			defer d.Close()
			if len(up.Applied) != 0 || up.Backup != "" {
				t.Errorf("the second start did it again: %+v", up)
			}
		})
	}
}
