package db

import (
	"fmt"

	"github.com/liustack/sqlite/search"
)

// Tokenizer is how every search index cuts its text into words, and so how
// what is searched for is cut. Chinese is cut by a dictionary, a name in
// camelCase is also cut into its parts, and an English word is also kept by its
// stem, so that decide finds decided, after what has the word itself. An index
// made by other rules is made again: when this changes, each needs a new
// Migration with the statements of Index.
const Tokenizer = "chinese1 camelcase stem"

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
