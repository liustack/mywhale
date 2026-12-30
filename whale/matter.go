package whale

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"unicode"

	"golang.org/x/text/width"
)

// MaxNameWidth is how wide a name may be, in columns, see NameWidth: ten
// Chinese characters or twenty Latin letters, which is one line of the sidebar
// without cutting it. It is the one limit for all who give names: the user, a
// whale, and the application.
const MaxNameWidth = 20

// NameWidth is how many columns a name takes: a Chinese, Japanese or Korean
// character two, a mark that goes with the character before it none, and any
// other character one.
func NameWidth(name string) int {
	n := 0
	for _, r := range name {
		if !joins(r) {
			n += columns(r)
		}
	}
	return n
}

var (
	ErrNameTooLong = fmt.Errorf("whale: a name is at most %d columns wide", MaxNameWidth)
	// ErrSettled refuses a whale that writes for a second time what it looks
	// after, without the user having asked for it.
	ErrSettled = errors.New("whale: what it looks after is settled")
	// ErrByUser is an ErrSettled because the user has settled it.
	ErrByUser = fmt.Errorf("%w by the user", ErrSettled)
	// ErrCountsByUser refuses a whale that changes how its goal counts, which
	// the user has set.
	ErrCountsByUser = errors.New("whale: the user has set how the goal counts")
)

// nextID takes the next number of the table. AUTOINCREMENT goes on from the row
// that is kept here for it, which is there once the table had a row.
func nextID(ctx context.Context, tx *sql.Tx) (id int64, err error) {
	if _, err := tx.ExecContext(ctx, `INSERT INTO sqlite_sequence (name, seq)
		SELECT 'whales', 0 WHERE NOT EXISTS (SELECT 1 FROM sqlite_sequence WHERE name = 'whales')`); err != nil {
		return 0, err
	}
	err = tx.QueryRowContext(ctx, `UPDATE sqlite_sequence SET seq = seq + 1 WHERE name = 'whales' RETURNING seq`).Scan(&id)
	return id, err
}

// Matter is what a whale writes about itself. Empty fields stay as they are.
type Matter struct {
	Name, Duty string
	// Kind and DoneWhen are how the goal counts.
	Kind     DutyKind
	DoneWhen string
	// Asked says that the user wants it so. Else it is the whale's own idea,
	// which it may have once for the name and the goal, and for how that counts
	// as long as the user has not set it.
	Asked bool
}

// TakeOn has a whale write what it is called and what it looks after, and gives
// it as it was and as it is. Only how the goal counts is the whale's to write by
// itself. A name or a goal it writes only when the user asks: ErrByUser when the
// user wrote the goal, else ErrSettled. How the goal counts needs a goal,
// ErrNoGoal, and stays when the user set it, ErrCountsByUser.
// A name or a goal the same as before is no change.
//
// line is asked for the message in the chat that says so, which is appended in
// the same transaction, so that no change is kept without it. It gives false
// when there is nothing to say, and m is then the zero Message.
func (s *Store) TakeOn(ctx context.Context, id int64, t Matter, line func(was, now Whale) (NewMessage, bool)) (was, now Whale, m Message, err error) {
	err = s.write(ctx, func(tx *sql.Tx) error {
		if was, err = getWhale(ctx, tx, `id = ?`, id); err != nil {
			return err
		}
		if t.Name == was.Name {
			t.Name = ""
		}
		if t.Duty == was.Duty {
			t.Duty = ""
		}
		counts := t.Kind != "" || t.DoneWhen != ""
		if !t.Asked {
			switch {
			case t.Name == "" && t.Duty == "":
			case was.DutyByUser:
				return ErrByUser
			default:
				return ErrSettled
			}
			if counts && was.CountsByUser {
				return ErrCountsByUser
			}
		}
		now = was
		if t.Duty != "" {
			now.Duty, now.DutyByUser = t.Duty, false
		}
		if t.Name != "" {
			now.Name, now.NameByUser = t.Name, t.Asked
		}
		if counts && !now.HasGoal() {
			return ErrNoGoal
		}
		if t.Kind != "" {
			now.DutyKind, now.CountsByUser = t.Kind, false
		}
		if t.DoneWhen != "" {
			now.DoneWhen, now.CountsByUser = t.DoneWhen, false
		}
		if err := updateWhale(ctx, tx, was, &now); err != nil {
			return err
		}
		n, ok := line(was, now)
		if !ok {
			return nil
		}
		n.WhaleID = id
		m, err = s.append(ctx, tx, n)
		return err
	})
	return was, now, m, err
}

// ErrMovedOn refuses to take back a change that is not the last one any more:
// what it changed was changed again since.
var ErrMovedOn = errors.New("whale: it was changed again since")

// Change is what a whale changed about itself, each part as it was and as it
// became. A part that is the same in both was not changed.
type Change struct {
	Name, WasName         string
	Duty, WasDuty         string
	Kind, WasKind         DutyKind
	DoneWhen, WasDoneWhen string
}

// Revert takes back a change a whale made about itself and gives the whale as
// it is then. The parts it changed must be as it left them, or else it is
// ErrMovedOn and nothing is written. What is put back is the user's. line is the
// message in the chat that told of the change, whose data becomes data in the
// same transaction.
func (s *Store) Revert(ctx context.Context, id, line int64, c Change, data json.RawMessage) (now Whale, err error) {
	if err := checkData(data); err != nil {
		return Whale{}, err
	}
	err = s.write(ctx, func(tx *sql.Tx) error {
		was, err := getWhale(ctx, tx, `id = ?`, id)
		if err != nil {
			return err
		}
		now = was
		if c.Name != c.WasName {
			if was.Name != c.Name {
				return ErrMovedOn
			}
			now.Name, now.NameByUser = c.WasName, true
		}
		if c.Duty != c.WasDuty {
			if was.Duty != c.Duty {
				return ErrMovedOn
			}
			now.Duty, now.DutyByUser = c.WasDuty, true
		}
		if c.Kind != c.WasKind || c.DoneWhen != c.WasDoneWhen {
			if was.DutyKind != c.Kind || was.DoneWhen != c.DoneWhen {
				return ErrMovedOn
			}
			now.DutyKind, now.DoneWhen, now.CountsByUser = c.WasKind, c.WasDoneWhen, true
		}
		if err := updateWhale(ctx, tx, was, &now); err != nil {
			return err
		}
		return s.changeIn(ctx, tx, line, func(m *Message) error {
			if m.WhaleID != id || m.Kind != KindSystem {
				return ErrMessageNotFound
			}
			m.Data = data
			return nil
		})
	})
	return now, err
}

// joins says that a character belongs to the one before it.
func joins(r rune) bool { return unicode.Is(unicode.M, r) || r == zeroWidthJoiner }

const zeroWidthJoiner = '\u200d'

func columns(r rune) int {
	switch width.LookupRune(r).Kind() {
	case width.EastAsianWide, width.EastAsianFullwidth:
		return 2
	}
	return 1
}
