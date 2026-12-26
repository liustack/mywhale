package page

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/liustack/mywhale/db"
)

// Migrations creates the tables of this package. A row holds of one file only,
// and only of the version with this size and time.
var Migrations = []db.Migration{{ID: "page/0001-create", Stmts: []string{
	`CREATE TABLE page_look (
		whale_id INTEGER NOT NULL,
		path TEXT NOT NULL,
		size INTEGER NOT NULL,
		modified INTEGER NOT NULL,
		verdict TEXT NOT NULL,
		thumb BLOB,
		looked_at INTEGER NOT NULL,
		PRIMARY KEY (whale_id, path)
	)`,
}}}

// Store keeps the last look at each page of a whale. The picture for the whale
// is not kept, the one for the card is.
type Store struct {
	d   *sql.DB
	now func() time.Time
}

// NewStore returns a store on a database that has Migrations applied.
func NewStore(d *sql.DB, now func() time.Time) *Store { return &Store{d: d, now: now} }

// Keep records a look in place of the one there was. One that did not come off
// leaves what was seen of the same version.
func (s *Store) Keep(ctx context.Context, whaleID int64, path string, l Look) error {
	verdict, err := json.Marshal(l.Verdict)
	if err != nil {
		return fmt.Errorf("page: %w", err)
	}
	if _, err := s.d.ExecContext(ctx, `INSERT INTO page_look (whale_id, path, size, modified, verdict, thumb, looked_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (whale_id, path) DO UPDATE SET size = excluded.size, modified = excluded.modified,
			verdict = excluded.verdict, thumb = excluded.thumb, looked_at = excluded.looked_at
		WHERE NOT ? OR size <> excluded.size OR modified <> excluded.modified`,
		whaleID, path, l.Size, l.Modified.UnixNano(), string(verdict), l.Thumb, s.now().UnixMilli(), l.State == Unseen); err != nil {
		return fmt.Errorf("page: keep: %w", err)
	}
	return nil
}

// Find gives the last look at a file with this size and time, without its
// Picture. ok is false when there is none of this version.
func (s *Store) Find(ctx context.Context, whaleID int64, path string, size int64, modified time.Time) (l Look, ok bool, err error) {
	var verdict string
	err = s.d.QueryRowContext(ctx, `SELECT verdict, thumb FROM page_look
		WHERE whale_id = ? AND path = ? AND size = ? AND modified = ?`,
		whaleID, path, size, modified.UnixNano()).Scan(&verdict, &l.Thumb)
	if errors.Is(err, sql.ErrNoRows) {
		return Look{}, false, nil
	}
	if err != nil {
		return Look{}, false, fmt.Errorf("page: find: %w", err)
	}
	if err := json.Unmarshal([]byte(verdict), &l.Verdict); err != nil {
		return Look{}, false, fmt.Errorf("page: find: %w", err)
	}
	l.Size, l.Modified = size, modified
	return l, true, nil
}

// DeleteWhale removes everything this package holds for a whale.
func (s *Store) DeleteWhale(ctx context.Context, tx *sql.Tx, whaleID int64) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM page_look WHERE whale_id = ?`, whaleID); err != nil {
		return fmt.Errorf("page: delete whale %d: %w", whaleID, err)
	}
	return nil
}
