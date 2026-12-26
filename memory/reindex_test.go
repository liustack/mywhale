package memory_test

import (
	"database/sql"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/memory"
)

// before is what a database had until migration id came: the migrations of the
// package up to it, and neither it nor any later one, which may build on it.
func before(id string) []db.Migration {
	i := slices.IndexFunc(memory.Migrations, func(m db.Migration) bool { return m.ID == id })
	if i < 0 {
		panic("no migration " + id)
	}
	return memory.Migrations[:i]
}

// writeAsBefore saves a memory as every version did, in the columns all of them
// have. The store of this version writes others too.
func writeAsBefore(t *testing.T, d *sql.DB, content string) {
	t.Helper()
	if _, err := d.Exec(`INSERT INTO memories (whale_id, kind, content, origin, message_id, quote, resident,
		confirmed, importance, created_at, updated_at, superseded_by, deleted_at)
		VALUES (?, 'fact', ?, 'user', 0, ?, 0, 1, 3, 1, 1, 0, 0)`, whale, content, content); err != nil {
		t.Fatal(err)
	}
}

func TestSearchInADatabaseFromBefore(t *testing.T) {
	for name, id := range map[string]string{
		"no camelCase": "memory/0006-search-camelcase",
		"no stems":     "memory/0008-search-stem",
		"no aliases":   "memory/0009-aliases",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, "m.db")
			open := func(migrations []db.Migration) (*sql.DB, func() int, db.Upgrade) {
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
				return d, indexed, up
			}

			d, indexed, _ := open(before(id))
			for _, content := range []string{"默认值写在 NewDetectorConfig 里", "周报每周五发", "invoices are stored by month"} {
				writeAsBefore(t, d, content)
			}
			count := indexed()
			d.Close()

			d, indexed, up := open(memory.Migrations)
			if up.Backup == "" {
				t.Fatal("the index was made again without a backup")
			}
			s := memory.NewStore(d, time.Now, memory.Config{ProfileBudget: 1000, WhaleBudget: 1000})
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
				if len(hits) == 1 && hits[0].ByAlias {
					t.Errorf("Search(%q): a memory from before, with no aliases, was found by one", query)
				}
			}
			if got := indexed(); got != count || count != 3 {
				t.Errorf("%d memories indexed, there were %d", got, count)
			}
			// What is written now is found by its aliases too.
			if _, err := s.Write(ctx, memory.Draft{WhaleID: whale, Kind: memory.Fact, Content: "只喝美式", Aliases: []string{"咖啡口味"}},
				memory.Evidence{Speaker: whale}); err != nil {
				t.Fatal(err)
			}
			if hits, err := s.Search(ctx, whale, "咖啡口味", 0); err != nil || len(hits) != 1 || !hits[0].ByAlias {
				t.Errorf("a new memory by its alias: %+v, %v", hits, err)
			}
			if got := indexed(); got != 4 {
				t.Errorf("%d memories indexed after a new one, want 4", got)
			}
			d.Close()

			d, _, up = open(memory.Migrations)
			defer d.Close()
			if len(up.Applied) != 0 || up.Backup != "" {
				t.Errorf("the second start did it again: %+v", up)
			}
		})
	}
}
