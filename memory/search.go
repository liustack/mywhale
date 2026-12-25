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
	Memory Memory
	Match  search.Match
}

// Search finds what a whale can see, its own memories and the profile, leaving
// out deleted and replaced ones. A closer match comes first, then the words as
// they were typed before another form of one, then Score.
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
		Table: "memories_fts", Text: text, In: in, Args: args, Limit: math.MaxInt32,
	})
	if err != nil {
		return nil, err
	}
	level, err := db.Levels(ctx, s.db, "memories_fts", text, found)
	if err != nil {
		return nil, err
	}
	now := s.now()
	hits := make([]Hit, 0, len(found))
	score := make(map[int64]float64, len(found))
	// The driver's scores compare only within a level, so relevance is the
	// share of the best score of the same one.
	best := map[int]float64{}
	for _, f := range found {
		best[level[f.RowID]] = max(best[level[f.RowID]], f.Score)
	}
	for _, f := range found {
		// One by one: the set of whale memories is small.
		m, err := get(ctx, s.db, f.RowID)
		if err != nil {
			return nil, err
		}
		hits = append(hits, Hit{m, f.Match})
		score[m.ID] = Score(Signals{
			Relevance: f.Score / best[level[m.ID]], Importance: m.Importance, Age: now.Sub(m.UpdatedAt),
		}, s.cfg.HalfLife)
	}
	// Stable: equal scores keep the order of the driver.
	slices.SortStableFunc(hits, func(a, b Hit) int {
		return cmp.Or(cmp.Compare(level[a.Memory.ID], level[b.Memory.ID]), cmp.Compare(score[b.Memory.ID], score[a.Memory.ID]))
	})
	return hits, nil
}
