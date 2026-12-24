// Package db opens the application's SQLite database and brings its schema
// up to date.
//
// Each business package owns its tables and hands its migrations to Open.
// A migration runs once: its ID is recorded in the table schema_migrations
// in the same transaction as its statements, so a migration that fails
// leaves nothing behind and runs whole the next time.
package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/liustack/sqlite"
)

// Migration is one step of the schema. ID never changes once released, and
// neither do Stmts: a change to the schema is a new Migration.
type Migration struct {
	ID    string
	Stmts []string
}

// Open opens the database at path and applies, in the order given, the
// migrations that have not been applied to it yet.
func Open(ctx context.Context, path string, migrations ...Migration) (*sql.DB, error) {
	seen := make(map[string]bool, len(migrations))
	for _, m := range migrations {
		if seen[m.ID] {
			return nil, fmt.Errorf("db: migration %s is listed twice", m.ID)
		}
		seen[m.ID] = true
	}

	d, err := sqlite.Open(path)
	if err != nil {
		return nil, fmt.Errorf("db: open %s: %w", path, err)
	}
	if err := migrate(ctx, d, migrations); err != nil {
		d.Close()
		return nil, err
	}
	return d, nil
}

func migrate(ctx context.Context, d *sql.DB, migrations []Migration) error {
	if _, err := d.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		id TEXT PRIMARY KEY,
		applied_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
	)`); err != nil {
		return fmt.Errorf("db: create schema_migrations: %w", err)
	}
	for _, m := range migrations {
		if err := apply(ctx, d, m); err != nil {
			return fmt.Errorf("db: migration %s: %w", m.ID, err)
		}
	}
	return nil
}

func apply(ctx context.Context, d *sql.DB, m Migration) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var done int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM schema_migrations WHERE id = ?`, m.ID).Scan(&done); err != nil {
		return err
	}
	if done == 1 {
		return nil
	}
	for _, stmt := range m.Stmts {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (id) VALUES (?)`, m.ID); err != nil {
		return err
	}
	return tx.Commit()
}
