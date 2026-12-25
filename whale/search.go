package whale

import (
	"cmp"
	"context"
	"database/sql"
	"math"
	"slices"
	"strings"
	"time"

	_ "github.com/liustack/sqlite/chinese" // the dictionary of chinese1
	"github.com/liustack/sqlite/search"

	"github.com/liustack/mywhale/db"
)

// searchTokenizer is the tokenizer of message_search.
const searchTokenizer = "chinese1 camelcase"

// snippetRunes is about how long the text shown with a result is.
const snippetRunes = 80

// searchMigration is on its own: the index is made again when the tokenizer
// gets new options. What it covers is what the view gives, so that
// a rebuild of the index reads the same messages as the triggers write: what
// the user and the whales said and handed over, once it is finished.
var searchMigration = db.Migration{ID: "whale/0004-search", Stmts: []string{
	`CREATE VIEW searchable_messages AS SELECT id, body FROM messages
		WHERE kind IN ('user', 'whale', 'handoff') AND state <> 'streaming'`,
	`CREATE VIRTUAL TABLE message_search USING fts5(body,
		content='searchable_messages', content_rowid='id', tokenize='chinese1')`,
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
	`INSERT INTO message_search (message_search) VALUES ('rebuild')`,
}}

// camelCaseMigration makes the index again, so that the parts of a name in
// camelCase are found too. The triggers stay as they are.
var camelCaseMigration = db.Migration{ID: "whale/0009-search-camelcase", Stmts: []string{
	`DROP TABLE message_search`,
	`CREATE VIRTUAL TABLE message_search USING fts5(body,
		content='searchable_messages', content_rowid='id', tokenize='chinese1 camelcase')`,
	`INSERT INTO message_search (message_search) VALUES ('rebuild')`,
}}

// filterIndexMigration lets the filters of a search be answered from an index
// alone. The driver runs them once for each statement it asks, and without the
// index each run reads the whole table, text and all. The index starts with a
// column that no other query narrows by, so that none of them takes it for its
// own: filter names it.
var filterIndexMigration = db.Migration{ID: "whale/0010-search-filter", Stmts: []string{
	`CREATE INDEX messages_search ON messages (created_at, kind, whale_id, thread_id)`,
}}

// SearchQuery says what to look for. The filters left zero allow everything.
type SearchQuery struct {
	Text    string // as the user typed it
	WhaleID int64
	Kinds   []Kind
	Since   time.Time // included
	Until   time.Time // not included
	View    *View     // for a whale that looks something up, nil for the user
	Limit   int       // above 0
	Offset  int
}

// SearchResult is a message found.
type SearchResult struct {
	Message Message
	Match   search.Match // how close it is
	Snippet []search.Part
}

// Search gives the messages that fit the text: the closest level of match
// first, the newest first inside a level.
func (s *Store) Search(ctx context.Context, q SearchQuery) ([]SearchResult, error) {
	if q.Limit <= 0 || q.Offset < 0 {
		return nil, ErrBadLimit
	}
	var out []SearchResult
	err := s.read(ctx, func(tx *sql.Tx) error {
		in, args := q.filter()
		// Find orders a level by relevance, so all of it is read and put
		// in order of time here: the number of a message grows with time.
		hits, err := search.Find(ctx, tx, search.Query{
			Table: "message_search", Text: q.Text, In: in, Args: args, Limit: math.MaxInt32,
		})
		if err != nil {
			return err
		}
		slices.SortFunc(hits, func(a, b search.Hit) int {
			return cmp.Or(cmp.Compare(a.Match, b.Match), cmp.Compare(b.RowID, a.RowID))
		})
		hits = hits[min(q.Offset, len(hits)):]
		for _, h := range hits[:min(q.Limit, len(hits))] {
			m, err := getMessage(ctx, tx, h.RowID)
			if err != nil {
				return err
			}
			parts, err := search.Snippet(searchTokenizer, m.Body, q.Text, snippetRunes)
			if err != nil {
				return err
			}
			out = append(out, SearchResult{Message: m, Match: h.Match, Snippet: parts})
		}
		return nil
	})
	return out, err
}

// filter gives the SELECT of the messages allowed, and its arguments.
func (q SearchQuery) filter() (string, []any) {
	var where []string
	var args []any
	if q.WhaleID != 0 {
		where, args = append(where, "whale_id = ?"), append(args, q.WhaleID)
	}
	if len(q.Kinds) > 0 {
		where = append(where, "kind IN (?"+strings.Repeat(", ?", len(q.Kinds)-1)+")")
		for _, k := range q.Kinds {
			args = append(args, k)
		}
	}
	if !q.Since.IsZero() {
		where, args = append(where, "created_at >= ?"), append(args, q.Since.UnixMilli())
	}
	if !q.Until.IsZero() {
		where, args = append(where, "created_at < ?"), append(args, q.Until.UnixMilli())
	}
	if q.View != nil {
		cond, more := q.View.where()
		where, args = append(where, cond), append(args, more...)
	}
	if len(where) == 0 {
		return "", nil
	}
	return "SELECT id FROM messages INDEXED BY messages_search WHERE " + strings.Join(where, " AND "), args
}
