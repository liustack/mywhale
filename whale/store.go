package whale

import (
	"context"
	"database/sql"
	"time"

	"github.com/liustack/mywhale/db"
)

// Migrations is the schema of this package, for db.Open.
var Migrations = []db.Migration{
	whalesMigration,
	messagesMigration,
	segmentsMigration,
	searchMigration,
	threadsMigration,
	replacedMigration,
	handoffMigration,
	lookMigration,
	camelCaseMigration,
	filterIndexMigration,
	matterMigration,
	noThreadsMigration,
	cardMigration,
	rewrittenIndexMigration,
	stemMigration,
	shapeMigration,
	goalMigration,
	primaryGoalMigration,
	trialsIndexMigration,
	modelMigration,
}

// Store reads and writes the tables of this package.
type Store struct {
	db  *sql.DB
	now func() time.Time
}

// NewStore takes a database opened with Migrations, and the clock.
func NewStore(d *sql.DB, now func() time.Time) *Store {
	return &Store{db: d, now: now}
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// write runs f in one transaction. The driver takes the write lock at BEGIN,
// so what f reads cannot change before it writes.
func (s *Store) write(ctx context.Context, f func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// read runs f on one snapshot of the database, without the write lock.
func (s *Store) read(ctx context.Context, f func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	return f(tx)
}

// affectOne turns a statement that changed no row into the error missing.
func affectOne(res sql.Result, err error, missing error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return missing
	}
	return nil
}
