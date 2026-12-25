package memory_test

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/memory"
)

func TestSearchFindsCamelCaseNamesInADatabaseFromBefore(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "m.db")
	before := slices.DeleteFunc(slices.Clone(memory.Migrations), func(m db.Migration) bool { return m.ID == "memory/0006-search-camelcase" })
	open := func(migrations []db.Migration) (*memory.Store, func() int, func(), string) {
		t.Helper()
		d, up, err := db.OpenUpgrading(ctx, file, dir, migrations...)
		if err != nil {
			t.Fatal(err)
		}
		indexed := func() (n int) {
			t.Helper()
			if err := d.QueryRow(`SELECT count(*) FROM memories_fts_docsize`).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		s := memory.NewStore(d, time.Now, memory.Config{ProfileBudget: 1000, WhaleBudget: 1000})
		return s, indexed, func() { d.Close() }, up.Backup
	}

	s, indexed, shut, _ := open(before)
	for _, content := range []string{"默认值写在 NewDetectorConfig 里", "周报每周五发"} {
		if _, err := s.WriteByUser(ctx, memory.UserDraft{WhaleID: whale, Kind: memory.Fact, Content: content}); err != nil {
			t.Fatal(err)
		}
	}
	count := indexed()
	shut()

	s, indexed, shut, backup := open(memory.Migrations)
	defer shut()
	if backup == "" {
		t.Fatal("the index was made again without a backup")
	}
	for query, want := range map[string]string{"detector": "默认值写在 NewDetectorConfig 里", "周报": "周报每周五发"} {
		hits, err := s.Search(ctx, whale, query, 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := contents(hits); !slices.Equal(got, []string{want}) {
			t.Errorf("Search(%q) = %q, want %q", query, got, want)
		}
	}
	if got := indexed(); got != count {
		t.Errorf("%d memories indexed, there were %d", got, count)
	}
}
