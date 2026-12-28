package memory

import (
	"context"
	"database/sql"
	"slices"
)

// Filter narrows List. The zero Filter keeps every memory not deleted.
type Filter struct {
	Kind     Kind   // empty for any
	Origin   Origin // empty for any
	Resident *bool  // nil for any
	Query    string // empty for no search
	Deleted  bool   // the deleted ones in place of the others
}

// List returns the memories of one owner for the interface, replaced ones
// included. They come newest first, or best first when there is a Query.
func (s *Store) List(ctx context.Context, owner int64, f Filter) ([]Memory, error) {
	var all []Memory
	if f.Query == "" {
		var err error
		if all, err = list(ctx, s.db, `WHERE whale_id = ? ORDER BY id DESC`, owner); err != nil {
			return nil, err
		}
	} else {
		hits, err := s.find(ctx, f.Query, `SELECT id FROM memories WHERE whale_id = ?`, owner)
		if err != nil {
			return nil, err
		}
		for _, h := range hits {
			all = append(all, h.Memory)
		}
	}
	return slices.DeleteFunc(all, func(m Memory) bool {
		return m.DeletedAt.IsZero() == f.Deleted ||
			f.Kind != "" && m.Kind != f.Kind ||
			f.Origin != "" && m.Origin != f.Origin ||
			f.Resident != nil && m.Resident != *f.Resident
	}), nil
}

// DeleteWhale removes a whale's memories and their record for good, inside the
// transaction that removes the whale. The profile stays, and so does the
// record of what this whale changed in it.
func (s *Store) DeleteWhale(ctx context.Context, tx *sql.Tx, whaleID int64) error {
	if whaleID == Profile {
		return ErrProfile
	}
	for _, stmt := range []string{
		// First the batches that are about nothing else, while their changes
		// still say so.
		`DELETE FROM memory_batches AS b
			WHERE (b.whale_id = ?1 OR b.id IN (SELECT batch_id FROM memory_changes WHERE whale_id = ?1))
			AND NOT EXISTS (SELECT 1 FROM memory_changes c WHERE c.batch_id = b.id AND c.whale_id <> ?1)`,
		`DELETE FROM memory_changes WHERE whale_id = ?1`,
		`DELETE FROM memories WHERE whale_id = ?1`,
		`DELETE FROM memory_offers WHERE whale_id = ?1`,
	} {
		if _, err := tx.ExecContext(ctx, stmt, whaleID); err != nil {
			return err
		}
	}
	return nil
}
