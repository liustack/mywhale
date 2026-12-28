package memory

import (
	"fmt"

	"github.com/liustack/mywhale/db"
)

// Migrations make the tables of this package.
var Migrations = []db.Migration{
	{ID: "memory/0001-tables", Stmts: []string{
		// AUTOINCREMENT: an id is never used again, so the message log, the
		// change log and the cursors of ChangesSince can hold on to it.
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
			embedding_model TEXT,
			embedding_dim INTEGER,
			embedding BLOB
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
			created_at INTEGER NOT NULL
		)`,
		`CREATE INDEX memory_changes_batch ON memory_changes (batch_id)`,
		`CREATE INDEX memory_changes_owner ON memory_changes (whale_id, id)`,
		`CREATE INDEX memory_changes_memory ON memory_changes (memory_id, id)`,
	}},
	// On its own: a change of tokenizer options means building it again.
	{ID: "memory/0002-search", Stmts: []string{
		`CREATE VIRTUAL TABLE memories_fts USING fts5(content,
			content='memories', content_rowid='id', tokenize='chinese1')`,
		`CREATE TRIGGER memories_fts_insert AFTER INSERT ON memories BEGIN
			INSERT INTO memories_fts(rowid, content) VALUES (new.id, new.content);
		END`,
		`CREATE TRIGGER memories_fts_delete AFTER DELETE ON memories BEGIN
			INSERT INTO memories_fts(memories_fts, rowid, content) VALUES ('delete', old.id, old.content);
		END`,
		`CREATE TRIGGER memories_fts_update AFTER UPDATE OF content ON memories BEGIN
			INSERT INTO memories_fts(memories_fts, rowid, content) VALUES ('delete', old.id, old.content);
			INSERT INTO memories_fts(rowid, content) VALUES (new.id, new.content);
		END`,
		`INSERT INTO memories_fts(memories_fts) VALUES ('rebuild')`,
	}},
	{ID: "memory/0003-change-actor", Stmts: []string{
		`ALTER TABLE memory_changes ADD COLUMN by_whale INTEGER NOT NULL DEFAULT 0`,
	}},
	{ID: "memory/0004-change-task", Stmts: []string{
		`ALTER TABLE memory_changes ADD COLUMN by_task INTEGER NOT NULL DEFAULT 0`,
	}},
	{ID: "memory/0005-change-thread", Stmts: []string{
		`ALTER TABLE memory_changes ADD COLUMN by_thread INTEGER NOT NULL DEFAULT 0`,
	}},
	// The index again, so that the parts of a name in camelCase are found
	// too. The triggers stay as they are.
	{ID: "memory/0006-search-camelcase", Stmts: []string{
		`DROP TABLE memories_fts`,
		`CREATE VIRTUAL TABLE memories_fts USING fts5(content,
			content='memories', content_rowid='id', tokenize='chinese1 camelcase')`,
		`INSERT INTO memories_fts(memories_fts) VALUES ('rebuild')`,
	}},
	{ID: "memory/0007-no-threads", Stmts: []string{
		`ALTER TABLE memory_changes DROP COLUMN by_thread`,
	}},
	// The index again, so that decide finds decided too.
	{ID: "memory/0008-search-stem", Stmts: db.Index("memories_fts", "content", "memories")},
	// A memory keeps, besides its text, the other ways the user may refer to
	// what it is about (aliases), so that a search in words the memory does not
	// use finds it all the same. The index covers both columns. The empty
	// embedding columns of 0001, left from when vectors were still an option, go
	// now. The triggers are made again for the second column, the one that
	// updates on a change of either.
	{ID: "memory/0009-aliases", Stmts: []string{
		`DROP TRIGGER memories_fts_insert`,
		`DROP TRIGGER memories_fts_delete`,
		`DROP TRIGGER memories_fts_update`,
		`DROP TABLE memories_fts`,
		`ALTER TABLE memories ADD COLUMN aliases TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE memories DROP COLUMN embedding`,
		`ALTER TABLE memories DROP COLUMN embedding_dim`,
		`ALTER TABLE memories DROP COLUMN embedding_model`,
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
		`INSERT INTO memories_fts(memories_fts) VALUES ('rebuild')`,
	}},
	// How a job is done, behind the one line that is in view, and what the job
	// is called. The index stays with the line: a full text is opened, not found.
	{ID: "memory/0010-full", Stmts: []string{
		`ALTER TABLE memories ADD COLUMN job TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE memories ADD COLUMN full_text TEXT NOT NULL DEFAULT ''`,
	}},
	// How a job is done, which a whale suggested, see Offer.
	{ID: "memory/0011-offers", Stmts: []string{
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
	}},
}
