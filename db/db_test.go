package db_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liustack/mywhale/db"
)

func TestOpenAppliesMigrationsInOrder(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "a.db")
	d, err := db.Open(ctx, path,
		db.Migration{ID: "t/1", Stmts: []string{`CREATE TABLE t (id INTEGER PRIMARY KEY, v TEXT)`}},
		db.Migration{ID: "t/2", Stmts: []string{
			`ALTER TABLE t ADD COLUMN w TEXT`,
			`INSERT INTO t (v, w) VALUES ('a', 'b')`,
		}},
	)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer d.Close()
	var w string
	if err := d.QueryRowContext(ctx, `SELECT w FROM t WHERE v = 'a'`).Scan(&w); err != nil {
		t.Fatalf("query: %v", err)
	}
	if w != "b" {
		t.Fatalf("w = %q, want b", w)
	}
}

func TestOpenAgainAppliesOnlyNewMigrations(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "a.db")
	first := db.Migration{ID: "t/1", Stmts: []string{
		`CREATE TABLE t (id INTEGER PRIMARY KEY, v TEXT)`,
		`INSERT INTO t (v) VALUES ('once')`,
	}}
	d, err := db.Open(ctx, path, first)
	if err != nil {
		t.Fatalf("first Open: %v", err)
	}
	d.Close()

	d, err = db.Open(ctx, path, first,
		db.Migration{ID: "t/2", Stmts: []string{`INSERT INTO t (v) VALUES ('second')`}})
	if err != nil {
		t.Fatalf("second Open: %v", err)
	}
	defer d.Close()
	var n int
	if err := d.QueryRowContext(ctx, `SELECT count(*) FROM t`).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 2 {
		t.Fatalf("rows = %d, want 2 (t/1 once, t/2 once)", n)
	}
}

func TestOpenFailingMigrationLeavesNothingBehind(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "a.db")
	_, err := db.Open(ctx, path,
		db.Migration{ID: "t/1", Stmts: []string{`CREATE TABLE t (id INTEGER PRIMARY KEY)`}},
		db.Migration{ID: "t/2", Stmts: []string{
			`CREATE TABLE half (id INTEGER PRIMARY KEY)`,
			`THIS IS NOT SQL`,
		}},
	)
	if err == nil {
		t.Fatal("Open succeeded, want an error from t/2")
	}
	if !strings.Contains(err.Error(), "t/2") {
		t.Fatalf("error %q does not name the migration t/2", err)
	}

	// The fixed list applies: t/1 stays applied, t/2 runs whole.
	d, err := db.Open(ctx, path,
		db.Migration{ID: "t/1", Stmts: []string{`CREATE TABLE t (id INTEGER PRIMARY KEY)`}},
		db.Migration{ID: "t/2", Stmts: []string{`CREATE TABLE half (id INTEGER PRIMARY KEY)`}},
	)
	if err != nil {
		t.Fatalf("Open after fix: %v (a half-applied t/2 would fail with table half already exists)", err)
	}
	d.Close()
}

func TestOpenRejectsDuplicateIDs(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "a.db")
	_, err := db.Open(ctx, path,
		db.Migration{ID: "t/1", Stmts: []string{`CREATE TABLE a (id INTEGER PRIMARY KEY)`}},
		db.Migration{ID: "t/1", Stmts: []string{`CREATE TABLE b (id INTEGER PRIMARY KEY)`}},
	)
	if err == nil || !strings.Contains(err.Error(), "t/1") {
		t.Fatalf("err = %v, want an error naming the duplicate t/1", err)
	}
}
