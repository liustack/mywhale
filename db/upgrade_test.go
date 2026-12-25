package db_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/liustack/mywhale/db"
	_ "github.com/liustack/sqlite/chinese"
)

var (
	notes = db.Migration{ID: "note/0001-notes", Stmts: []string{
		`CREATE TABLE notes (id INTEGER PRIMARY KEY, body TEXT NOT NULL)`,
		`CREATE VIRTUAL TABLE note_search USING fts5(body, content='notes', content_rowid='id', tokenize='chinese1')`,
		`CREATE TRIGGER note_search_insert AFTER INSERT ON notes BEGIN
			INSERT INTO note_search (rowid, body) VALUES (new.id, new.body);
		END`,
	}}
	pinned = db.Migration{ID: "note/0002-pinned", Stmts: []string{
		`ALTER TABLE notes ADD COLUMN pinned INTEGER NOT NULL DEFAULT 0`,
	}}
	broken = db.Migration{ID: "note/0003-broken", Stmts: []string{
		`UPDATE notes SET body = 'overwritten'`,
		`THIS IS NOT SQL`,
	}}
)

// userDatabase makes the database of someone who has been using the first
// version, with one note in it.
func userDatabase(t *testing.T) (path, backups string) {
	t.Helper()
	dir := t.TempDir()
	path, backups = filepath.Join(dir, "mywhale.db"), filepath.Join(dir, "backups")
	d, up, err := db.OpenUpgrading(context.Background(), path, backups, notes)
	if err != nil {
		t.Fatalf("first open: %v", err)
	}
	if up.Backup != "" {
		t.Fatalf("a new database was backed up to %s, there was nothing to back up", up.Backup)
	}
	if _, err := d.Exec(`INSERT INTO notes (body) VALUES ('周报用中文写')`); err != nil {
		t.Fatal(err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	return path, backups
}

func body(t *testing.T, d *sql.DB) string {
	t.Helper()
	var s string
	if err := d.QueryRow(`SELECT body FROM notes WHERE id = 1`).Scan(&s); err != nil {
		t.Fatalf("read the note: %v", err)
	}
	return s
}

func files(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestUpgradeBacksUpBeforeMigrating(t *testing.T) {
	ctx := context.Background()
	path, backups := userDatabase(t)
	d, up, err := db.OpenUpgrading(ctx, path, backups, notes, pinned)
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	defer d.Close()
	if len(up.Applied) != 1 || up.Applied[0] != pinned.ID {
		t.Fatalf("applied = %v, want only %s", up.Applied, pinned.ID)
	}
	if up.Backup == "" {
		t.Fatal("no backup was made before the migration")
	}

	// The backup is a whole database as it was before, search included.
	old, _, err := db.OpenUpgrading(ctx, up.Backup, t.TempDir(), notes)
	if err != nil {
		t.Fatalf("open the backup: %v", err)
	}
	defer old.Close()
	var found int
	if err := old.QueryRow(`SELECT rowid FROM note_search WHERE note_search MATCH '中文'`).Scan(&found); err != nil || found != 1 {
		t.Fatalf("search in the backup: row %d, %v, want row 1", found, err)
	}
	if _, err := old.Exec(`SELECT pinned FROM notes`); err == nil {
		t.Fatal("the backup already has the new column")
	}
}

func TestNothingToMigrateMakesNoBackup(t *testing.T) {
	path, backups := userDatabase(t)
	d, up, err := db.OpenUpgrading(context.Background(), path, backups, notes)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if up.Backup != "" || len(files(t, backups)) != 0 {
		t.Fatalf("backup %q, files %v, want none", up.Backup, files(t, backups))
	}
}

func TestFailedMigrationPutsTheOldDatabaseBack(t *testing.T) {
	ctx := context.Background()
	path, backups := userDatabase(t)
	_, _, err := db.OpenUpgrading(ctx, path, backups, notes, pinned, broken)
	if err == nil || !strings.Contains(err.Error(), broken.ID) {
		t.Fatalf("err = %v, want one naming %s", err, broken.ID)
	}
	if !errors.Is(err, db.ErrUndone) {
		t.Fatalf("err = %v, want it to say the old database is back (ErrUndone)", err)
	}

	// The version before opens it as if nothing had happened, although
	// note/0002-pinned had been committed before the failure.
	d, up, err := db.OpenUpgrading(ctx, path, backups, notes)
	if err != nil {
		t.Fatalf("the version before cannot open the database: %v", err)
	}
	defer d.Close()
	if up.Backup != "" {
		t.Fatal("the version before found something to migrate")
	}
	if got := body(t, d); got != "周报用中文写" {
		t.Fatalf("note = %q, want it untouched", got)
	}
}

func TestNoBackupNoMigration(t *testing.T) {
	ctx := context.Background()
	path, _ := userDatabase(t)
	// A file where the folder should be: the backup cannot be written.
	blocked := filepath.Join(t.TempDir(), "backups")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := db.OpenUpgrading(ctx, path, blocked, notes, pinned); err == nil {
		t.Fatal("migrated without a backup")
	}
	d, _, err := db.OpenUpgrading(ctx, path, t.TempDir(), notes)
	if err != nil {
		t.Fatalf("the database was changed although no backup could be made: %v", err)
	}
	d.Close()
}

func TestOlderVersionRefusesNewerDatabase(t *testing.T) {
	ctx := context.Background()
	path, backups := userDatabase(t)
	d, _, err := db.OpenUpgrading(ctx, path, backups, notes, pinned)
	if err != nil {
		t.Fatal(err)
	}
	d.Close()
	_, _, err = db.OpenUpgrading(ctx, path, backups, notes)
	if !errors.Is(err, db.ErrNewer) || !strings.Contains(err.Error(), pinned.ID) {
		t.Fatalf("err = %v, want ErrNewer naming %s", err, pinned.ID)
	}
}

func TestRestorePutsABackupBackAndKeepsWhatItReplaced(t *testing.T) {
	ctx := context.Background()
	path, backups := userDatabase(t)
	d, up, err := db.OpenUpgrading(ctx, path, backups, notes, pinned)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`UPDATE notes SET body = 'written by the new version'`); err != nil {
		t.Fatal(err)
	}
	d.Close()

	if err := db.Restore(ctx, path, up.Backup); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	d, _, err = db.OpenUpgrading(ctx, path, backups, notes)
	if err != nil {
		t.Fatalf("open after Restore: %v", err)
	}
	defer d.Close()
	if got := body(t, d); got != "周报用中文写" {
		t.Fatalf("note = %q, want the one in the backup", got)
	}
	kept, _, err := db.OpenUpgrading(ctx, path+".replaced", t.TempDir(), notes, pinned)
	if err != nil {
		t.Fatalf("the replaced database is not kept: %v", err)
	}
	defer kept.Close()
	if got := body(t, kept); got != "written by the new version" {
		t.Fatalf("kept note = %q", got)
	}
	if _, err := os.Stat(up.Backup); err != nil {
		t.Fatalf("the backup is gone after restoring it: %v", err)
	}
}

func TestRestoreRefusesADamagedBackup(t *testing.T) {
	ctx := context.Background()
	path, backups := userDatabase(t)
	bad := filepath.Join(t.TempDir(), "bad.db")
	if err := os.WriteFile(bad, []byte(strings.Repeat("not a database ", 1000)), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, backup := range []string{bad, filepath.Join(t.TempDir(), "missing.db")} {
		if err := db.Restore(ctx, path, backup); err == nil {
			t.Fatalf("restored %s", filepath.Base(backup))
		}
	}
	d, _, err := db.OpenUpgrading(ctx, path, backups, notes)
	if err != nil {
		t.Fatalf("the database was touched: %v", err)
	}
	defer d.Close()
	if got := body(t, d); got != "周报用中文写" {
		t.Fatalf("note = %q", got)
	}
}

func TestOnlyTheNewestBackupsAreKept(t *testing.T) {
	ctx := context.Background()
	path, backups := userDatabase(t)
	list := []db.Migration{notes}
	var last string
	for _, id := range []string{"a", "b", "c", "d", "e"} {
		list = append(list, db.Migration{ID: "note/" + id, Stmts: []string{`CREATE TABLE t_` + id + ` (id INTEGER PRIMARY KEY)`}})
		d, up, err := db.OpenUpgrading(ctx, path, backups, list...)
		if err != nil {
			t.Fatal(err)
		}
		d.Close()
		last = up.Backup
	}
	got := files(t, backups)
	if len(got) != 3 {
		t.Fatalf("backups = %v, want the newest 3", got)
	}
	if _, err := os.Stat(last); err != nil {
		t.Fatalf("the newest backup was removed: %v", err)
	}
}

// What the user is told while it lasts: nothing when there is nothing to
// migrate, and no longer that it migrates once that has failed.
func TestStepsOfAnUpgrade(t *testing.T) {
	ctx := context.Background()
	path, backups := userDatabase(t)
	for _, c := range []struct {
		name       string
		path       string
		migrations []db.Migration
		want       []db.Step
	}{
		{"new", filepath.Join(t.TempDir(), "new.db"), []db.Migration{notes}, nil},
		{"up to date", path, []db.Migration{notes}, nil},
		{"fails", path, []db.Migration{notes, pinned, broken}, []db.Step{db.Migrating, db.Undoing}},
		{"older", path, []db.Migration{notes, pinned}, []db.Step{db.Migrating}},
	} {
		var told []db.Step
		d, _, err := db.OpenTelling(ctx, c.path, backups, func(s db.Step) { told = append(told, s) }, c.migrations...)
		if (err != nil) != (c.name == "fails") {
			t.Fatalf("%s: %v", c.name, err)
		}
		if d != nil {
			d.Close()
		}
		if !slices.Equal(told, c.want) {
			t.Errorf("%s: told %v, want %v", c.name, told, c.want)
		}
	}
}
