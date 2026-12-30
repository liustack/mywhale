package whale

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// Draft is what the user has put into the input box of a whale and not sent:
// words, and files.
type Draft struct {
	Text  string
	Files []DraftFile
}

// Empty says that there is nothing in the box.
func (d Draft) Empty() bool { return d.Text == "" && len(d.Files) == 0 }

// DraftFile is a file in the box. InPlace is one that is not copied when it
// is sent, as it lies where the whale is to find it already: what the user
// is looking at, or what is kept for the whale.
type DraftFile struct {
	Attachment
	InPlace bool `json:",omitempty"`
}

// SaveDraft keeps what the user has put into the box of a whale and not sent.
// An empty draft forgets it.
func (s *Store) SaveDraft(ctx context.Context, whaleID int64, d Draft) error {
	files := ""
	if len(d.Files) > 0 {
		b, err := json.Marshal(d.Files)
		if err != nil {
			return err
		}
		files = string(b)
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		if err := checkWhale(ctx, tx, whaleID); err != nil {
			return err
		}
		if d.Empty() {
			_, err := tx.ExecContext(ctx, `DELETE FROM drafts WHERE whale_id = ?`, whaleID)
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO drafts (whale_id, body, files, updated_at) VALUES (?, ?, ?, ?)
			ON CONFLICT (whale_id) DO UPDATE SET body = excluded.body, files = excluded.files, updated_at = excluded.updated_at`,
			whaleID, d.Text, files, s.now().UnixMilli())
		return err
	})
}

// Draft gives the draft to a whale, empty when there is none.
func (s *Store) Draft(ctx context.Context, whaleID int64) (Draft, error) {
	var d Draft
	var files string
	err := s.db.QueryRowContext(ctx, `SELECT body, files FROM drafts WHERE whale_id = ?`, whaleID).Scan(&d.Text, &files)
	if errors.Is(err, sql.ErrNoRows) {
		return Draft{}, nil
	}
	if err != nil || files == "" {
		return d, err
	}
	return d, json.Unmarshal([]byte(files), &d.Files)
}
