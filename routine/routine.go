// Package routine keeps what whales do on their own: the definitions, when
// each one is due, and a record of every run. It never runs anything. The
// engine asks what to start and reports back.
//
// The next time is always worked out from the routine's row and the current
// time. There is no queue and no job left over from the last run, so a crash
// or a week of sleep cannot break the chain: there is no chain. The only state
// is one position per routine, "everything up to here is dealt with".
//
// What other schedulers taught:
//
//   - A laptop that slept owes one run, not one per missed slot: Codync and
//     hermes-agent both coalesce, and hermes-agent also records how many
//     were missed. We go one step further: every routine has its own "too late
//     to bother" limit, and a run skipped for it is recorded with the count,
//     so nothing disappears without a trace.
//   - Running twice is the other classic bug (openclaw 18875, 122028). Here
//     (routine, due time) is unique in the database, and at most one run per
//     routine is waiting or running, also enforced by the database.
//   - A pause must not eat a one-off reminder silently (hermes-agent 153683):
//     the routine stays listed, with no next time.
//   - A run cut off by sleep or a crash is marked interrupted. It is not run
//     again by itself, since nobody knows how far it got.
//   - Daylight saving is where cron libraries differ and break: robfig/cron
//     can run a repeated hour twice and has been stale since 2024, gronx keeps
//     fixing transition bugs. So robfig only parses the expression, and the
//     instants are worked out here by one rule: a wall clock time that does
//     not exist is not run, one that happens twice runs once. A very frequent
//     schedule is therefore quiet for the repeated hour.
package routine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/liustack/mywhale/db"
)

var (
	ErrNotFound   = errors.New("routine: not found")
	ErrEmpty      = errors.New("routine: a title is required, and a prompt or a reminder")
	ErrTimezone   = errors.New("routine: unknown time zone")
	ErrTrigger    = errors.New("routine: give exactly one valid trigger")
	ErrCron       = errors.New("routine: bad cron expression")
	ErrTooOften   = errors.New("routine: runs less than 5 minutes apart")
	ErrPast       = errors.New("routine: the one-off time is not in the future")
	ErrTokenCap   = errors.New("routine: token cap is negative")
	ErrStaleAfter = errors.New("routine: stale limit must be zero or at least a minute")
	ErrTooMany    = errors.New("routine: this whale already has 50 routines")
	ErrReminder   = errors.New("routine: a reminder goes by time, and has no prompt, token cap or stale limit")
	ErrWatchOnly  = errors.New("routine: once and until are about a folder, and until goes with once")
	ErrFollowUp   = errors.New("routine: a follow-up is a prompt for one time, with no token cap or stale limit")
	ErrFar        = errors.New("routine: a follow-up is at most 14 days ahead")
	ErrFollowUps  = errors.New("routine: this whale has 5 follow-ups waiting already")
)

const maxPerWhale = 50

// A whale sets itself follow-ups on its own, so they are kept short and few.
const (
	FollowUpAhead = 14 * 24 * time.Hour
	MaxFollowUps  = 5
)

// Migrations are the tables of this package.
var Migrations = []db.Migration{{ID: "routine/1-tables", Stmts: []string{
	// stopped says that it was paused because its whale was wrapped up, and
	// the user has not said yet whether it goes on. seen is the Files that are
	// dealt with, empty for none on record. finished says that a routine was
	// paused because it did what it was for.
	`CREATE TABLE routines (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		whale_id INTEGER NOT NULL,
		message_id INTEGER NOT NULL,
		title TEXT NOT NULL,
		prompt TEXT NOT NULL,
		timezone TEXT NOT NULL,
		cron TEXT NOT NULL,
		at_ms INTEGER NOT NULL,
		watch_path TEXT NOT NULL,
		watch_pattern TEXT NOT NULL,
		token_cap INTEGER NOT NULL,
		stale_after_ms INTEGER NOT NULL,
		paused INTEGER NOT NULL,
		cursor_ms INTEGER NOT NULL,
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL,
		stopped INTEGER NOT NULL DEFAULT 0,
		seen TEXT NOT NULL DEFAULT '',
		remind TEXT NOT NULL DEFAULT '',
		once INTEGER NOT NULL DEFAULT 0,
		until_ms INTEGER NOT NULL DEFAULT 0,
		finished INTEGER NOT NULL DEFAULT 0
	)`,
	`CREATE INDEX routines_whale ON routines (whale_id)`,
	`CREATE TABLE routine_runs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		routine_id INTEGER NOT NULL,
		due_at INTEGER NOT NULL,
		cause TEXT NOT NULL,
		status TEXT NOT NULL,
		missed INTEGER NOT NULL,
		task_id INTEGER NOT NULL DEFAULT 0,
		started_at INTEGER NOT NULL DEFAULT 0,
		ended_at INTEGER NOT NULL DEFAULT 0,
		note TEXT NOT NULL DEFAULT '',
		UNIQUE (routine_id, due_at)
	)`,
	// At most one unfinished run per routine.
	`CREATE UNIQUE INDEX routine_runs_active ON routine_runs (routine_id)
		WHERE status IN ('waiting', 'running')`,
	// Apart from the runs, so that nothing that counts those can count a trial.
	`CREATE TABLE routine_trials (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		routine_id INTEGER NOT NULL,
		whale_id INTEGER NOT NULL,
		title TEXT NOT NULL,
		prompt TEXT NOT NULL,
		status TEXT NOT NULL,
		task_id INTEGER NOT NULL DEFAULT 0,
		started_at INTEGER NOT NULL,
		ended_at INTEGER NOT NULL DEFAULT 0,
		note TEXT NOT NULL DEFAULT ''
	)`,
	`CREATE INDEX routine_trials_routine ON routine_trials (routine_id)`,
	// One at a time for each whale. That is how it is known which one a call of
	// a whale that only looks belongs to.
	`CREATE UNIQUE INDEX routine_trials_active ON routine_trials (whale_id) WHERE status = 'running'`,
	`CREATE TABLE routine_trial_steps (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		trial_id INTEGER NOT NULL,
		tool TEXT NOT NULL,
		args TEXT NOT NULL,
		asks INTEGER NOT NULL,
		about TEXT NOT NULL DEFAULT ''
	)`,
	`CREATE INDEX routine_trial_steps_trial ON routine_trial_steps (trial_id)`,
	// See Offer. spec is a Spec as JSON.
	`CREATE TABLE routine_offers (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		whale_id INTEGER NOT NULL,
		spec TEXT NOT NULL,
		outside INTEGER NOT NULL,
		status TEXT NOT NULL,
		routine_id INTEGER NOT NULL DEFAULT 0,
		created_at INTEGER NOT NULL
	)`,
	`CREATE INDEX routine_offers_whale ON routine_offers (whale_id, status)`,
}}, {ID: "routine/2-follow-up", Stmts: []string{
	// follow_up says that the whale set it for itself, see Spec.FollowUp.
	`ALTER TABLE routines ADD COLUMN follow_up INTEGER NOT NULL DEFAULT 0`,
}}}

// Watch fires when files in a folder change. The engine does the watching and
// calls RecordEvent.
type Watch struct {
	Path    string
	Pattern string // file name pattern as in path/filepath.Match, empty for any
}

// Files are the files a watch is about: a stamp by name, which is another one
// when the file has changed. Nil means that nobody has looked yet, which is not
// the same as an empty folder.
type Files map[string]string

func (f Files) encode() (string, error) {
	if f == nil {
		return "", nil
	}
	b, err := json.Marshal(f)
	return string(b), err
}

// Trigger says what starts a routine. Exactly one of Cron, At and Watch is set.
type Trigger struct {
	Cron  string    // five fields, in the routine's zone
	At    time.Time // once
	Watch Watch
	// Once ends a watch with the first files. Until is how long they are waited
	// for, zero for no end. When none came by then, that is told, and the watch
	// is over too. It goes with Once.
	Once  bool
	Until time.Time
}

// Spec is the part of a routine that can be edited. It is either work, with a
// Prompt, or a reminder, with Remind.
type Spec struct {
	Title  string
	Prompt string // what the whale is told when the routine fires
	// Remind is what the user is told when it comes due. Nobody does anything
	// then. It goes by time, is always made up when it was missed, and costs
	// nothing.
	Remind     string
	Trigger    Trigger
	Timezone   string        // IANA name
	TokenCap   int64         // 0: none
	StaleAfter time.Duration // a missed time older than this is not made up, 0: always
	// FollowUp is what a whale set for itself, to look at Prompt again in its
	// chat at Trigger.At: nothing else is run. It is for one time, at most
	// FollowUpAhead ahead, and a whale has at most MaxFollowUps waiting. It
	// cannot be changed into a routine of another kind.
	FollowUp bool
}

// Routine is a stored definition.
type Routine struct {
	ID        int64
	WhaleID   int64
	MessageID int64 // the message that created it, 0 if none
	Spec
	Paused bool
	// Finished says that it is paused as it did what it was for: a reminder for
	// one time was given, or a watch with Once is over. A new Trigger sets it
	// going again.
	Finished  bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Store keeps routines and their runs.
type Store struct {
	db   *sql.DB
	now  func() time.Time
	keep int
}

// Option changes how a Store behaves.
type Option func(*Store)

// KeepRuns sets how many run records each routine keeps, 50 by default.
func KeepRuns(n int) Option {
	return func(s *Store) { s.keep = n }
}

// NewStore works on a database opened with Migrations.
func NewStore(d *sql.DB, now func() time.Time, opts ...Option) *Store {
	s := &Store{db: d, now: now, keep: 50}
	for _, o := range opts {
		o(s)
	}
	return s
}

// stored is a row: the routine and its position in the schedule.
type stored struct {
	Routine
	cursor time.Time // times up to here are dealt with
}

func (r *stored) location() (*time.Location, error) {
	loc, err := time.LoadLocation(r.Timezone)
	if err != nil {
		return nil, fmt.Errorf("%w: routine %d: %v", ErrTimezone, r.ID, err)
	}
	return loc, nil
}

// after is the first scheduled time later than t, zero if there is none.
func (r *stored) after(t time.Time) (time.Time, error) {
	switch {
	case r.Trigger.Cron != "":
		x, err := parseExpr(r.Trigger.Cron)
		if err != nil {
			return time.Time{}, fmt.Errorf("routine %d: %w", r.ID, err)
		}
		loc, err := r.location()
		if err != nil {
			return time.Time{}, err
		}
		return x.next(t, loc), nil
	case r.Trigger.At.After(t):
		return r.Trigger.At, nil
	}
	return time.Time{}, nil
}

// validate checks a definition. Times that are not those of old have to be in
// the future.
func (s *Store) validate(spec Spec, old Trigger) error {
	if spec.Title == "" || spec.Prompt == "" && spec.Remind == "" {
		return ErrEmpty
	}
	if spec.Remind != "" && (spec.Prompt != "" || spec.TokenCap != 0 || spec.StaleAfter != 0 || spec.Trigger.Watch != Watch{}) {
		return ErrReminder
	}
	if spec.FollowUp && (spec.Prompt == "" || spec.TokenCap != 0 || spec.StaleAfter != 0 || spec.Trigger.At.IsZero() || spec.Trigger.Cron != "" || spec.Trigger.Watch != Watch{}) {
		return ErrFollowUp
	}
	if spec.FollowUp && spec.Trigger.At.After(s.now().Add(FollowUpAhead)) {
		return ErrFar
	}
	// LoadLocation takes "" for UTC and "Local" for whatever the machine says.
	if spec.Timezone == "" || spec.Timezone == "Local" {
		return fmt.Errorf("%w: %q", ErrTimezone, spec.Timezone)
	}
	if _, err := time.LoadLocation(spec.Timezone); err != nil {
		return fmt.Errorf("%w: %v", ErrTimezone, err)
	}
	if spec.TokenCap < 0 {
		return ErrTokenCap
	}
	if spec.StaleAfter != 0 && spec.StaleAfter < time.Minute {
		return ErrStaleAfter
	}

	t := spec.Trigger
	kinds := 0
	for _, set := range []bool{t.Cron != "", !t.At.IsZero(), t.Watch != Watch{}} {
		if set {
			kinds++
		}
	}
	if kinds != 1 {
		return ErrTrigger
	}
	if (t.Once || !t.Until.IsZero()) && t.Watch == (Watch{}) || !t.Until.IsZero() && !t.Once {
		return ErrWatchOnly
	}
	past := func(at, was time.Time) bool {
		return !at.IsZero() && at.UnixMilli() != millis(was) && at.UnixMilli() <= s.now().UnixMilli()
	}
	if past(t.At, old.At) || past(t.Until, old.Until) {
		return ErrPast
	}
	switch {
	case t.Cron != "":
		x, err := parseExpr(t.Cron)
		if err != nil {
			return err
		}
		return x.check()
	case t.At.IsZero():
		if t.Watch.Path == "" {
			return ErrTrigger
		}
		if _, err := filepath.Match(t.Watch.Pattern, ""); err != nil {
			return fmt.Errorf("%w: pattern %q: %v", ErrTrigger, t.Watch.Pattern, err)
		}
	}
	return nil
}

// Create adds a routine. Times before now are not made up, and neither are the
// files that are in its folder, if it has one.
func (s *Store) Create(ctx context.Context, whaleID, messageID int64, spec Spec, there Files) (Routine, error) {
	return s.create(ctx, whaleID, messageID, spec, there, false)
}

// Draft is Create for one that is off until the user lets it run, so that it can
// be tried first.
func (s *Store) Draft(ctx context.Context, whaleID, messageID int64, spec Spec, there Files) (Routine, error) {
	return s.create(ctx, whaleID, messageID, spec, there, true)
}

func (s *Store) create(ctx context.Context, whaleID, messageID int64, spec Spec, there Files, paused bool) (Routine, error) {
	if err := s.validate(spec, Trigger{}); err != nil {
		return Routine{}, err
	}
	var out Routine
	err := s.write(ctx, func(tx *sql.Tx) (err error) {
		out, err = s.add(ctx, tx, whaleID, messageID, spec, there, paused)
		return err
	})
	return out, err
}

// add writes a routine whose spec is valid.
func (s *Store) add(ctx context.Context, tx *sql.Tx, whaleID, messageID int64, spec Spec, there Files, paused bool) (Routine, error) {
	seen, err := there.encode()
	if err != nil {
		return Routine{}, err
	}
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM routines WHERE whale_id = ?`, whaleID).Scan(&n); err != nil {
		return Routine{}, err
	}
	if n >= maxPerWhale {
		return Routine{}, ErrTooMany
	}
	if spec.FollowUp {
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM routines WHERE whale_id = ? AND follow_up = 1 AND finished = 0`, whaleID).Scan(&n); err != nil {
			return Routine{}, err
		}
		if n >= MaxFollowUps {
			return Routine{}, ErrFollowUps
		}
	}
	now := s.now().UnixMilli()
	res, err := tx.ExecContext(ctx, `INSERT INTO routines (whale_id, message_id, title, prompt, timezone,
			cron, at_ms, watch_path, watch_pattern, token_cap, stale_after_ms, paused, cursor_ms, created_at, updated_at, seen,
			remind, once, until_ms, follow_up)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		whaleID, messageID, spec.Title, spec.Prompt, spec.Timezone,
		spec.Trigger.Cron, millis(spec.Trigger.At), spec.Trigger.Watch.Path, spec.Trigger.Watch.Pattern,
		spec.TokenCap, spec.StaleAfter.Milliseconds(), paused, now, now, now, seen,
		spec.Remind, spec.Trigger.Once, millis(spec.Trigger.Until), spec.FollowUp)
	if err != nil {
		return Routine{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Routine{}, err
	}
	r, err := getRoutine(ctx, tx, id)
	return r.Routine, err
}

// Update replaces the editable part of a routine. A new schedule or zone
// starts from now, and another folder from the files that are there. They are
// ignored when the folder stays. A new schedule sets one that is Finished going
// again, as nobody would change it otherwise.
func (s *Store) Update(ctx context.Context, id int64, spec Spec, there Files) (Routine, error) {
	seen, err := there.encode()
	if err != nil {
		return Routine{}, err
	}
	var out Routine
	err = s.write(ctx, func(tx *sql.Tx) error {
		old, err := getRoutine(ctx, tx, id)
		if err != nil {
			return err
		}
		a, b := old.Trigger, spec.Trigger
		newTrigger := a.Cron != b.Cron || millis(a.At) != millis(b.At) || a.Watch != b.Watch || a.Once != b.Once || millis(a.Until) != millis(b.Until)
		spec.FollowUp = old.FollowUp
		if err := s.validate(spec, a); err != nil {
			return err
		}
		now := s.now()
		cursor := old.cursor
		if (newTrigger || old.Timezone != spec.Timezone) && now.After(cursor) {
			cursor = now
		}
		again := old.Finished && newTrigger
		if _, err := tx.ExecContext(ctx, `UPDATE routines SET title = ?, prompt = ?, remind = ?, timezone = ?, cron = ?,
			at_ms = ?, watch_path = ?, watch_pattern = ?, once = ?, until_ms = ?, token_cap = ?, stale_after_ms = ?, cursor_ms = ?,
			paused = ?, finished = ?, updated_at = ?, seen = CASE WHEN ? THEN ? ELSE seen END WHERE id = ?`,
			spec.Title, spec.Prompt, spec.Remind, spec.Timezone, b.Cron, millis(b.At), b.Watch.Path, b.Watch.Pattern, b.Once, millis(b.Until),
			spec.TokenCap, spec.StaleAfter.Milliseconds(), cursor.UnixMilli(), old.Paused && !again, old.Finished && !again, now.UnixMilli(),
			a.Watch != b.Watch || again, seen, id); err != nil {
			return err
		}
		r, err := getRoutine(ctx, tx, id)
		out = r.Routine
		return err
	})
	return out, err
}

// Get returns one routine.
func (s *Store) Get(ctx context.Context, id int64) (Routine, error) {
	r, err := getRoutine(ctx, s.db, id)
	return r.Routine, err
}

// Delete removes a routine with its runs and trials.
func (s *Store) Delete(ctx context.Context, id int64) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		if err := deleteTrials(ctx, tx, `routine_id = ?`, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM routine_runs WHERE routine_id = ?`, id); err != nil {
			return err
		}
		return mustChange(tx.ExecContext(ctx, `DELETE FROM routines WHERE id = ?`, id))
	})
}

// DeleteWhale removes a whale's routines with their runs and trials, and its
// offers, as part of the transaction that deletes the whale.
func (s *Store) DeleteWhale(ctx context.Context, tx *sql.Tx, whaleID int64) error {
	if err := deleteTrials(ctx, tx, `whale_id = ?`, whaleID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM routine_runs
		WHERE routine_id IN (SELECT id FROM routines WHERE whale_id = ?)`, whaleID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM routine_offers WHERE whale_id = ?`, whaleID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM routines WHERE whale_id = ?`, whaleID)
	return err
}

// Summary is a routine as a list shows it.
type Summary struct {
	Routine
	Last *Run      // latest record, nil if it never ran
	Next time.Time // zero if it will not come due by the clock
	// Waits is until when a watch waits for files, zero for no end, and once
	// that was dealt with.
	Waits time.Time
}

// List returns a whale's routines, oldest first.
func (s *Store) List(ctx context.Context, whaleID int64, now time.Time) ([]Summary, error) {
	all, err := selectRoutines(ctx, s.db, `WHERE whale_id = ?`, whaleID)
	if err != nil {
		return nil, err
	}
	out := make([]Summary, 0, len(all))
	for _, r := range all {
		sum := Summary{Routine: r.Routine}
		if sum.Next, err = r.nextShown(now); err != nil {
			return nil, err
		}
		sum.Waits = r.waits()
		last, err := selectRuns(ctx, s.db, `WHERE routine_id = ? ORDER BY id DESC LIMIT 1`, r.ID)
		if err != nil {
			return nil, err
		}
		if len(last) == 1 {
			sum.Last = &last[0]
		}
		out = append(out, sum)
	}
	return out, nil
}

// Pause stops a routine from coming due.
func (s *Store) Pause(ctx context.Context, id int64) error {
	return mustChange(s.db.ExecContext(ctx,
		`UPDATE routines SET paused = 1, stopped = 0, finished = 0, updated_at = ? WHERE id = ?`, s.now().UnixMilli(), id))
}

// Resume starts it again from now: times that passed while paused are gone.
func (s *Store) Resume(ctx context.Context, id int64) error { return s.resume(ctx, s.db, id) }

func (s *Store) resume(ctx context.Context, x execer, id int64) error {
	now := s.now().UnixMilli()
	return mustChange(x.ExecContext(ctx, `UPDATE routines SET
		cursor_ms = CASE WHEN paused = 1 THEN max(cursor_ms, ?) ELSE cursor_ms END,
		paused = 0, stopped = 0, finished = 0, updated_at = ? WHERE id = ?`, now, now, id))
}

// StopAll pauses the routines of a whale until Settle, in the caller's
// transaction. Those that are paused already are not touched.
func (s *Store) StopAll(ctx context.Context, tx *sql.Tx, whaleID int64) error {
	_, err := tx.ExecContext(ctx,
		`UPDATE routines SET paused = 1, stopped = 1, updated_at = ? WHERE whale_id = ? AND paused = 0`, s.now().UnixMilli(), whaleID)
	return err
}

// Stopped counts by whale the routines that StopAll paused and nobody has
// decided on since.
func (s *Store) Stopped(ctx context.Context) (map[int64]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT whale_id, count(*) FROM routines WHERE stopped = 1 GROUP BY whale_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int{}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// Settle decides on the routines that StopAll paused: they go on from now, or
// stay paused like any other.
func (s *Store) Settle(ctx context.Context, whaleID int64, goOn bool) error {
	now := s.now().UnixMilli()
	_, err := s.db.ExecContext(ctx, `UPDATE routines SET
		cursor_ms = CASE WHEN ? THEN max(cursor_ms, ?) ELSE cursor_ms END,
		paused = NOT ?, stopped = 0, updated_at = ? WHERE whale_id = ? AND stopped = 1`, goOn, now, goOn, now, whaleID)
	return err
}

// Next is when the routine will next come due after now, for showing to the
// user. It is zero for paused, finished and event routines.
func (s *Store) Next(ctx context.Context, id int64, now time.Time) (time.Time, error) {
	r, err := getRoutine(ctx, s.db, id)
	if err != nil {
		return time.Time{}, err
	}
	return r.nextShown(now)
}

func (r *stored) nextShown(now time.Time) (time.Time, error) {
	if r.Paused {
		return time.Time{}, nil
	}
	if now.Before(r.cursor) {
		now = r.cursor
	}
	return r.after(now)
}

// waits is until when a watch waits for files, zero when nothing is to be told
// of that any more.
func (r *stored) waits() time.Time {
	if r.Paused || !r.Trigger.Until.After(r.cursor) {
		return time.Time{}
	}
	return r.Trigger.Until
}

// NextAt is the earliest time any routine comes due, for the engine's alarm,
// or a watch has waited long enough. A time at or before now means Due has work
// already. Zero means none.
func (s *Store) NextAt(ctx context.Context, now time.Time) (time.Time, error) {
	all, err := selectRoutines(ctx, s.db, `WHERE paused = 0`)
	if err != nil {
		return time.Time{}, err
	}
	var first time.Time
	for _, r := range all {
		at, err := r.after(r.cursor)
		if err != nil {
			return time.Time{}, err
		}
		// One that has passed is up to who looks at the folder, not to Due.
		if until := r.waits(); until.After(now) {
			at = until
		}
		if !at.IsZero() && (first.IsZero() || at.Before(first)) {
			first = at
		}
	}
	return first, nil
}

// UpcomingWithin reports whether a routine comes due within d, so the engine
// can keep the computer from idle sleep.
func (s *Store) UpcomingWithin(ctx context.Context, now time.Time, d time.Duration) (bool, error) {
	at, err := s.NextAt(ctx, now)
	return !at.IsZero() && !at.After(now.Add(d)), err
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func selectRoutines(ctx context.Context, q querier, where string, args ...any) ([]stored, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, whale_id, message_id, title, prompt, timezone, cron, at_ms,
		watch_path, watch_pattern, token_cap, stale_after_ms, paused, cursor_ms, created_at, updated_at,
		remind, once, until_ms, finished, follow_up
		FROM routines `+where+` ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []stored
	for rows.Next() {
		var r stored
		var at, stale, cursor, created, updated, until int64
		if err := rows.Scan(&r.ID, &r.WhaleID, &r.MessageID, &r.Title, &r.Prompt, &r.Timezone, &r.Trigger.Cron, &at,
			&r.Trigger.Watch.Path, &r.Trigger.Watch.Pattern, &r.TokenCap, &stale, &r.Paused, &cursor, &created, &updated,
			&r.Remind, &r.Trigger.Once, &until, &r.Finished, &r.FollowUp); err != nil {
			return nil, err
		}
		r.Trigger.At, r.Trigger.Until = fromMillis(at), fromMillis(until)
		r.StaleAfter = time.Duration(stale) * time.Millisecond
		r.cursor, r.CreatedAt, r.UpdatedAt = fromMillis(cursor), fromMillis(created), fromMillis(updated)
		out = append(out, r)
	}
	return out, rows.Err()
}

func getRoutine(ctx context.Context, q querier, id int64) (stored, error) {
	all, err := selectRoutines(ctx, q, `WHERE id = ?`, id)
	if err != nil {
		return stored{}, err
	}
	if len(all) == 0 {
		return stored{}, ErrNotFound
	}
	return all[0], nil
}

// write runs f in one transaction. The driver takes the write lock at BEGIN,
// so what f reads cannot change before it commits.
func (s *Store) write(ctx context.Context, f func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func mustChange(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// millis and fromMillis keep the zero time as 0.
func millis(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func fromMillis(ms int64) time.Time {
	if ms == 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms) // as everywhere, in the zone of the user's clock
}
