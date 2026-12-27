package whale

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/liustack/mywhale/db"
)

// MaxDoneWhen is how many characters what shows a goal is done may have.
const MaxDoneWhen = 300

var goalMigration = db.Migration{ID: "whale/0017-goal", Stmts: []string{
	// The kind of goal, see DutyKind. '' when it is not written down.
	`ALTER TABLE whales ADD COLUMN duty_kind TEXT NOT NULL DEFAULT ''`,
	// What shows it is done, or for a goal that is kept that it holds. '' when
	// nobody could say.
	`ALTER TABLE whales ADD COLUMN done_when TEXT NOT NULL DEFAULT ''`,
	// Whether the kind and done_when are the user's.
	`ALTER TABLE whales ADD COLUMN counts_by_user INTEGER NOT NULL DEFAULT 0`,
	// When the user said the goal is reached, 0 while it is not. reached_by is
	// the request they agreed to, 0 when they chose it while archiving.
	`ALTER TABLE whales ADD COLUMN reached_at INTEGER NOT NULL DEFAULT 0`,
	`ALTER TABLE whales ADD COLUMN reached_by INTEGER NOT NULL DEFAULT 0`,
}}

// The main whale has a goal like any other. That it had none was not the
// user's doing, so StartPrimaryGoal gives it one.
var primaryGoalMigration = db.Migration{ID: "whale/0018-primary-goal", Stmts: []string{
	`UPDATE whales SET duty_by_user = 0 WHERE is_primary = 1 AND duty = ''`,
}}

// DutyKind is what kind of goal a whale looks after.
type DutyKind string

const (
	// DutyEvidence ends once there is proof the application can check.
	DutyEvidence DutyKind = "evidence"
	// DutyUserSays ends once the user says it is done.
	DutyUserSays DutyKind = "user_says"
	// DutyKeep has no end: something is to stay true.
	DutyKeep DutyKind = "keep"
)

// DutyKinds are the kinds there are, the empty one aside.
var DutyKinds = []DutyKind{DutyEvidence, DutyUserSays, DutyKeep}

var (
	ErrBadDutyKind     = errors.New("whale: unknown kind of goal")
	ErrDoneWhenTooLong = errors.New("whale: what shows a goal is done is too long")
	// ErrNoGoal refuses to reach the goal of a whale that has none.
	ErrNoGoal = errors.New("whale: it has no goal")
	// ErrKept refuses to reach a goal that is kept: it has no end.
	ErrKept = errors.New("whale: a goal that is kept has no end")
	// ErrPrimaryKept refuses to say how the goal of the primary whale counts.
	ErrPrimaryKept = errors.New("whale: the goal of the primary whale is always kept")
	// ErrReached refuses to reach a goal a second time.
	ErrReached = errors.New("whale: the goal is reached already")
)

func (k DutyKind) valid() bool { return k == "" || slices.Contains(DutyKinds, k) }

// Reached says whether the user said that the goal is done.
func (w Whale) Reached() bool { return !w.ReachedAt.IsZero() }

// HasGoal says whether the whale has a goal that can be reached or kept.
func (w Whale) HasGoal() bool { return strings.TrimSpace(w.Duty) != "" }

// Kept says whether the goal has no end. That of the primary whale never has
// one: it looks after the user.
func (w Whale) Kept() bool { return w.Primary || w.DutyKind == DutyKeep }

// StartPrimaryGoal gives the primary whale a goal in the words of the
// application, as long as it has none and the user has not left it empty.
func (s *Store) StartPrimaryGoal(ctx context.Context, duty string) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE whales SET duty = ? WHERE is_primary = 1 AND duty = '' AND duty_by_user = 0`, duty)
		return err
	})
}

// startsAgain takes away that a goal was reached once it is another goal: its
// words changed, or it is to be kept from now on.
func startsAgain(was Whale, w *Whale) {
	if w.Duty != was.Duty || w.DutyKind == DutyKeep && was.DutyKind != DutyKeep {
		w.ReachedAt, w.ReachedBy = time.Time{}, 0
	}
}

// Reach writes that the user agreed that a whale's goal is done, by the request
// request, or 0 when they chose it while archiving. also writes the other side
// of that in the same transaction.
func (s *Store) Reach(ctx context.Context, id, request int64, also func(tx *sql.Tx) error) (w Whale, err error) {
	err = s.write(ctx, func(tx *sql.Tx) error {
		if w, err = getWhale(ctx, tx, `id = ?`, id); err != nil {
			return err
		}
		switch {
		case !w.HasGoal():
			return ErrNoGoal
		case w.Kept():
			return ErrKept
		case w.Reached():
			return ErrReached
		}
		w.ReachedAt, w.ReachedBy = time.UnixMilli(s.now().UnixMilli()), request
		if _, err := tx.ExecContext(ctx, `UPDATE whales SET reached_at = ?, reached_by = ? WHERE id = ?`, w.ReachedAt.UnixMilli(), request, id); err != nil {
			return err
		}
		return also(tx)
	})
	return w, err
}

// Unreach takes back that a goal was reached, when the user chose that while
// archiving and undid it. What they agreed to on a card stays.
func (s *Store) Unreach(ctx context.Context, id int64) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE whales SET reached_at = 0 WHERE id = ? AND reached_by = 0`, id)
		return err
	})
}
