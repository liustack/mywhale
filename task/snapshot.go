package task

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// Snapshot is what a folder held at one moment: each file by its path in the
// folder, with its size and the time it was changed. What is in .git is left
// out, as git changes it by itself.
type Snapshot struct {
	Files map[string]Stamp `json:"files"`
	// Complete is false when the folder held too much to go through in time.
	// Nothing can be told from it then.
	Complete bool `json:"complete"`
	// AtRest says that it was taken as the task stopped working, and not as it
	// began.
	AtRest bool `json:"at_rest,omitempty"`
}

// Stamp tells one version of a file from another.
type Stamp struct {
	Size     int64       `json:"size"`
	Modified int64       `json:"modified"` // in nanoseconds
	Mode     fs.FileMode `json:"mode,omitempty"`
}

// maxFiles is the most a snapshot takes in. A folder with more is not looked at
// file by file.
const maxFiles = 20_000

// Take goes through a folder until ctx ends. It fails only when the folder
// itself cannot be read.
func Take(ctx context.Context, dir string) (Snapshot, error) {
	if info, err := os.Stat(dir); err != nil {
		return Snapshot{}, err
	} else if !info.IsDir() {
		return Snapshot{}, fmt.Errorf("task: %s is not a folder", dir)
	}
	s := Snapshot{Files: map[string]Stamp{}}
	errFull := errors.New("full")
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return err
		}
		if d.Name() == ".git" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if len(s.Files) >= maxFiles {
			return errFull
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		s.Files[rel] = Stamp{Size: info.Size(), Modified: info.ModTime().UnixNano(), Mode: info.Mode().Type()}
		return nil
	})
	s.Complete = err == nil
	if !s.Complete {
		s.Files = nil
	}
	return s, nil
}

// Changes lists the files that are new, gone or changed in now, in order.
// complete is false when either snapshot is not, and nothing is listed then.
func (s Snapshot) Changes(now Snapshot) (paths []string, complete bool) {
	if !s.Complete || !now.Complete {
		return nil, false
	}
	for path, was := range s.Files {
		if is, ok := now.Files[path]; !ok || is != was {
			paths = append(paths, path)
		}
	}
	for path := range now.Files {
		if _, ok := s.Files[path]; !ok {
			paths = append(paths, path)
		}
	}
	slices.Sort(paths)
	return paths, true
}

// SaveSnapshot keeps a snapshot of the folder a task works in, in place of the
// one it had.
func (s *Store) SaveSnapshot(ctx context.Context, id int64, snap Snapshot) error {
	data, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	if _, err := s.d.ExecContext(ctx, `INSERT INTO task_snapshot (task_id, data) VALUES (?, ?)
		ON CONFLICT (task_id) DO UPDATE SET data = excluded.data`, id, data); err != nil {
		return fmt.Errorf("task: snapshot of %d: %w", id, err)
	}
	return nil
}

// Snapshot gives the one kept for a task. ok is false when there is none.
func (s *Store) Snapshot(ctx context.Context, id int64) (snap Snapshot, ok bool, err error) {
	var data []byte
	err = s.d.QueryRowContext(ctx, `SELECT data FROM task_snapshot WHERE task_id = ?`, id).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return Snapshot{}, false, nil
	}
	if err != nil {
		return Snapshot{}, false, fmt.Errorf("task: snapshot of %d: %w", id, err)
	}
	if err := json.Unmarshal(data, &snap); err != nil {
		return Snapshot{}, false, fmt.Errorf("task: snapshot of %d: %w", id, err)
	}
	return snap, true, nil
}
