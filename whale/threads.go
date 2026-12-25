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

// rootKinds are the messages a thread can start at. Below the card of a long
// task or of a run of a routine is its log, which is stored the same way and is
// no thread.
const rootKinds = `('user', 'whale', 'handoff', 'file')`

// threadRoot gives the message a thread starts at, which is one of the main
// conversation.
func threadRoot(ctx context.Context, q querier, rootID int64) (Message, error) {
	root, err := getMessage(ctx, q, rootID)
	if err != nil {
		return root, err
	}
	switch root.Kind {
	case KindUser, KindWhale, KindHandoff, KindFile:
		if root.ThreadID == 0 {
			return root, nil
		}
	}
	return root, ErrBadThread
}

// View is how much of what was said a conversation may look up. The words of a
// thread stay in it, and a thread does not learn what the main conversation
// went on to say.
type View struct {
	// ThreadID is the thread that looks, 0 for the main conversation.
	ThreadID int64
}

// where is the condition on a message.
func (v View) where() (string, []any) {
	const inThread = `EXISTS (SELECT 1 FROM messages r WHERE r.id = messages.thread_id AND r.kind IN ` + rootKinds + `)`
	if v.ThreadID == 0 {
		return "NOT " + inThread, nil
	}
	return "(thread_id = ? OR id <= ? AND NOT " + inThread + ")", []any{v.ThreadID, v.ThreadID}
}

// Sees tells whether a message is part of a view.
func (s *Store) Sees(ctx context.Context, v View, m Message) (ok bool, err error) {
	cond, args := v.where()
	err = s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM messages WHERE id = ? AND `+cond+`)`,
		append([]any{m.ID}, args...)...).Scan(&ok)
	return ok, err
}

// ThreadVerbatim is RecentVerbatim for a thread: what the main conversation
// said after the message with the number after and up to the root, as it stood
// then, and what was said in the thread itself.
func (s *Store) ThreadVerbatim(ctx context.Context, rootID, after int64, budget int) (out []Message, err error) {
	err = s.read(ctx, func(tx *sql.Tx) error {
		root, err := threadRoot(ctx, tx, rootID)
		if err != nil {
			return err
		}
		out, err = verbatim(ctx, tx, budget, `whale_id = ? AND (thread_id = 0 AND id > ? AND id <= ? AND (replaced_by = 0 OR replaced_by > ?)
			OR thread_id = ? AND replaced_by = 0)`, root.WhaleID, after, rootID, rootID, rootID)
		return err
	})
	return out, err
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

// UnreadInThreads counts, for every whale with some, what it brought in its
// threads that the user has not seen.
func (s *Store) UnreadInThreads(ctx context.Context) (map[int64]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT m.whale_id, count(*) FROM messages m JOIN messages r ON r.id = m.thread_id
		LEFT JOIN thread_reads t ON t.root_id = m.thread_id
		WHERE r.kind IN `+rootKinds+` AND m.kind NOT IN ('user', 'tool', 'system') AND m.state <> 'streaming' AND m.id > coalesce(t.read_id, 0)
		GROUP BY m.whale_id`)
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

func threadRoots(ctx context.Context, q querier, whaleID int64) ([]int64, error) {
	rows, err := q.QueryContext(ctx, `SELECT DISTINCT m.thread_id FROM messages m JOIN messages r ON r.id = m.thread_id
		WHERE m.whale_id = ? AND r.kind IN `+rootKinds, whaleID)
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
