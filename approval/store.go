package approval

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/liustack/mywhale/db"
)

// Migrations creates the tables of this package.
var Migrations = []db.Migration{{ID: "approval/1-tables", Stmts: []string{
	`CREATE TABLE approval (
		id INTEGER PRIMARY KEY,
		whale_id INTEGER NOT NULL,
		task_id INTEGER NOT NULL,
		kind TEXT NOT NULL,
		tool TEXT NOT NULL,
		summary TEXT NOT NULL,
		detail TEXT NOT NULL,
		choices TEXT NOT NULL,
		call_id TEXT NOT NULL,
		fingerprint TEXT NOT NULL,
		status TEXT NOT NULL,
		pre_approved INTEGER NOT NULL,
		answer TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL,
		decided_at INTEGER NOT NULL,
		standing INTEGER NOT NULL DEFAULT 0,
		loss TEXT NOT NULL DEFAULT '{}',
		later INTEGER NOT NULL DEFAULT 0,
		about TEXT NOT NULL DEFAULT ''
	)`,
	`CREATE INDEX approval_status ON approval (status, created_at)`,
	`CREATE INDEX approval_whale ON approval (whale_id, task_id)`,
	// One row per request approved again. used_by is the request it passed,
	// revoked is set when the process is lost before that.
	`CREATE TABLE approval_grant (
		request_id INTEGER PRIMARY KEY,
		whale_id INTEGER NOT NULL,
		task_id INTEGER NOT NULL,
		fingerprint TEXT NOT NULL,
		used_by INTEGER NOT NULL DEFAULT 0,
		revoked INTEGER NOT NULL DEFAULT 0
	)`,
}}}

// Store reads and writes approvals and questions.
type Store struct {
	d   *sql.DB
	now func() time.Time
}

// NewStore returns a store on a database that has Migrations applied.
func NewStore(d *sql.DB, now func() time.Time) *Store {
	return &Store{d: d, now: now}
}

// Open records a new request. It comes back Pending, or Allowed with
// PreApproved set when it uses up a pre-approval, or Drafting when asked.
func (s *Store) Open(ctx context.Context, n New) (Request, error) {
	if n.Kind != KindApproval && n.Kind != KindQuestion {
		return Request{}, fmt.Errorf("%w: %q", ErrKind, n.Kind)
	}
	if n.Drafting && !n.Standing {
		return Request{}, fmt.Errorf("%w: only a standing request is drafted", ErrKind)
	}
	if len(n.Detail) > 0 && !json.Valid(n.Detail) {
		return Request{}, fmt.Errorf("%w: detail", ErrBadJSON)
	}
	if len(n.About) > 0 && !json.Valid(n.About) {
		return Request{}, fmt.Errorf("%w: about", ErrBadJSON)
	}
	var fingerprint string
	loss := n.Loss
	if n.Kind == KindApproval {
		if loss.None() {
			loss = LossOf(n.Tool, n.Args)
		}
		var err error
		fingerprint, err = Fingerprint(n.Tool, n.Args)
		if err != nil && !errors.Is(err, ErrNoArgs) {
			return Request{}, err
		}
	}
	choices, err := json.Marshal(n.Choices)
	if err != nil {
		return Request{}, fmt.Errorf("approval: open: %w", err)
	}
	lost, err := json.Marshal(loss)
	if err != nil {
		return Request{}, fmt.Errorf("approval: open: %w", err)
	}

	var out Request
	err = s.tx(ctx, func(tx *sql.Tx) error {
		at := s.now().UnixMilli()
		var grant int64
		if fingerprint != "" {
			err := tx.QueryRowContext(ctx, `SELECT request_id FROM approval_grant
				WHERE whale_id = ? AND task_id = ? AND fingerprint = ? AND used_by = 0 AND revoked = 0
				ORDER BY request_id LIMIT 1`, n.WhaleID, n.TaskID, fingerprint).Scan(&grant)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		status, decided := Pending, int64(0)
		if n.Drafting {
			status = Drafting
		}
		if grant != 0 {
			status, decided = Allowed, at
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO approval
			(whale_id, task_id, kind, tool, summary, detail, about, choices, call_id, standing, loss, fingerprint, status, pre_approved, created_at, decided_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			n.WhaleID, n.TaskID, n.Kind, n.Tool, n.Summary, string(n.Detail), string(n.About), string(choices), n.CallID, n.Standing, string(lost),
			fingerprint, status, grant != 0, at, decided)
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		if grant != 0 {
			if _, err := tx.ExecContext(ctx, `UPDATE approval_grant SET used_by = ? WHERE request_id = ?`, id, grant); err != nil {
				return err
			}
		}
		out, err = get(ctx, tx, id)
		return err
	})
	return out, err
}

// Get returns one request.
func (s *Store) Get(ctx context.Context, id int64) (Request, error) {
	var out Request
	err := s.tx(ctx, func(tx *sql.Tx) (err error) {
		out, err = get(ctx, tx, id)
		return err
	})
	return out, err
}

// Allow approves a pending approval.
func (s *Store) Allow(ctx context.Context, id int64) (Request, error) {
	return s.decide(ctx, id, KindApproval, Allowed, "")
}

// Answer answers a pending question, with one of its Choices or anything else.
func (s *Store) Answer(ctx context.Context, id int64, answer string) (Request, error) {
	if answer == "" {
		return Request{}, ErrNoAnswer
	}
	return s.decide(ctx, id, KindQuestion, Allowed, answer)
}

// Deny refuses a pending request.
func (s *Store) Deny(ctx context.Context, id int64) (Request, error) {
	return s.decide(ctx, id, "", Denied, "")
}

// Cancel withdraws a pending request.
func (s *Store) Cancel(ctx context.Context, id int64) (Request, error) {
	return s.decide(ctx, id, "", Cancelled, "")
}

// decide settles a pending request. An empty kind accepts either.
func (s *Store) decide(ctx context.Context, id int64, kind Kind, status Status, answer string) (Request, error) {
	var out Request
	err := s.tx(ctx, func(tx *sql.Tx) (err error) {
		out, err = s.decideIn(ctx, tx, id, kind, status, answer)
		return err
	})
	return out, err
}

// DecideIn settles a pending request of the application itself, see
// New.Standing, in a transaction of the caller: what it was for is written in
// the same one. status is Allowed, Denied or Cancelled.
func (s *Store) DecideIn(ctx context.Context, tx *sql.Tx, id int64, status Status) (Request, error) {
	if status != Allowed && status != Denied && status != Cancelled {
		return Request{}, fmt.Errorf("approval: %q is no decision", status)
	}
	r, err := get(ctx, tx, id)
	if err != nil {
		return Request{}, err
	}
	if !r.Standing {
		return Request{}, ErrKind
	}
	return s.decideIn(ctx, tx, id, KindApproval, status, "")
}

func (s *Store) decideIn(ctx context.Context, tx *sql.Tx, id int64, kind Kind, status Status, answer string) (Request, error) {
	r, err := get(ctx, tx, id)
	if err != nil {
		return Request{}, err
	}
	if kind != "" && r.Kind != kind {
		return Request{}, ErrKind
	}
	if !r.Status.Undecided() {
		return Request{}, ErrDecided
	}
	if _, err := tx.ExecContext(ctx, `UPDATE approval SET status = ?, answer = ?, decided_at = ?, later = 0 WHERE id = ?`,
		status, answer, s.now().UnixMilli(), id); err != nil {
		return Request{}, err
	}
	return get(ctx, tx, id)
}

// Amend writes what a pending request of the application itself is about
// anew, see New.Standing: what the user sees on its card and what is done once
// it is allowed. A draft is written then, and Pending. One a process waits for
// is ErrKind, one that is decided ErrDecided.
func (s *Store) Amend(ctx context.Context, id int64, summary string, detail json.RawMessage) (Request, error) {
	if len(detail) > 0 && !json.Valid(detail) {
		return Request{}, ErrBadJSON
	}
	var out Request
	err := s.tx(ctx, func(tx *sql.Tx) error {
		r, err := get(ctx, tx, id)
		switch {
		case err != nil:
			return err
		case !r.Standing:
			return ErrKind
		case !r.Status.Undecided():
			return ErrDecided
		}
		if _, err := tx.ExecContext(ctx, `UPDATE approval SET summary = ?, detail = ?, status = ? WHERE id = ?`, summary, string(detail), Pending, id); err != nil {
			return err
		}
		out, err = get(ctx, tx, id)
		return err
	})
	return out, err
}

// Reapprove records that the user approves an expired request again. The next
// request for the same action passes; see Open.
func (s *Store) Reapprove(ctx context.Context, id int64) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		r, err := get(ctx, tx, id)
		if err != nil {
			return err
		}
		switch {
		case r.Kind != KindApproval:
			return ErrKind
		case r.Status != Expired:
			return ErrNotExpired
		case r.Fingerprint == "":
			return ErrNoArgs
		}
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM approval_grant WHERE request_id = ?`, id).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			return ErrReapproved
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO approval_grant (request_id, whale_id, task_id, fingerprint) VALUES (?, ?, ?, ?)`,
			id, r.WhaleID, r.TaskID, r.Fingerprint)
		return err
	})
}

// ExpireWhale is for when a whale's processes are gone: its pending requests
// expire, all but the standing ones, and its unused pre-approvals are dropped.
// It returns the requests.
func (s *Store) ExpireWhale(ctx context.Context, whaleID int64) ([]Request, error) {
	return s.expire(ctx, `whale_id = ?`, whaleID)
}

// ExpireTask is ExpireWhale for one task, or with taskID 0 for the whale's
// main conversation.
func (s *Store) ExpireTask(ctx context.Context, whaleID, taskID int64) ([]Request, error) {
	return s.expire(ctx, `whale_id = ? AND task_id = ?`, whaleID, taskID)
}

// Reconcile is for start-up, when no process from the last run is left.
func (s *Store) Reconcile(ctx context.Context) ([]Request, error) {
	return s.expire(ctx, `TRUE`)
}

func (s *Store) expire(ctx context.Context, cond string, args ...any) ([]Request, error) {
	var out []Request
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var err error
		pending := append([]any{Pending}, args...)
		out, err = list(ctx, tx, `WHERE status = ? AND standing = 0 AND `+cond+` ORDER BY created_at, id`, pending...)
		if err != nil {
			return err
		}
		at := s.now().UnixMilli()
		if _, err := tx.ExecContext(ctx, `UPDATE approval SET status = ?, decided_at = ?, later = 0 WHERE status = ? AND standing = 0 AND `+cond,
			append([]any{Expired, at, Pending}, args...)...); err != nil {
			return err
		}
		for i := range out {
			out[i].Status, out[i].DecidedAt, out[i].Later = Expired, time.UnixMilli(at), time.Time{}
		}
		_, err = tx.ExecContext(ctx, `UPDATE approval_grant SET revoked = 1 WHERE used_by = 0 AND `+cond, args...)
		return err
	})
	return out, err
}

// PutOff has a pending request come back at a time, and with the zero time at
// once. It stays pending: nothing is decided, by this or by the time passing.
func (s *Store) PutOff(ctx context.Context, id int64, until time.Time) (Request, error) {
	var out Request
	err := s.tx(ctx, func(tx *sql.Tx) error {
		r, err := get(ctx, tx, id)
		if err != nil {
			return err
		}
		if !r.Status.Undecided() {
			return ErrDecided
		}
		at := int64(0)
		if !until.IsZero() {
			at = until.UnixMilli()
		}
		if _, err := tx.ExecContext(ctx, `UPDATE approval SET later = ? WHERE id = ?`, at, id); err != nil {
			return err
		}
		out, err = get(ctx, tx, id)
		return err
	})
	return out, err
}

// TakeUpDue brings back the requests whose time has come, and gives them.
func (s *Store) TakeUpDue(ctx context.Context, now time.Time) ([]Request, error) {
	var out []Request
	err := s.tx(ctx, func(tx *sql.Tx) (err error) {
		const due = `WHERE status = ? AND later <> 0 AND later <= ?`
		if out, err = list(ctx, tx, due+` ORDER BY created_at, id`, Pending, now.UnixMilli()); err != nil || len(out) == 0 {
			return err
		}
		for i := range out {
			out[i].Later = time.Time{}
		}
		_, err = tx.ExecContext(ctx, `UPDATE approval SET later = 0 `+due, Pending, now.UnixMilli())
		return err
	})
	return out, err
}

// NextLater is when the next one that is put off comes back, zero for none.
func (s *Store) NextLater(ctx context.Context) (time.Time, error) {
	var at sql.NullInt64
	if err := s.d.QueryRowContext(ctx, `SELECT min(later) FROM approval WHERE status = ? AND later <> 0`, Pending).Scan(&at); err != nil {
		return time.Time{}, fmt.Errorf("approval: next: %w", err)
	}
	if !at.Valid {
		return time.Time{}, nil
	}
	return time.UnixMilli(at.Int64), nil
}

// Pending lists what waits for the user across all whales, oldest first, those
// that are put off among them.
func (s *Store) Pending(ctx context.Context) ([]Request, error) {
	var out []Request
	err := s.tx(ctx, func(tx *sql.Tx) (err error) {
		out, err = list(ctx, tx, `WHERE status = ? ORDER BY created_at, id`, Pending)
		return err
	})
	return out, err
}

// Drafts lists the requests of a whale that are still being written, oldest
// first.
func (s *Store) Drafts(ctx context.Context, whaleID int64) ([]Request, error) {
	var out []Request
	err := s.tx(ctx, func(tx *sql.Tx) (err error) {
		out, err = list(ctx, tx, `WHERE whale_id = ? AND status = ? ORDER BY created_at, id`, whaleID, Drafting)
		return err
	})
	return out, err
}

// Lapsed lists the expired approvals of a whale that the user can still give,
// the newest first. One that was approved again, or asked for again since, is
// not among them.
func (s *Store) Lapsed(ctx context.Context, whaleID int64) ([]Request, error) {
	var out []Request
	err := s.tx(ctx, func(tx *sql.Tx) (err error) {
		out, err = list(ctx, tx, `WHERE whale_id = ? AND status = ? AND kind = ? AND fingerprint <> ''
			AND NOT EXISTS (SELECT 1 FROM approval_grant WHERE request_id = approval.id)
			AND NOT EXISTS (SELECT 1 FROM approval AS later WHERE later.whale_id = approval.whale_id
				AND later.task_id = approval.task_id AND later.fingerprint = approval.fingerprint AND later.id > approval.id)
			ORDER BY created_at DESC, id DESC`, whaleID, Expired, KindApproval)
		return err
	})
	return out, err
}

// PendingCounts gives the number of pending requests of each whale that has any,
// those that are put off apart from the others.
func (s *Store) PendingCounts(ctx context.Context) (now, later map[int64]int, err error) {
	rows, err := s.d.QueryContext(ctx, `SELECT whale_id, sum(later = 0), sum(later <> 0) FROM approval WHERE status = ? GROUP BY whale_id`, Pending)
	if err != nil {
		return nil, nil, fmt.Errorf("approval: count: %w", err)
	}
	defer rows.Close()
	now, later = map[int64]int{}, map[int64]int{}
	for rows.Next() {
		var whale int64
		var n, off int
		if err := rows.Scan(&whale, &n, &off); err != nil {
			return nil, nil, fmt.Errorf("approval: count: %w", err)
		}
		if n > 0 {
			now[whale] = n
		}
		if off > 0 {
			later[whale] = off
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("approval: count: %w", err)
	}
	return now, later, nil
}

// DeleteWhale removes everything this package holds for a whale.
func (s *Store) DeleteWhale(ctx context.Context, tx *sql.Tx, whaleID int64) error {
	for _, stmt := range []string{
		`DELETE FROM approval_grant WHERE whale_id = ?`,
		`DELETE FROM approval WHERE whale_id = ?`,
	} {
		if _, err := tx.ExecContext(ctx, stmt, whaleID); err != nil {
			return fmt.Errorf("approval: delete whale %d: %w", whaleID, err)
		}
	}
	return nil
}

// tx runs do in one write transaction.
func (s *Store) tx(ctx context.Context, do func(*sql.Tx) error) error {
	tx, err := s.d.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("approval: %w", err)
	}
	defer tx.Rollback()
	if err := do(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("approval: %w", err)
	}
	return nil
}

func get(ctx context.Context, tx *sql.Tx, id int64) (Request, error) {
	got, err := list(ctx, tx, `WHERE id = ?`, id)
	if err != nil {
		return Request{}, err
	}
	if len(got) == 0 {
		return Request{}, ErrNotFound
	}
	return got[0], nil
}

func list(ctx context.Context, tx *sql.Tx, tail string, args ...any) ([]Request, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, whale_id, task_id, kind, tool, summary, detail, about, choices,
		call_id, standing, loss, fingerprint, status, pre_approved, answer, later, created_at, decided_at,
		EXISTS (SELECT 1 FROM approval_grant WHERE request_id = approval.id) FROM approval `+tail, args...)
	if err != nil {
		return nil, fmt.Errorf("approval: read: %w", err)
	}
	defer rows.Close()
	var out []Request
	for rows.Next() {
		var r Request
		var detail, about, choices, lost string
		var later, created, decided int64
		if err := rows.Scan(&r.ID, &r.WhaleID, &r.TaskID, &r.Kind, &r.Tool, &r.Summary, &detail, &about, &choices,
			&r.CallID, &r.Standing, &lost, &r.Fingerprint, &r.Status, &r.PreApproved, &r.Answer, &later, &created, &decided, &r.Reapproved); err != nil {
			return nil, fmt.Errorf("approval: read: %w", err)
		}
		if detail != "" {
			r.Detail = json.RawMessage(detail)
		}
		if about != "" {
			r.About = json.RawMessage(about)
		}
		if err := json.Unmarshal([]byte(choices), &r.Choices); err != nil {
			return nil, fmt.Errorf("approval: read choices of %d: %w", r.ID, err)
		}
		if err := json.Unmarshal([]byte(lost), &r.Loss); err != nil {
			return nil, fmt.Errorf("approval: read the loss of %d: %w", r.ID, err)
		}
		r.CreatedAt = time.UnixMilli(created)
		if later != 0 {
			r.Later = time.UnixMilli(later)
		}
		if decided != 0 {
			r.DecidedAt = time.UnixMilli(decided)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("approval: read: %w", err)
	}
	return out, nil
}
