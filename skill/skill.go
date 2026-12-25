// Package skill keeps the skills: ways of doing something the user wants done
// the same way again. It owns their text and files, which whale has which one
// switched on, the drafts made from a stretch of conversation, and how a skill
// looks on disk for dsh.
//
// A skill on disk follows the open Agent Skills format: a folder with the name
// of the skill, SKILL.md in it, and any other files next to that.
//
// The package does not write drafts itself, does not talk to dsh and does not
// choose where the files go: the engine asks the model, and hands in the
// folder. It does not know whales or messages beyond their numbers.
package skill

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/liustack/mywhale/db"
)

var (
	ErrNotFound   = errors.New("skill: no such skill or draft")
	ErrContent    = errors.New("skill: this cannot be a skill")
	ErrNameTaken  = errors.New("skill: another skill has this name")
	ErrSource     = errors.New("skill: a draft comes from a stretch of one whale's conversation")
	ErrDraftState = errors.New("skill: the state of the draft does not allow this")
	ErrChanged    = errors.New("skill: the skill was changed after the draft was started")
	ErrForeign    = errors.New("skill: the folder holds something of this name that is not ours")
)

// Migrations make the tables of this package.
var Migrations = []db.Migration{
	{ID: "skill/0001-tables", Stmts: []string{
		// AUTOINCREMENT: the number of a deleted skill is not used again.
		`CREATE TABLE skills (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL UNIQUE,
			title TEXT NOT NULL,
			description TEXT NOT NULL,
			body TEXT NOT NULL,
			everyone INTEGER NOT NULL,
			source_whale_id INTEGER NOT NULL,
			source_thread_id INTEGER NOT NULL,
			source_from_id INTEGER NOT NULL,
			source_to_id INTEGER NOT NULL,
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE TABLE skill_files (
			skill_id INTEGER NOT NULL,
			path TEXT NOT NULL,
			content BLOB NOT NULL,
			PRIMARY KEY (skill_id, path)
		) WITHOUT ROWID`,
		// A row only where a whale's own switch was set.
		`CREATE TABLE skill_switches (
			skill_id INTEGER NOT NULL,
			whale_id INTEGER NOT NULL,
			enabled INTEGER NOT NULL,
			PRIMARY KEY (skill_id, whale_id)
		) WITHOUT ROWID`,
		// revision is updated_at of the skill to improve when the draft was
		// started.
		`CREATE TABLE skill_drafts (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			whale_id INTEGER NOT NULL,
			thread_id INTEGER NOT NULL,
			from_id INTEGER NOT NULL,
			to_id INTEGER NOT NULL,
			hint TEXT NOT NULL,
			skill_id INTEGER NOT NULL,
			revision INTEGER NOT NULL,
			state TEXT NOT NULL,
			content TEXT NOT NULL,
			problem TEXT NOT NULL,
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		)`,
	}},
	// On its own: a change of tokenizer options means building it again.
	{ID: "skill/0002-search", Stmts: []string{
		`CREATE VIRTUAL TABLE skills_fts USING fts5(title, name, description, body,
			content='skills', content_rowid='id', tokenize='chinese1')`,
		`CREATE TRIGGER skills_fts_insert AFTER INSERT ON skills BEGIN
			INSERT INTO skills_fts(rowid, title, name, description, body)
				VALUES (new.id, new.title, new.name, new.description, new.body);
		END`,
		`CREATE TRIGGER skills_fts_delete AFTER DELETE ON skills BEGIN
			INSERT INTO skills_fts(skills_fts, rowid, title, name, description, body)
				VALUES ('delete', old.id, old.title, old.name, old.description, old.body);
		END`,
		`CREATE TRIGGER skills_fts_update AFTER UPDATE OF title, name, description, body ON skills BEGIN
			INSERT INTO skills_fts(skills_fts, rowid, title, name, description, body)
				VALUES ('delete', old.id, old.title, old.name, old.description, old.body);
			INSERT INTO skills_fts(rowid, title, name, description, body)
				VALUES (new.id, new.title, new.name, new.description, new.body);
		END`,
	}},
	// The index again, so that the parts of a name in camelCase are found
	// too. The triggers stay as they are.
	{ID: "skill/0003-search-camelcase", Stmts: []string{
		`DROP TABLE skills_fts`,
		`CREATE VIRTUAL TABLE skills_fts USING fts5(title, name, description, body,
			content='skills', content_rowid='id', tokenize='chinese1 camelcase')`,
		`INSERT INTO skills_fts(skills_fts) VALUES ('rebuild')`,
	}},
	// What was said in threads is gone, so a draft from there has lost its
	// source, and a skill has nothing to show for one.
	{ID: "skill/0004-no-threads", Stmts: []string{
		`DELETE FROM skill_drafts WHERE thread_id <> 0`,
		`ALTER TABLE skill_drafts DROP COLUMN thread_id`,
		`UPDATE skills SET source_from_id = 0, source_to_id = 0 WHERE source_thread_id <> 0`,
		`ALTER TABLE skills DROP COLUMN source_thread_id`,
	}},
	// The index again, so that decide finds decided too.
	{ID: "skill/0005-search-stem", Stmts: db.Index("skills_fts", "title, name, description, body", "skills")},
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
	if err == nil && n == 0 {
		return missing
	}
	return err
}
