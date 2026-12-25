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
	"github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/memory"
	"github.com/liustack/mywhale/routine"
	"github.com/liustack/mywhale/skill"
	"github.com/liustack/mywhale/spend"
	"github.com/liustack/mywhale/task"
	"github.com/liustack/mywhale/whale"
)

// Migrations is the schema of every business package and of the engine, for
// db.Open.
var Migrations = slices.Concat(whale.Migrations, memory.Migrations, approval.Migrations,
	spend.Migrations, task.Migrations, routine.Migrations, artifact.Migrations, own,
	skill.Migrations, connector.Migrations)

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
}}, {ID: "engine/0002-homes", Stmts: []string{
	// The handoff is kept with the session it is from, and the changes of a
	// round are found by its batch.
	`ALTER TABLE engine_whale DROP COLUMN handoff`,
	`ALTER TABLE engine_whale DROP COLUMN handoff_at`,
	`ALTER TABLE engine_tidy DROP COLUMN after_change`,
}}, {ID: "engine/0003-settings", Stmts: []string{
	`CREATE TABLE engine_setting (key TEXT PRIMARY KEY, value TEXT NOT NULL)`,
}}, {ID: "engine/0004-news", Stmts: []string{
	// What the whale has to be told with the next message of the user. outside
	// says that some of the text may come from a page or a file.
	`CREATE TABLE engine_news (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		whale_id INTEGER NOT NULL,
		text TEXT NOT NULL,
		outside INTEGER NOT NULL
	)`,
	`CREATE INDEX engine_news_whale ON engine_news (whale_id, id)`,
}}, {ID: "engine/0005-handoffs", Stmts: []string{
	// Requests of one whale to another. data is the Handoff.
	`CREATE TABLE engine_handoff (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		from_whale INTEGER NOT NULL,
		to_whale INTEGER NOT NULL,
		parent INTEGER NOT NULL,
		root INTEGER NOT NULL,
		depth INTEGER NOT NULL,
		outside INTEGER NOT NULL,
		status TEXT NOT NULL,
		data TEXT NOT NULL,
		created_at INTEGER NOT NULL
	)`,
	`CREATE INDEX engine_handoff_status ON engine_handoff (status)`,
	`CREATE INDEX engine_handoff_root ON engine_handoff (root)`,
}}, {ID: "engine/0006-threads", Stmts: []string{
	// What engine_whale is for the chat, for the thread under a message.
	`CREATE TABLE engine_thread (
		root_id INTEGER PRIMARY KEY,
		whale_id INTEGER NOT NULL,
		told INTEGER NOT NULL,
		shown INTEGER NOT NULL
	)`,
	// Where turns of the chat ended in its open session, for a thread to begin
	// from. upto is the newest message there was, and told that of
	// engine_whale.
	`CREATE TABLE engine_mark (
		segment_id INTEGER NOT NULL,
		mark INTEGER NOT NULL,
		whale_id INTEGER NOT NULL,
		upto INTEGER NOT NULL,
		told INTEGER NOT NULL,
		PRIMARY KEY (segment_id, mark)
	) WITHOUT ROWID`,
	`ALTER TABLE engine_news ADD COLUMN thread_id INTEGER NOT NULL DEFAULT 0`,
}}, {ID: "engine/0007-words", Stmts: []string{
	// What was kept as a sentence is data now. How a run went is an Outcome, in
	// its record as on its card, and the answers to a question are a list.
	`UPDATE routine_runs SET note = json_object('summary', note) WHERE note <> ''`,
	`UPDATE messages SET data = json_remove(json_set(data, '$.outcome', json_object('summary', data ->> '$.note')), '$.note')
		WHERE kind = 'routine' AND data ->> '$.note' <> ''`,
	`UPDATE approval SET answer = json_array(answer) WHERE answer <> ''`,
}}}

type store struct{ d *sql.DB }

// progress is a row of engine_whale or engine_thread.
type progress struct{ told, shown int64 }

// cursor gives the row that keeps the progress of a conversation. A long task
// shares that of the chat.
func (w who) cursor() (table, where string, id int64) {
	if w.thread != 0 {
		return "engine_thread", "WHERE root_id = ?", w.thread
	}
	return "engine_whale", "WHERE whale_id = ?", w.whale
}

func (s store) progress(ctx context.Context, w who) (p progress, ok bool, err error) {
	table, where, id := w.cursor()
	err = s.d.QueryRowContext(ctx, `SELECT told, shown FROM `+table+` `+where, id).Scan(&p.told, &p.shown)
	if errors.Is(err, sql.ErrNoRows) {
		return progress{}, false, nil
	}
	return p, err == nil, err
}

func (s store) addWhale(ctx context.Context, whaleID, change int64) error {
	return s.write(ctx, func(tx *sql.Tx) error { return addWhale(ctx, tx, whaleID, change) })
}

func addWhale(ctx context.Context, tx *sql.Tx, whaleID, change int64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO engine_whale (whale_id, told, shown) VALUES (?, ?, ?)`, whaleID, change, change)
	return err
}

func (s store) addThread(ctx context.Context, whaleID, root, change int64) error {
	_, err := s.d.ExecContext(ctx, `INSERT INTO engine_thread (root_id, whale_id, told, shown) VALUES (?, ?, ?, ?)`, root, whaleID, change, change)
	return err
}

func (s store) setTold(ctx context.Context, w who, change int64) error {
	table, where, id := w.cursor()
	_, err := s.d.ExecContext(ctx, `UPDATE `+table+` SET told = ? `+where, change, id)
	return err
}

func (s store) setShown(ctx context.Context, w who, change int64) error {
	table, where, id := w.cursor()
	_, err := s.d.ExecContext(ctx, `UPDATE `+table+` SET shown = ? `+where, change, id)
	return err
}

// turnMark is a place in a session where a turn ended.
type turnMark struct {
	mark int64 // of dsh
	upto int64 // the newest message of the chat
	told int64 // the last memory change it was told
}

func (s store) addMark(ctx context.Context, whaleID, segmentID int64, m turnMark) error {
	_, err := s.d.ExecContext(ctx, `INSERT OR IGNORE INTO engine_mark (segment_id, mark, whale_id, upto, told) VALUES (?, ?, ?, ?, ?)`,
		segmentID, m.mark, whaleID, m.upto, m.told)
	return err
}

// markFor gives the last place at which nothing was said after a message. Of
// those with the same message the first one counts, as a turn without a word
// may have come after it.
func (s store) markFor(ctx context.Context, segmentID, message int64) (m turnMark, ok bool, err error) {
	err = s.d.QueryRowContext(ctx, `SELECT mark, upto, told FROM engine_mark WHERE segment_id = ? AND upto <= ?
		ORDER BY upto DESC, mark LIMIT 1`, segmentID, message).Scan(&m.mark, &m.upto, &m.told)
	if errors.Is(err, sql.ErrNoRows) {
		return m, false, nil
	}
	return m, err == nil, err
}

// dropMarks is for a session that has ended.
func (s store) dropMarks(ctx context.Context, segmentID int64) error {
	_, err := s.d.ExecContext(ctx, `DELETE FROM engine_mark WHERE segment_id = ?`, segmentID)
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

type newsRow struct {
	id      int64
	text    string
	outside bool
}

func (s store) addNews(ctx context.Context, w who, text string, outside bool) error {
	_, err := s.d.ExecContext(ctx, `INSERT INTO engine_news (whale_id, thread_id, text, outside) VALUES (?, ?, ?, ?)`, w.whale, w.thread, text, outside)
	return err
}

func (s store) news(ctx context.Context, w who) ([]newsRow, error) {
	rows, err := s.d.QueryContext(ctx, `SELECT id, text, outside FROM engine_news WHERE whale_id = ? AND thread_id = ? ORDER BY id`, w.whale, w.thread)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []newsRow
	for rows.Next() {
		var n newsRow
		if err := rows.Scan(&n.id, &n.text, &n.outside); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// dropNews forgets what the whale has been told, up to a row.
func (s store) dropNews(ctx context.Context, w who, upTo int64) error {
	_, err := s.d.ExecContext(ctx, `DELETE FROM engine_news WHERE whale_id = ? AND thread_id = ? AND id <= ?`, w.whale, w.thread, upTo)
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
	id, batch      int64
	cause, outcome string
	handoff        string
	startedAt      time.Time
}

func (s store) startTidy(ctx context.Context, whaleID int64, cause string, batch int64, now time.Time) (int64, error) {
	res, err := s.d.ExecContext(ctx, `INSERT INTO engine_tidy (whale_id, cause, batch_id, outcome, started_at)
		VALUES (?, ?, ?, ?, ?)`, whaleID, cause, batch, tidyRunning, now.UnixMilli())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// endTidy records how a round ended.
func (s store) endTidy(ctx context.Context, id int64, outcome, handoff string, now time.Time) error {
	_, err := s.d.ExecContext(ctx, `UPDATE engine_tidy SET outcome = ?, handoff = ?, ended_at = ? WHERE id = ?`,
		outcome, handoff, now.UnixMilli(), id)
	return err
}

// reconcileTidy ends the rounds that were cut off with the last run.
func (s store) reconcileTidy(ctx context.Context, now time.Time) error {
	_, err := s.d.ExecContext(ctx, `UPDATE engine_tidy SET outcome = ?, ended_at = ? WHERE outcome = ?`,
		tidyFailed, now.UnixMilli(), tidyRunning)
	return err
}

func (s store) tidies(ctx context.Context, whaleID int64, limit int) ([]tidyRow, error) {
	rows, err := s.d.QueryContext(ctx, `SELECT id, batch_id, cause, outcome, handoff, started_at
		FROM engine_tidy WHERE whale_id = ? ORDER BY id DESC LIMIT ?`, whaleID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []tidyRow
	for rows.Next() {
		var r tidyRow
		var at int64
		if err := rows.Scan(&r.id, &r.batch, &r.cause, &r.outcome, &r.handoff, &at); err != nil {
			return nil, err
		}
		r.startedAt = time.UnixMilli(at)
		out = append(out, r)
	}
	return out, rows.Err()
}

// tidyBatch gives the batch of memory changes of a round.
func (s store) tidyBatch(ctx context.Context, whaleID, id int64) (batch int64, err error) {
	err = s.d.QueryRowContext(ctx, `SELECT batch_id FROM engine_tidy WHERE whale_id = ? AND id = ?`, whaleID, id).Scan(&batch)
	if errors.Is(err, sql.ErrNoRows) {
		err = memory.ErrNotFound
	}
	return batch, err
}

func (s store) deleteWhale(ctx context.Context, tx *sql.Tx, whaleID int64) error {
	for _, table := range []string{"engine_whale", "engine_session", "engine_tidy", "engine_news", "engine_thread", "engine_mark"} {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE whale_id = ?`, whaleID); err != nil {
			return fmt.Errorf("engine: delete whale %d: %w", whaleID, err)
		}
	}
	// What was said goes. That there was a request stays, as others that came
	// of it may still be open and are counted from it.
	_, err := tx.ExecContext(ctx, `UPDATE engine_handoff SET data = json_object('id', id, 'status', status,
		'from', json_object('id', from_whale), 'to', json_object('id', to_whale)) WHERE ? IN (from_whale, to_whale)`, whaleID)
	if err != nil {
		return fmt.Errorf("engine: delete whale %d: %w", whaleID, err)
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
