package memory

import (
	"fmt"

	"github.com/liustack/mywhale/db"
)

// Migrations make the tables of this package.
var Migrations = []db.Migration{{ID: "memory/1-tables", Stmts: []string{
	// AUTOINCREMENT: an id is never used again, so the message log, the
	// change log and the cursors of ChangesSince can hold on to it.
	//
	// A memory keeps, besides its text, the other ways the user may refer to
	// what it is about (aliases), so that a search in words the memory does
	// not use finds it all the same. job and full_text are how a job is done,
	// behind the one line that is in view, and what the job is called.
	`CREATE TABLE memories (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		whale_id INTEGER NOT NULL,
		kind TEXT NOT NULL,
		content TEXT NOT NULL,
		origin TEXT NOT NULL,
		message_id INTEGER NOT NULL,
		quote TEXT NOT NULL,
		resident INTEGER NOT NULL,
		confirmed INTEGER NOT NULL,
		importance INTEGER NOT NULL,
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL,
		superseded_by INTEGER NOT NULL,
		deleted_at INTEGER NOT NULL,
		aliases TEXT NOT NULL DEFAULT '',
		job TEXT NOT NULL DEFAULT '',
		full_text TEXT NOT NULL DEFAULT ''
	)`,
	`CREATE INDEX memories_owner ON memories (whale_id)`,
	`CREATE TABLE memory_batches (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		whale_id INTEGER NOT NULL,
		note TEXT NOT NULL,
		cause TEXT NOT NULL,
		undo_of INTEGER NOT NULL,
		created_at INTEGER NOT NULL
	)`,
	// whale_id is the owner of the memory, not of the batch. before and
	// after are the memory as JSON, before is NULL for a new one.
	`CREATE TABLE memory_changes (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		batch_id INTEGER NOT NULL,
		memory_id INTEGER NOT NULL,
		whale_id INTEGER NOT NULL,
		op TEXT NOT NULL,
		before TEXT,
		after TEXT NOT NULL,
		created_at INTEGER NOT NULL,
		by_whale INTEGER NOT NULL DEFAULT 0,
		by_task INTEGER NOT NULL DEFAULT 0
	)`,
	`CREATE INDEX memory_changes_batch ON memory_changes (batch_id)`,
	`CREATE INDEX memory_changes_owner ON memory_changes (whale_id, id)`,
	`CREATE INDEX memory_changes_memory ON memory_changes (memory_id, id)`,
	// The index covers the text and the aliases. It stays with the line: a
	// full text is opened, not found. A change of db.Tokenizer makes it again
	// with db.Index in a migration of its own. The trigger for updates fires
	// on a change of either column.
	fmt.Sprintf(`CREATE VIRTUAL TABLE memories_fts USING fts5(content, aliases,
		content='memories', content_rowid='id', tokenize='%s')`, db.Tokenizer),
	`CREATE TRIGGER memories_fts_insert AFTER INSERT ON memories BEGIN
		INSERT INTO memories_fts(rowid, content, aliases) VALUES (new.id, new.content, new.aliases);
	END`,
	`CREATE TRIGGER memories_fts_delete AFTER DELETE ON memories BEGIN
		INSERT INTO memories_fts(memories_fts, rowid, content, aliases) VALUES ('delete', old.id, old.content, old.aliases);
	END`,
	`CREATE TRIGGER memories_fts_update AFTER UPDATE OF content, aliases ON memories BEGIN
		INSERT INTO memories_fts(memories_fts, rowid, content, aliases) VALUES ('delete', old.id, old.content, old.aliases);
		INSERT INTO memories_fts(rowid, content, aliases) VALUES (new.id, new.content, new.aliases);
	END`,
	// How a job is done, which a whale suggested, see Offer.
	`CREATE TABLE memory_offers (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		whale_id INTEGER NOT NULL,
		owner_id INTEGER NOT NULL,
		job TEXT NOT NULL,
		content TEXT NOT NULL,
		full_text TEXT NOT NULL,
		aliases TEXT NOT NULL,
		replaces INTEGER NOT NULL,
		was_content TEXT NOT NULL,
		was_full TEXT NOT NULL,
		outside INTEGER NOT NULL,
		message_id INTEGER NOT NULL,
		status TEXT NOT NULL,
		memory_id INTEGER NOT NULL,
		change_id INTEGER NOT NULL,
		created_at INTEGER NOT NULL
	)`,
	`CREATE INDEX memory_offers_whale ON memory_offers (whale_id, status)`,
}}}
