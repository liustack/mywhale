package db

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/liustack/sqlite"
)

var (
	// ErrNewer means a newer version of the application has already changed
	// the database. This version does not know what those changes mean, so it
	// leaves the file alone.
	ErrNewer = errors.New("db: the database was changed by a newer version")
	// ErrUndone means a migration failed and the database is back to what it
	// was before the upgrade. The version before can open it.
	ErrUndone = errors.New("db: the upgrade failed and was undone")
)

// keepBackups is how many backups made before migrations stay on the disk.
const keepBackups = 3

// Upgrade says what OpenUpgrading did to a database.
type Upgrade struct {
	Backup  string   // copy made before the migrations, empty when nothing was backed up
	Applied []string // IDs of the migrations that ran now
}

// Step is how far an upgrade is.
type Step int

const (
	// Migrating begins with the backup, and only when a database with data in
	// it has something to migrate.
	Migrating Step = iota + 1
	// Undoing begins when a migration failed and the backup is put back.
	Undoing
)

// OpenUpgrading is Open for a database with a user's data in it. When there
// is something to migrate it first writes a copy into the folder backups and
// checks that the copy is sound. Without a sound copy nothing is migrated.
// When a migration fails the copy is put back whole, including what earlier
// migrations of the same upgrade had committed, and the error is ErrUndone.
//
// A database that a newer version has migrated is refused with ErrNewer.
func OpenUpgrading(ctx context.Context, path, backups string, migrations ...Migration) (*sql.DB, Upgrade, error) {
	return OpenTelling(ctx, path, backups, func(Step) {}, migrations...)
}

// OpenTelling is OpenUpgrading for one who shows the user that it takes a
// while: tell is called as each Step begins.
func OpenTelling(ctx context.Context, path, backups string, tell func(Step), migrations ...Migration) (*sql.DB, Upgrade, error) {
	var up Upgrade
	_, err := os.Stat(path)
	isNew := errors.Is(err, os.ErrNotExist)
	if err != nil && !isNew {
		return nil, up, fmt.Errorf("db: %w", err)
	}

	if !isNew {
		applied, err := appliedMigrations(ctx, path)
		if err != nil {
			return nil, up, err
		}
		known := make([]string, len(migrations))
		for i, m := range migrations {
			known[i] = m.ID
			if !slices.Contains(applied, m.ID) {
				up.Applied = append(up.Applied, m.ID)
			}
		}
		for _, id := range applied {
			if !slices.Contains(known, id) {
				return nil, Upgrade{}, fmt.Errorf("%w: migration %s is unknown here", ErrNewer, id)
			}
		}
		if len(up.Applied) > 0 {
			tell(Migrating)
			if up.Backup, err = backUp(ctx, path, backups, up.Applied[0]); err != nil {
				return nil, Upgrade{}, fmt.Errorf("db: nothing was migrated, the backup before it failed: %w", err)
			}
		}
	}

	d, err := Open(ctx, path, migrations...)
	if err == nil {
		return d, up, nil
	}
	if up.Backup == "" {
		return nil, Upgrade{}, err
	}
	tell(Undoing)
	// The context may be what ended the migration. Putting the data back
	// must not end with it.
	if undo := Restore(context.WithoutCancel(ctx), path, up.Backup); undo != nil {
		return nil, up, fmt.Errorf("%w. Putting the backup %s back failed too: %w", err, up.Backup, undo)
	}
	return nil, up, fmt.Errorf("%w: %w", ErrUndone, err)
}

// Restore replaces the database at path with a copy of backup. No program may
// have the database open. The replaced database stays beside it with the
// suffix ".replaced", until the next Restore. The file at path is always
// either the old database or the restored one, whole.
func Restore(ctx context.Context, path, backup string) error {
	if err := check(ctx, backup); err != nil {
		return fmt.Errorf("db: the backup %s cannot be used: %w", backup, err)
	}
	// The latest commits may be in the file app.db-wal. Left there it would be
	// applied to the restored database, so they go into the old file first.
	if err := settle(ctx, path); err != nil {
		return fmt.Errorf("db: restore: %w", err)
	}

	tmp := path + ".restoring"
	if err := copyFile(tmp, backup); err != nil {
		return fmt.Errorf("db: restore: %w", err)
	}
	defer os.Remove(tmp) // gone already when the rename went through

	replaced := path + ".replaced"
	if err := os.Remove(replaced); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("db: restore: %w", err)
	}
	if err := os.Link(path, replaced); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("db: keep the replaced database: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("db: restore: %w", err)
	}
	return syncDir(filepath.Dir(path))
}

func appliedMigrations(ctx context.Context, path string) ([]string, error) {
	d, err := sqlite.Open(path)
	if err != nil {
		return nil, fmt.Errorf("db: open %s: %w", path, err)
	}
	defer d.Close()
	var recorded int
	if err := d.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema WHERE type = 'table' AND name = 'schema_migrations'`).Scan(&recorded); err != nil {
		return nil, fmt.Errorf("db: open %s: %w", path, err)
	}
	if recorded == 0 {
		return nil, nil
	}
	rows, err := d.QueryContext(ctx, `SELECT id FROM schema_migrations`)
	if err != nil {
		return nil, fmt.Errorf("db: read schema_migrations: %w", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("db: read schema_migrations: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// backUp writes a copy of the database at path into dir and returns its name,
// which says which migration it was made before.
func backUp(ctx context.Context, path, dir, before string) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	tmp := filepath.Join(dir, "unfinished")
	if err := os.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	d, err := sqlite.Open(path)
	if err != nil {
		return "", err
	}
	_, err = d.ExecContext(ctx, `VACUUM INTO ?`, tmp)
	if err := errors.Join(err, d.Close()); err != nil {
		return "", err
	}
	if err := check(ctx, tmp); err != nil {
		return "", err
	}
	if err := syncFile(tmp); err != nil {
		return "", err
	}

	name := filepath.Join(dir, "before-"+strings.ReplaceAll(before, "/", "-"))
	final := name + ".db"
	for n := 2; ; n++ {
		if _, err := os.Lstat(final); errors.Is(err, os.ErrNotExist) {
			break
		} else if err != nil {
			return "", err
		}
		final = name + "-" + strconv.Itoa(n) + ".db"
	}
	if err := os.Rename(tmp, final); err != nil {
		return "", err
	}
	if err := syncDir(dir); err != nil {
		return "", err
	}
	return final, prune(dir, final)
}

// prune removes all but the newest backups. The one just made always stays.
func prune(dir, made string) error {
	paths, err := filepath.Glob(filepath.Join(dir, "before-*.db"))
	if err != nil {
		return err
	}
	type backup struct {
		path string
		time int64
	}
	var old []backup
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			return err
		}
		if p != made {
			old = append(old, backup{p, info.ModTime().UnixNano()})
		}
	}
	slices.SortFunc(old, func(a, b backup) int { return cmp.Compare(b.time, a.time) })
	for i := keepBackups - 1; i < len(old); i++ {
		if err := os.Remove(old[i].path); err != nil {
			return err
		}
	}
	return nil
}

// check reports whether the database file at path is there and sound.
func check(ctx context.Context, path string) error {
	if _, err := os.Stat(path); err != nil {
		return err // Open would make an empty database
	}
	d, err := sqlite.Open(path)
	if err != nil {
		return err
	}
	var result string
	err = d.QueryRowContext(ctx, `PRAGMA integrity_check(1)`).Scan(&result)
	if err == nil && result != "ok" {
		err = errors.New(result)
	}
	// Back to a single file: opening it turned on the write-ahead log.
	return errors.Join(err, d.Close(), noLog(path))
}

// settle moves everything committed to the database at path into the one file.
func settle(ctx context.Context, path string) error {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	d, err := sqlite.Open(path)
	if err != nil {
		return err
	}
	var busy, log, moved int
	err = d.QueryRowContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&busy, &log, &moved)
	if err == nil && busy != 0 {
		err = errors.New("another program has the database open")
	}
	return errors.Join(err, d.Close(), noLog(path))
}

// noLog reports a write-ahead log with commits in it beside path.
func noLog(path string) error {
	info, err := os.Stat(path + "-wal")
	if errors.Is(err, os.ErrNotExist) || err == nil && info.Size() == 0 {
		return nil
	}
	if err != nil {
		return err
	}
	return fmt.Errorf("%s-wal still holds commits, another program may have the database open", path)
}

func copyFile(dst, src string) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}

func syncFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

func syncDir(path string) error { return syncFile(path) }
