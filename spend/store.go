package spend

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"

	"github.com/liustack/mywhale/db"
)

// Migrations creates the tables of this package.
var Migrations = []db.Migration{{ID: "spend/0001-create", Stmts: []string{
	`CREATE TABLE spend (
		id INTEGER PRIMARY KEY,
		whale_id INTEGER NOT NULL,
		task_id INTEGER NOT NULL,
		run_id INTEGER NOT NULL,
		input INTEGER NOT NULL,
		output INTEGER NOT NULL,
		kind TEXT NOT NULL,
		attended INTEGER NOT NULL,
		at INTEGER NOT NULL
	)`,
	`CREATE INDEX spend_task ON spend (task_id) WHERE task_id != 0`,
	`CREATE INDEX spend_run ON spend (run_id) WHERE run_id != 0`,
	`CREATE INDEX spend_whale ON spend (whale_id, at)`,
	`CREATE INDEX spend_at ON spend (at)`,
}}, {ID: "spend/0002-cached-estimated", Stmts: []string{
	`ALTER TABLE spend ADD COLUMN cached INTEGER NOT NULL DEFAULT 0`,
	`ALTER TABLE spend ADD COLUMN estimated INTEGER NOT NULL DEFAULT 0`,
}}, {ID: "spend/0003-model", Stmts: []string{
	`ALTER TABLE spend ADD COLUMN model TEXT NOT NULL DEFAULT ''`,
}}}

// totals reads a Total.
const totals = `coalesce(sum(input), 0), coalesce(sum(output), 0), coalesce(sum(cached), 0),
	coalesce(sum(CASE WHEN estimated THEN input + output ELSE 0 END), 0)`

func (t *Total) fields() []any { return []any{&t.Input, &t.Output, &t.Cached, &t.Estimated} }

// Store reads and writes the ledger.
type Store struct {
	d   *sql.DB
	now func() time.Time
}

// NewStore returns a store on a database that has Migrations applied.
func NewStore(d *sql.DB, now func() time.Time) *Store {
	return &Store{d: d, now: now}
}

// Record adds a step and returns the totals including it. The day totals are
// those of today in loc.
func (s *Store) Record(ctx context.Context, n New, loc *time.Location) (Totals, error) {
	switch {
	case !slices.Contains([]Kind{KindTurn, KindCompaction, KindSubtask, KindTrial}, n.Kind):
		return Totals{}, fmt.Errorf("%w: %q", ErrKind, n.Kind)
	case n.Input < 0 || n.Output < 0 || n.Cached < 0:
		return Totals{}, ErrNegative
	case n.Cached > n.Input:
		return Totals{}, ErrCached
	case n.Attended && (n.TaskID != 0 || n.RunID != 0):
		return Totals{}, ErrAttended
	}
	tx, err := s.d.BeginTx(ctx, nil)
	if err != nil {
		return Totals{}, fmt.Errorf("spend: record: %w", err)
	}
	defer tx.Rollback()

	now := s.now()
	if _, err := tx.ExecContext(ctx, `INSERT INTO spend (whale_id, task_id, run_id, input, cached, output, kind, attended, estimated, model, at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		n.WhaleID, n.TaskID, n.RunID, n.Input, n.Cached, n.Output, n.Kind, n.Attended, n.Estimated, n.Model, now.UnixMilli()); err != nil {
		return Totals{}, fmt.Errorf("spend: record: %w", err)
	}
	var out Totals
	if n.TaskID != 0 {
		if out.Task, err = sum(ctx, tx, `task_id = ?`, n.TaskID); err != nil {
			return Totals{}, err
		}
	}
	if n.RunID != 0 {
		if out.Run, err = sum(ctx, tx, `run_id = ?`, n.RunID); err != nil {
			return Totals{}, err
		}
	}
	from, to := day(now, loc)
	if out.WhaleDay, err = sum(ctx, tx, `whale_id = ? AND at >= ? AND at < ?`, n.WhaleID, from, to); err != nil {
		return Totals{}, err
	}
	if out.UnattendedDay, err = sum(ctx, tx, `attended = 0 AND at >= ? AND at < ?`, from, to); err != nil {
		return Totals{}, err
	}
	if err := tx.Commit(); err != nil {
		return Totals{}, fmt.Errorf("spend: record: %w", err)
	}
	return out, nil
}

// day returns the bounds in unix milliseconds of the calendar day that holds
// t in loc.
func day(t time.Time, loc *time.Location) (from, to int64) {
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, loc).UnixMilli(), time.Date(y, m, d+1, 0, 0, 0, 0, loc).UnixMilli()
}

// Task is the total of a long task, its subtasks and compactions included.
func (s *Store) Task(ctx context.Context, taskID int64) (Total, error) {
	if taskID == 0 {
		return Total{}, ErrNoID
	}
	return sum(ctx, s.d, `task_id = ?`, taskID)
}

// Run is the total of a routine run.
func (s *Store) Run(ctx context.Context, runID int64) (Total, error) {
	if runID == 0 {
		return Total{}, ErrNoID
	}
	return sum(ctx, s.d, `run_id = ?`, runID)
}

// WhaleDay is what a whale used on the day that holds at in loc.
func (s *Store) WhaleDay(ctx context.Context, whaleID int64, at time.Time, loc *time.Location) (Total, error) {
	from, to := day(at, loc)
	return sum(ctx, s.d, `whale_id = ? AND at >= ? AND at < ?`, whaleID, from, to)
}

// UnattendedDay is what all whales used with nobody watching on the day that
// holds at in loc.
func (s *Store) UnattendedDay(ctx context.Context, at time.Time, loc *time.Location) (Total, error) {
	from, to := day(at, loc)
	return sum(ctx, s.d, `attended = 0 AND at >= ? AND at < ?`, from, to)
}

// Share is what one task, or one whale outside of any, used. Without a WhaleID
// it is that of whales that were deleted.
type Share struct {
	WhaleID int64
	TaskID  int64
	RunID   int64
	Total   Total
}

// Unattended says what UnattendedDay went on, the most first.
func (s *Store) Unattended(ctx context.Context, at time.Time, loc *time.Location) ([]Share, error) {
	from, to := day(at, loc)
	rows, err := s.d.QueryContext(ctx, `SELECT whale_id, task_id, run_id, `+totals+` FROM spend
		WHERE attended = 0 AND at >= ? AND at < ? GROUP BY whale_id, task_id, run_id
		ORDER BY sum(input) + sum(output) DESC, whale_id, task_id`, from, to)
	if err != nil {
		return nil, fmt.Errorf("spend: read: %w", err)
	}
	defer rows.Close()
	var out []Share
	for rows.Next() {
		var x Share
		if err := rows.Scan(append([]any{&x.WhaleID, &x.TaskID, &x.RunID}, x.Total.fields()...)...); err != nil {
			return nil, fmt.Errorf("spend: read: %w", err)
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func sum(ctx context.Context, q querier, cond string, args ...any) (Total, error) {
	var t Total
	err := q.QueryRowContext(ctx,
		`SELECT `+totals+` FROM spend WHERE `+cond, args...).
		Scan(t.fields()...)
	if err != nil {
		return Total{}, fmt.Errorf("spend: sum: %w", err)
	}
	return t, nil
}

// TaskEntries lists each step of a long task, oldest first.
func (s *Store) TaskEntries(ctx context.Context, taskID int64) ([]Entry, error) {
	if taskID == 0 {
		return nil, ErrNoID
	}
	return s.entries(ctx, `task_id = ?`, taskID)
}

// RunEntries lists each step of a routine run, oldest first.
func (s *Store) RunEntries(ctx context.Context, runID int64) ([]Entry, error) {
	if runID == 0 {
		return nil, ErrNoID
	}
	return s.entries(ctx, `run_id = ?`, runID)
}

func (s *Store) entries(ctx context.Context, cond string, args ...any) ([]Entry, error) {
	rows, err := s.d.QueryContext(ctx, `SELECT id, whale_id, task_id, run_id, input, cached, output, kind, attended, estimated, model, at
		FROM spend WHERE `+cond+` ORDER BY at, id`, args...)
	if err != nil {
		return nil, fmt.Errorf("spend: read: %w", err)
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		var e Entry
		var at int64
		if err := rows.Scan(&e.ID, &e.WhaleID, &e.TaskID, &e.RunID, &e.Input, &e.Cached, &e.Output, &e.Kind, &e.Attended, &e.Estimated, &e.Model, &at); err != nil {
			return nil, fmt.Errorf("spend: read: %w", err)
		}
		e.At = time.UnixMilli(at)
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("spend: read: %w", err)
	}
	return out, nil
}

// DeleteWhale takes a whale and its tasks out of the ledger. The numbers stay
// as nobody's: they were spent, and the totals of the day go by them.
func (s *Store) DeleteWhale(ctx context.Context, tx *sql.Tx, whaleID int64) error {
	if _, err := tx.ExecContext(ctx, `UPDATE spend SET whale_id = 0, task_id = 0, run_id = 0 WHERE whale_id = ?`, whaleID); err != nil {
		return fmt.Errorf("spend: delete whale %d: %w", whaleID, err)
	}
	return nil
}
