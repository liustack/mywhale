package engine_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/liustack/sqlite"

	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/engine"
)

// The migrations were made into one for each package on 2026-12-29. A database
// from before has steps this version does not know. It is refused as one of a
// newer version, and left as it was.
func TestADatabaseFromBeforeTheMigrationsWereOneIsLeftAlone(t *testing.T) {
	dir := t.TempDir()
	file, backups := filepath.Join(dir, "whales.db"), filepath.Join(dir, "backups")
	d, err := sqlite.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{
		`CREATE TABLE schema_migrations (id TEXT PRIMARY KEY, applied_at TEXT NOT NULL DEFAULT '')`,
		`INSERT INTO schema_migrations (id) VALUES ('whale/0001-whales'), ('whale/0020-model'), ('engine/0013-apps')`,
		`CREATE TABLE whales (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL)`,
		`INSERT INTO whales (name) VALUES ('小鲸')`,
	} {
		if _, err := d.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	was, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}

	if _, _, err := db.OpenUpgrading(ctx, file, backups, engine.Migrations...); !errors.Is(err, db.ErrNewer) {
		t.Fatalf("err = %v, want ErrNewer", err)
	}
	if now, err := os.ReadFile(file); err != nil || !bytes.Equal(now, was) {
		t.Errorf("the database was changed (%v)", err)
	}
	if _, err := os.Stat(backups); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a backup was made: %v", err)
	}
}
