package engine_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/sqlite"

	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/whale"
)

// The goals there are when the kind of goal comes in stay word for word, and a
// power cut while the table changes leaves them as they were. The next start
// does the rest, and a whale is told of itself as before.
func TestOldGoalsStayWordForWordThroughAPowerCut(t *testing.T) {
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	const id = "whale/0017-goal"
	old := []struct {
		name, duty                string
		byUser, primary, archived bool
	}{
		{"小鲸", "", true, true, false},
		{"东京之行", "三月底和朋友去东京五天 🗼\n机票酒店都定下来", false, false, false},
		{"Release", "把 v1.4.0 发出去：tag 打好，DMG 传到 GitHub Releases", true, false, false},
		{"长的", strings.Repeat("每个月 5 号前把账对上，", 40), false, false, false},
		{"空白", "  \n ", true, false, false},
		{"留空", "", true, false, false},
		{"没接事", "", false, false, false},
		{"归档了", "学会做天然酵种面包", false, false, true},
	}
	dir := t.TempDir()
	file, copied := filepath.Join(dir, "whales.db"), filepath.Join(dir, "copied.db")
	d, err := db.Open(ctx, file, migrationsBefore(id, "whales")...)
	must(err)
	for i, w := range old {
		// In the columns of then: this version writes the new ones too.
		_, err := d.Exec(`INSERT INTO whales (id, name, name_key, duty, is_primary, hidden, permission, position, created_at,
			name_by_user, duty_by_user, look_version, look_seed, look_sea) VALUES (?, ?, ?, ?, ?, ?, 'workspace-write', ?, 1, ?, ?, 2, ?, 'ice')`,
			i+1, w.name, strings.ToUpper(w.name), w.duty, w.primary, w.archived, i+1, w.byUser, w.byUser, w.name)
		must(err)
	}
	type row struct {
		name, duty  string
		byUser      bool
		hidden      bool
		columnCount int
	}
	read := func(path string) (out []row) {
		t.Helper()
		d, err := sqlite.Open(path)
		must(err)
		defer d.Close()
		var n int
		must(d.QueryRow(`SELECT count(*) FROM pragma_table_info('whales')`).Scan(&n))
		rows, err := d.Query(`SELECT name, duty, duty_by_user, hidden FROM whales ORDER BY id`)
		must(err)
		defer rows.Close()
		for rows.Next() {
			r := row{columnCount: n}
			must(rows.Scan(&r.name, &r.duty, &r.byUser, &r.hidden))
			out = append(out, r)
		}
		must(rows.Err())
		var done int
		must(d.QueryRow(`SELECT count(*) FROM schema_migrations WHERE id = ?`, id).Scan(&done))
		if done != 0 {
			t.Errorf("%s: the migration counts as done", filepath.Base(path))
		}
		return out
	}
	must(d.Close())
	before := read(file)

	cutPower = func() error {
		var err error
		for _, end := range []string{"", "-wal"} {
			data, e := os.ReadFile(file + end)
			if errors.Is(e, os.ErrNotExist) {
				continue
			}
			err = errors.Join(err, e, os.WriteFile(copied+end, data, 0o600))
		}
		return errors.Join(errors.New("the power is gone"), err)
	}
	cut := slices.Clone(engine.Migrations)
	i := slices.IndexFunc(cut, func(m db.Migration) bool { return m.ID == id })
	cut[i].Stmts = append(slices.Clone(cut[i].Stmts), `SELECT power_cut()`)
	if _, err := db.Open(ctx, file, cut...); err == nil || !strings.HasSuffix(err.Error(), "the power is gone (1)") {
		t.Fatalf("the power cut: %v", err)
	}
	for _, left := range []string{copied, file} {
		if got := read(left); !slices.Equal(got, before) {
			t.Errorf("%s after the power cut:\n%v\nwas\n%v", filepath.Base(left), got, before)
		}
	}

	d, up, err := db.OpenUpgrading(ctx, copied, t.TempDir(), engine.Migrations...)
	must(err)
	defer d.Close()
	if !slices.Contains(up.Applied, id) {
		t.Errorf("the next start did %v", up.Applied)
	}
	var ok string
	must(d.QueryRow(`PRAGMA integrity_check`).Scan(&ok))
	if ok != "ok" {
		t.Errorf("integrity: %s", ok)
	}
	ws, err := whale.NewStore(d, time.Now).Whales(ctx, true)
	must(err)
	for i, w := range ws {
		o := old[i]
		// That the main whale had no goal was not the user's doing.
		if w.Name != o.name || w.Duty != o.duty || w.DutyByUser != (o.byUser && !o.primary) || w.Hidden != o.archived ||
			w.DutyKind != "" || w.DoneWhen != "" || w.CountsByUser || w.Reached() || w.ReachedBy != 0 {
			t.Errorf("after the upgrade %+v", w)
		}
	}
	// As a whale of before was told of itself.
	for i, w := range ws {
		was := whale.Whale{Name: w.Name, Duty: w.Duty, NameByUser: w.NameByUser, DutyByUser: w.DutyByUser, Primary: w.Primary}
		if engine.YouText(w) != engine.YouText(was) {
			t.Errorf("%d is told of itself otherwise:\n%s", i, engine.YouText(w))
		}
	}
}
