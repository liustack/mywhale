package whale

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/liustack/mywhale/db"
)

// Migrations is the schema of this package, for db.Open.
var Migrations = []db.Migration{{ID: "whale/1-tables", Stmts: []string{
	// name_key is the name folded to one case: names are how whales are
	// told apart when one hands work to another. read_id is the newest
	// message of the main conversation the user has seen. The look_ columns
	// are a Look.
	//
	// name_by_user and duty_by_user say whether the name and the duty are
	// the user's. made_for is the key of what it was made for, the message it
	// began with or a proposal, so that it is made once. Empty for none.
	//
	// duty_kind is the kind of goal, see DutyKind, '' when it is not written
	// down. done_when is what shows it is done, or for a goal that is kept that
	// it holds, '' when nobody could say. counts_by_user says whether the kind
	// and done_when are the user's. reached_at is when the user said the goal
	// is reached, 0 while it is not. reached_by is the request they agreed to,
	// 0 when they chose it while archiving.
	`CREATE TABLE whales (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		name_key TEXT NOT NULL UNIQUE,
		duty TEXT NOT NULL,
		is_primary INTEGER NOT NULL,
		pinned INTEGER NOT NULL DEFAULT 0,
		hidden INTEGER NOT NULL DEFAULT 0,
		notify INTEGER NOT NULL DEFAULT 1,
		permission TEXT NOT NULL,
		position INTEGER NOT NULL,
		created_at INTEGER NOT NULL,
		read_id INTEGER NOT NULL DEFAULT 0,
		look_version INTEGER NOT NULL DEFAULT 0,
		look_seed TEXT NOT NULL DEFAULT '',
		look_sea TEXT NOT NULL DEFAULT '',
		name_by_user INTEGER NOT NULL DEFAULT 1,
		duty_by_user INTEGER NOT NULL DEFAULT 1,
		made_for TEXT NOT NULL DEFAULT '',
		duty_kind TEXT NOT NULL DEFAULT '',
		done_when TEXT NOT NULL DEFAULT '',
		counts_by_user INTEGER NOT NULL DEFAULT 0,
		reached_at INTEGER NOT NULL DEFAULT 0,
		reached_by INTEGER NOT NULL DEFAULT 0,
		model TEXT NOT NULL DEFAULT '',
		effort TEXT NOT NULL DEFAULT ''
	)`,
	`CREATE UNIQUE INDEX whales_one_primary ON whales (is_primary) WHERE is_primary = 1`,
	`CREATE UNIQUE INDEX whales_made_for ON whales (made_for) WHERE made_for <> ''`,
	`CREATE TABLE whale_folders (
		id INTEGER PRIMARY KEY,
		whale_id INTEGER NOT NULL,
		path TEXT NOT NULL
	)`,
	`CREATE INDEX whale_folders_whale ON whale_folders (whale_id)`,

	// card_id is named for what is left of its use, see Message.CardID.
	`CREATE TABLE messages (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		whale_id INTEGER NOT NULL,
		kind TEXT NOT NULL,
		body TEXT NOT NULL,
		ref INTEGER NOT NULL,
		data TEXT NOT NULL,
		state TEXT NOT NULL,
		segment_id INTEGER NOT NULL,
		card_id INTEGER NOT NULL,
		client_key TEXT NOT NULL,
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL,
		replaces INTEGER NOT NULL DEFAULT 0,
		replaced_by INTEGER NOT NULL DEFAULT 0
	)`,
	`CREATE INDEX messages_conversation ON messages (whale_id, card_id, id)`,
	`CREATE UNIQUE INDEX messages_client_key ON messages (whale_id, client_key) WHERE client_key <> ''`,
	// For Reconcile, which would otherwise read the whole history at start.
	`CREATE INDEX messages_unfinished ON messages (state) WHERE state IN ('sending', 'streaming')`,
	// This lets the filters of a search be answered from an index alone. The
	// driver runs them once for each statement it asks, and without the index
	// each run reads the whole table, text and all. The index starts with a
	// column that no other query narrows by, so that none of them takes it for
	// its own: filter names it.
	`CREATE INDEX messages_search ON messages (created_at, kind, whale_id, card_id)`,
	// For leaving out what the user rewrote, which is a few messages of all
	// there are.
	`CREATE INDEX messages_rewritten ON messages (replaced_by) WHERE replaced_by <> 0`,
	// For leaving out what was said while something was only tried out.
	`CREATE INDEX messages_trials ON messages (id) WHERE kind = 'trial'`,
	`CREATE TABLE message_attachments (
		id INTEGER PRIMARY KEY,
		message_id INTEGER NOT NULL,
		path TEXT NOT NULL,
		name TEXT NOT NULL,
		mime TEXT NOT NULL,
		size INTEGER NOT NULL,
		width INTEGER NOT NULL DEFAULT 0,
		height INTEGER NOT NULL DEFAULT 0
	)`,
	`CREATE INDEX message_attachments_message ON message_attachments (message_id)`,

	`CREATE TABLE segments (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		whale_id INTEGER NOT NULL,
		task_id INTEGER NOT NULL,
		session_id TEXT NOT NULL,
		started_at INTEGER NOT NULL,
		ended_at INTEGER,
		end_reason TEXT NOT NULL DEFAULT '',
		handoff TEXT NOT NULL DEFAULT '',
		used_tokens INTEGER NOT NULL DEFAULT 0,
		window_tokens INTEGER NOT NULL,
		handoff_at INTEGER NOT NULL DEFAULT 0
	)`,
	`CREATE INDEX segments_whale ON segments (whale_id)`,
	`CREATE UNIQUE INDEX segments_one_current ON segments (whale_id) WHERE task_id = 0 AND ended_at IS NULL`,
	`CREATE TABLE drafts (
		whale_id INTEGER PRIMARY KEY,
		body TEXT NOT NULL,
		updated_at INTEGER NOT NULL
	)`,

	// The search index covers what the view gives, so that a rebuild of the
	// index reads the same messages as the triggers write: what the user and
	// the whales said and handed over, once it is finished. A change of
	// db.Tokenizer makes it again with db.Index in a migration of its own.
	`CREATE VIEW searchable_messages AS SELECT id, body FROM messages
		WHERE kind IN ('user', 'whale', 'handoff') AND state <> 'streaming'`,
	fmt.Sprintf(`CREATE VIRTUAL TABLE message_search USING fts5(body,
		content='searchable_messages', content_rowid='id', tokenize='%s')`, db.Tokenizer),
	`CREATE TRIGGER message_search_insert AFTER INSERT ON messages
		WHEN new.kind IN ('user', 'whale', 'handoff') AND new.state <> 'streaming'
	BEGIN
		INSERT INTO message_search (rowid, body) VALUES (new.id, new.body);
	END`,
	`CREATE TRIGGER message_search_delete AFTER DELETE ON messages
		WHEN old.kind IN ('user', 'whale', 'handoff') AND old.state <> 'streaming'
	BEGIN
		INSERT INTO message_search (message_search, rowid, body) VALUES ('delete', old.id, old.body);
	END`,
	// A reply in progress is left alone until it is finished, and a change
	// of state that keeps the text does not write the index again.
	`CREATE TRIGGER message_search_update AFTER UPDATE OF body, state ON messages
		WHEN new.kind IN ('user', 'whale', 'handoff')
		AND (new.body <> old.body OR (old.state = 'streaming') <> (new.state = 'streaming'))
	BEGIN
		INSERT INTO message_search (message_search, rowid, body)
			SELECT 'delete', old.id, old.body WHERE old.state <> 'streaming';
		INSERT INTO message_search (rowid, body)
			SELECT new.id, new.body WHERE new.state <> 'streaming';
	END`,
}}, {ID: "whale/2-draft-files", Stmts: []string{
	// files is Draft.Files as JSON, '' for none.
	`ALTER TABLE drafts ADD COLUMN files TEXT NOT NULL DEFAULT ''`,
}}}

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
