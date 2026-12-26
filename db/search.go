package db

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/liustack/sqlite/search"
)

// Tokenizer is how every search index cuts its text into words, and so how
// what is searched for is cut. Chinese is cut by a dictionary, a name in
// camelCase is also cut into its parts, and an English word is also kept by its
// stem, so that decide finds decided, after what has the word itself. An index
// made by other rules is made again: when this changes, each needs a new
// Migration with the statements of Index.
const Tokenizer = asTyped + " stem"

// asTyped cuts as Tokenizer does, and knows no stems: what is asked by it finds
// only the words themselves.
const asTyped = "chinese1 camelcase"

// Index gives the statements that make a search index again by Tokenizer.
// columns are those it covers of the table or view content, which holds the
// text. The triggers that keep it in step stay as they are.
func Index(table, columns, content string) []string {
	return []string{
		fmt.Sprintf(`DROP TABLE %s`, table),
		fmt.Sprintf(`CREATE VIRTUAL TABLE %s USING fts5(%s, content='%s', content_rowid='id', tokenize='%s')`, table, columns, content, Tokenizer),
		fmt.Sprintf(`INSERT INTO %[1]s (%[1]s) VALUES ('rebuild')`, table),
	}
}

// Level is where a row that search.Find found stands, the lower the closer: a
// closer Match, and within one every word as it was typed before another form of
// one. The scores compare only within a level, so whoever sorts the rows again
// does that inside it, or settings.json comes before setting.
func Level(m search.Match, stem bool) int {
	if stem {
		return 2*int(m) + 1
	}
	return 2 * int(m)
}

// AliasOnly tells which of the rows that search.Find put at Phrase or All do
// not have all the words of text in column col, their own text, so they were
// found by another column, the aliases. The index is asked for the words
// themselves or their stems in col alone: a row whose own text has them, even
// in another form, is not alias-only.
func AliasOnly(ctx context.Context, q search.Querier, table, col, text string, hits []search.Hit) (map[int64]bool, error) {
	out := map[int64]bool{}
	var ids []int64
	for _, h := range hits {
		if h.Match == search.Phrase || h.Match == search.All {
			out[h.RowID], ids = true, append(ids, h.RowID)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	expr, err := search.Expr(Tokenizer, text)
	if err != nil {
		return nil, err
	}
	list, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, fmt.Sprintf(`SELECT rowid FROM %[1]s WHERE %[1]s MATCH ? AND +rowid IN (SELECT value FROM json_each(?))`, table), col+" : ("+expr+")", string(list))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		delete(out, id)
	}
	return out, rows.Err()
}

// OtherForms tells which of the rows that search.Find found in a table for text
// have a word of it only in another form. Hit.Stem is of the row as a whole:
// for book flight it says so of "book flights, a flight" too, where both words
// stand, only not side by side. So the index is asked for the words themselves.
func OtherForms(ctx context.Context, q search.Querier, table, text string, hits []search.Hit) (map[int64]bool, error) {
	out := map[int64]bool{}
	var ids []int64
	for _, h := range hits {
		if h.Stem {
			out[h.RowID], ids = true, append(ids, h.RowID)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	expr, err := search.Expr(asTyped, text)
	if err != nil {
		return nil, err
	}
	list, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	// With the + the index is read once, and not once for each row.
	rows, err := q.QueryContext(ctx, fmt.Sprintf(`SELECT rowid FROM %[1]s WHERE %[1]s MATCH ? AND +rowid IN (SELECT value FROM json_each(?))`, table), expr, string(list))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		delete(out, id)
	}
	return out, rows.Err()
}
