package skill

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// DraftState says how far a draft has come.
type DraftState string

const (
	DraftWriting DraftState = "writing" // the model is at it
	DraftReady   DraftState = "ready"   // the user decides
	DraftFailed  DraftState = "failed"  // Problem says why
)

// Interrupted is the Problem of a draft the application quit on.
const Interrupted = "interrupted"

// Draft is a skill in the making. It is no skill, and no whale has it, before
// the user accepts it.
type Draft struct {
	ID     int64
	Source Source
	Hint   string // what the user asked for, in their words
	// SkillID is the skill the draft improves, 0 for a new one.
	SkillID   int64
	State     DraftState
	Content   Content // once ready
	Problem   string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// NewDraft is what a draft is started with.
type NewDraft struct {
	Source  Source
	Hint    string
	SkillID int64
}

// StartDraft records that a skill is to be made from a stretch of
// conversation. The engine then has the model write it.
func (s *Store) StartDraft(ctx context.Context, n NewDraft) (d Draft, err error) {
	if n.Source.WhaleID <= 0 || n.Source.FromID <= 0 || n.Source.ToID < n.Source.FromID {
		return Draft{}, ErrSource
	}
	err = s.write(ctx, func(tx *sql.Tx) error {
		var revision int64
		if n.SkillID != 0 {
			k, err := get(ctx, tx, `id = ?`, n.SkillID)
			if err != nil {
				return err
			}
			revision = k.UpdatedAt.UnixMilli()
		}
		now := s.now().UnixMilli()
		res, err := tx.ExecContext(ctx, `INSERT INTO skill_drafts (whale_id, from_id, to_id, hint,
			skill_id, revision, state, content, problem, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, '{}', '', ?, ?)`, n.Source.WhaleID, n.Source.FromID,
			n.Source.ToID, n.Hint, n.SkillID, revision, DraftWriting, now, now)
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		d, _, err = getDraft(ctx, tx, id)
		return err
	})
	return d, err
}

// FillDraft takes what the model wrote. When that cannot be a skill, the error
// says all that is wrong and the draft waits for another try. improves is the
// skill the model says it is a new text for, 0 for none. It counts only for a
// draft that was not started for one.
func (s *Store) FillDraft(ctx context.Context, id int64, c Content, improves int64) (d Draft, err error) {
	err = s.write(ctx, func(tx *sql.Tx) error {
		if d, _, err = getDraft(ctx, tx, id); err != nil {
			return err
		}
		if d.State != DraftWriting {
			return ErrDraftState
		}
		if improves != 0 && d.SkillID == 0 {
			k, err := get(ctx, tx, `id = ?`, improves)
			if err != nil {
				return err
			}
			d.SkillID = k.ID
			if _, err := tx.ExecContext(ctx, `UPDATE skill_drafts SET skill_id = ?, revision = ? WHERE id = ?`, k.ID, k.UpdatedAt.UnixMilli(), id); err != nil {
				return err
			}
		}
		if err := c.Check(); err != nil {
			return err
		}
		c = c.clean()
		if err := checkFree(ctx, tx, c.Name, d.SkillID); err != nil {
			return err
		}
		text, err := json.Marshal(c)
		if err != nil {
			return err
		}
		if err := s.setDraft(ctx, tx, id, DraftReady, string(text), ""); err != nil {
			return err
		}
		d, _, err = getDraft(ctx, tx, id)
		return err
	})
	return d, err
}

// FailDraft ends a draft the model could not write.
func (s *Store) FailDraft(ctx context.Context, id int64, problem string) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		d, _, err := getDraft(ctx, tx, id)
		if err != nil {
			return err
		}
		if d.State != DraftWriting {
			return ErrDraftState
		}
		return s.setDraft(ctx, tx, id, DraftFailed, "{}", problem)
	})
}

func (s *Store) setDraft(ctx context.Context, tx *sql.Tx, id int64, state DraftState, content, problem string) error {
	_, err := tx.ExecContext(ctx, `UPDATE skill_drafts SET state = ?, content = ?, problem = ?, updated_at = ? WHERE id = ?`,
		state, content, problem, s.now().UnixMilli(), id)
	return err
}

// AcceptDraft makes the draft a skill, or the new text of the one it improves,
// and forgets the draft. c is the text the user agreed to. everyone is for a
// new skill only, one improved keeps its switches.
func (s *Store) AcceptDraft(ctx context.Context, id int64, c Content, everyone bool) (k Skill, err error) {
	err = s.write(ctx, func(tx *sql.Tx) error {
		d, revision, err := getDraft(ctx, tx, id)
		if err != nil {
			return err
		}
		if d.State != DraftReady {
			return ErrDraftState
		}
		if d.SkillID == 0 {
			k, err = s.create(ctx, tx, New{Content: c, Everyone: everyone, Source: d.Source})
		} else {
			if k, err = get(ctx, tx, `id = ?`, d.SkillID); err != nil {
				return err
			}
			if k.UpdatedAt.UnixMilli() != revision {
				return ErrChanged
			}
			k, err = s.update(ctx, tx, d.SkillID, c)
		}
		if err != nil {
			return err
		}
		return dropDraft(ctx, tx, id)
	})
	if err != nil {
		return Skill{}, err
	}
	return k, nil
}

// DropDraft forgets a draft, whatever its state.
func (s *Store) DropDraft(ctx context.Context, id int64) error {
	return s.write(ctx, func(tx *sql.Tx) error { return dropDraft(ctx, tx, id) })
}

func dropDraft(ctx context.Context, tx *sql.Tx, id int64) error {
	res, err := tx.ExecContext(ctx, `DELETE FROM skill_drafts WHERE id = ?`, id)
	return affectOne(res, err, ErrNotFound)
}

// Reconcile fails the drafts that were being written when the application
// last quit, and gives their numbers. Call it at start.
func (s *Store) Reconcile(ctx context.Context) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx, `UPDATE skill_drafts SET state = ?, problem = ?, updated_at = ?
		WHERE state = ? RETURNING id`, DraftFailed, Interrupted, s.now().UnixMilli(), DraftWriting)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

const draftColumns = `id, whale_id, from_id, to_id, hint, skill_id, revision, state, content, problem, created_at, updated_at`

func scanDraft(row interface{ Scan(...any) error }) (d Draft, revision int64, err error) {
	var content string
	var created, updated int64
	if err := row.Scan(&d.ID, &d.Source.WhaleID, &d.Source.FromID, &d.Source.ToID, &d.Hint,
		&d.SkillID, &revision, &d.State, &content, &d.Problem, &created, &updated); err != nil {
		return Draft{}, 0, err
	}
	d.CreatedAt, d.UpdatedAt = time.UnixMilli(created), time.UnixMilli(updated)
	return d, revision, json.Unmarshal([]byte(content), &d.Content)
}

func getDraft(ctx context.Context, q querier, id int64) (Draft, int64, error) {
	d, revision, err := scanDraft(q.QueryRowContext(ctx, `SELECT `+draftColumns+` FROM skill_drafts WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return d, revision, err
}

func (s *Store) Draft(ctx context.Context, id int64) (Draft, error) {
	d, _, err := getDraft(ctx, s.db, id)
	return d, err
}

// Drafts gives every draft, the newest first.
func (s *Store) Drafts(ctx context.Context) ([]Draft, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+draftColumns+` FROM skill_drafts ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Draft
	for rows.Next() {
		d, _, err := scanDraft(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
