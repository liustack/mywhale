package memory

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Change is one change of one memory.
type Change struct {
	ID      int64 // grows with time, the cursor of ChangesSince
	BatchID int64
	Op      string
	By      int64   // the whale that made it, 0 for the user
	Task    int64   // the long task it was made in, 0 for none
	Before  *Memory // nil for a new memory
	After   Memory
	At      time.Time
}

// ChangeFilter narrows ChangesSince.
type ChangeFilter int

// ByWhale keeps only what that whale itself wrote or changed, leaving out the
// user's own hand and other whales. It is what the conversation shows, a line
// each, with After.Quote, After.Origin, After.Resident and BatchID.
const ByWhale ChangeFilter = 1

// Batch is a set of changes made together.
type Batch struct {
	ID      int64
	WhaleID int64 // who made it
	Note    string
	Cause   string
	UndoOf  int64 // the batch this one undid, 0 for none
	At      time.Time
	Changes []Change
}

// ConflictError is ErrConflict for one memory.
type ConflictError struct{ MemoryID int64 }

func (e *ConflictError) Error() string {
	return fmt.Sprintf("%v: memory %d", ErrConflict, e.MemoryID)
}

// Is makes errors.Is(err, ErrConflict) true.
func (e *ConflictError) Is(target error) bool { return target == ErrConflict }

// NewBatch opens a batch for a round of work of one whale, such as tidying up
// before compaction. Changes made through the returned store belong to it, and
// may touch only that whale's memories and the profile.
func (s *Store) NewBatch(ctx context.Context, whaleID int64, note, cause string) (*Store, int64, error) {
	id, err := insertBatch(ctx, s.db, whaleID, note, cause, 0, s.now())
	if err != nil {
		return nil, 0, err
	}
	in := *s
	in.batch, in.batchWhale = id, whaleID
	return &in, id, nil
}

// Batches returns the latest batches that a whale made or that changed its
// memories, newest first. A batch without changes is left out.
func (s *Store) Batches(ctx context.Context, whaleID int64, limit int) ([]Batch, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, whale_id, note, cause, undo_of, created_at
		FROM memory_batches b
		WHERE EXISTS (SELECT 1 FROM memory_changes c
			WHERE c.batch_id = b.id AND (b.whale_id = ?1 OR c.whale_id = ?1))
		ORDER BY id DESC LIMIT ?2`, whaleID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var all []Batch
	for rows.Next() {
		var b Batch
		var at int64
		if err := rows.Scan(&b.ID, &b.WhaleID, &b.Note, &b.Cause, &b.UndoOf, &at); err != nil {
			return nil, err
		}
		b.At = fromMillis(at)
		all = append(all, b)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range all {
		if all[i].Changes, err = changes(ctx, s.db, `WHERE batch_id = ?`, all[i].ID); err != nil {
			return nil, err
		}
	}
	return all, nil
}

// Batch returns one batch, also when it has no changes.
func (s *Store) Batch(ctx context.Context, id int64) (Batch, error) {
	var b Batch
	var at int64
	err := s.db.QueryRowContext(ctx, `SELECT id, whale_id, note, cause, undo_of, created_at FROM memory_batches WHERE id = ?`, id).
		Scan(&b.ID, &b.WhaleID, &b.Note, &b.Cause, &b.UndoOf, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return Batch{}, ErrNotFound
	}
	if err != nil {
		return Batch{}, err
	}
	b.At = fromMillis(at)
	b.Changes, err = changes(ctx, s.db, `WHERE batch_id = ?`, id)
	return b, err
}

// Cursor is the place in the changes, of all whales, after which nothing has
// happened yet. ChangesSince goes on from there.
func (s *Store) Cursor(ctx context.Context) (int64, error) {
	var last int64
	err := s.db.QueryRowContext(ctx, `SELECT coalesce(max(id), 0) FROM memory_changes`).Scan(&last)
	return last, err
}

// ChangesSince returns the changes after cursor to what a whale can see, its
// own memories and the profile, oldest first, and the cursor to pass next
// time. A cursor of 0 means from the beginning. ByWhale narrows the list.
func (s *Store) ChangesSince(ctx context.Context, whaleID, cursor int64, only ...ChangeFilter) ([]Change, int64, error) {
	where, args := `WHERE whale_id IN (0, ?) AND id > ?`, []any{whaleID, cursor}
	if slices.Contains(only, ByWhale) {
		// A whale can change nothing outside what it sees.
		where, args = where+` AND by_whale = ?`, append(args, whaleID)
	}
	all, err := changes(ctx, s.db, where, args...)
	if err != nil {
		return nil, 0, err
	}
	if len(all) > 0 {
		cursor = all[len(all)-1].ID
	}
	return all, cursor, nil
}

func changes(ctx context.Context, q querier, where string, args ...any) ([]Change, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, batch_id, op, before, after, created_at, by_whale, by_task
		FROM memory_changes `+where+` ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var all []Change
	for rows.Next() {
		var c Change
		var before sql.NullString
		var after string
		var at int64
		if err := rows.Scan(&c.ID, &c.BatchID, &c.Op, &before, &after, &at, &c.By, &c.Task); err != nil {
			return nil, err
		}
		if before.Valid {
			if err := json.Unmarshal([]byte(before.String), &c.Before); err != nil {
				return nil, err
			}
		}
		if err := json.Unmarshal([]byte(after), &c.After); err != nil {
			return nil, err
		}
		c.At = fromMillis(at)
		all = append(all, c)
	}
	return all, rows.Err()
}

// sameState compares what a change can alter. UpdatedAt follows Content.
// Times are compared as instants: one read back from the log of changes and
// the same one read from the table can carry different time.Locations.
func sameState(a, b Memory) bool {
	if !a.CreatedAt.Equal(b.CreatedAt) || !a.DeletedAt.Equal(b.DeletedAt) {
		return false
	}
	a.CreatedAt, a.UpdatedAt, a.DeletedAt = b.CreatedAt, b.UpdatedAt, b.DeletedAt
	return a == b
}

// Undo turns every change of a batch back, as a new batch whose id it
// returns. When a memory was changed by someone else since, or the result
// would be over budget, it changes nothing.
func (s *Store) Undo(ctx context.Context, batchID int64) (int64, error) {
	return s.revert(ctx, func(t *txn) ([]Change, error) {
		return changes(ctx, t.tx, `WHERE batch_id = ?`, batchID)
	})
}

// UndoChange is Undo for one line. A replacement is two changes, the new
// memory and the old one retired, and either of them takes both back: half of
// it would lose the memory or double it.
func (s *Store) UndoChange(ctx context.Context, changeID int64) (int64, error) {
	return s.revert(ctx, func(t *txn) ([]Change, error) { return t.line(changeID) })
}

// line gives a change with the other half of the replacement it is of.
func (t *txn) line(changeID int64) ([]Change, error) {
	one, err := changes(t.ctx, t.tx, `WHERE id = ?`, changeID)
	if err != nil || len(one) == 0 {
		return nil, err
	}
	batch, err := changes(t.ctx, t.tx, `WHERE batch_id = ?`, one[0].BatchID)
	if err != nil {
		return nil, err
	}
	// The id of the new memory of the replacement, 0 when there is none.
	var next int64
	switch c := one[0]; c.Op {
	case "supersede":
		next = c.After.SupersededBy
	case "add":
		next = c.After.ID
	}
	return slices.DeleteFunc(batch, func(c Change) bool {
		pair := next != 0 && (c.Op == "add" && c.After.ID == next ||
			c.Op == "supersede" && c.After.SupersededBy == next)
		return c.ID != changeID && !pair
	}), nil
}

// revert turns back the changes pick chooses, all from one batch, oldest first.
func (s *Store) revert(ctx context.Context, pick func(*txn) ([]Change, error)) (int64, error) {
	own := *s
	own.batch = 0
	var undo int64
	var repinned []Memory
	err := own.change(ctx, -1, func(t *txn) error {
		all, err := pick(t)
		if err != nil {
			return err
		}
		if len(all) == 0 {
			return ErrNotFound
		}
		var ids []int64
		first, last := map[int64]Change{}, map[int64]Memory{}
		for _, c := range all {
			id := c.After.ID
			if _, ok := first[id]; !ok {
				ids = append(ids, id)
				first[id] = c
			} else if !sameState(*c.Before, last[id]) {
				// Changed from outside while the batch was open.
				return &ConflictError{MemoryID: id}
			}
			last[id] = c.After
		}
		of := all[0].BatchID
		if err := t.tx.QueryRowContext(ctx, `SELECT whale_id FROM memory_batches WHERE id = ?`,
			of).Scan(&t.batchWhale); err != nil {
			return err
		}
		if undo, err = insertBatch(ctx, t.tx, t.batchWhale, "", "", of, t.now); err != nil {
			return err
		}
		t.batch = undo
		for _, id := range ids {
			now, err := get(ctx, t.tx, id)
			if err != nil {
				return err
			}
			if !sameState(now, last[id]) {
				return &ConflictError{MemoryID: id}
			}
			back := now
			if was := first[id].Before; was != nil {
				back = *was
			} else if back.DeletedAt.IsZero() {
				back.DeletedAt = t.now
			}
			if back.Resident && back.DeletedAt.IsZero() && back.SupersededBy == 0 {
				repinned = append(repinned, back)
			}
			if err := t.save("undo", now, back); err != nil {
				return err
			}
		}
		return nil
	})
	var over *BudgetError
	if errors.As(err, &over) {
		for _, m := range repinned {
			if m.WhaleID == over.WhaleID {
				over.MemoryID = m.ID
				break
			}
		}
	}
	if err != nil {
		return 0, err
	}
	return undo, nil
}

// Edit is the user changing the wording in the interface. The origin stays.
func (s *Store) Edit(ctx context.Context, id int64, content string) error {
	if strings.TrimSpace(content) == "" {
		return ErrEmptyContent
	}
	now := fromMillis(s.now().UnixMilli())
	return s.update(ctx, id, "edit", func(m *Memory) error {
		if m.Content != content {
			// Other wordings for the old text may be wrong for the new one.
			m.Content, m.Aliases, m.UpdatedAt = content, "", now
		}
		return nil
	})
}

// Revise is a whale changing the wording. The origin stays. After reading
// outside content it may not revise a trusted memory, and a confirmed
// guess has to be confirmed again.
func (s *Store) Revise(ctx context.Context, id int64, content string, e Evidence) (Result, error) {
	if strings.TrimSpace(content) == "" {
		return Result{}, ErrEmptyContent
	}
	var res Result
	err := s.change(ctx, e.Speaker, func(t *txn) error {
		old, err := t.live(id)
		if err != nil {
			return err
		}
		if err := whaleMay(old, e); err != nil {
			return err
		}
		t.by, t.task = e.Speaker, e.Task
		if old.Full != "" {
			return ErrHasFull // the line and the full text change together, see Write
		}
		m := old
		if m.Content != content {
			// Other wordings for the old text may be wrong for the new one.
			m.Content, m.Aliases, m.UpdatedAt = content, "", t.now
			if m.Origin == Inferred && m.Confirmed {
				m.Confirmed, m.Resident = false, false
				res.Demoted = DemotedUnconfirmed
			}
		}
		res.Memory = m
		return t.save("edit", old, m)
	})
	if err != nil {
		return Result{}, err
	}
	return res, nil
}

// Delete is the user hiding a memory until Restore.
func (s *Store) Delete(ctx context.Context, id int64) error {
	return s.change(ctx, -1, func(t *txn) error {
		return t.delete(id, func(Memory) error { return nil })
	})
}

func (t *txn) delete(id int64, may func(Memory) error) error {
	old, err := get(t.ctx, t.tx, id)
	if err != nil {
		return err
	}
	if err := may(old); err != nil {
		return err
	}
	if !old.DeletedAt.IsZero() {
		return ErrDeleted
	}
	m := old
	m.DeletedAt = t.now
	return t.save("delete", old, m)
}

// Restore is the user bringing a deleted memory back as it was.
func (s *Store) Restore(ctx context.Context, id int64) error {
	return s.change(ctx, -1, func(t *txn) error {
		return t.restore(id, func(Memory) error { return nil })
	})
}

func (t *txn) restore(id int64, may func(Memory) error) error {
	old, err := get(t.ctx, t.tx, id)
	if err != nil {
		return err
	}
	if err := may(old); err != nil {
		return err
	}
	if old.DeletedAt.IsZero() {
		return ErrNotDeleted
	}
	m := old
	m.DeletedAt = time.Time{}
	return t.save("restore", old, m)
}
