package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/artifact"
	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/memory"
	"github.com/liustack/mywhale/routine"
	"github.com/liustack/mywhale/spend"
	"github.com/liustack/mywhale/task"
	"github.com/liustack/mywhale/whale"
)

// Migrations is the schema of every business package and of the engine, for
// db.Open.
var Migrations = slices.Concat(whale.Migrations, memory.Migrations, approval.Migrations,
	spend.Migrations, task.Migrations, routine.Migrations, artifact.Migrations, own)

// own holds how far the engine has come with a whale, which no business
// package has a place for: losing it would tell the whale or the user the same
// thing twice, or not at all.
var own = []db.Migration{{ID: "engine/0001-create", Stmts: []string{
	// told is the last memory change the whale was told of, shown the last one
	// of its own the user was shown. handoff is the newest note to itself.
	`CREATE TABLE engine_whale (
		whale_id INTEGER PRIMARY KEY,
		told INTEGER NOT NULL,
		shown INTEGER NOT NULL,
		handoff TEXT NOT NULL DEFAULT '',
		handoff_at INTEGER NOT NULL DEFAULT 0
	)`,
	// persona is a fingerprint of the one the session began with. renewed says
	// that its context was lost and the next message has to make up for it.
	`CREATE TABLE engine_session (
		segment_id INTEGER PRIMARY KEY,
		whale_id INTEGER NOT NULL,
		persona TEXT NOT NULL,
		renewed INTEGER NOT NULL
	)`,
	// One row for each round of tidying up.
	`CREATE TABLE engine_tidy (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		whale_id INTEGER NOT NULL,
		cause TEXT NOT NULL,
		batch_id INTEGER NOT NULL,
		after_change INTEGER NOT NULL,
		outcome TEXT NOT NULL,
		handoff TEXT NOT NULL DEFAULT '',
		started_at INTEGER NOT NULL,
		ended_at INTEGER NOT NULL DEFAULT 0
	)`,
	`CREATE INDEX engine_tidy_whale ON engine_tidy (whale_id, id)`,
}}}

type store struct{ d *sql.DB }

// progress is a row of engine_whale.
type progress struct {
	told, shown int64
	handoff     string
	handoffAt   time.Time
}

func (s store) progress(ctx context.Context, whaleID int64) (p progress, ok bool, err error) {
	var at int64
	err = s.d.QueryRowContext(ctx, `SELECT told, shown, handoff, handoff_at FROM engine_whale WHERE whale_id = ?`, whaleID).
		Scan(&p.told, &p.shown, &p.handoff, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return progress{}, false, nil
	}
	p.handoffAt = time.UnixMilli(at)
	return p, err == nil, err
}

func (s store) addWhale(ctx context.Context, whaleID, change int64) error {
	_, err := s.d.ExecContext(ctx, `INSERT INTO engine_whale (whale_id, told, shown) VALUES (?, ?, ?)`, whaleID, change, change)
	return err
}

func (s store) setTold(ctx context.Context, whaleID, change int64) error {
	_, err := s.d.ExecContext(ctx, `UPDATE engine_whale SET told = ? WHERE whale_id = ?`, change, whaleID)
	return err
}

func (s store) setShown(ctx context.Context, whaleID, change int64) error {
	_, err := s.d.ExecContext(ctx, `UPDATE engine_whale SET shown = ? WHERE whale_id = ?`, change, whaleID)
	return err
}

// session gives what is known of a dsh session. One without a record was cut
// off while it was opened: its empty persona gets it replaced.
func (s store) session(ctx context.Context, segmentID int64) (persona string, renewed bool, err error) {
	err = s.d.QueryRowContext(ctx, `SELECT persona, renewed FROM engine_session WHERE segment_id = ?`, segmentID).
		Scan(&persona, &renewed)
	if errors.Is(err, sql.ErrNoRows) {
		return "", true, nil
	}
	return persona, renewed, err
}

func (s store) addSession(ctx context.Context, segmentID, whaleID int64, persona string) error {
	_, err := s.d.ExecContext(ctx, `INSERT INTO engine_session (segment_id, whale_id, persona, renewed) VALUES (?, ?, ?, 1)`,
		segmentID, whaleID, persona)
	return err
}

func (s store) setRenewed(ctx context.Context, segmentID int64, renewed bool) error {
	_, err := s.d.ExecContext(ctx, `UPDATE engine_session SET renewed = ? WHERE segment_id = ?`, renewed, segmentID)
	return err
}

// Outcomes of a round of tidying up.
const (
	tidyRunning = "running"
	tidyDone    = "done"
	tidyFailed  = "failed"
	tidySkipped = "skipped" // over the limit of what may be spent unwatched
)

type tidyRow struct {
	id, batch, after int64
	cause, outcome   string
	handoff          string
	startedAt        time.Time
}

func (s store) startTidy(ctx context.Context, whaleID int64, cause string, batch, after int64, now time.Time) (int64, error) {
	res, err := s.d.ExecContext(ctx, `INSERT INTO engine_tidy (whale_id, cause, batch_id, after_change, outcome, started_at)
		VALUES (?, ?, ?, ?, ?, ?)`, whaleID, cause, batch, after, tidyRunning, now.UnixMilli())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// endTidy records how a round ended, and keeps its handoff for the whale.
func (s store) endTidy(ctx context.Context, id, whaleID int64, outcome, handoff string, now time.Time) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE engine_tidy SET outcome = ?, handoff = ?, ended_at = ? WHERE id = ?`,
			outcome, handoff, now.UnixMilli(), id); err != nil || handoff == "" {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE engine_whale SET handoff = ?, handoff_at = ? WHERE whale_id = ?`,
			handoff, now.UnixMilli(), whaleID)
		return err
	})
}

// reconcileTidy ends the rounds that were cut off with the last run.
func (s store) reconcileTidy(ctx context.Context, now time.Time) error {
	_, err := s.d.ExecContext(ctx, `UPDATE engine_tidy SET outcome = ?, ended_at = ? WHERE outcome = ?`,
		tidyFailed, now.UnixMilli(), tidyRunning)
	return err
}

func (s store) tidies(ctx context.Context, whaleID int64, limit int) ([]tidyRow, error) {
	rows, err := s.d.QueryContext(ctx, `SELECT id, batch_id, after_change, cause, outcome, handoff, started_at
		FROM engine_tidy WHERE whale_id = ? ORDER BY id DESC LIMIT ?`, whaleID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []tidyRow
	for rows.Next() {
		var r tidyRow
		var at int64
		if err := rows.Scan(&r.id, &r.batch, &r.after, &r.cause, &r.outcome, &r.handoff, &at); err != nil {
			return nil, err
		}
		r.startedAt = time.UnixMilli(at)
		out = append(out, r)
	}
	return out, rows.Err()
}

// isTidyBatch says whether a batch of memory changes came from tidying up.
func (s store) isTidyBatch(ctx context.Context, whaleID, batch int64) (bool, error) {
	var n int
	err := s.d.QueryRowContext(ctx, `SELECT count(*) FROM engine_tidy WHERE whale_id = ? AND batch_id = ?`, whaleID, batch).Scan(&n)
	return n > 0, err
}

func (s store) deleteWhale(ctx context.Context, tx *sql.Tx, whaleID int64) error {
	for _, table := range []string{"engine_whale", "engine_session", "engine_tidy"} {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE whale_id = ?`, whaleID); err != nil {
			return fmt.Errorf("engine: delete whale %d: %w", whaleID, err)
		}
	}
	return nil
}

func (s store) write(ctx context.Context, f func(*sql.Tx) error) error {
	tx, err := s.d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}
