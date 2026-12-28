package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/artifact"
	"github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/memory"
	"github.com/liustack/mywhale/page"
	"github.com/liustack/mywhale/putback"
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
	skill.Migrations, connector.Migrations, page.Migrations, putback.Migrations)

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
}}, {ID: "engine/0008-no-threads", Stmts: []string{
	`DROP TABLE engine_thread`,
	`DROP TABLE engine_mark`,
	`DELETE FROM engine_news WHERE thread_id <> 0`,
	`ALTER TABLE engine_news DROP COLUMN thread_id`,
	`DELETE FROM engine_session WHERE segment_id NOT IN (SELECT id FROM segments)`,
	// What came from a message of a thread shows no way back to it.
	`UPDATE memories SET message_id = 0 WHERE message_id NOT IN (SELECT id FROM messages)`,
	`UPDATE routines SET message_id = 0 WHERE message_id NOT IN (SELECT id FROM messages)`,
	`UPDATE artifact SET message_id = 0 WHERE message_id NOT IN (SELECT id FROM messages)`,
}}, {ID: "engine/0009-fewer-settings", Stmts: []string{
	// Three switches for notifications where there were five. The one for what
	// waits for the user takes in two others, and is off only if all three were:
	// better one too many than one that goes silent.
	`UPDATE engine_setting SET value = (SELECT json_group_array(value) FROM json_each(engine_setting.value)
		WHERE value IN ('task_done', 'routine_done') OR value = 'needs_you' AND 3 = (SELECT count(DISTINCT value)
			FROM json_each(engine_setting.value) WHERE value IN ('needs_you', 'task_failed', 'over_limit')))
		WHERE key = 'muted'`,
	// The limits of a long task and of a run can no longer be seen or set, so
	// they are the defaults again.
	`UPDATE engine_setting SET value = json_object('day', value ->> '$.day') WHERE key = 'limits'`,
}}, {ID: "engine/0010-alone", Stmts: []string{
	// The turn under way in the chat, or the last one, was not set off by the
	// user. After a crash that says how to book the call it had begun.
	`ALTER TABLE engine_whale ADD COLUMN alone INTEGER NOT NULL DEFAULT 0`,
}}, {ID: "engine/0011-trash", Stmts: []string{
	// What whales moved to the Trash: where it was and where it is now. trashed
	// is empty for one that was on its way when the application ended.
	`CREATE TABLE engine_trash (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		whale_id INTEGER NOT NULL,
		task_id INTEGER NOT NULL,
		path TEXT NOT NULL,
		trashed TEXT NOT NULL,
		at INTEGER NOT NULL
	)`,
	`CREATE INDEX engine_trash_whale ON engine_trash (whale_id, id)`,
}}, {ID: "engine/0012-reminded", Stmts: []string{
	// The routine that told the user something itself. Only the last time of
	// each waits for the whale. 0 is news of anything else.
	`ALTER TABLE engine_news ADD COLUMN routine_id INTEGER NOT NULL DEFAULT 0`,
}}, {ID: "engine/0013-apps", Stmts: []string{
	// Applications that whales were let into when controlling the computer, by the
	// name the user saw and what else identified them. One without a session is
	// for good and for all whales, and whale_id is 0 then. dsh keeps the same for
	// itself and takes nothing back, so this is what counts.
	`CREATE TABLE engine_app (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		whale_id INTEGER NOT NULL,
		session TEXT NOT NULL,
		name TEXT NOT NULL,
		ids TEXT NOT NULL,
		at INTEGER NOT NULL
	)`,
}}}

type store struct{ d *sql.DB }

// progress is a row of engine_whale.
type progress struct{ told, shown int64 }

func (s store) progress(ctx context.Context, whaleID int64) (p progress, ok bool, err error) {
	err = s.d.QueryRowContext(ctx, `SELECT told, shown FROM engine_whale WHERE whale_id = ?`, whaleID).Scan(&p.told, &p.shown)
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

func (s store) setTold(ctx context.Context, whaleID, change int64) error {
	_, err := s.d.ExecContext(ctx, `UPDATE engine_whale SET told = ? WHERE whale_id = ?`, change, whaleID)
	return err
}

func (s store) setShown(ctx context.Context, whaleID, change int64) error {
	_, err := s.d.ExecContext(ctx, `UPDATE engine_whale SET shown = ? WHERE whale_id = ?`, change, whaleID)
	return err
}

func (s store) setAlone(ctx context.Context, whaleID int64, alone bool) error {
	_, err := s.d.ExecContext(ctx, `UPDATE engine_whale SET alone = ? WHERE whale_id = ?`, alone, whaleID)
	return err
}

// takeAlone gives the whales whose last turn nobody had set off, and starts
// over.
func (s store) takeAlone(ctx context.Context) (map[int64]bool, error) {
	out := map[int64]bool{}
	err := s.write(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `UPDATE engine_whale SET alone = 0 WHERE alone = 1 RETURNING whale_id`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				return err
			}
			out[id] = true
		}
		return rows.Err()
	})
	return out, err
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

// addTrash records a thing that is about to go to the Trash.
func (s store) addTrash(ctx context.Context, whaleID, taskID int64, path string, now time.Time) (id int64, err error) {
	res, err := s.d.ExecContext(ctx, `INSERT INTO engine_trash (whale_id, task_id, path, trashed, at) VALUES (?, ?, ?, '', ?)`,
		whaleID, taskID, path, now.UnixMilli())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// setTrash records where in the Trash it is.
func (s store) setTrash(ctx context.Context, id int64, landed string) error {
	_, err := s.d.ExecContext(ctx, `UPDATE engine_trash SET trashed = ? WHERE id = ?`, landed, id)
	return err
}

// dropTrash is for one that was not moved after all.
func (s store) dropTrash(ctx context.Context, id int64) error {
	_, err := s.d.ExecContext(ctx, `DELETE FROM engine_trash WHERE id = ?`, id)
	return err
}

type newsRow struct {
	id      int64
	text    string
	outside bool
}

func (s store) addNews(ctx context.Context, whaleID int64, text string, outside bool) error {
	_, err := s.d.ExecContext(ctx, `INSERT INTO engine_news (whale_id, text, outside) VALUES (?, ?, ?)`, whaleID, text, outside)
	return err
}

// addReminded is addNews for what a routine told the user itself. It takes the
// place of what the same one told before, so that a daily reminder does not
// pile up while the user is away, and one that is told again after a crash is
// there once.
func (s store) addReminded(ctx context.Context, whaleID, routineID int64, text string) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM engine_news WHERE routine_id = ?`, routineID); err != nil {
			return err
		}
		// These are words the user was shown, not something the whale has read.
		_, err := tx.ExecContext(ctx, `INSERT INTO engine_news (whale_id, text, outside, routine_id) VALUES (?, ?, 0, ?)`, whaleID, text, routineID)
		return err
	})
}

func (s store) news(ctx context.Context, whaleID int64) ([]newsRow, error) {
	rows, err := s.d.QueryContext(ctx, `SELECT id, text, outside FROM engine_news WHERE whale_id = ? ORDER BY id`, whaleID)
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
func (s store) dropNews(ctx context.Context, whaleID, upTo int64) error {
	_, err := s.d.ExecContext(ctx, `DELETE FROM engine_news WHERE whale_id = ? AND id <= ?`, whaleID, upTo)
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

// apps gives the applications whales were let into, by name.
func (s store) apps(ctx context.Context) ([]appRow, error) {
	return s.appsIn(ctx, s.d)
}

func (s store) appsIn(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}) ([]appRow, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, session, name, ids, at FROM engine_app ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []appRow
	for rows.Next() {
		var r appRow
		var ids string
		var at int64
		if err := rows.Scan(&r.id, &r.session, &r.name, &ids, &at); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(ids), &r.ids); err != nil {
			return nil, err
		}
		r.at = time.UnixMilli(at)
		out = append(out, r)
	}
	return out, rows.Err()
}

// addApp keeps one, unless it is on record already.
func (s store) addApp(ctx context.Context, whaleID int64, r appRow) error {
	ids, err := json.Marshal(r.ids)
	if err != nil {
		return err
	}
	if r.session == "" {
		whaleID = 0
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		all, err := s.appsIn(ctx, tx)
		if err != nil || slices.ContainsFunc(all, func(o appRow) bool { return o.session == r.session && o.covers(r.app) }) {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO engine_app (whale_id, session, name, ids, at) VALUES (?, ?, ?, ?, ?)`, whaleID, r.session, r.name, string(ids), r.at.UnixMilli())
		return err
	})
}

// dropApp forgets one, and that any conversation was let into the same.
func (s store) dropApp(ctx context.Context, id int64) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		all, err := s.appsIn(ctx, tx)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(all, func(r appRow) bool { return r.id == id })
		if i < 0 {
			return nil // it was taken back already
		}
		gone := all[i]
		for _, r := range all {
			if r.name != gone.name && !slices.ContainsFunc(r.ids, func(id string) bool { return slices.Contains(gone.ids, id) }) {
				continue
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM engine_app WHERE id = ?`, r.id); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s store) deleteWhale(ctx context.Context, tx *sql.Tx, whaleID int64) error {
	for _, table := range []string{"engine_whale", "engine_session", "engine_tidy", "engine_news", "engine_trash", "engine_app"} {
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
