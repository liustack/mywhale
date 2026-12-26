package engine_test

import (
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/sqlite"
	"github.com/liustack/sqlite/search"

	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/memory"
	"github.com/liustack/mywhale/skill"
	"github.com/liustack/mywhale/whale"
)

// cutPower is what power_cut() does in SQL: it keeps the files of the database
// as they are at that moment.
var cutPower func() error

func init() {
	sqlite.Register(sqlite.WithFunction("power_cut", 0, func([]driver.Value) (driver.Value, error) { return nil, cutPower() }))
}

// migrationsBefore is what a database had until migration id made the index
// table again: neither it nor any later migration that touches the table,
// which may build on it. The others are there: they stand apart from it, and
// the stores of this version write what they add.
func migrationsBefore(id, table string) []db.Migration {
	i := slices.IndexFunc(engine.Migrations, func(m db.Migration) bool { return m.ID == id })
	var out []db.Migration
	for j, m := range engine.Migrations {
		touches := slices.ContainsFunc(m.Stmts, func(s string) bool { return strings.Contains(s, table) })
		if j < i || j > i && !touches {
			out = append(out, m)
		}
	}
	return out
}

// While an index is made again the power may go. Whatever is on the disk then,
// everything is still found, and the next start makes the rest.
func TestThePowerGoesWhileTheIndexesAreMadeAgain(t *testing.T) {
	must := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	// finds says how many rows of an index a text finds, all of which are read.
	finds := func(t *testing.T, d *sql.DB, table, text string) int {
		t.Helper()
		hits, err := search.Find(ctx, d, search.Query{Table: table, Text: text, Limit: 1000})
		must(t, err)
		return len(hits)
	}
	stems := func(table string) func(*testing.T, *sql.DB) bool {
		return func(t *testing.T, d *sql.DB) bool { return finds(t, d, table, "decide") != 0 }
	}
	indexes := []struct {
		id, table string
		made      func(*testing.T, *sql.DB) bool // whether what the migration makes is there
	}{
		{"whale/0015-search-stem", "message_search", stems("message_search")},
		{"memory/0008-search-stem", "memories_fts", stems("memories_fts")},
		{"skill/0005-search-stem", "skills_fts", stems("skills_fts")},
		{"memory/0009-aliases", "memories_fts", func(t *testing.T, d *sql.DB) bool {
			rows, err := d.Query(`SELECT * FROM memories_fts LIMIT 0`)
			must(t, err)
			defer rows.Close()
			columns, err := rows.Columns()
			must(t, err)
			return slices.Contains(columns, "aliases")
		}},
	}
	const said = 300
	rows := map[string]int{"message_search": said, "memories_fts": said / 10, "skills_fts": said / 100}
	// old writes a database as it was before the migration id made table again.
	old := func(t *testing.T, file, id, table string) {
		d, err := db.Open(ctx, file, migrationsBefore(id, table)...)
		must(t, err)
		chat, skills := whale.NewStore(d, time.Now), skill.NewStore(d, time.Now)
		w, err := chat.CreateWhale(ctx, whale.NewWhale{Name: "小蓝"})
		must(t, err)
		for i := range said {
			text := fmt.Sprintf("第 %d 句，灯塔 decided", i)
			_, err := chat.Append(ctx, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindUser, State: whale.StateSent, Body: text + strings.Repeat("，再说一句", 200)})
			must(t, err)
			if i%10 == 0 {
				// In the columns every version has: the store of this one
				// writes the aliases too.
				_, err = d.Exec(`INSERT INTO memories (whale_id, kind, content, origin, message_id, quote, resident,
					confirmed, importance, created_at, updated_at, superseded_by, deleted_at)
					VALUES (?, 'fact', ?, 'user', 0, ?, 0, 1, 3, 1, 1, 0, 0)`, w.ID, text, text)
				must(t, err)
			}
			if i%100 == 0 {
				_, err = skills.Create(ctx, skill.New{Content: skill.Content{Name: fmt.Sprintf("s-%d", i), Title: text, Description: "要的时候用。", Body: "做。"}})
				must(t, err)
			}
		}
		must(t, d.Close())
	}
	copyTo := func(to, from string) error {
		for _, end := range []string{"", "-wal"} {
			data, err := os.ReadFile(from + end)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err == nil {
				err = os.WriteFile(to+end, data, 0o600)
			}
			if err != nil {
				return err
			}
		}
		return nil
	}
	for _, index := range indexes {
		t.Run(index.id, func(t *testing.T) {
			id := index.id
			dir := t.TempDir()
			file, copied := filepath.Join(dir, "whales.db"), filepath.Join(dir, "copied.db")
			old(t, file, id, index.table)
			cutPower = func() error { return errors.Join(errors.New("the power is gone"), copyTo(copied, file)) }
			cut := slices.Clone(engine.Migrations)
			i := slices.IndexFunc(cut, func(m db.Migration) bool { return m.ID == id })
			cut[i].Stmts = append(slices.Clone(cut[i].Stmts), `SELECT power_cut()`)
			if _, err := db.Open(ctx, file, cut...); err == nil || !strings.HasSuffix(err.Error(), "the power is gone (1)") {
				t.Fatalf("%s: %v", id, err)
			}
			for _, left := range []string{copied, file} {
				// As it was left, before anything is migrated.
				d, err := sqlite.Open(left)
				must(t, err)
				for other, n := range rows {
					if got := finds(t, d, other, "灯塔"); got != n {
						t.Errorf("%d of %d found in %s", got, n, other)
					}
				}
				if index.made(t, d) {
					t.Error("the new index was there already")
				}
				must(t, d.Close())
			}
			d, up, err := db.OpenUpgrading(ctx, copied, t.TempDir(), engine.Migrations...)
			must(t, err)
			defer d.Close()
			if !slices.Contains(up.Applied, id) || !index.made(t, d) {
				t.Errorf("the next start did %v", up.Applied)
			}
			for other, n := range rows {
				for _, text := range []string{"灯塔", "decide"} {
					if got := finds(t, d, other, text); got != n {
						t.Errorf("started again: %s finds %d of %d in %s", text, got, n, other)
					}
				}
				var indexed int
				must(t, d.QueryRow(`SELECT count(*) FROM `+other+`_docsize`).Scan(&indexed))
				if indexed != n {
					t.Errorf("started again: %d of %d in %s", indexed, n, other)
				}
				if _, err := d.Exec(`INSERT INTO ` + other + ` (` + other + `, rank) VALUES ('integrity-check', 1)`); err != nil {
					t.Errorf("started again: %s does not match its rows: %v", other, err)
				}
			}
			// What is written now is found by its aliases too.
			known := memory.NewStore(d, time.Now, memory.Config{})
			_, err = known.Write(ctx, memory.Draft{WhaleID: memory.Profile, Kind: memory.Fact, Content: "只喝美式", Aliases: []string{"咖啡口味"}}, memory.Evidence{Speaker: 1})
			must(t, err)
			if hits, err := known.Search(ctx, 1, "咖啡口味", 0); err != nil || len(hits) != 1 || !hits[0].ByAlias {
				t.Errorf("started again: a new memory by its alias: %+v, %v", hits, err)
			}
		})
	}
}
