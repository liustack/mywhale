package memory

import (
	"cmp"
	"context"
	"math"
	"slices"

	"github.com/liustack/sqlite/search"
	// The dictionary of the tokenizer chinese1.
	_ "github.com/liustack/sqlite/chinese"

	"github.com/liustack/mywhale/db"
)

// Hit is a memory found.
type Hit struct {
	Memory    Memory
	Match     search.Match
	OtherForm bool // it has all the words, but one or more only in another form
	ByAlias   bool // it has all the words only in its aliases, not its own text
}

// aliasWeight has a word in the aliases count for less than one in the memory
// itself, so a memory found only by an alias comes after one found by its text.
var aliasWeight = []float64{1, 0.5}

// Search finds what a whale can see, its own memories and the profile, leaving
// out deleted and replaced ones. A closer match comes first, then the words as
// they were typed before another form of one, then Score. A memory found only
// by its aliases comes after every one with the words in its own text.
// A limit of 0 gives all.
func (s *Store) Search(ctx context.Context, whaleID int64, query string, limit int) ([]Hit, error) {
	hits, err := s.find(ctx, query,
		`SELECT id FROM memories WHERE whale_id IN (0, ?) AND `+active, whaleID)
	if err != nil {
		return nil, err
	}
	if limit > 0 && len(hits) > limit {
		hits = hits[:limit]
	}
	return hits, nil
}

// find ranks all the memories that fit the text among those in selects.
func (s *Store) find(ctx context.Context, text, in string, args ...any) ([]Hit, error) {
	// All of them: the driver's order within a tier is not ours, so a short
	// page from it could miss the best.
	found, err := search.Find(ctx, s.db, search.Query{
		Table: "memories_fts", Text: text, In: in, Args: args, Weights: aliasWeight, Limit: math.MaxInt32,
	})
	if err != nil {
		return nil, err
	}
	other, err := db.OtherForms(ctx, s.db, "memories_fts", text, found)
	if err != nil {
		return nil, err
	}
	byAlias, err := db.AliasOnly(ctx, s.db, "memories_fts", "content", text, found)
	if err != nil {
		return nil, err
	}
	now := s.now()
	hits := make([]Hit, 0, len(found))
	score := make(map[int64]float64, len(found))
	// The driver's scores compare only within a level, so relevance is the
	// share of the best score of the same one.
	best, level := map[int]float64{}, map[int64]int{}
	for _, f := range found {
		l := rank(f.Match, f.Stem, byAlias[f.RowID])
		level[f.RowID], best[l] = l, max(best[l], f.Score)
	}
	for _, f := range found {
		// One by one: the set of whale memories is small.
		m, err := get(ctx, s.db, f.RowID)
		if err != nil {
			return nil, err
		}
		hits = append(hits, Hit{m, f.Match, other[f.RowID], byAlias[f.RowID]})
		score[m.ID] = Score(Signals{
			Relevance: f.Score / best[level[f.RowID]], Importance: m.Importance, Age: now.Sub(m.UpdatedAt),
		}, s.cfg.HalfLife)
	}
	// Stable: equal scores keep the order of the driver.
	slices.SortStableFunc(hits, func(a, b Hit) int {
		return cmp.Or(cmp.Compare(level[a.Memory.ID], level[b.Memory.ID]), cmp.Compare(score[b.Memory.ID], score[a.Memory.ID]))
	})
	return hits, nil
}

// rank is where a hit stands, the lower the closer: its db.Level, and what has
// the words only in its aliases after every memory that has them in its own
// text, however important or new, and before those with only some of them.
func rank(m search.Match, stem, byAlias bool) int {
	if byAlias {
		return 2*db.Level(search.All, true) + 1
	}
	return 2 * db.Level(m, stem)
}

// maxNear is the most memories Near gives.
const maxNear = 3

// Near finds the memories of an owner that have at least half of the words of a
// text, those with the most of them first: what a new one may take the place of.
// Nearly all memories share a word like 的 with it, which says nothing.
func (s *Store) Near(ctx context.Context, owner int64, text string) ([]Memory, error) {
	found, err := search.Find(ctx, s.db, search.Query{
		Table: "memories_fts", Text: text, Limit: math.MaxInt32, CountWords: true,
		In: `SELECT id FROM memories WHERE whale_id = ? AND ` + active, Args: []any{owner},
	})
	if err != nil {
		return nil, err
	}
	found = slices.DeleteFunc(found, func(h search.Hit) bool { return 2*h.Matched < h.Words })
	slices.SortStableFunc(found, func(a, b search.Hit) int { return cmp.Compare(b.Matched, a.Matched) })
	var near []Memory
	for _, h := range found[:min(len(found), maxNear)] {
		m, err := get(ctx, s.db, h.RowID)
		if err != nil {
			return nil, err
		}
		near = append(near, m)
	}
	return near, nil
}
