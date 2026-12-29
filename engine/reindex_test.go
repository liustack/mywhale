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
	"github.com/liustack/mywhale/whale"
)

// cutPower is what power_cut() does in SQL: it keeps the files of the database
// as they are at that moment.
var cutPower func() error

func init() {
	sqlite.Register(sqlite.WithFunction("power_cut", 0, func([]driver.Value) (driver.Value, error) { return nil, cutPower() }))
}

// A change of db.Tokenizer makes each index again with db.Index. While that
// runs the power may go. Whatever is on the disk then, everything is still
// found, and the next start makes the rest.
func TestThePowerGoesWhileAnIndexIsMadeAgain(t *testing.T) {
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
	indexes := []struct{ table, columns, content string }{
		{"message_search", "body", "searchable_messages"},
		{"memories_fts", "content, aliases", "memories"},
	}
	const said = 300
	rows := map[string]int{"message_search": said, "memories_fts": said / 10}
	// old writes a database as this version leaves it.
	old := func(t *testing.T, file string) {
		d, err := db.Open(ctx, file, engine.Migrations...)
		must(t, err)
		chat := whale.NewStore(d, time.Now)
		w, err := chat.CreateWhale(ctx, whale.NewWhale{Name: "小蓝"})
		must(t, err)
		for i := range said {
			text := fmt.Sprintf("第 %d 句，灯塔 decided", i)
			_, err := chat.Append(ctx, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindUser, State: whale.StateSent, Body: text + strings.Repeat("，再说一句", 200)})
			must(t, err)
			if i%10 == 0 {
				_, err = d.Exec(`INSERT INTO memories (whale_id, kind, content, origin, message_id, quote, resident,
					confirmed, importance, created_at, updated_at, superseded_by, deleted_at, aliases)
					VALUES (?, 'fact', ?, 'user', 0, ?, 0, 1, 3, 1, 1, 0, 0, '灯塔')`, w.ID, text, text)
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
		t.Run(index.table, func(t *testing.T) {
			again := db.Migration{ID: "zz-again/" + index.table, Stmts: db.Index(index.table, index.columns, index.content)}
			dir := t.TempDir()
			file, copied := filepath.Join(dir, "whales.db"), filepath.Join(dir, "copied.db")
			old(t, file)
			cutPower = func() error { return errors.Join(errors.New("the power is gone"), copyTo(copied, file)) }
			cut := again
			cut.Stmts = append(slices.Clone(again.Stmts), `SELECT power_cut()`)
			if _, err := db.Open(ctx, file, append(slices.Clone(engine.Migrations), cut)...); err == nil || !strings.HasSuffix(err.Error(), "the power is gone (1)") {
				t.Fatalf("%s: %v", again.ID, err)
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
				must(t, d.Close())
			}
			d, up, err := db.OpenUpgrading(ctx, copied, t.TempDir(), append(slices.Clone(engine.Migrations), again)...)
			must(t, err)
			defer d.Close()
			if !slices.Equal(up.Applied, []string{again.ID}) {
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
		})
	}
}
