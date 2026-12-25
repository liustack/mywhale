package whale

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/liustack/mywhale/avatar"
	"github.com/liustack/mywhale/db"
)

// Look is what a whale is drawn from, see package avatar. It stays the same
// when the whale gets another name.
type Look struct {
	Version int    // of the way of drawing
	Seed    string // the name it was made with, which gives its form and features
	Sea     string // the background, one that no other whale had
}

// ErrBadLook refuses a look that cannot be drawn.
var ErrBadLook = errors.New("whale: no such look")

var lookMigration = db.Migration{ID: "whale/0008-look", Stmts: []string{
	`ALTER TABLE whales ADD COLUMN look_version INTEGER NOT NULL DEFAULT 0`,
	`ALTER TABLE whales ADD COLUMN look_seed TEXT NOT NULL DEFAULT ''`,
	`ALTER TABLE whales ADD COLUMN look_sea TEXT NOT NULL DEFAULT ''`,
	`UPDATE whales SET look_version = 2, look_seed = substr(avatar_shape, 4), look_sea = avatar_color WHERE avatar_shape LIKE 'v2:_%'`,
	`ALTER TABLE whales DROP COLUMN avatar_shape`,
	`ALTER TABLE whales DROP COLUMN avatar_color`,
}}

func (l Look) check() error {
	if l.Seed == "" || l.Version == 0 || l.Sea == "" {
		return fmt.Errorf("%w: %+v", ErrBadLook, l)
	}
	if _, err := avatar.New(l.Seed, avatar.Options{Version: avatar.Version(l.Version), Sea: avatar.Sea(l.Sea)}); err != nil {
		return fmt.Errorf("%w: %w", ErrBadLook, err)
	}
	return nil
}

// NewLook makes one from a name. The sea is the one the name gives, unless it
// is among taken, those of the other whales, and there is one left that is not.
func NewLook(name string, taken []string) (Look, error) {
	p, err := avatar.New(name, avatar.Options{Version: avatar.Latest})
	if err != nil {
		return Look{}, err
	}
	l, seas := Look{Version: int(avatar.Latest), Seed: name, Sea: string(p.Traits.Sea)}, avatar.AllSeas()
	for _, i := range spread(slices.Index(seas, p.Traits.Sea), len(seas)) {
		if sea := string(seas[i]); !slices.Contains(taken, sea) {
			l.Sea = sea
			break
		}
	}
	return l, nil
}

// spread goes through 0 to n once, from start on and by threes, so that whales
// made one after the other look different: the seas are in the order of their
// hues. What the first round leaves out follows in two more, one further each,
// whatever n is.
func spread(start, n int) []int {
	const step = 3
	out := make([]int, 0, n)
	for from := range step {
		for i := from; i < n; i += step {
			out = append(out, (start+i)%n)
		}
	}
	return out
}

// newLook makes the look of a new whale, among those there are.
func newLook(ctx context.Context, tx *sql.Tx, name string) (Look, error) {
	rows, err := tx.QueryContext(ctx, `SELECT look_sea FROM whales`)
	if err != nil {
		return Look{}, err
	}
	defer rows.Close()
	var taken []string
	for rows.Next() {
		var sea string
		if err := rows.Scan(&sea); err != nil {
			return Look{}, err
		}
		taken = append(taken, sea)
	}
	if err := rows.Err(); err != nil {
		return Look{}, err
	}
	return NewLook(name, taken)
}

// giveLooks gives one to every whale that has none.
func giveLooks(ctx context.Context, tx *sql.Tx) error {
	bare, err := scanWhales(ctx, tx, `WHERE look_seed = '' ORDER BY id`)
	if err != nil {
		return err
	}
	for _, w := range bare {
		l, err := newLook(ctx, tx, w.Name)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE whales SET look_version = ?, look_seed = ?, look_sea = ? WHERE id = ?`,
			l.Version, l.Seed, l.Sea, w.ID); err != nil {
			return err
		}
	}
	return nil
}
