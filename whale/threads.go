package whale

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/liustack/mywhale/db"
)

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

// Thread sums up what was said under one message of the main conversation.
// Tool activity, notices and a reply in progress do not count, as in Summary.
type Thread struct {
	RootID  int64
	WhaleID int64
	Replies int
	Unread  int
	Working bool // the whale is at it right now
	// The newest reply. All zero when there is none.
	LastID   int64
	LastKind Kind
	LastText string // on one line
	LastAt   time.Time
}

// threadRoot gives the message a thread starts at, which is one of the main
// conversation.
func threadRoot(ctx context.Context, q querier, rootID int64) (Message, error) {
	root, err := getMessage(ctx, q, rootID)
	if err == nil && root.ThreadID != 0 {
		err = ErrBadThread
	}
	return root, err
}

func sumThread(ctx context.Context, q querier, whaleID, rootID int64) (Thread, error) {
	t := Thread{RootID: rootID, WhaleID: whaleID}
	if err := q.QueryRowContext(ctx, `SELECT
		count(*) FILTER (WHERE kind NOT IN ('tool', 'system') AND state <> 'streaming'),
		count(*) FILTER (WHERE kind NOT IN ('user', 'tool', 'system') AND state <> 'streaming'
			AND id > coalesce((SELECT read_id FROM thread_reads WHERE root_id = ?2), 0)),
		count(*) FILTER (WHERE state = 'streaming') > 0
		FROM messages WHERE whale_id = ?1 AND thread_id = ?2`, whaleID, rootID).Scan(&t.Replies, &t.Unread, &t.Working); err != nil {
		return Thread{}, err
	}
	ms, err := scanMessages(ctx, q, every, `WHERE whale_id = ? AND thread_id = ? AND kind NOT IN ('tool', 'system')
		AND state <> 'streaming' ORDER BY id DESC LIMIT 1`, whaleID, rootID)
	if err != nil {
		return Thread{}, err
	}
	if len(ms) == 1 {
		t.LastID, t.LastKind, t.LastAt = ms[0].ID, ms[0].Kind, ms[0].CreatedAt
		t.LastText = oneLine(ms[0].Body)
		if r := []rune(t.LastText); len(r) > summaryRunes {
			t.LastText = string(r[:summaryRunes])
		}
	}
	return t, nil
}

// Thread sums up the thread under a message. A message nobody replied to has
// an empty one. Before and After give what was said in it.
func (s *Store) Thread(ctx context.Context, rootID int64) (t Thread, err error) {
	err = s.read(ctx, func(tx *sql.Tx) error {
		root, err := threadRoot(ctx, tx, rootID)
		if err != nil {
			return err
		}
		t, err = sumThread(ctx, tx, root.WhaleID, rootID)
		return err
	})
	return t, err
}

// Threads sums up every thread of a whale, the one with the newest reply first.
func (s *Store) Threads(ctx context.Context, whaleID int64) ([]Thread, error) {
	var out []Thread
	err := s.read(ctx, func(tx *sql.Tx) error {
		if err := checkWhale(ctx, tx, whaleID); err != nil {
			return err
		}
		roots, err := threadRoots(ctx, tx, whaleID)
		if err != nil {
			return err
		}
		for _, root := range roots {
			t, err := sumThread(ctx, tx, whaleID, root)
			if err != nil {
				return err
			}
			out = append(out, t)
		}
		return nil
	})
	slices.SortFunc(out, func(a, b Thread) int { return cmp.Compare(b.LastID, a.LastID) })
	return out, err
}

func threadRoots(ctx context.Context, q querier, whaleID int64) ([]int64, error) {
	rows, err := q.QueryContext(ctx, `SELECT DISTINCT thread_id FROM messages WHERE whale_id = ? AND thread_id > 0`, whaleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// MarkThreadRead says the user has seen the thread up to messageID, one of its
// replies. The mark never moves back. MarkRead is for the main conversation
// only: a reply given to it would mark what came before in the main one.
func (s *Store) MarkThreadRead(ctx context.Context, rootID, messageID int64) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		if _, err := threadRoot(ctx, tx, rootID); err != nil {
			return err
		}
		m, err := getMessage(ctx, tx, messageID)
		if err != nil {
			return err
		}
		if m.ThreadID != rootID {
			return ErrMessageNotFound
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO thread_reads (root_id, read_id) VALUES (?, ?)
			ON CONFLICT (root_id) DO UPDATE SET read_id = max(read_id, excluded.read_id)`, rootID, messageID)
		return err
	})
}

// OpenThreadSegment records the dsh session a thread talks in. A thread has
// one open at a time, next to that of the main conversation.
func (s *Store) OpenThreadSegment(ctx context.Context, rootID int64, sessionID string, windowTokens int64) (Segment, error) {
	if sessionID == "" {
		return Segment{}, ErrEmptySessionID
	}
	var g Segment
	err := s.write(ctx, func(tx *sql.Tx) error {
		root, err := threadRoot(ctx, tx, rootID)
		if err != nil {
			return err
		}
		_, err = currentThreadSegment(ctx, tx, rootID)
		if err == nil {
			return ErrSegmentOpen
		}
		if !errors.Is(err, ErrSegmentNotFound) {
			return err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO segments (whale_id, task_id, thread_id, session_id, started_at, window_tokens)
			VALUES (?, 0, ?, ?, ?, ?)`, root.WhaleID, rootID, sessionID, s.now().UnixMilli(), windowTokens)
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

func currentThreadSegment(ctx context.Context, q querier, rootID int64) (Segment, error) {
	return getSegment(ctx, q, `thread_id = ? AND ended_at IS NULL`, rootID)
}

// CurrentThreadSegment gives the open session of a thread, if any.
func (s *Store) CurrentThreadSegment(ctx context.Context, rootID int64) (g Segment, ok bool, err error) {
	err = s.read(ctx, func(tx *sql.Tx) error {
		g, err = currentThreadSegment(ctx, tx, rootID)
		return err
	})
	if errors.Is(err, ErrSegmentNotFound) {
		return Segment{}, false, nil
	}
	return g, err == nil, err
}
