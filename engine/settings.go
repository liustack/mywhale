package engine

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// The limits to begin with. They are rough on purpose: no program of this kind
// publishes a figure of its own, and one that had none was reported to burn
// through 20 dollars a day in scheduled jobs (hermes-agent issue 23419).
// Counted at the prices of December 2026 with nine tenths of the input coming
// from the cache, which is what Claude Code measured, a day at the limit costs
// about 4 dollars with the dearest model in the dearest hours, and about 26 if
// nothing at all came from the cache.
const (
	defaultDayTokens  = 20_000_000
	defaultTaskTokens = 5_000_000
	defaultRunTokens  = 2_000_000
)

// Limits are caps in tokens, input and output together. Reaching one stops the
// work after the step under way. A chat the user is in has none.
type Limits struct {
	Day  int64 `json:"day"`            // of all whales in a day, with nobody watching
	Task int64 `json:"task,omitempty"` // of a long task that has no lower one of its own
	Run  int64 `json:"run,omitempty"`  // of one run of a routine, likewise
}

// Settings are what the user has set for all whales.
type Settings struct {
	Limits Limits
	Muted  []NotificationKind // some of the NotificationSwitches, see Mute
}

// ErrLimits refuses to have whales work unwatched without a limit.
var ErrLimits = errors.New("engine: a limit must be above 0")

const settingLimits = "limits"

func (s store) setting(ctx context.Context, key string, into any) error {
	var raw []byte
	err := s.d.QueryRowContext(ctx, `SELECT value FROM engine_setting WHERE key = ?`, key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, into)
}

func (s store) set(ctx context.Context, key string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = s.d.ExecContext(ctx, `INSERT INTO engine_setting (key, value) VALUES (?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, string(raw))
	return err
}

// FirstTime reports whether it is asked about what for the first time ever, and
// keeps that it was. For what the application does once by itself and leaves to
// the user from then on. With an error nothing is kept, so do nothing.
func (e *Engine) FirstTime(ctx context.Context, what string) (bool, error) {
	done, err := e.store.d.ExecContext(ctx, `INSERT INTO engine_setting (key, value) VALUES (?, 'true') ON CONFLICT (key) DO NOTHING`, "once/"+what)
	if err != nil {
		return false, err
	}
	n, err := done.RowsAffected()
	return n == 1, err
}

func (e *Engine) limits(ctx context.Context) (Limits, error) {
	l := Limits{Day: e.cfg.DayTokens, Task: e.cfg.TaskTokens, Run: e.cfg.RunTokens}
	err := e.store.setting(ctx, settingLimits, &l)
	return l, err
}

// Settings gives the settings in force.
func (e *Engine) Settings(ctx context.Context) (s Settings, err error) {
	if s.Limits, err = e.limits(ctx); err != nil {
		return s, err
	}
	s.Muted, err = e.muted(ctx)
	return s, err
}

// SetLimits changes the limits. They count from the next step on, also for
// what is under way, except that a long task keeps the one it began with. Task
// and Run at 0 are the defaults, whatever was set before.
func (e *Engine) SetLimits(ctx context.Context, l Limits) error {
	if l.Day <= 0 || l.Task < 0 || l.Run < 0 {
		return ErrLimits
	}
	if err := e.store.set(ctx, settingLimits, l); err != nil {
		return err
	}
	return e.dayRaised(ctx)
}

// LimitKind names one of the Limits.
type LimitKind string

const (
	LimitDay  LimitKind = "day"
	LimitTask LimitKind = "task"
	LimitRun  LimitKind = "run"
)

// Spending is how much of a limit is used, and what it went on, the most first.
type Spending struct {
	Limit LimitKind `json:"limit"`
	Cap   int64     `json:"cap"`
	Used  int64     `json:"used"`
	// Guessed is the part of Used that nobody has a bill for: dsh reports none
	// for a call that was stopped, failed or cut off. Each counts for all the
	// model had in view, so it is rather too much than too little.
	Guessed int64     `json:"guessed,omitempty"`
	On      []SpentOn `json:"on"`
}

// SpentWhat says what a part of Spending went on.
type SpentWhat string

const (
	SpentWhale   SpentWhat = "whale"   // the chat of a whale
	SpentTask    SpentWhat = "task"    // a long task
	SpentTrial   SpentWhat = "trial"   // a routine that was tried out
	SpentGone    SpentWhat = "gone"    // whales that are deleted
	SpentWork    SpentWhat = "work"    // within one long task, the work itself
	SpentTidying SpentWhat = "tidying" // and making room to go on
)

// SpentOn is one part of Spending.
type SpentOn struct {
	What    SpentWhat `json:"what"`
	Name    string    `json:"name,omitempty"` // of the whale or the long task
	Tokens  int64     `json:"tokens"`
	WhaleID int64     `json:"whale_id,omitempty"`
	TaskID  int64     `json:"task_id,omitempty"`
}

// SpentToday says what the whales used today with nobody watching.
func (e *Engine) SpentToday(ctx context.Context) (Spending, error) {
	l, err := e.limits(ctx)
	if err != nil {
		return Spending{}, err
	}
	out := Spending{Limit: LimitDay, Cap: l.Day}
	shares, err := e.spending.Unattended(ctx, e.now(), e.cfg.Location)
	if err != nil {
		return Spending{}, err
	}
	all, err := e.whales.Whales(ctx, true)
	if err != nil {
		return Spending{}, err
	}
	names := map[int64]string{}
	for _, w := range all {
		names[w.ID] = w.Name
	}
	for _, s := range shares {
		on := SpentOn{What: SpentWhale, Name: names[s.WhaleID], Tokens: s.Total.Sum(), WhaleID: s.WhaleID, TaskID: s.TaskID}
		switch {
		case s.TaskID != 0:
			k, err := e.tasks.Get(ctx, s.TaskID)
			if err != nil {
				return Spending{}, err
			}
			on.What, on.Name = SpentTask, k.Title
			if k.Origin.TrialID != 0 {
				on.What = SpentTrial
			}
		case s.WhaleID == 0:
			on.What = SpentGone
		}
		out.Used += on.Tokens
		out.Guessed += s.Total.Estimated
		out.On = append(out.On, on)
	}
	return out, nil
}

// dayLeft says whether anything may be spent today with nobody watching.
func (e *Engine) dayLeft(ctx context.Context) (bool, error) {
	l, err := e.limits(ctx)
	if err != nil {
		return false, err
	}
	used, err := e.spending.UnattendedDay(ctx, e.now(), e.cfg.Location)
	return used.Sum() < l.Day, err
}

func (c Config) withLimits() Config {
	c.DayTokens = cmp.Or(c.DayTokens, defaultDayTokens)
	c.TaskTokens = cmp.Or(c.TaskTokens, defaultTaskTokens)
	c.RunTokens = cmp.Or(c.RunTokens, defaultRunTokens)
	return c
}

const settingWorkName = "work_name"

// settingBooksDone says that the last run closed in good order: what its calls
// cost until then is in the books.
const settingBooksDone = "books_done"

// WorkName gives the name of the folder that Config.Dir is to have in a place
// it shares with others. It is made up the first time and kept with the
// records, so that they find the folders of their whales again.
func WorkName(ctx context.Context, d *sql.DB) (string, error) {
	s := store{d}
	var name string
	if err := s.setting(ctx, settingWorkName, &name); err != nil || name != "" {
		return name, err
	}
	name = strings.ToLower(rand.Text())
	return name, s.set(ctx, settingWorkName, name)
}
