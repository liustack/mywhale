package routine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

var (
	// ErrTrialActive refuses a second trial of a whale at the same time.
	ErrTrialActive = errors.New("routine: this whale is trying a routine out already")
	// ErrNoTrial is for a step when the whale tries nothing out.
	ErrNoTrial = errors.New("routine: this whale is trying nothing out")
)

// keptTrials is how many trials of a routine stay on record.
const keptTrials = 5

// Trial is the record of one time a routine was tried out, by a whale that only
// looks. It is no Run: the schedule, the history and the count of failures know
// nothing of it.
type Trial struct {
	ID        int64
	RoutineID int64
	WhaleID   int64
	Title     string // of the routine, as they were tried
	Prompt    string
	Status    Status // StatusRunning, or how it ended
	TaskID    int64  // the long task doing it, 0 if none was begun
	StartedAt time.Time
	EndedAt   time.Time
	Note      string // on how it went
	Steps     []Step // what it did not do, in order
}

// Step is something a whale would have done in a trial.
type Step struct {
	Tool string
	Args string
	Asks bool // the user would have been asked first
	// About is what the application found out about the call, for whoever shows it.
	About string
}

// StartTrial records that a routine is being tried out. A paused one can be, and a
// reminder cannot, as it does nothing.
func (s *Store) StartTrial(ctx context.Context, routineID int64) (Trial, error) {
	var out Trial
	err := s.write(ctx, func(tx *sql.Tx) error {
		r, err := getRoutine(ctx, tx, routineID)
		if err != nil {
			return err
		}
		if r.Remind != "" {
			return ErrReminder
		}
		if r.FollowUp {
			return ErrFollowUp
		}
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM routine_trials WHERE whale_id = ? AND status = ?`, r.WhaleID, StatusRunning).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return ErrTrialActive
		}
		if err := deleteTrials(ctx, tx, `routine_id = ?1 AND id NOT IN
			(SELECT id FROM routine_trials WHERE routine_id = ?1 ORDER BY id DESC LIMIT ?2)`, routineID, keptTrials-1); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO routine_trials (routine_id, whale_id, title, prompt, status, started_at)
			VALUES (?, ?, ?, ?, ?, ?)`, routineID, r.WhaleID, r.Title, r.Prompt, StatusRunning, s.now().UnixMilli())
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		out, err = getTrial(ctx, tx, id)
		return err
	})
	return out, err
}

// DoTrial says which long task does a trial.
func (s *Store) DoTrial(ctx context.Context, id, taskID int64) error {
	return mustChange(s.db.ExecContext(ctx, `UPDATE routine_trials SET task_id = ? WHERE id = ?`, taskID, id))
}

// Hold adds a step to the trial a whale is at.
func (s *Store) Hold(ctx context.Context, whaleID int64, step Step) error {
	res, err := s.db.ExecContext(ctx, `INSERT INTO routine_trial_steps (trial_id, tool, args, asks, about)
		SELECT id, ?, ?, ?, ? FROM routine_trials WHERE whale_id = ? AND status = ?`, step.Tool, step.Args, step.Asks, step.About, whaleID, StatusRunning)
	if err = mustChange(res, err); errors.Is(err, ErrNotFound) {
		return ErrNoTrial
	}
	return err
}

// EndTrial ends a trial with a final status and a note about it.
func (s *Store) EndTrial(ctx context.Context, id int64, status Status, note string) (Trial, error) {
	if len(transitions[status]) > 0 {
		return Trial{}, fmt.Errorf("%w: %s", ErrTransition, status)
	}
	var out Trial
	err := s.write(ctx, func(tx *sql.Tx) error {
		t, err := getTrial(ctx, tx, id)
		if err != nil {
			return err
		}
		if t.Status != StatusRunning {
			return fmt.Errorf("%w: %s to %s", ErrTransition, t.Status, status)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE routine_trials SET status = ?, note = ?, ended_at = ? WHERE id = ?`,
			status, note, s.now().UnixMilli(), id); err != nil {
			return err
		}
		out, err = getTrial(ctx, tx, id)
		return err
	})
	return out, err
}

// Trial returns one record.
func (s *Store) Trial(ctx context.Context, id int64) (Trial, error) { return getTrial(ctx, s.db, id) }

// LastTrial returns the latest trial of a routine. ok is false when it was never
// tried.
func (s *Store) LastTrial(ctx context.Context, routineID int64) (t Trial, ok bool, err error) {
	all, err := selectTrials(ctx, s.db, `WHERE routine_id = ? ORDER BY id DESC LIMIT 1`, routineID)
	if err != nil || len(all) == 0 {
		return t, false, err
	}
	return all[0], true, nil
}

// OpenTrials gives the trials that have not ended. At startup those are the ones the
// last exit cut off.
func (s *Store) OpenTrials(ctx context.Context) ([]Trial, error) {
	return selectTrials(ctx, s.db, `WHERE status = ? ORDER BY id`, StatusRunning)
}

func getTrial(ctx context.Context, q querier, id int64) (Trial, error) {
	all, err := selectTrials(ctx, q, `WHERE id = ?`, id)
	if err != nil {
		return Trial{}, err
	}
	if len(all) == 0 {
		return Trial{}, ErrNotFound
	}
	return all[0], nil
}

func deleteTrials(ctx context.Context, tx *sql.Tx, which string, args ...any) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM routine_trial_steps WHERE trial_id IN (SELECT id FROM routine_trials WHERE `+which+`)`, args...); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM routine_trials WHERE `+which, args...)
	return err
}

func selectTrials(ctx context.Context, q querier, where string, args ...any) ([]Trial, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, routine_id, whale_id, title, prompt, status, task_id, started_at, ended_at, note
		FROM routine_trials `+where, args...)
	if err != nil {
		return nil, err
	}
	var out []Trial
	for rows.Next() {
		var t Trial
		var started, ended int64
		if err := rows.Scan(&t.ID, &t.RoutineID, &t.WhaleID, &t.Title, &t.Prompt, &t.Status, &t.TaskID, &started, &ended, &t.Note); err != nil {
			return nil, errors.Join(err, rows.Close())
		}
		t.StartedAt, t.EndedAt = fromMillis(started), fromMillis(ended)
		out = append(out, t)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Steps, err = selectSteps(ctx, q, out[i].ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func selectSteps(ctx context.Context, q querier, trialID int64) ([]Step, error) {
	rows, err := q.QueryContext(ctx, `SELECT tool, args, asks, about FROM routine_trial_steps WHERE trial_id = ? ORDER BY id`, trialID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Step
	for rows.Next() {
		var x Step
		if err := rows.Scan(&x.Tool, &x.Args, &x.Asks, &x.About); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}
