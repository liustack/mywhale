package putback

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/liustack/mywhale/db"
)

// Migrations creates the tables of this package.
//
// A sitting is one stretch of work of a round. There is a second one when the round
// was cut off and went on: what the user did in between is not of the round. files,
// back and bytes are of the round up to a sitting, all its sittings together.
var Migrations = []db.Migration{{ID: "putback/0001-create", Stmts: []string{
	`CREATE TABLE putback_sitting (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		whale_id INTEGER NOT NULL,
		task_id INTEGER NOT NULL,
		round INTEGER NOT NULL,
		root TEXT NOT NULL,
		state TEXT NOT NULL,
		why TEXT NOT NULL DEFAULT '',
		commits INTEGER NOT NULL DEFAULT 0,
		trading INTEGER NOT NULL DEFAULT 0,
		files INTEGER NOT NULL DEFAULT 0,
		back INTEGER NOT NULL DEFAULT 0,
		bytes INTEGER NOT NULL DEFAULT 0,
		began_at INTEGER NOT NULL,
		ended_at INTEGER NOT NULL DEFAULT 0
	)`,
	`CREATE INDEX putback_sitting_task ON putback_sitting (task_id, id)`,
	// original and result are the stamps of the file before and after the round,
	// empty where there was none. place is the name it is kept under, and ino the
	// file that is known by. back says that the original is where it was.
	`CREATE TABLE putback_change (
		sitting_id INTEGER NOT NULL,
		place INTEGER NOT NULL,
		path TEXT NOT NULL,
		kind TEXT NOT NULL,
		folder INTEGER NOT NULL,
		files INTEGER NOT NULL,
		bytes INTEGER NOT NULL,
		original TEXT NOT NULL,
		result TEXT NOT NULL,
		ino INTEGER NOT NULL,
		since INTEGER NOT NULL,
		why TEXT NOT NULL,
		back INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (sitting_id, place)
	) WITHOUT ROWID`,
}}}

// The states of a sitting.
const (
	stateOpen    = "open"    // it goes on, or was not compared yet
	stateSorting = "sorting" // its changes are on record, and move out of the clone
	stateKept    = "kept"
	stateLost    = "lost" // nothing was kept, see why
	stateExpired = "expired"
)

type sitting struct {
	id, task int64
	round    int
	root     string
	state    string
	why      Why
	commits  bool
	trading  bool // a trade began and is not on record as done
	files    int
	back     int
	bytes    int64
	began    time.Time
	ended    time.Time
}

type change struct {
	place            int64
	path             string
	kind             Kind
	folder           bool
	files            int
	bytes            int64
	original, result string
	ino              uint64
	since            bool
	why              Why
	back             bool
}

// Store keeps the originals in a folder of its own, and what they are in the
// database.
type Store struct {
	d   *sql.DB
	now func() time.Time
	dir string

	mu    sync.Mutex
	locks map[int64]chan struct{} // by thread
}

// NewStore returns a store on a database that has Migrations applied. The folder
// has to be on the disk of the folders threads work in.
func NewStore(d *sql.DB, now func() time.Time, dir string) *Store {
	return &Store{d: d, now: now, dir: dir, locks: map[int64]chan struct{}{}}
}

// lock has one thing at a time done for a thread.
func (s *Store) lock(ctx context.Context, taskID int64) (unlock func(), err error) {
	s.mu.Lock()
	l := s.locks[taskID]
	if l == nil {
		l = make(chan struct{}, 1)
		s.locks[taskID] = l
	}
	s.mu.Unlock()
	select {
	case l <- struct{}{}:
		return func() { <-l }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *Store) home(id int64) string { return filepath.Join(s.dir, strconv.FormatInt(id, 10)) }

func (s *Store) place(id, n int64) string {
	return filepath.Join(s.home(id), keptName, strconv.FormatInt(n, 10))
}

// Begin keeps a folder as it is, before a round changes it, or goes on after it was
// cut off. That it could not be kept is on record then, and no error: the work goes
// on. root is without links.
func (s *Store) Begin(ctx context.Context, whaleID, taskID int64, round int, root string) error {
	unlock, err := s.lock(ctx, taskID)
	if err != nil {
		return err
	}
	defer unlock()
	if err := s.settle(ctx, taskID); err != nil && !errors.Is(err, ErrFolderGone) {
		return err
	}
	res, err := s.d.ExecContext(ctx, `INSERT INTO putback_sitting (whale_id, task_id, round, root, state, began_at) VALUES (?, ?, ?, ?, ?, ?)`,
		whaleID, taskID, round, root, stateOpen, s.now().UnixMilli())
	if err != nil {
		return fmt.Errorf("putback: begin: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return fmt.Errorf("putback: begin: %w", err)
	}
	err = s.keep(ctx, id, root)
	if err == nil {
		return nil
	}
	why, known := whyNot(err)
	if !known {
		// It was told to stop, or our own folder is at fault. There was no round, so
		// there is nothing to remember.
		_, dropErr := s.d.ExecContext(context.WithoutCancel(ctx), `DELETE FROM putback_sitting WHERE id = ?`, id)
		return errors.Join(fmt.Errorf("putback: keep %s: %w", root, err), dropErr, s.discard(id))
	}
	if _, err := s.d.ExecContext(ctx, `UPDATE putback_sitting SET state = ?, why = ?, ended_at = began_at WHERE id = ?`, stateLost, why, id); err != nil {
		return fmt.Errorf("putback: begin: %w", err)
	}
	return s.discard(id)
}

func whyNot(err error) (Why, bool) {
	switch {
	case errors.Is(err, errTooMuch), errors.Is(err, context.DeadlineExceeded):
		return WhyTooMuch, true
	case errors.Is(err, unix.EXDEV), errors.Is(err, unix.ENOTSUP):
		return WhyOtherDisk, true
	case errors.Is(err, unix.ENOSPC), errors.Is(err, unix.EDQUOT):
		return WhyNoRoom, true
	case errors.Is(err, fs.ErrPermission):
		return WhyUnread, true
	}
	return "", false
}

// keep clones a folder, and notes what is in it.
func (s *Store) keep(ctx context.Context, id int64, root string) error {
	if _, err := os.Stat(s.dir); errors.Is(err, fs.ErrNotExist) {
		if err := errors.Join(os.MkdirAll(s.dir, 0o700), notForUs(s.dir)); err != nil {
			return err
		}
	}
	home := s.home(id)
	if err := os.MkdirAll(filepath.Join(home, keptName), 0o700); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, scanTime)
	defer cancel()
	in, err := scan(ctx, root, false)
	if err != nil {
		return err
	}
	b := before{Entries: in, Heads: heads(root, in)}
	if b.Unkept, err = cloneTo(ctx, root, filepath.Join(home, cloneName), in); err != nil {
		return err
	}
	if err := s.mark(id); err != nil {
		return err
	}
	// It is there last, so that a clone without it is known for unfinished.
	tmp := filepath.Join(home, beforeName+".new")
	if err := writeBefore(tmp, b); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(home, beforeName))
}

// mark notes the time of the disk, which is what changes of files are told in.
func (s *Store) mark(id int64) error {
	return os.WriteFile(filepath.Join(s.home(id), markName), []byte("x"), 0o600)
}

// Mark says that a thread is at work until now. What changes in its folder after
// the last Mark is not taken for its work.
func (s *Store) Mark(ctx context.Context, taskID int64) error {
	open, err := s.open(ctx, taskID)
	if err != nil || open == nil || open.state != stateOpen {
		return err
	}
	if _, err := os.Stat(filepath.Join(s.home(open.id), beforeName)); errors.Is(err, fs.ErrNotExist) {
		return nil // it does not work yet
	}
	return s.mark(open.id)
}

// open gives the sitting of a thread that is not settled, nil for none.
func (s *Store) open(ctx context.Context, taskID int64) (*sitting, error) {
	all, err := s.sittings(ctx, `WHERE task_id = ? AND state IN (?, ?)`, taskID, stateOpen, stateSorting)
	if err != nil || len(all) == 0 {
		return nil, err
	}
	return &all[0], nil
}

// Settle finds out what a thread changed since Begin, keeps the originals of that
// and lets go of the rest. It does nothing when there is nothing to settle. When the
// folder is gone it gives ErrFolderGone and keeps everything, to be tried again.
func (s *Store) Settle(ctx context.Context, taskID int64) error {
	unlock, err := s.lock(ctx, taskID)
	if err != nil {
		return err
	}
	defer unlock()
	return s.settle(ctx, taskID)
}

func (s *Store) settle(ctx context.Context, taskID int64) error {
	t, err := s.open(ctx, taskID)
	if err != nil || t == nil {
		return err
	}
	if t.state == stateOpen {
		b, err := readBefore(filepath.Join(s.home(t.id), beforeName))
		if errors.Is(err, fs.ErrNotExist) {
			// The application ended before the round could begin.
			if _, err := s.d.ExecContext(ctx, `DELETE FROM putback_sitting WHERE id = ?`, t.id); err != nil {
				return fmt.Errorf("putback: settle: %w", err)
			}
			return s.discard(t.id)
		}
		if err != nil {
			return fmt.Errorf("putback: settle: %w", err)
		}
		found, err := s.compare(ctx, t, b)
		if err != nil {
			return err
		}
		if err := s.record(ctx, t, b, found); errors.Is(err, ErrNothing) {
			return nil
		} else if err != nil {
			return err
		}
	}
	if err := s.sort(ctx, t.id); err != nil {
		return err
	}
	if _, err := s.d.ExecContext(ctx, `UPDATE putback_sitting SET state = ? WHERE id = ?`, stateKept, t.id); err != nil {
		return fmt.Errorf("putback: settle: %w", err)
	}
	return s.tally(ctx, t.task, t.round)
}

// compare finds what is not as it was. Only the clone is believed: what the disk
// says of a file tells where to look.
func (s *Store) compare(ctx context.Context, t *sitting, b before) ([]change, error) {
	clone := filepath.Join(s.home(t.id), cloneName)
	m, err := look(filepath.Join(s.home(t.id), markName))
	if err != nil {
		return nil, fmt.Errorf("putback: settle: %w", err)
	}
	now, err := scan(ctx, t.root, false)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, unix.ENOTDIR) {
		return nil, fmt.Errorf("%w: %s", ErrFolderGone, t.root)
	}
	if err != nil {
		return nil, fmt.Errorf("putback: settle: %w", err)
	}
	// folderAfter says that the names in the folder of a path changed after the round.
	folderAfter := func(path string) bool {
		e, ok := now[filepath.Dir(path)]
		if filepath.Dir(path) == "." {
			e, err = look(t.root)
			ok = err == nil
		}
		return ok && e.M > m.C
	}
	var out []change
	whole := map[string]bool{} // folders that are in out as one
	under := func(path string) bool {
		for path != "." {
			if path = filepath.Dir(path); whole[path] {
				return true
			}
		}
		return false
	}
	paths := make([]string, 0, len(b.Entries))
	for path := range b.Entries {
		paths = append(paths, path)
	}
	slices.Sort(paths)
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		was := b.Entries[path]
		is, there := now[path]
		if there && was == is && !was.Shut {
			continue
		}
		why := b.Unkept[path]
		if was.Shut && why == "" && !there {
			why = WhyUnread
		}
		if there && was.dir() == is.dir() {
			if was.dir() || (why == WhyCloud || inCloud(path, is)) && was.stamp() == is.stamp() {
				continue // a file that only came from the cloud, or went back to it, is as it was
			}
			c := change{path: path, kind: Changed, files: 1, bytes: was.Size, original: was.stamp(), result: is.stamp(), since: is.C > m.C, why: why}
			if why == "" {
				old, err := look(filepath.Join(clone, path))
				if err != nil {
					return nil, fmt.Errorf("putback: settle: %w", err)
				}
				same, err := alike(ctx, filepath.Join(clone, path), old, filepath.Join(t.root, path), is)
				if err != nil {
					return nil, fmt.Errorf("putback: settle: %w", err)
				}
				if same {
					continue
				}
				c.original, c.bytes, c.ino = old.stamp(), old.Size, old.Ino
			}
			out = append(out, c)
			continue
		}
		if under(path) && why == "" {
			continue
		}
		c := change{path: path, kind: Gone, folder: was.dir(), files: 1, bytes: was.Size, original: was.stamp(), since: folderAfter(path), why: why}
		if why == "" {
			old, err := at(ctx, filepath.Join(clone, path))
			if errors.Is(err, fs.ErrNotExist) {
				continue // it went before the clone was made
			}
			if err != nil {
				return nil, fmt.Errorf("putback: settle: %w", err)
			}
			c.original, c.bytes, c.files, c.ino = old.stamp, old.bytes, old.files, old.Ino
			whole[path] = was.dir()
		}
		out = append(out, c)
	}
	clear(whole)
	paths = paths[:0]
	for path, is := range now {
		if was, had := b.Entries[path]; !had || was.dir() != is.dir() {
			paths = append(paths, path)
		}
	}
	slices.Sort(paths)
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if under(path) {
			continue
		}
		if _, had := b.Entries[path]; !had {
			// It may have come between the look at the folder and the clone.
			if old, err := look(filepath.Join(clone, path)); err == nil && !old.dir() && !now[path].dir() && named(filepath.Join(clone, path)) {
				same, err := alike(ctx, filepath.Join(clone, path), old, filepath.Join(t.root, path), now[path])
				if err != nil {
					return nil, fmt.Errorf("putback: settle: %w", err)
				}
				if !same {
					out = append(out, change{path: path, kind: Changed, files: 1, bytes: old.Size, original: old.stamp(), result: now[path].stamp(), ino: old.Ino, since: now[path].C > m.C})
				}
				continue
			}
		}
		is, err := at(ctx, filepath.Join(t.root, path))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("putback: settle: %w", err)
		}
		whole[path] = is.dir()
		out = append(out, change{path: path, kind: Made, folder: is.dir(), files: is.files, result: is.stamp, ino: is.Ino, since: is.last > m.C || folderAfter(path)})
	}
	for i := range out {
		out[i].place = int64(i)
	}
	return out, nil
}

// alike says whether two files are the same to whoever uses them.
func alike(ctx context.Context, a string, ea entry, b string, eb entry) (bool, error) {
	if ea.Mode&^uint32(unix.S_ISUID|unix.S_ISGID) != eb.Mode&^uint32(unix.S_ISUID|unix.S_ISGID) || ea.Size != eb.Size {
		return false, nil
	}
	switch ea.kind() {
	case unix.S_IFLNK:
		la, errA := os.Readlink(a)
		lb, errB := os.Readlink(b)
		return la == lb, errors.Join(errA, errB)
	case unix.S_IFREG:
	default:
		return true, nil
	}
	fa, err := os.Open(a)
	if err != nil {
		return false, err
	}
	defer fa.Close()
	fb, err := os.Open(b)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer fb.Close()
	ba, bb := make([]byte, 1<<18), make([]byte, 1<<18)
	for {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		na, errA := io.ReadFull(fa, ba)
		nb, errB := io.ReadFull(fb, bb)
		if !bytes.Equal(ba[:na], bb[:nb]) {
			return false, nil
		}
		ended := func(err error) bool { return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) }
		switch {
		case ended(errA) && ended(errB):
			return true, nil
		case errA != nil || errB != nil:
			return false, cmp.Or(errA, errB)
		}
	}
}

// record puts the changes of a sitting on record, before anything moves.
func (s *Store) record(ctx context.Context, t *sitting, b before, found []change) error {
	commits := false
	for dir, was := range b.Heads {
		is, err := look(filepath.Join(gitHome(filepath.Join(t.root, dir)), "logs", "HEAD"))
		commits = commits || err == nil && is.Size != was.Size
	}
	tx, err := s.d.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("putback: %w", err)
	}
	defer tx.Rollback()
	add, err := tx.PrepareContext(ctx, `INSERT INTO putback_change
		(sitting_id, place, path, kind, folder, files, bytes, original, result, ino, since, why) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("putback: record: %w", err)
	}
	defer add.Close()
	for _, c := range found {
		if _, err := add.ExecContext(ctx, t.id, c.place, c.path, c.kind, c.folder, c.files, c.bytes, c.original, c.result, int64(c.ino), c.since, c.why); err != nil {
			return fmt.Errorf("putback: record %s: %w", c.path, err)
		}
	}
	res, err := tx.ExecContext(ctx, `UPDATE putback_sitting SET state = ?, commits = ?, ended_at = ? WHERE id = ?`, stateSorting, commits, s.now().UnixMilli(), t.id)
	if err != nil {
		return fmt.Errorf("putback: record: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return cmp.Or(err, ErrNothing) // the whale was deleted meanwhile
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("putback: record: %w", err)
	}
	return nil
}

// sort moves the originals on record out of the clone, and lets go of the rest. It
// goes on where it was cut off.
func (s *Store) sort(ctx context.Context, id int64) error {
	all, err := s.changes(ctx, id)
	if err != nil {
		return err
	}
	clone := filepath.Join(s.home(id), cloneName)
	for _, c := range all {
		if c.kind == Made || c.why != "" {
			continue
		}
		from, to := filepath.Join(clone, c.path), s.place(id, c.place)
		if _, err := look(to); err == nil {
			continue
		}
		err := unix.RenamexNp(from, to, unix.RENAME_EXCL)
		if errors.Is(err, fs.ErrPermission) {
			if err = unlock(from); err == nil { // it was locked, or in a folder that may not be written
				err = unix.RenamexNp(from, to, unix.RENAME_EXCL)
			}
		}
		if err != nil {
			return fmt.Errorf("putback: keep the original of %s: %w", c.path, err)
		}
	}
	return s.spare(id)
}

// spare lets go of the clone. Clearing many files takes a while, so Clear does it.
func (s *Store) spare(id int64) error {
	home := s.home(id)
	for _, name := range []string{cloneName, beforeName, markName} {
		err := os.Rename(filepath.Join(home, name), filepath.Join(s.dir, fmt.Sprintf("%s%d-%s", sparePrefix, id, name)))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("putback: %w", err)
		}
	}
	return nil
}

// discard lets go of all of a sitting.
func (s *Store) discard(id int64) error {
	err := os.Rename(s.home(id), filepath.Join(s.dir, fmt.Sprintf("%s%d", sparePrefix, id)))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("putback: %w", err)
	}
	return nil
}

// sparePrefix begins the name of what is to be cleared away.
const sparePrefix = "spare-"

// Clear removes what was let go of. It may take long, and nothing waits for it. What
// is left when ctx ends goes the next time.
func (s *Store) Clear(ctx context.Context) error {
	all, err := os.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("putback: clear: %w", err)
	}
	for _, d := range all {
		if !strings.HasPrefix(d.Name(), sparePrefix) {
			continue
		}
		if err := removeAll(ctx, filepath.Join(s.dir, d.Name())); err != nil && ctx.Err() == nil {
			return fmt.Errorf("putback: clear: %w", err)
		}
	}
	return ctx.Err()
}

// Expire lets go of what was kept longer than a time, and of what no record is left
// of, as of a whale that was deleted.
func (s *Store) Expire(ctx context.Context, after time.Duration) error {
	old := s.now().Add(-after).UnixMilli()
	due, err := s.sittings(ctx, `WHERE state = ? AND ended_at < ? OR state IN (?, ?) AND began_at < ?`, stateKept, old, stateOpen, stateSorting, old)
	if err != nil {
		return err
	}
	for _, t := range due {
		if err := s.expire(ctx, t); err != nil {
			return err
		}
	}
	all, err := os.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("putback: %w", err)
	}
	for _, d := range all {
		id, err := strconv.ParseInt(d.Name(), 10, 64)
		if err != nil {
			continue
		}
		// The record is there before the folder is.
		if known, err := s.sittings(ctx, `WHERE id = ?`, id); err != nil {
			return err
		} else if len(known) == 0 {
			if err := s.discard(id); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Store) expire(ctx context.Context, t sitting) error {
	unlock, err := s.lock(ctx, t.task)
	if err != nil {
		return err
	}
	defer unlock()
	if _, err := s.d.ExecContext(ctx, `UPDATE putback_sitting SET state = ? WHERE id = ?`, stateExpired, t.id); err != nil {
		return fmt.Errorf("putback: expire: %w", err)
	}
	if _, err := s.d.ExecContext(ctx, `DELETE FROM putback_change WHERE sitting_id = ?`, t.id); err != nil {
		return fmt.Errorf("putback: expire: %w", err)
	}
	return s.discard(t.id)
}

// DeleteWhale removes the records of a whale. The originals go with the next Expire.
func (s *Store) DeleteWhale(ctx context.Context, tx *sql.Tx, whaleID int64) error {
	for _, stmt := range []string{
		`DELETE FROM putback_change WHERE sitting_id IN (SELECT id FROM putback_sitting WHERE whale_id = ?)`,
		`DELETE FROM putback_sitting WHERE whale_id = ?`,
	} {
		if _, err := tx.ExecContext(ctx, stmt, whaleID); err != nil {
			return fmt.Errorf("putback: delete whale %d: %w", whaleID, err)
		}
	}
	return nil
}

// Unsettled lists the threads that Settle has something to do for.
func (s *Store) Unsettled(ctx context.Context) ([]int64, error) {
	all, err := s.sittings(ctx, `WHERE state IN (?, ?)`, stateOpen, stateSorting)
	out := make([]int64, len(all))
	for i, t := range all {
		out[i] = t.task
	}
	return out, err
}

func (s *Store) sittings(ctx context.Context, where string, args ...any) ([]sitting, error) {
	rows, err := s.d.QueryContext(ctx, `SELECT id, task_id, round, root, state, why, commits, trading, files, back, bytes, began_at, ended_at FROM putback_sitting `+where+` ORDER BY id`, args...)
	if err != nil {
		return nil, fmt.Errorf("putback: read: %w", err)
	}
	defer rows.Close()
	var out []sitting
	for rows.Next() {
		var t sitting
		var began, ended int64
		if err := rows.Scan(&t.id, &t.task, &t.round, &t.root, &t.state, &t.why, &t.commits, &t.trading, &t.files, &t.back, &t.bytes, &began, &ended); err != nil {
			return nil, fmt.Errorf("putback: read: %w", err)
		}
		t.began = time.UnixMilli(began)
		if ended != 0 {
			t.ended = time.UnixMilli(ended)
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("putback: read: %w", err)
	}
	return out, nil
}

func (s *Store) changes(ctx context.Context, id int64) ([]change, error) {
	rows, err := s.d.QueryContext(ctx, `SELECT place, path, kind, folder, files, bytes, original, result, ino, since, why, back FROM putback_change WHERE sitting_id = ? ORDER BY place`, id)
	if err != nil {
		return nil, fmt.Errorf("putback: read: %w", err)
	}
	defer rows.Close()
	var out []change
	for rows.Next() {
		var c change
		var ino int64
		if err := rows.Scan(&c.place, &c.path, &c.kind, &c.folder, &c.files, &c.bytes, &c.original, &c.result, &ino, &c.since, &c.why, &c.back); err != nil {
			return nil, fmt.Errorf("putback: read: %w", err)
		}
		c.ino = uint64(ino)
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("putback: read: %w", err)
	}
	return out, nil
}
