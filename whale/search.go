package whale

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"time"

	_ "github.com/liustack/sqlite/chinese" // the dictionary of chinese1
	"github.com/liustack/sqlite/search"

	"github.com/liustack/mywhale/db"
)

// snippetRunes is about how long the text shown with a result is, unless more
// is asked for.
const snippetRunes = 80

// SearchQuery says what to look for. The filters left zero allow everything but
// what a whale said in a trial: there it tells of what it would have done, which
// nobody is to find later and take for done.
type SearchQuery struct {
	Text    string // as the user typed it
	WhaleID int64
	Kinds   []Kind
	Since   time.Time // included
	Until   time.Time // not included
	// Best puts the message that fits best first inside a level of match, and
	// not the newest. Of two that fit about as well the newer one comes first.
	Best bool
	// Current leaves out what the user has rewritten since.
	Current bool
	Without []int64 // messages to leave out
	Limit   int     // above 0
	Offset  int
	// Excerpt is about how many characters of a message Snippet gives, 0 for as
	// many as fit a line of a list.
	Excerpt int
}

// SearchResult is a message found.
type SearchResult struct {
	Message Message
	Match   search.Match // how close it is
	// OtherForm says it has all the words, but one or more only in another form.
	OtherForm bool
	// Snippet is the part of it that fits best, or all of a message no longer
	// than that.
	Snippet []search.Part
}

// Search gives the messages that fit the text: the closest level of match
// first, and inside a level the newest, or the best with SearchQuery.Best.
func (s *Store) Search(ctx context.Context, q SearchQuery) ([]SearchResult, error) {
	if q.Limit <= 0 || q.Offset < 0 {
		return nil, ErrBadLimit
	}
	var out []SearchResult
	err := s.read(ctx, func(tx *sql.Tx) error {
		in, args := q.filter()
		// The number of a message grows with time, so the newest of a level
		// is the one with the largest.
		order, limit, offset := search.Newest, q.Limit, q.Offset
		if q.Best {
			order, limit, offset = search.Best, max(pool, q.Offset+q.Limit), 0
		}
		hits, err := search.Find(ctx, tx, search.Query{
			Table: "message_search", Text: q.Text, In: in, Args: args,
			Order: order, Limit: limit, Offset: offset, CountWords: q.Best,
		})
		if err != nil {
			return err
		}
		if q.Best {
			if err := s.weighAge(ctx, tx, hits); err != nil {
				return err
			}
			hits = hits[min(q.Offset, len(hits)):min(q.Offset+q.Limit, len(hits))]
		}
		other, err := db.OtherForms(ctx, tx, "message_search", q.Text, hits)
		if err != nil {
			return err
		}
		for _, h := range hits {
			m, err := getMessage(ctx, tx, h.RowID)
			if err != nil {
				return err
			}
			parts, err := search.Snippet(db.Tokenizer, m.Body, q.Text, cmp.Or(q.Excerpt, snippetRunes))
			if err != nil {
				return err
			}
			out = append(out, SearchResult{Message: m, Match: h.Match, OtherForm: other[h.RowID], Snippet: parts})
		}
		return nil
	})
	return out, err
}

const (
	// pool is how many of the best messages are put in order with their age.
	pool = 200
	// A new message counts this share of the best score of its level more than
	// an old one, and half of that at the half-life. It is little, as the user
	// asks for old things as well. memory.Score weighs the two the same.
	recency  = 0.25
	halfLife = 30 * 24 * time.Hour
	// A message of more characters is a long one, see lone.
	long = 300
)

// weighAge puts the hits of each level in order by how well they fit and how
// new they are.
func (s *Store) weighAge(ctx context.Context, tx *sql.Tx, hits []search.Hit) error {
	ids := make([]int64, len(hits))
	best := map[int]float64{}
	for i, h := range hits {
		l := db.Level(h.Match, h.Stem)
		ids[i], best[l] = h.RowID, max(best[l], h.Score)
	}
	list, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, created_at, length(body) > ? FROM messages WHERE id IN (SELECT value FROM json_each(?))`, long, string(list))
	if err != nil {
		return err
	}
	defer rows.Close()
	bonus := make(map[int64]float64, len(hits))
	isLong := map[int64]bool{}
	now := s.now()
	for rows.Next() {
		var id, at int64
		var l bool
		if err := rows.Scan(&id, &at, &l); err != nil {
			return err
		}
		isLong[id] = l
		// The wall clock can be set back.
		age := max(0, now.Sub(time.UnixMilli(at)))
		bonus[id] = recency * math.Pow(0.5, float64(age)/float64(halfLife))
	}
	if err := rows.Err(); err != nil {
		return err
	}
	one := lone(hits, isLong)
	weight := func(h search.Hit) float64 {
		if h.RowID == one {
			return 1 + recency // as the best and newest of its level
		}
		return h.Score/best[db.Level(h.Match, h.Stem)] + bonus[h.RowID]
	}
	slices.SortStableFunc(hits, func(a, b search.Hit) int {
		return cmp.Or(cmp.Compare(db.Level(a.Match, a.Stem), db.Level(b.Match, b.Stem)), cmp.Compare(weight(b), weight(a)))
	})
	return nil
}

// lone gives the one long message that no other long one matches in how many of
// the words it has, and no short one beats, or 0. Of those with only some of the
// words BM25 puts the long ones last, even one that has two of three where the
// short ones have one. When several long ones have as many it says little of
// each, and they would take the places of short ones, so they stay where they
// are.
func lone(hits []search.Hit, isLong map[int64]bool) int64 {
	most := 2 // a single word says nothing
	for _, h := range hits {
		if h.Match == search.Some {
			most = max(most, h.Matched, (h.Words+1)/2)
		}
	}
	var one int64
	for _, h := range hits {
		if h.Match != search.Some || !isLong[h.RowID] || h.Matched < most {
			continue
		}
		if one != 0 {
			return 0
		}
		one = h.RowID
	}
	return one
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
	if len(q.Without) > 0 {
		where = append(where, "id NOT IN (?"+strings.Repeat(", ?", len(q.Without)-1)+")")
		for _, id := range q.Without {
			args = append(args, id)
		}
	}
	if q.Current {
		where = append(where, "id NOT IN (SELECT id FROM messages WHERE replaced_by <> 0)")
	}
	where = append(where, "card_id NOT IN (SELECT id FROM messages WHERE kind = 'trial')")
	return "SELECT id FROM messages INDEXED BY messages_search WHERE " + strings.Join(where, " AND "), args
}
