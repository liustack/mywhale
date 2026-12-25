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
const (
	Tokenizer = wordsAsTyped + " stem"
	// wordsAsTyped asks an index of Tokenizer for the words themselves.
	wordsAsTyped = "chinese1 camelcase"
)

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

// Levels gives the level of each row that search.Find found for text in an
// index, by its number. A lower one is closer: a closer Match, and within one
// every word as it was typed before another form of one. Find puts the rows in
// this order and its scores do not show it, so whoever sorts them again does
// that within a level, or settings.json comes before setting.
func Levels(ctx context.Context, q search.Querier, table, text string, rows []search.Hit) (map[int64]int, error) {
	forms, err := search.Expr(Tokenizer, text)
	if err != nil {
		return nil, err
	}
	typed, err := search.Expr(wordsAsTyped, text)
	if err != nil {
		return nil, err
	}
	levels := make(map[int64]int, len(rows))
	ids := make([]int64, len(rows))
	for i, r := range rows {
		ids[i], levels[r.RowID] = r.RowID, 2*int(r.Match)
	}
	if typed == forms || len(rows) == 0 {
		return levels, nil // no word of it has other forms
	}
	list, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	// With the + the index is read once, and not once for each row.
	found, err := q.QueryContext(ctx, fmt.Sprintf(`SELECT rowid FROM %[1]s WHERE %[1]s MATCH ? AND +rowid IN (SELECT value FROM json_each(?))`, table), typed, string(list))
	if err != nil {
		return nil, err
	}
	defer found.Close()
	for found.Next() {
		var id int64
		if err := found.Scan(&id); err != nil {
			return nil, err
		}
		levels[id]--
	}
	return levels, found.Err()
}
