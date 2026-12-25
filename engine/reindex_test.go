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

// While an index is made again the power may go. Whatever is on the disk then,
// everything is still found, and the next start makes the rest.
func TestThePowerGoesWhileTheIndexesAreMadeAgain(t *testing.T) {
	indexes := map[string]string{"whale/0015-search-stem": "message_search", "memory/0008-search-stem": "memories_fts", "skill/0005-search-stem": "skills_fts"}
	const said = 300
	old := filepath.Join(t.TempDir(), "whales.db")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	before := slices.DeleteFunc(slices.Clone(engine.Migrations), func(m db.Migration) bool { return indexes[m.ID] != "" })
	d, err := db.Open(ctx, old, before...)
	must(err)
	chat, known, skills := whale.NewStore(d, time.Now), memory.NewStore(d, time.Now, memory.Config{}), skill.NewStore(d, time.Now)
	w, err := chat.CreateWhale(ctx, whale.NewWhale{Name: "小蓝"})
	must(err)
	for i := range said {
		text := fmt.Sprintf("第 %d 句，灯塔 decided", i)
		_, err := chat.Append(ctx, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindUser, State: whale.StateSent, Body: text + strings.Repeat("，再说一句", 200)})
		must(err)
		if i%10 == 0 {
			_, err = known.WriteByUser(ctx, memory.UserDraft{WhaleID: w.ID, Kind: memory.Fact, Content: text})
			must(err)
		}
		if i%100 == 0 {
			_, err = skills.Create(ctx, skill.New{Content: skill.Content{Name: fmt.Sprintf("s-%d", i), Title: text, Description: "要的时候用。", Body: "做。"}})
			must(err)
		}
	}
	must(d.Close())
	rows := map[string]int{"message_search": said, "memories_fts": said / 10, "skills_fts": said / 100}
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
	// finds says how many rows of an index a text finds, all of which are read.
	finds := func(d *sql.DB, table, text string) int {
		t.Helper()
		hits, err := search.Find(ctx, d, search.Query{Table: table, Text: text, Limit: 1000})
		must(err)
		return len(hits)
	}

	for id, table := range indexes {
		dir := t.TempDir()
		file, copied := filepath.Join(dir, "whales.db"), filepath.Join(dir, "copied.db")
		must(copyTo(file, old))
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
			must(err)
			for other, n := range rows {
				if got := finds(d, other, "灯塔"); got != n {
					t.Errorf("cut in %s: %d of %d found in %s", table, got, n, other)
				}
			}
			if got := finds(d, table, "decide"); got != 0 {
				t.Errorf("cut in %s: the new index was there already", table)
			}
			must(d.Close())
		}
		d, up, err := db.OpenUpgrading(ctx, copied, t.TempDir(), engine.Migrations...)
		must(err)
		if !slices.Contains(up.Applied, id) {
			t.Errorf("cut in %s: the next start did %v", table, up.Applied)
		}
		for other, n := range rows {
			for _, text := range []string{"灯塔", "decide"} {
				if got := finds(d, other, text); got != n {
					t.Errorf("cut in %s, started again: %s finds %d of %d in %s", table, text, got, n, other)
				}
			}
			var indexed int
			must(d.QueryRow(`SELECT count(*) FROM ` + other + `_docsize`).Scan(&indexed))
			if indexed != n {
				t.Errorf("cut in %s, started again: %d of %d in %s", table, indexed, n, other)
			}
			_, err := d.Exec(`INSERT INTO ` + other + ` (` + other + `, rank) VALUES ('integrity-check', 1)`)
			must(err)
		}
		must(d.Close())
	}
}
