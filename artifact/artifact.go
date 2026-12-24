// Package artifact keeps the files whales made or changed.
package artifact

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/liustack/mywhale/db"
)

var (
	ErrPath = errors.New("artifact: path must be absolute and clean")
	ErrName = errors.New("artifact: no name")
)

// Migrations creates the tables of this package.
var Migrations = []db.Migration{{ID: "artifact/0001-create", Stmts: []string{
	`CREATE TABLE artifact (
		id INTEGER PRIMARY KEY,
		whale_id INTEGER NOT NULL,
		task_id INTEGER NOT NULL,
		message_id INTEGER NOT NULL,
		path TEXT NOT NULL,
		name TEXT NOT NULL,
		type TEXT NOT NULL,
		size INTEGER NOT NULL,
		registered_at INTEGER NOT NULL,
		UNIQUE (whale_id, path)
	)`,
}}}

// New is what a whale registers.
type New struct {
	WhaleID   int64
	TaskID    int64 // 0 when not from a long task
	MessageID int64 // 0 when not from a message
	Path      string
	Name      string // shown to the user
	Type      string
	Size      int64
}

// FileState says what became of the file of an artifact.
type FileState string

const (
	FilePresent FileState = "present"
	FileMissing FileState = "missing"
	FileUnknown FileState = "unknown" // could not be looked at
)

// Artifact is a registered file. File is looked up on each read, not stored.
type Artifact struct {
	ID int64
	New
	RegisteredAt time.Time // of the latest registration
	File         FileState
}

// Groups are artifacts by when they were registered, each newest first.
type Groups struct {
	Today    []Artifact
	ThisWeek []Artifact // since Monday, today excluded
	Earlier  []Artifact
}

// Store reads and writes artifacts.
type Store struct {
	// Stat reads the file system to see whether a file is still there.
	Stat func(path string) (fs.FileInfo, error)

	d   *sql.DB
	now func() time.Time
}

// NewStore returns a store on a database that has Migrations applied.
func NewStore(d *sql.DB, now func() time.Time) *Store {
	return &Store{Stat: os.Stat, d: d, now: now}
}

const columns = `id, whale_id, task_id, message_id, path, name, type, size, registered_at`

// Register records a file. The same path of the same whale is updated, not
// added again.
func (s *Store) Register(ctx context.Context, n New) (Artifact, error) {
	if !filepath.IsAbs(n.Path) || filepath.Clean(n.Path) != n.Path {
		return Artifact{}, fmt.Errorf("%w: %q", ErrPath, n.Path)
	}
	if n.Name == "" {
		return Artifact{}, ErrName
	}
	got, err := s.query(ctx, `INSERT INTO artifact (whale_id, task_id, message_id, path, name, type, size, registered_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (whale_id, path) DO UPDATE SET task_id = excluded.task_id, message_id = excluded.message_id,
			name = excluded.name, type = excluded.type, size = excluded.size, registered_at = excluded.registered_at
		RETURNING `+columns,
		n.WhaleID, n.TaskID, n.MessageID, n.Path, n.Name, n.Type, n.Size, s.now().UnixMilli())
	if err != nil {
		return Artifact{}, fmt.Errorf("artifact: register: %w", err)
	}
	return got[0], nil
}

// List returns the artifacts of a whale, grouped by the calendar of loc.
func (s *Store) List(ctx context.Context, whaleID int64, loc *time.Location) (Groups, error) {
	all, err := s.all(ctx, whaleID)
	if err != nil {
		return Groups{}, err
	}
	y, m, d := s.now().In(loc).Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, loc)
	sinceMonday := (int(today.Weekday()) + 6) % 7
	monday := time.Date(y, m, d-sinceMonday, 0, 0, 0, 0, loc)

	var out Groups
	for _, a := range all {
		switch {
		case !a.RegisteredAt.Before(today):
			out.Today = append(out.Today, a)
		case !a.RegisteredAt.Before(monday):
			out.ThisWeek = append(out.ThisWeek, a)
		default:
			out.Earlier = append(out.Earlier, a)
		}
	}
	return out, nil
}

// Search returns the artifacts of a whale whose name contains query, case
// ignored, newest first.
func (s *Store) Search(ctx context.Context, whaleID int64, query string) ([]Artifact, error) {
	all, err := s.all(ctx, whaleID)
	if err != nil {
		return nil, err
	}
	// Filtered here because SQLite folds the case of ASCII only.
	query = strings.ToLower(query)
	var out []Artifact
	for _, a := range all {
		if strings.Contains(strings.ToLower(a.Name), query) {
			out = append(out, a)
		}
	}
	return out, nil
}

// DeleteWhale removes everything this package holds for a whale. The files
// themselves stay.
func (s *Store) DeleteWhale(ctx context.Context, tx *sql.Tx, whaleID int64) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM artifact WHERE whale_id = ?`, whaleID); err != nil {
		return fmt.Errorf("artifact: delete whale %d: %w", whaleID, err)
	}
	return nil
}

func (s *Store) all(ctx context.Context, whaleID int64) ([]Artifact, error) {
	got, err := s.query(ctx, `SELECT `+columns+` FROM artifact WHERE whale_id = ? ORDER BY registered_at DESC, id DESC`, whaleID)
	if err != nil {
		return nil, fmt.Errorf("artifact: list: %w", err)
	}
	return got, nil
}

func (s *Store) query(ctx context.Context, stmt string, args ...any) ([]Artifact, error) {
	rows, err := s.d.QueryContext(ctx, stmt, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Artifact
	for rows.Next() {
		var a Artifact
		var at int64
		if err := rows.Scan(&a.ID, &a.WhaleID, &a.TaskID, &a.MessageID, &a.Path, &a.Name, &a.Type, &a.Size, &at); err != nil {
			return nil, err
		}
		a.RegisteredAt = time.UnixMilli(at)
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Looked up after the rows are read, to hold no connection over the disk.
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for i := range out {
		out[i].File = s.state(out[i].Path)
	}
	return out, nil
}

func (s *Store) state(path string) FileState {
	_, err := s.Stat(path)
	switch {
	case err == nil:
		return FilePresent
	// ENOTDIR: a folder on the way is now a file, so this one is gone.
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ENOTDIR):
		return FileMissing
	}
	return FileUnknown
}
