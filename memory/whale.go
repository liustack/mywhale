package memory

import "context"

// The calls a whale makes through its tools. Each takes the Evidence of the
// turn, along with Write and Revise. The calls without Evidence are the user's
// own hand in the interface and must never be reachable by a model.

// trusted memories are the ones the user said or vouched for.
func trusted(m Memory) bool { return m.Origin == FromUser || m.Confirmed }

// whaleMay says whether a whale may take away or change m: it must be its own
// or in the profile, and not trusted if the turn has read outside content.
func whaleMay(m Memory, e Evidence) error {
	if m.WhaleID != Profile && m.WhaleID != e.Speaker {
		return ErrNotYours
	}
	if e.ExternalSeen && trusted(m) {
		return ErrExternalSeen
	}
	return nil
}

// WhaleDelete is Delete asked for by a whale.
func (s *Store) WhaleDelete(ctx context.Context, id int64, e Evidence) error {
	return s.change(ctx, e.Speaker, func(t *txn) error {
		t.by, t.task, t.thread = e.Speaker, e.Task, e.Thread
		return t.delete(id, func(m Memory) error { return whaleMay(m, e) })
	})
}

// WhaleRestore is Restore asked for by a whale.
func (s *Store) WhaleRestore(ctx context.Context, id int64, e Evidence) error {
	return s.change(ctx, e.Speaker, func(t *txn) error {
		t.by, t.task, t.thread = e.Speaker, e.Task, e.Thread
		return t.restore(id, func(m Memory) error { return whaleMay(m, e) })
	})
}

// WhaleSetResident is SetResident asked for by a whale. Pinning what may be
// pinned takes nothing from the user, so outside content only stops unpinning.
func (s *Store) WhaleSetResident(ctx context.Context, id int64, resident bool, e Evidence) error {
	return s.change(ctx, e.Speaker, func(t *txn) error {
		t.by, t.task, t.thread = e.Speaker, e.Task, e.Thread
		return t.setResident(id, resident, func(m Memory) error {
			if resident {
				e.ExternalSeen = false
			}
			return whaleMay(m, e)
		})
	})
}
