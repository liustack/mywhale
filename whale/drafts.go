package whale

import (
	"context"
	"database/sql"
	"errors"
)

// SaveDraft keeps what the user has typed to a whale and not sent. An empty
// body forgets it.
func (s *Store) SaveDraft(ctx context.Context, whaleID int64, body string) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		if err := checkWhale(ctx, tx, whaleID); err != nil {
			return err
		}
		if body == "" {
			_, err := tx.ExecContext(ctx, `DELETE FROM drafts WHERE whale_id = ?`, whaleID)
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO drafts (whale_id, body, updated_at) VALUES (?, ?, ?)
			ON CONFLICT (whale_id) DO UPDATE SET body = excluded.body, updated_at = excluded.updated_at`,
			whaleID, body, s.now().UnixMilli())
		return err
	})
}

// Draft gives the draft to a whale, empty when there is none.
func (s *Store) Draft(ctx context.Context, whaleID int64) (string, error) {
	var body string
	err := s.db.QueryRowContext(ctx, `SELECT body FROM drafts WHERE whale_id = ?`, whaleID).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return body, err
}
