package memory_test

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/memory"
)

func TestSearchInADatabaseFromBefore(t *testing.T) {
	for name, missing := range map[string][]string{
		"no camelCase": {"memory/0006-search-camelcase", "memory/0008-search-stem"},
		"no stems":     {"memory/0008-search-stem"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, "m.db")
			before := slices.DeleteFunc(slices.Clone(memory.Migrations), func(m db.Migration) bool { return slices.Contains(missing, m.ID) })
			open := func(migrations []db.Migration) (*memory.Store, func() int, func(), db.Upgrade) {
				t.Helper()
				d, up, err := db.OpenUpgrading(ctx, file, dir, migrations...)
				if err != nil {
					t.Fatal(err)
				}
				indexed := func() (n int) {
					t.Helper()
					if _, err := d.Exec(`INSERT INTO memories_fts (memories_fts, rank) VALUES ('integrity-check', 1)`); err != nil {
						t.Errorf("the index does not match the memories: %v", err)
					}
					if err := d.QueryRow(`SELECT count(*) FROM memories_fts_docsize`).Scan(&n); err != nil {
						t.Fatal(err)
					}
					return n
				}
				s := memory.NewStore(d, time.Now, memory.Config{ProfileBudget: 1000, WhaleBudget: 1000})
				return s, indexed, func() { d.Close() }, up
			}

			s, indexed, shut, _ := open(before)
			for _, content := range []string{"默认值写在 NewDetectorConfig 里", "周报每周五发", "invoices are stored by month"} {
				if _, err := s.WriteByUser(ctx, memory.UserDraft{WhaleID: whale, Kind: memory.Fact, Content: content}); err != nil {
					t.Fatal(err)
				}
			}
			count := indexed()
			shut()

			s, indexed, shut, up := open(memory.Migrations)
			if up.Backup == "" {
				t.Fatal("the index was made again without a backup")
			}
			for query, want := range map[string]string{
				"detector": "默认值写在 NewDetectorConfig 里", "周报": "周报每周五发", "store invoice": "invoices are stored by month",
			} {
				hits, err := s.Search(ctx, whale, query, 0)
				if err != nil {
					t.Fatal(err)
				}
				if got := contents(hits); !slices.Equal(got, []string{want}) {
					t.Errorf("Search(%q) = %q, want %q", query, got, want)
				}
			}
			if got := indexed(); got != count || count != 3 {
				t.Errorf("%d memories indexed, there were %d", got, count)
			}
			shut()

			_, _, shut, up = open(memory.Migrations)
			defer shut()
			if len(up.Applied) != 0 || up.Backup != "" {
				t.Errorf("the second start did it again: %+v", up)
			}
		})
	}
}
