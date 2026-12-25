package whale

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/liustack/mywhale/db"
)

var (
	ErrSegmentNotFound = errors.New("whale: no such session of this whale")
	ErrSegmentOpen     = errors.New("whale: end the current session of the main conversation first")
	ErrSegmentEnded    = errors.New("whale: the session has ended")
	ErrEmptySessionID  = errors.New("whale: the dsh session id is empty")
	ErrEmptyReason     = errors.New("whale: a session ends for a reason")
)

var segmentsMigration = db.Migration{ID: "whale/0003-segments-drafts", Stmts: []string{
	`CREATE TABLE segments (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		whale_id INTEGER NOT NULL,
		task_id INTEGER NOT NULL,
		session_id TEXT NOT NULL,
		started_at INTEGER NOT NULL,
		ended_at INTEGER,
		end_reason TEXT NOT NULL DEFAULT '',
		handoff TEXT NOT NULL DEFAULT '',
		used_tokens INTEGER NOT NULL DEFAULT 0,
		window_tokens INTEGER NOT NULL
	)`,
	`CREATE INDEX segments_whale ON segments (whale_id)`,
	`CREATE UNIQUE INDEX segments_one_current ON segments (whale_id) WHERE task_id = 0 AND ended_at IS NULL`,
	`CREATE TABLE drafts (
		whale_id INTEGER PRIMARY KEY,
		body TEXT NOT NULL,
		updated_at INTEGER NOT NULL
	)`,
}}

var handoffMigration = db.Migration{ID: "whale/0007-handoff-time", Stmts: []string{
	`ALTER TABLE segments ADD COLUMN handoff_at INTEGER NOT NULL DEFAULT 0`,
}}

// Threads were asides under a message, each with a session of its own. There are
// none since noThreadsMigration.
var threadsMigration = db.Migration{ID: "whale/0005-threads", Stmts: []string{
	// The newest message of a thread the user has seen.
	`CREATE TABLE thread_reads (
		root_id INTEGER PRIMARY KEY,
		read_id INTEGER NOT NULL
	)`,
	`CREATE TRIGGER thread_reads_delete AFTER DELETE ON messages BEGIN
		DELETE FROM thread_reads WHERE root_id = old.id;
	END`,
	`ALTER TABLE segments ADD COLUMN thread_id INTEGER NOT NULL DEFAULT 0`,
	// The main conversation still has one open session at a time, and now so
	// does each thread.
	`DROP INDEX segments_one_current`,
	`CREATE UNIQUE INDEX segments_one_current ON segments (whale_id, thread_id) WHERE task_id = 0 AND ended_at IS NULL`,
}}

// noThreadsMigration takes out what was said in threads. Below the card of a
// long task or of a run of a routine is its log, which is stored the same way
// and stays.
var noThreadsMigration = db.Migration{ID: "whale/0012-no-threads", Stmts: []string{
	`DROP TRIGGER thread_reads_delete`,
	`DROP TABLE thread_reads`,
	`DELETE FROM messages WHERE thread_id IN
		(SELECT id FROM messages WHERE thread_id = 0 AND kind IN ('user', 'whale', 'handoff', 'file'))`,
	`DELETE FROM message_attachments WHERE message_id NOT IN (SELECT id FROM messages)`,
	`DELETE FROM segments WHERE thread_id <> 0`,
	`DROP INDEX segments_one_current`,
	`ALTER TABLE segments DROP COLUMN thread_id`,
	`CREATE UNIQUE INDEX segments_one_current ON segments (whale_id) WHERE task_id = 0 AND ended_at IS NULL`,
}}

// Segment is one dsh session under a whale.
type Segment struct {
	ID      int64
	WhaleID int64
	// TaskID is the long task the session works on, 0 for the main
	// conversation.
	TaskID       int64
	SessionID    string // dsh's own
	StartedAt    time.Time
	EndedAt      time.Time // zero while it is open
	EndReason    string
	Handoff      string
	UsedTokens   int64
	WindowTokens int64
}

const segmentColumns = `id, whale_id, task_id, session_id, started_at, ended_at, end_reason, handoff, used_tokens, window_tokens`

func getSegment(ctx context.Context, q querier, where string, arg any) (Segment, error) {
	var g Segment
	var started int64
	var ended sql.NullInt64
	err := q.QueryRowContext(ctx, `SELECT `+segmentColumns+` FROM segments WHERE `+where, arg).Scan(
		&g.ID, &g.WhaleID, &g.TaskID, &g.SessionID, &started, &ended, &g.EndReason, &g.Handoff, &g.UsedTokens, &g.WindowTokens)
	if errors.Is(err, sql.ErrNoRows) {
		return Segment{}, ErrSegmentNotFound
	}
	g.StartedAt = time.UnixMilli(started)
	if ended.Valid {
		g.EndedAt = time.UnixMilli(ended.Int64)
	}
	return g, err
}

// OpenSegment records a new dsh session. The main conversation has one open
// at a time.
func (s *Store) OpenSegment(ctx context.Context, whaleID, taskID int64, sessionID string, windowTokens int64) (Segment, error) {
	if sessionID == "" {
		return Segment{}, ErrEmptySessionID
	}
	var g Segment
	err := s.write(ctx, func(tx *sql.Tx) error {
		if err := checkWhale(ctx, tx, whaleID); err != nil {
			return err
		}
		if taskID == 0 {
			_, err := currentSegment(ctx, tx, whaleID)
			if err == nil {
				return ErrSegmentOpen
			}
			if !errors.Is(err, ErrSegmentNotFound) {
				return err
			}
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO segments (whale_id, task_id, session_id, started_at, window_tokens)
			VALUES (?, ?, ?, ?, ?)`, whaleID, taskID, sessionID, s.now().UnixMilli(), windowTokens)
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		g, err = getSegment(ctx, tx, `id = ?`, id)
		return err
	})
	return g, err
}

func currentSegment(ctx context.Context, q querier, whaleID int64) (Segment, error) {
	return getSegment(ctx, q, `whale_id = ? AND task_id = 0 AND ended_at IS NULL`, whaleID)
}

// CurrentSegment gives the open session of the main conversation, if any.
func (s *Store) CurrentSegment(ctx context.Context, whaleID int64) (g Segment, ok bool, err error) {
	err = s.read(ctx, func(tx *sql.Tx) error {
		g, err = currentSegment(ctx, tx, whaleID)
		return err
	})
	if errors.Is(err, ErrSegmentNotFound) {
		return Segment{}, false, nil
	}
	return g, err == nil, err
}

func (s *Store) Segment(ctx context.Context, id int64) (g Segment, err error) {
	err = s.read(ctx, func(tx *sql.Tx) error {
		g, err = getSegment(ctx, tx, `id = ?`, id)
		return err
	})
	return g, err
}

// changeOpen runs one update on a session that has not ended.
func (s *Store) changeOpen(ctx context.Context, id int64, update string, args ...any) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		g, err := getSegment(ctx, tx, `id = ?`, id)
		if err != nil {
			return err
		}
		if !g.EndedAt.IsZero() {
			return ErrSegmentEnded
		}
		_, err = tx.ExecContext(ctx, `UPDATE segments SET `+update+` WHERE id = ?`, append(args, id)...)
		return err
	})
}

// SaveHandoff keeps what the whale should be told once the session has lost
// its context, in place of what was kept before. The session goes on.
func (s *Store) SaveHandoff(ctx context.Context, id int64, text string) error {
	return s.changeOpen(ctx, id, `handoff = ?, handoff_at = ?`, text, s.now().UnixMilli())
}

// LastHandoff gives the newest handoff of the main conversation and when it
// was written, empty when there is none.
func (s *Store) LastHandoff(ctx context.Context, whaleID int64) (text string, at time.Time, err error) {
	var ms int64
	err = s.db.QueryRowContext(ctx, `SELECT handoff, handoff_at FROM segments
		WHERE whale_id = ? AND task_id = 0 AND handoff <> '' ORDER BY id DESC LIMIT 1`, whaleID).Scan(&text, &ms)
	if errors.Is(err, sql.ErrNoRows) {
		return "", time.Time{}, nil
	}
	return text, time.UnixMilli(ms), err
}

// TaskSegment gives the open session of a long task, if any.
func (s *Store) TaskSegment(ctx context.Context, taskID int64) (g Segment, ok bool, err error) {
	err = s.read(ctx, func(tx *sql.Tx) error {
		g, err = getSegment(ctx, tx, `task_id = ? AND ended_at IS NULL ORDER BY id DESC LIMIT 1`, taskID)
		return err
	})
	if errors.Is(err, ErrSegmentNotFound) {
		return Segment{}, false, nil
	}
	return g, err == nil, err
}

// EndSegment ends a session, with what the next one should be told. An empty
// handoff leaves the one that was saved.
func (s *Store) EndSegment(ctx context.Context, id int64, reason, handoff string) error {
	if reason == "" {
		return ErrEmptyReason
	}
	now := s.now().UnixMilli()
	if handoff == "" {
		return s.changeOpen(ctx, id, `ended_at = ?, end_reason = ?`, now, reason)
	}
	return s.changeOpen(ctx, id, `ended_at = ?, end_reason = ?, handoff = ?, handoff_at = ?`, now, reason, handoff, now)
}

// SetUsage records the tokens used and the size of the window of a session.
func (s *Store) SetUsage(ctx context.Context, id, usedTokens, windowTokens int64) error {
	return s.changeOpen(ctx, id, `used_tokens = ?, window_tokens = ?`, usedTokens, windowTokens)
}
