package routine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
)

var (
	ErrRunActive  = errors.New("routine: the previous run is not finished")
	ErrDuplicate  = errors.New("routine: a run for this time is already recorded")
	ErrNotEvent   = errors.New("routine: not an event routine")
	ErrPaused     = errors.New("routine: paused")
	ErrOtherWatch = errors.New("routine: watches another folder by now")
	ErrTransition = errors.New("routine: the run cannot go to that status")
)

// Status is where a run stands.
type Status string

const (
	StatusWaiting        Status = "waiting"
	StatusRunning        Status = "running"
	StatusDone           Status = "done"
	StatusFailed         Status = "failed"
	StatusInterrupted    Status = "interrupted"
	StatusOverCap        Status = "over_cap"        // stopped at a spending limit
	StatusSkippedExpired Status = "skipped_expired" // too late to make up
	StatusSkippedOverlap Status = "skipped_overlap" // the previous run was not finished
)

// transitions lists where a status may go. Anything absent is final.
var transitions = map[Status][]Status{
	StatusWaiting: {StatusRunning, StatusFailed, StatusInterrupted, StatusOverCap},
	StatusRunning: {StatusDone, StatusFailed, StatusInterrupted, StatusOverCap},
}

// Cause is what brought a run about.
type Cause string

const (
	TriggerScheduled Cause = "scheduled"
	TriggerCatchUp   Cause = "catch_up"
	TriggerManual    Cause = "manual"
	TriggerEvent     Cause = "event"
	TriggerResumed   Cause = "resumed" // the user let it go on after GiveUp
)

// lateAfter is how late an alarm may ring and still count as on time.
const lateAfter = time.Minute

// Run is the record of one time a routine came up.
type Run struct {
	ID        int64
	RoutineID int64
	DueAt     time.Time // for events and manual runs, when it happened
	Trigger   Cause
	Status    Status
	Missed    int   // earlier times folded into this one
	TaskID    int64 // the long task doing it, 0 if none
	StartedAt time.Time
	EndedAt   time.Time
	Note      string // one line on how it went
}

// Due records what has come due by now and returns the runs to start.
//
// Times missed since the last call make one record, for the latest of them.
// It is safe to call at any moment, again and concurrently. It is all or
// nothing, so no run is recorded without being returned.
func (s *Store) Due(ctx context.Context, now time.Time) ([]Run, error) {
	start, _, err := s.Check(ctx, now)
	return start, err
}

// Check is Due, and gives what was recorded without being run as well.
func (s *Store) Check(ctx context.Context, now time.Time) (start, skipped []Run, err error) {
	err = s.write(ctx, func(tx *sql.Tx) error {
		all, err := selectRoutines(ctx, tx, `WHERE paused = 0`)
		if err != nil {
			return err
		}
		for _, r := range all {
			latest, count, err := r.dueBy(now)
			if err != nil {
				return err
			}
			if count == 0 {
				continue
			}
			run := Run{RoutineID: r.ID, DueAt: latest, Trigger: TriggerScheduled, Status: StatusWaiting, Missed: count - 1}
			late := now.Sub(latest)
			if run.Missed > 0 || late > lateAfter {
				run.Trigger = TriggerCatchUp
			}
			if r.StaleAfter > 0 && late > r.StaleAfter {
				run.Status = StatusSkippedExpired
			}
			run, err = s.record(ctx, tx, run)
			switch {
			case errors.Is(err, ErrDuplicate):
			case err != nil:
				return err
			case run.Status == StatusWaiting:
				start = append(start, run)
			default:
				skipped = append(skipped, run)
			}
			if _, err := tx.ExecContext(ctx, `UPDATE routines SET cursor_ms = ? WHERE id = ?`, latest.UnixMilli(), r.ID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return start, skipped, nil
}

// dueBy counts the scheduled times after the cursor and up to now, and returns
// the latest.
func (r *stored) dueBy(now time.Time) (latest time.Time, count int, err error) {
	switch {
	case r.Trigger.Cron != "":
		x, err := parseExpr(r.Trigger.Cron)
		if err != nil {
			return latest, 0, fmt.Errorf("routine %d: %w", r.ID, err)
		}
		loc, err := r.location()
		if err != nil {
			return latest, 0, err
		}
		x.each(r.cursor, loc, func(t time.Time) bool {
			if t.After(now) {
				return false
			}
			latest, count = t, count+1
			return true
		})
	case r.Trigger.At.After(r.cursor) && !r.Trigger.At.After(now):
		latest, count = r.Trigger.At, 1
	}
	return latest, count, nil
}

// record inserts a run. A run that wants to start while another is unfinished
// is recorded as skipped. It returns ErrDuplicate if the routine already has a
// record for that time.
func (s *Store) record(ctx context.Context, tx *sql.Tx, run Run) (Run, error) {
	if run.Status == StatusWaiting {
		active, err := hasActive(ctx, tx, run.RoutineID)
		if err != nil {
			return Run{}, err
		}
		if active {
			run.Status = StatusSkippedOverlap
		}
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO routine_runs (routine_id, due_at, cause, status, missed)
		VALUES (?, ?, ?, ?, ?) ON CONFLICT (routine_id, due_at) DO NOTHING`,
		run.RoutineID, run.DueAt.UnixMilli(), run.Trigger, run.Status, run.Missed)
	if err != nil {
		return Run{}, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return Run{}, err
	} else if n == 0 {
		return Run{}, ErrDuplicate
	}
	if run.ID, err = res.LastInsertId(); err != nil {
		return Run{}, err
	}
	run.DueAt = fromMillis(run.DueAt.UnixMilli())
	// An unfinished run is never pruned, however old.
	_, err = tx.ExecContext(ctx, `DELETE FROM routine_runs
		WHERE routine_id = ?1 AND status NOT IN ('waiting', 'running')
		AND id NOT IN (SELECT id FROM routine_runs WHERE routine_id = ?1 ORDER BY id DESC LIMIT ?2)`,
		run.RoutineID, s.keep)
	return run, err
}

func hasActive(ctx context.Context, tx *sql.Tx, routineID int64) (bool, error) {
	var n int
	err := tx.QueryRowContext(ctx, `SELECT count(*) FROM routine_runs
		WHERE routine_id = ? AND status IN ('waiting', 'running')`, routineID).Scan(&n)
	return n > 0, err
}

// RunNow records a run the user asked for. The schedule is not affected, and a
// paused routine can be run too.
func (s *Store) RunNow(ctx context.Context, routineID int64) (Run, error) {
	var out Run
	err := s.write(ctx, func(tx *sql.Tx) error {
		if _, err := getRoutine(ctx, tx, routineID); err != nil {
			return err
		}
		active, err := hasActive(ctx, tx, routineID)
		if err != nil {
			return err
		}
		if active {
			return ErrRunActive
		}
		out, err = s.record(ctx, tx, Run{RoutineID: routineID, DueAt: s.now(), Trigger: TriggerManual, Status: StatusWaiting})
		return err
	})
	return out, err
}

// Seen gives the files of a watch that are dealt with, nil if none are on
// record.
func (s *Store) Seen(ctx context.Context, routineID int64, w Watch) (Files, error) {
	var seen string
	err := s.db.QueryRowContext(ctx, `SELECT seen FROM routines WHERE id = ? AND watch_path = ? AND watch_pattern = ?`,
		routineID, w.Path, w.Pattern).Scan(&seen)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrOtherWatch
	}
	if err != nil || seen == "" {
		return nil, err
	}
	var out Files
	if err := json.Unmarshal([]byte(seen), &out); err != nil {
		return nil, fmt.Errorf("routine %d: files: %w", routineID, err)
	}
	return out, nil
}

// See counts the files of a watch as dealt with, without a run.
func (s *Store) See(ctx context.Context, routineID int64, w Watch, files Files) error {
	return see(ctx, s.db, routineID, w, files)
}

// execer is the database, or a transaction in it.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func see(ctx context.Context, x execer, routineID int64, w Watch, files Files) error {
	seen, err := files.encode()
	if err != nil {
		return err
	}
	err = mustChange(x.ExecContext(ctx, `UPDATE routines SET seen = ? WHERE id = ? AND watch_path = ? AND watch_pattern = ?`,
		seen, routineID, w.Path, w.Pattern))
	if errors.Is(err, ErrNotFound) {
		return ErrOtherWatch
	}
	return err
}

// RecordEvent records that a routine's folder changed at the given time, and
// counts the files as dealt with. It does both or neither, so that no file is
// passed over without a record. Start the run only if its status is waiting.
func (s *Store) RecordEvent(ctx context.Context, routineID int64, w Watch, files Files, at time.Time) (Run, error) {
	var out Run
	err := s.write(ctx, func(tx *sql.Tx) error {
		r, err := getRoutine(ctx, tx, routineID)
		switch {
		case err != nil:
			return err
		case r.Trigger.Watch == Watch{}:
			return ErrNotEvent
		case r.Paused:
			return ErrPaused
		}
		if err := see(ctx, tx, routineID, w, files); err != nil {
			return err
		}
		out, err = s.record(ctx, tx, Run{RoutineID: routineID, DueAt: at, Trigger: TriggerEvent, Status: StatusWaiting})
		return err
	})
	return out, err
}

// Start marks a waiting run as running, done by the given long task (0: none).
func (s *Store) Start(ctx context.Context, runID, taskID int64) error {
	return s.move(ctx, runID, StatusRunning,
		`UPDATE routine_runs SET status = ?, task_id = ?, started_at = ? WHERE id = ?`,
		StatusRunning, taskID, s.now().UnixMilli(), runID)
}

// Finish ends a run with a final status and a line about it.
func (s *Store) Finish(ctx context.Context, runID int64, status Status, note string) error {
	if status == StatusRunning {
		return fmt.Errorf("%w: use Start", ErrTransition)
	}
	return s.write(ctx, func(tx *sql.Tx) error { return s.finish(ctx, tx, runID, status, note) })
}

func (s *Store) finish(ctx context.Context, tx *sql.Tx, runID int64, status Status, note string) error {
	return moveRun(ctx, tx, runID, status,
		`UPDATE routine_runs SET status = ?, note = ?, ended_at = ? WHERE id = ?`,
		status, note, s.now().UnixMilli(), runID)
}

// GiveUp is Finish, and pauses the routine with it, so that no other run gets
// in between. It reports whether the routine was on until then.
func (s *Store) GiveUp(ctx context.Context, runID int64, status Status, note string) (was bool, err error) {
	err = s.write(ctx, func(tx *sql.Tx) error {
		if err := s.finish(ctx, tx, runID, status, note); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `UPDATE routines SET paused = 1, stopped = 0, updated_at = ?
			WHERE id = (SELECT routine_id FROM routine_runs WHERE id = ?) AND paused = 0`, s.now().UnixMilli(), runID)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		was = n > 0
		return err
	})
	return was, err
}

// MakeUp lets a paused routine go on from now, and records one run for what it
// missed. It does nothing to one that is not paused, and gives false. Start the
// run only if its status is waiting.
func (s *Store) MakeUp(ctx context.Context, routineID int64) (run Run, ok bool, err error) {
	err = s.write(ctx, func(tx *sql.Tx) error {
		r, err := getRoutine(ctx, tx, routineID)
		if err != nil || !r.Paused {
			return err
		}
		if err := s.resume(ctx, tx, routineID); err != nil {
			return err
		}
		ok = true
		run, err = s.record(ctx, tx, Run{RoutineID: routineID, DueAt: s.now(), Trigger: TriggerResumed, Status: StatusWaiting})
		return err
	})
	return run, ok && err == nil, err
}

func (s *Store) move(ctx context.Context, runID int64, to Status, update string, args ...any) error {
	return s.write(ctx, func(tx *sql.Tx) error { return moveRun(ctx, tx, runID, to, update, args...) })
}

func moveRun(ctx context.Context, tx *sql.Tx, runID int64, to Status, update string, args ...any) error {
	var from Status
	err := tx.QueryRowContext(ctx, `SELECT status FROM routine_runs WHERE id = ?`, runID).Scan(&from)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if !slices.Contains(transitions[from], to) {
		return fmt.Errorf("%w: %s to %s", ErrTransition, from, to)
	}
	_, err = tx.ExecContext(ctx, update, args...)
	return err
}

// Reconcile is for startup: runs left unfinished by the last exit become
// interrupted and are returned. They are not run again.
func (s *Store) Reconcile(ctx context.Context) ([]Run, error) {
	var out []Run
	err := s.write(ctx, func(tx *sql.Tx) error {
		runs, err := selectRuns(ctx, tx, `WHERE status IN ('waiting', 'running') ORDER BY id`)
		if err != nil {
			return err
		}
		now := fromMillis(s.now().UnixMilli())
		for i := range runs {
			runs[i].Status, runs[i].EndedAt = StatusInterrupted, now
			if _, err := tx.ExecContext(ctx, `UPDATE routine_runs SET status = ?, ended_at = ? WHERE id = ?`,
				StatusInterrupted, now.UnixMilli(), runs[i].ID); err != nil {
				return err
			}
		}
		out = runs
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Run returns one record.
func (s *Store) Run(ctx context.Context, id int64) (Run, error) {
	runs, err := selectRuns(ctx, s.db, `WHERE id = ?`, id)
	if err != nil {
		return Run{}, err
	}
	if len(runs) == 0 {
		return Run{}, ErrNotFound
	}
	return runs[0], nil
}

// Runs returns a routine's history, newest first.
func (s *Store) Runs(ctx context.Context, routineID int64) ([]Run, error) {
	return selectRuns(ctx, s.db, `WHERE routine_id = ? ORDER BY id DESC`, routineID)
}

func selectRuns(ctx context.Context, q querier, where string, args ...any) ([]Run, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, routine_id, due_at, cause, status, missed, task_id,
		started_at, ended_at, note FROM routine_runs `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Run
	for rows.Next() {
		var r Run
		var due, started, ended int64
		if err := rows.Scan(&r.ID, &r.RoutineID, &due, &r.Trigger, &r.Status, &r.Missed, &r.TaskID,
			&started, &ended, &r.Note); err != nil {
			return nil, err
		}
		r.DueAt, r.StartedAt, r.EndedAt = fromMillis(due), fromMillis(started), fromMillis(ended)
		out = append(out, r)
	}
	return out, rows.Err()
}
