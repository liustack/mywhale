package task

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/liustack/mywhale/db"
)

// Migrations creates the tables of this package.
var Migrations = []db.Migration{{ID: "task/1-tables", Stmts: []string{
	`CREATE TABLE task (
		id INTEGER PRIMARY KEY,
		whale_id INTEGER NOT NULL,
		title TEXT NOT NULL,
		brief TEXT NOT NULL,
		phase TEXT NOT NULL,
		message_id INTEGER NOT NULL,
		routine_run_id INTEGER NOT NULL,
		memory_id INTEGER NOT NULL,
		work_dir TEXT NOT NULL,
		token_limit INTEGER NOT NULL,
		summary TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL,
		started_at INTEGER NOT NULL,
		ended_at INTEGER NOT NULL DEFAULT 0,
		handoff_id INTEGER NOT NULL DEFAULT 0,
		card_id INTEGER NOT NULL DEFAULT 0,
		note TEXT NOT NULL DEFAULT '',
		copy TEXT NOT NULL DEFAULT '',
		branch TEXT NOT NULL DEFAULT '',
		round INTEGER NOT NULL DEFAULT 0,
		follow_up TEXT NOT NULL DEFAULT '',
		woken_by INTEGER NOT NULL DEFAULT 0,
		changed INTEGER NOT NULL DEFAULT -1,
		woken_at INTEGER NOT NULL DEFAULT 0,
		trial_id INTEGER NOT NULL DEFAULT 0
	)`,
	`CREATE INDEX task_whale ON task (whale_id, created_at)`,
	`CREATE INDEX task_phase ON task (phase, updated_at)`,
	// data is what a kind that the application finds has more, see foundData.
	`CREATE TABLE task_evidence (
		id INTEGER PRIMARY KEY,
		task_id INTEGER NOT NULL,
		kind TEXT NOT NULL,
		path TEXT NOT NULL,
		result_id INTEGER NOT NULL,
		excerpt TEXT NOT NULL,
		url TEXT NOT NULL,
		verified INTEGER NOT NULL,
		reason TEXT NOT NULL,
		round INTEGER NOT NULL DEFAULT 0,
		data TEXT NOT NULL DEFAULT ''
	)`,
	`CREATE INDEX task_evidence_task ON task_evidence (task_id)`,
	`CREATE TABLE task_snapshot (
		task_id INTEGER PRIMARY KEY,
		data BLOB NOT NULL
	)`,
}}, {ID: "task/2-follow", Stmts: []string{
	// follow is New.Follow.
	`ALTER TABLE task ADD COLUMN follow INTEGER NOT NULL DEFAULT 0`,
}}, {ID: "task/3-later", Stmts: []string{
	// later is Task.Later, in milliseconds, 0 for none.
	`ALTER TABLE task ADD COLUMN later INTEGER NOT NULL DEFAULT 0`,
}}}

// foundData is what the column data of task_evidence keeps, empty for the kinds
// that are handed in.
type foundData struct {
	Tests   *Tests   `json:"tests,omitempty"`
	Commits []Commit `json:"commits,omitempty"`
	Pull    *Pull    `json:"pull,omitempty"`
	Found   bool     `json:"found,omitempty"`
}

// Store reads and writes long tasks.
type Store struct {
	// Stat reads the file system when file evidence is checked.
	Stat func(path string) (fs.FileInfo, error)

	d   *sql.DB
	now func() time.Time
}

// NewStore returns a store on a database that has Migrations applied.
func NewStore(d *sql.DB, now func() time.Time) *Store {
	return &Store{Stat: os.Stat, d: d, now: now}
}

// Create stores a new task, which starts Running.
func (s *Store) Create(ctx context.Context, n New) (Task, error) {
	if n.Origin == (Origin{}) {
		return Task{}, ErrNoOrigin
	}
	at := s.now().UnixMilli()
	res, err := s.d.ExecContext(ctx, `INSERT INTO task
		(whale_id, title, brief, phase, message_id, routine_run_id, memory_id, handoff_id, trial_id, work_dir, token_limit, follow, created_at, updated_at, started_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		n.WhaleID, n.Title, n.Brief, Running, n.Origin.MessageID, n.Origin.RoutineRunID, n.Origin.MemoryID, n.Origin.HandoffID, n.Origin.TrialID,
		n.WorkDir, n.TokenLimit, n.Follow, at, at, at)
	if err != nil {
		return Task{}, fmt.Errorf("task: create: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Task{}, fmt.Errorf("task: create: %w", err)
	}
	return s.Get(ctx, id)
}

// Get returns one task with its evidence.
func (s *Store) Get(ctx context.Context, id int64) (Task, error) {
	got, err := s.query(ctx, `WHERE id = ?`, id)
	if err != nil {
		return Task{}, err
	}
	if len(got) == 0 {
		return Task{}, ErrNotFound
	}
	return got[0], nil
}

// OnCard returns the task whose messages hang under a card, which is a card of
// its own or that of a run of a routine.
func (s *Store) OnCard(ctx context.Context, cardID int64) (Task, error) {
	got, err := s.query(ctx, `WHERE card_id = ?`, cardID)
	if err != nil {
		return Task{}, err
	}
	if len(got) != 1 {
		return Task{}, fmt.Errorf("%w: %d on card %d", ErrNotFound, len(got), cardID)
	}
	return got[0], nil
}

// Place records where a new task is shown and where it works, which are only
// known once it has a number.
func (s *Store) Place(ctx context.Context, id, cardID int64, workDir string) error {
	return s.set(ctx, id, `card_id = ?, work_dir = ?`, cardID, workDir)
}

// SetNote replaces the line that says where the task is.
func (s *Store) SetNote(ctx context.Context, id int64, note string) error {
	return s.set(ctx, id, `note = ?`, note)
}

// SetCopy records the copy a task works in, and its branch.
func (s *Store) SetCopy(ctx context.Context, id int64, copy, branch string) error {
	return s.set(ctx, id, `copy = ?, branch = ?`, copy, branch)
}

// SetChanged records how many files the latest round changed, -1 for not known.
func (s *Store) SetChanged(ctx context.Context, id int64, n int) error {
	return s.set(ctx, id, `changed = ?`, n)
}

// SetTokenLimit replaces the limit, 0 for none.
func (s *Store) SetTokenLimit(ctx context.Context, id, limit int64) error {
	return s.set(ctx, id, `token_limit = ?`, limit)
}

func (s *Store) set(ctx context.Context, id int64, columns string, args ...any) error {
	res, err := s.d.ExecContext(ctx, `UPDATE task SET `+columns+` WHERE id = ?`, append(args, id)...)
	if err != nil {
		return fmt.Errorf("task: update %d: %w", id, err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return cmp.Or(err, ErrNotFound)
	}
	return nil
}

// Also is more to write in the transaction that changes a task, given the
// task as it is then: what the change is to come with, or not at all. nil is
// for nothing.
type Also func(tx *sql.Tx, k Task) error

// Move changes the phase of a task that is not ending. Going from
// Interrupted back to Running starts it anew.
func (s *Store) Move(ctx context.Context, id int64, to Phase, also Also) (Task, error) {
	if to == Verified || to == Claimed || to == Failed {
		return Task{}, ErrOutcome
	}
	return s.change(ctx, id, also, func(_ *sql.Tx, k *Task, at time.Time) error {
		if !CanMove(k.Phase, to) {
			return fmt.Errorf("%w: %s to %s", ErrTransition, k.Phase, to)
		}
		if k.Phase == Interrupted && to == Running {
			k.StartedAt = at
		}
		k.Phase = to
		return nil
	})
}

// Wake takes a task that is Asleep up again, for more of the same job. It starts
// a new round: the summary, the evidence and what it changed are of the round
// before, and files count from now. messageID is what it was woken over, 0 for
// nothing in particular.
func (s *Store) Wake(ctx context.Context, id int64, followUp string, messageID int64) (Task, error) {
	return s.change(ctx, id, nil, func(tx *sql.Tx, k *Task, at time.Time) error {
		if !Asleep(k.Phase) {
			return fmt.Errorf("%w: %s cannot be woken", ErrTransition, k.Phase)
		}
		k.Phase, k.Summary, k.StartedAt = Running, "", at
		_, err := tx.ExecContext(ctx, `UPDATE task SET round = round + 1, follow_up = ?, woken_by = ?, changed = -1, woken_at = ? WHERE id = ?`,
			followUp, messageID, at.UnixMilli(), id)
		return err
	})
}

// Fail ends a task that did not work out.
func (s *Store) Fail(ctx context.Context, id int64, summary string, also Also) (Task, error) {
	return s.change(ctx, id, also, func(_ *sql.Tx, k *Task, _ time.Time) error {
		if !CanMove(k.Phase, Failed) {
			return fmt.Errorf("%w: %s to %s", ErrTransition, k.Phase, Failed)
		}
		k.Phase, k.Summary = Failed, summary
		return nil
	})
}

// Finish checks the evidence and ends the task as Verified when at least one
// piece passes and none is wrong, else as Claimed. A link proves nothing and is
// not wrong either. found is what Find gave. It comes after what was handed in,
// or in place of it where that is the same thing.
func (s *Store) Finish(ctx context.Context, id int64, summary string, evidence, found []Evidence, also Also) (Task, error) {
	return s.change(ctx, id, also, func(tx *sql.Tx, k *Task, _ time.Time) error {
		// Verified and Claimed are reachable from the same phases.
		if !CanMove(k.Phase, Claimed) {
			return fmt.Errorf("%w: %s cannot be finished", ErrTransition, k.Phase)
		}
		checked, rest := slices.Clone(evidence), slices.Clone(found)
		for i, e := range evidence {
			if at := slices.IndexFunc(rest, e.same); at >= 0 {
				checked[i] = rest[at]
				rest = slices.Delete(rest, at, at+1)
				continue
			}
			reason, err := s.check(e, *k)
			if err != nil {
				return err
			}
			checked[i].Verified, checked[i].Reason = reason == "", reason
		}
		for _, e := range rest {
			e.Found = true
			checked = append(checked, e)
		}
		for _, e := range checked {
			data, err := e.data()
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO task_evidence
				(task_id, round, kind, path, result_id, excerpt, url, verified, reason, data) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				k.ID, k.Round, e.Kind, e.Path, e.ResultID, e.Excerpt, e.URL, e.Verified, e.Reason, data); err != nil {
				return err
			}
		}
		k.Phase, k.Summary = Outcome(checked), summary
		return nil
	})
}

// same says whether evidence that was handed in is what the application found.
func (e Evidence) same(found Evidence) bool {
	switch e.Kind {
	case EvidenceCommand:
		return e.ResultID != 0 && e.ResultID == found.ResultID
	case EvidenceLink:
		return e.URL != "" && e.URL == found.URL
	}
	return false
}

// data is what is kept in the column of that name.
func (e Evidence) data() (string, error) {
	d := foundData{Tests: e.Tests, Commits: e.Commits, Pull: e.Pull, Found: e.Found}
	if d.Tests == nil && len(d.Commits) == 0 && d.Pull == nil {
		return "", nil
	}
	out, err := json.Marshal(d)
	return string(out), err
}

// check returns why the evidence does not pass, or "" when it does.
func (s *Store) check(e Evidence, k Task) (Reason, error) {
	return Check(e, k.Since(), k.RunDir(), s.Stat)
}

// Check returns why a piece of evidence does not pass, or "" when it does. A file
// passes when it was changed at since or later. A relative path is taken in dir,
// and does not pass when dir is "". stat reads the file system.
func Check(e Evidence, since time.Time, dir string, stat func(string) (fs.FileInfo, error)) (Reason, error) {
	switch e.Kind {
	case EvidenceCommand:
		if e.ResultID == 0 {
			return ReasonNoResult, nil
		}
		if e.Own {
			return ReasonOwnCommand, nil
		}
		return "", nil
	case EvidenceLink:
		return ReasonLink, nil
	case EvidenceFile:
	default:
		return "", fmt.Errorf("%w: %q", ErrEvidenceKind, e.Kind)
	}
	path := e.Path
	if path == "" {
		return ReasonNoPath, nil
	}
	if !filepath.IsAbs(path) {
		if dir == "" {
			return ReasonRelative, nil
		}
		path = filepath.Join(dir, path)
	}
	info, err := stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return ReasonMissing, nil
	case err != nil:
		return ReasonUnreadable, nil
	case !info.Mode().IsRegular():
		return ReasonNotFile, nil
	case info.ModTime().Before(since):
		return ReasonOld, nil
	}
	if reason := Hollow(path, info.Size()); reason != "" || !isPage(path) {
		return reason, nil
	}
	switch seen := e.Seen; {
	case seen == nil || seen.Size != info.Size() || !seen.Modified.Equal(info.ModTime()):
		return ReasonPageNotSeen, nil
	case !seen.Sound:
		return ReasonPageErrors, nil
	}
	return "", nil
}

// SeeAgain takes in what came of opening a web page that was evidence of a task
// and could not be seen when that was finished. The task may become Verified with
// it. A page that was changed after the end is not what was handed in. changed is
// false when nothing came of it.
func (s *Store) SeeAgain(ctx context.Context, id int64, path string, seen Seen) (k Task, changed bool, err error) {
	tx, err := s.d.BeginTx(ctx, nil)
	if err != nil {
		return Task{}, false, fmt.Errorf("task: %w", err)
	}
	defer tx.Rollback()
	got, err := query(ctx, tx, `WHERE id = ?`, id)
	if err != nil {
		return Task{}, false, err
	}
	if len(got) == 0 {
		return Task{}, false, ErrNotFound
	}
	k = got[0]
	if k.Phase != Claimed || seen.Modified.After(k.EndedAt) {
		return k, false, nil
	}
	for i, e := range k.Evidence {
		if e.Kind != EvidenceFile || e.Path != path || e.Reason != ReasonPageNotSeen {
			continue
		}
		e.Seen = &seen
		reason, err := s.check(e, k)
		if err != nil {
			return Task{}, false, err
		}
		if reason == ReasonPageNotSeen {
			continue
		}
		k.Evidence[i].Verified, k.Evidence[i].Reason, changed = reason == "", reason, true
		if _, err := tx.ExecContext(ctx, `UPDATE task_evidence SET verified = ?, reason = ?
			WHERE task_id = ? AND round = ? AND kind = ? AND path = ? AND reason = ?`,
			reason == "", reason, id, k.Round, EvidenceFile, path, ReasonPageNotSeen); err != nil {
			return Task{}, false, fmt.Errorf("task: update %d: %w", id, err)
		}
	}
	if !changed {
		return k, false, nil
	}
	k.Phase = Outcome(k.Evidence)
	if _, err := tx.ExecContext(ctx, `UPDATE task SET phase = ?, updated_at = ?, later = 0 WHERE id = ?`, k.Phase, s.now().UnixMilli(), id); err != nil {
		return Task{}, false, fmt.Errorf("task: update %d: %w", id, err)
	}
	if err := tx.Commit(); err != nil {
		return Task{}, false, fmt.Errorf("task: update %d: %w", id, err)
	}
	return k, true, nil
}

// Outcome is what checked evidence makes of a task that is said to be done:
// Verified when at least one piece passed and none that counts failed. What was
// not handed in cannot make it so, only keep it from being so.
func Outcome(evidence []Evidence) Phase {
	var passed bool
	for _, e := range evidence {
		if !e.Verified && e.Reason.Counts() {
			return Claimed
		}
		passed = passed || e.Verified && !e.Found
	}
	if passed {
		return Verified
	}
	return Claimed
}

// change reads a task, lets edit alter it, and writes it back in one
// transaction, with also.
func (s *Store) change(ctx context.Context, id int64, also Also, edit func(*sql.Tx, *Task, time.Time) error) (Task, error) {
	tx, err := s.d.BeginTx(ctx, nil)
	if err != nil {
		return Task{}, fmt.Errorf("task: %w", err)
	}
	defer tx.Rollback()

	got, err := query(ctx, tx, `WHERE id = ?`, id)
	if err != nil {
		return Task{}, err
	}
	if len(got) == 0 {
		return Task{}, ErrNotFound
	}
	k := got[0]
	at := time.UnixMilli(s.now().UnixMilli())
	if err := edit(tx, &k, at); err != nil {
		return Task{}, err
	}
	var ended int64
	if len(transitions[k.Phase]) == 0 {
		ended = at.UnixMilli()
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE task SET phase = ?, summary = ?, updated_at = ?, started_at = ?, ended_at = ?, later = 0 WHERE id = ?`,
		k.Phase, k.Summary, at.UnixMilli(), k.StartedAt.UnixMilli(), ended, id); err != nil {
		return Task{}, fmt.Errorf("task: update %d: %w", id, err)
	}
	got, err = query(ctx, tx, `WHERE id = ?`, id)
	if err != nil {
		return Task{}, err
	}
	if also != nil {
		if err := also(tx, got[0]); err != nil {
			return Task{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Task{}, fmt.Errorf("task: update %d: %w", id, err)
	}
	return got[0], nil
}

// Reconcile marks as Interrupted every task that was waiting on a process.
// Call it at start-up, when no process from the last run is left. It returns
// the tasks it changed, which also gets in the same transaction.
func (s *Store) Reconcile(ctx context.Context, also func(tx *sql.Tx, cut []Task) error) ([]Task, error) {
	tx, err := s.d.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("task: reconcile: %w", err)
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx,
		`UPDATE task SET phase = ?, updated_at = ?, later = 0 WHERE phase IN (?, ?, ?) RETURNING id`,
		Interrupted, s.now().UnixMilli(), Running, AwaitingApproval, AwaitingAnswer)
	if err != nil {
		return nil, fmt.Errorf("task: reconcile: %w", err)
	}
	var ids []any
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, fmt.Errorf("task: reconcile: %w", err)
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("task: reconcile: %w", err)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	cut, err := query(ctx, tx, `WHERE id IN (`+marks(len(ids))+`) ORDER BY id`, ids...)
	if err != nil {
		return nil, err
	}
	if also != nil {
		if err := also(tx, cut); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("task: reconcile: %w", err)
	}
	return cut, nil
}

// ByWhale lists the tasks of a whale, newest first. With phases given, only
// tasks in one of them. A trial is not among them: nothing was done in it.
func (s *Store) ByWhale(ctx context.Context, whaleID int64, phases ...Phase) ([]Task, error) {
	where, args := `WHERE whale_id = ? AND trial_id = 0`, []any{whaleID}
	if len(phases) > 0 {
		where += ` AND phase IN (` + marks(len(phases)) + `)`
		for _, p := range phases {
			args = append(args, p)
		}
	}
	return s.query(ctx, where+` ORDER BY created_at DESC, id DESC`, args...)
}

// Waiting lists, across all whales, the tasks that wait for the user, the
// one waiting longest first.
func (s *Store) Waiting(ctx context.Context) ([]Task, error) {
	return s.query(ctx, `WHERE phase IN (?, ?, ?) ORDER BY updated_at, id`,
		AwaitingApproval, AwaitingAnswer, AwaitingReview)
}

// Interrupted lists, across all whales, the tasks that were interrupted, the one
// that waits longest first. A trial is not among them: it never goes on.
func (s *Store) Interrupted(ctx context.Context) ([]Task, error) {
	return s.query(ctx, `WHERE phase = ? AND trial_id = 0 ORDER BY updated_at, id`, Interrupted)
}

// PutOff has one come back to the user at a time, and with the zero time at
// once. It stays as it is: nothing is decided, by this or by the time passing.
// Whether it waits for the user at all is for the caller to know: one that
// was cut off does, and so does one that would not stop. A move to another
// phase takes the time away.
func (s *Store) PutOff(ctx context.Context, id int64, until time.Time) (Task, error) {
	at := int64(0)
	if !until.IsZero() {
		at = until.UnixMilli()
	}
	res, err := s.d.ExecContext(ctx, `UPDATE task SET later = ? WHERE id = ?`, at, id)
	if err != nil {
		return Task{}, fmt.Errorf("task: put off %d: %w", id, err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return Task{}, fmt.Errorf("task: put off %d: %w", id, err)
	} else if n == 0 {
		return Task{}, ErrNotFound
	}
	return s.Get(ctx, id)
}

// TakeUpDue brings back the ones put off whose time has come, and gives them.
func (s *Store) TakeUpDue(ctx context.Context, now time.Time) ([]Task, error) {
	tx, err := s.d.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("task: take up: %w", err)
	}
	defer tx.Rollback()
	const due = `WHERE later <> 0 AND later <= ?`
	out, err := query(ctx, tx, due+` ORDER BY updated_at, id`, now.UnixMilli())
	if err != nil || len(out) == 0 {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE task SET later = 0 `+due, now.UnixMilli()); err != nil {
		return nil, fmt.Errorf("task: take up: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("task: take up: %w", err)
	}
	for i := range out {
		out[i].Later = time.Time{}
	}
	return out, nil
}

// NextLater is when the next one that is put off comes back, zero for none.
func (s *Store) NextLater(ctx context.Context) (time.Time, error) {
	var at sql.NullInt64
	if err := s.d.QueryRowContext(ctx, `SELECT min(later) FROM task WHERE later <> 0`).Scan(&at); err != nil {
		return time.Time{}, fmt.Errorf("task: next: %w", err)
	}
	if !at.Valid {
		return time.Time{}, nil
	}
	return time.UnixMilli(at.Int64), nil
}

// DeleteWhale removes everything this package holds for a whale.
func (s *Store) DeleteWhale(ctx context.Context, tx *sql.Tx, whaleID int64) error {
	for _, stmt := range []string{
		`DELETE FROM task_evidence WHERE task_id IN (SELECT id FROM task WHERE whale_id = ?)`,
		`DELETE FROM task_snapshot WHERE task_id IN (SELECT id FROM task WHERE whale_id = ?)`,
		`DELETE FROM task WHERE whale_id = ?`,
	} {
		if _, err := tx.ExecContext(ctx, stmt, whaleID); err != nil {
			return fmt.Errorf("task: delete whale %d: %w", whaleID, err)
		}
	}
	return nil
}

// query reads tasks and their evidence from one snapshot.
func (s *Store) query(ctx context.Context, tail string, args ...any) ([]Task, error) {
	tx, err := s.d.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("task: %w", err)
	}
	defer tx.Rollback()
	return query(ctx, tx, tail, args...)
}

func query(ctx context.Context, tx *sql.Tx, tail string, args ...any) ([]Task, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, whale_id, title, brief, phase, message_id, routine_run_id,
		memory_id, handoff_id, trial_id, work_dir, token_limit, card_id, note, summary, copy, branch, round, follow_up, woken_by, follow, changed,
		created_at, updated_at, started_at, woken_at, ended_at, later
		FROM task `+tail, args...)
	if err != nil {
		return nil, fmt.Errorf("task: read: %w", err)
	}
	defer rows.Close()
	var out []Task
	for rows.Next() {
		var k Task
		var created, updated, started, woken, ended, later int64
		if err := rows.Scan(&k.ID, &k.WhaleID, &k.Title, &k.Brief, &k.Phase, &k.Origin.MessageID,
			&k.Origin.RoutineRunID, &k.Origin.MemoryID, &k.Origin.HandoffID, &k.Origin.TrialID, &k.WorkDir, &k.TokenLimit, &k.CardID, &k.Note, &k.Summary,
			&k.Copy, &k.Branch, &k.Round, &k.FollowUp, &k.WokenBy, &k.Follow, &k.Changed,
			&created, &updated, &started, &woken, &ended, &later); err != nil {
			return nil, fmt.Errorf("task: read: %w", err)
		}
		k.CreatedAt, k.UpdatedAt = time.UnixMilli(created), time.UnixMilli(updated)
		k.StartedAt = time.UnixMilli(started)
		if woken != 0 {
			k.WokenAt = time.UnixMilli(woken)
		}
		if ended != 0 {
			k.EndedAt = time.UnixMilli(ended)
		}
		if later != 0 {
			k.Later = time.UnixMilli(later)
		}
		out = append(out, k)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("task: read: %w", err)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, addEvidence(ctx, tx, out)
}

func addEvidence(ctx context.Context, tx *sql.Tx, tasks []Task) error {
	ids := make([]any, len(tasks))
	for i, k := range tasks {
		ids[i] = k.ID
	}
	rows, err := tx.QueryContext(ctx, `SELECT e.task_id, e.kind, e.path, e.result_id, e.excerpt, e.url, e.verified, e.reason, e.data
		FROM task_evidence e JOIN task t ON t.id = e.task_id AND t.round = e.round
		WHERE e.task_id IN (`+marks(len(ids))+`) ORDER BY e.id`, ids...)
	if err != nil {
		return fmt.Errorf("task: read evidence: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var e Evidence
		var data string
		if err := rows.Scan(&id, &e.Kind, &e.Path, &e.ResultID, &e.Excerpt, &e.URL, &e.Verified, &e.Reason, &data); err != nil {
			return fmt.Errorf("task: read evidence: %w", err)
		}
		if data != "" {
			var d foundData
			if err := json.Unmarshal([]byte(data), &d); err != nil {
				return fmt.Errorf("task: read evidence: %w", err)
			}
			e.Tests, e.Commits, e.Pull, e.Found = d.Tests, d.Commits, d.Pull, d.Found
		}
		i := slices.IndexFunc(tasks, func(k Task) bool { return k.ID == id })
		tasks[i].Evidence = append(tasks[i].Evidence, e)
	}
	return rows.Err()
}

func marks(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}
