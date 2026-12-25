package skill

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	_ "github.com/liustack/sqlite/chinese" // the dictionary of chinese1
	"github.com/liustack/sqlite/search"
)

// Source is the stretch of conversation a skill was made from. Zero for a
// skill the user wrote.
type Source struct {
	WhaleID  int64
	ThreadID int64 // 0 for the main conversation
	FromID   int64 // the first message
	ToID     int64 // the last message
}

// Skill is one skill, whole.
type Skill struct {
	ID int64
	Content
	// Everyone says whether whales without a switch of their own have it.
	Everyone  bool
	Source    Source
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Item is a skill in a list. It leaves out the text, and cannot be mistaken
// for something to write back.
type Item struct {
	ID          int64
	Name        string
	Title       string
	Description string
	Everyone    bool
	Files       int
	UpdatedAt   time.Time
}

// New is what a skill is created with. Without a Name it gets skill-1 or the
// next number that is free.
type New struct {
	Content  Content
	Everyone bool
	Source   Source
}

func checkFree(ctx context.Context, q querier, name string, self int64) error {
	var n int
	err := q.QueryRowContext(ctx, `SELECT count(*) FROM skills WHERE name = ? AND id <> ?`, name, self).Scan(&n)
	if err == nil && n > 0 {
		return fmt.Errorf("%w: %s", ErrNameTaken, name)
	}
	return err
}

func freeName(ctx context.Context, q querier) (string, error) {
	for i := 1; ; i++ {
		name := fmt.Sprintf("skill-%d", i)
		if err := checkFree(ctx, q, name, 0); !errors.Is(err, ErrNameTaken) {
			return name, err
		}
	}
}

func (s *Store) Create(ctx context.Context, n New) (k Skill, err error) {
	err = s.write(ctx, func(tx *sql.Tx) error {
		k, err = s.create(ctx, tx, n)
		return err
	})
	return k, err
}

func (s *Store) create(ctx context.Context, tx *sql.Tx, n New) (Skill, error) {
	c := n.Content.clean()
	var err error
	if c.Name == "" {
		if c.Name, err = freeName(ctx, tx); err != nil {
			return Skill{}, err
		}
	}
	if err := c.Check(); err != nil {
		return Skill{}, err
	}
	if err := checkFree(ctx, tx, c.Name, 0); err != nil {
		return Skill{}, err
	}
	now := s.now().UnixMilli()
	res, err := tx.ExecContext(ctx, `INSERT INTO skills (name, title, description, body, everyone,
		source_whale_id, source_thread_id, source_from_id, source_to_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, c.Name, c.Title, c.Description, c.Body, n.Everyone,
		n.Source.WhaleID, n.Source.ThreadID, n.Source.FromID, n.Source.ToID, now, now)
	if err != nil {
		return Skill{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Skill{}, err
	}
	if err := setFiles(ctx, tx, id, c.Files); err != nil {
		return Skill{}, err
	}
	return get(ctx, tx, `id = ?`, id)
}

// Update replaces what a skill says, its files too.
func (s *Store) Update(ctx context.Context, id int64, c Content) (k Skill, err error) {
	err = s.write(ctx, func(tx *sql.Tx) error {
		k, err = s.update(ctx, tx, id, c)
		return err
	})
	return k, err
}

func (s *Store) update(ctx context.Context, tx *sql.Tx, id int64, c Content) (Skill, error) {
	if err := c.Check(); err != nil {
		return Skill{}, err
	}
	c = c.clean()
	if err := checkFree(ctx, tx, c.Name, id); err != nil {
		return Skill{}, err
	}
	res, err := tx.ExecContext(ctx, `UPDATE skills SET name = ?, title = ?, description = ?, body = ?,
		updated_at = max(updated_at + 1, ?) WHERE id = ?`, c.Name, c.Title, c.Description, c.Body, s.now().UnixMilli(), id)
	if err := affectOne(res, err, ErrNotFound); err != nil {
		return Skill{}, err
	}
	if err := setFiles(ctx, tx, id, c.Files); err != nil {
		return Skill{}, err
	}
	return get(ctx, tx, `id = ?`, id)
}

func setFiles(ctx context.Context, tx *sql.Tx, id int64, files []File) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM skill_files WHERE skill_id = ?`, id); err != nil {
		return err
	}
	for _, f := range files {
		// Never NULL: an empty file is a file.
		if _, err := tx.ExecContext(ctx, `INSERT INTO skill_files (skill_id, path, content) VALUES (?, ?, ?)`,
			id, f.Path, append([]byte{}, f.Content...)); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Delete(ctx context.Context, id int64) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM skills WHERE id = ?`, id)
		if err := affectOne(res, err, ErrNotFound); err != nil {
			return err
		}
		for _, stmt := range []string{
			`DELETE FROM skill_files WHERE skill_id = ?`,
			`DELETE FROM skill_switches WHERE skill_id = ?`,
		} {
			if _, err := tx.ExecContext(ctx, stmt, id); err != nil {
				return err
			}
		}
		return nil
	})
}

func get(ctx context.Context, q querier, where string, arg any) (Skill, error) {
	var k Skill
	var created, updated int64
	err := q.QueryRowContext(ctx, `SELECT id, name, title, description, body, everyone,
		source_whale_id, source_thread_id, source_from_id, source_to_id, created_at, updated_at
		FROM skills WHERE `+where, arg).Scan(&k.ID, &k.Name, &k.Title, &k.Description, &k.Body, &k.Everyone,
		&k.Source.WhaleID, &k.Source.ThreadID, &k.Source.FromID, &k.Source.ToID, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Skill{}, ErrNotFound
	}
	if err != nil {
		return Skill{}, err
	}
	k.CreatedAt, k.UpdatedAt = time.UnixMilli(created), time.UnixMilli(updated)
	rows, err := q.QueryContext(ctx, `SELECT path, content FROM skill_files WHERE skill_id = ? ORDER BY path`, k.ID)
	if err != nil {
		return Skill{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var f File
		if err := rows.Scan(&f.Path, &f.Content); err != nil {
			return Skill{}, err
		}
		k.Files = append(k.Files, f)
	}
	return k, rows.Err()
}

func (s *Store) Skill(ctx context.Context, id int64) (k Skill, err error) {
	err = s.read(ctx, func(tx *sql.Tx) error {
		k, err = get(ctx, tx, `id = ?`, id)
		return err
	})
	return k, err
}

func (s *Store) ByName(ctx context.Context, name string) (k Skill, err error) {
	err = s.read(ctx, func(tx *sql.Tx) error {
		k, err = get(ctx, tx, `name = ?`, name)
		return err
	})
	return k, err
}

func items(ctx context.Context, q querier, tail string, args ...any) ([]Item, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, name, title, description, everyone, updated_at,
		(SELECT count(*) FROM skill_files WHERE skill_id = id) FROM skills `+tail, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		var i Item
		var updated int64
		if err := rows.Scan(&i.ID, &i.Name, &i.Title, &i.Description, &i.Everyone, &updated, &i.Files); err != nil {
			return nil, err
		}
		i.UpdatedAt = time.UnixMilli(updated)
		out = append(out, i)
	}
	return out, rows.Err()
}

// List gives every skill by name.
func (s *Store) List(ctx context.Context) ([]Item, error) {
	return items(ctx, s.db, `ORDER BY name`)
}

// Search finds skills by title, name, description and text, the closest first.
func (s *Store) Search(ctx context.Context, text string) (out []Item, err error) {
	err = s.read(ctx, func(tx *sql.Tx) error {
		hits, err := search.Find(ctx, tx, search.Query{Table: "skills_fts", Text: text, Limit: math.MaxInt32})
		if err != nil {
			return err
		}
		for _, h := range hits {
			is, err := items(ctx, tx, `WHERE id = ?`, h.RowID)
			if err != nil {
				return err
			}
			out = append(out, is...)
		}
		return nil
	})
	return out, err
}

// SetEveryone switches a skill for all whales without a switch of their own,
// those yet to come too.
func (s *Store) SetEveryone(ctx context.Context, id int64, on bool) error {
	res, err := s.db.ExecContext(ctx, `UPDATE skills SET everyone = ? WHERE id = ?`, on, id)
	return affectOne(res, err, ErrNotFound)
}

// SetWhale switches a skill for one whale, whatever everyone has.
func (s *Store) SetWhale(ctx context.Context, id, whaleID int64, on bool) error {
	res, err := s.db.ExecContext(ctx, `INSERT INTO skill_switches (skill_id, whale_id, enabled)
		SELECT id, ?, ? FROM skills WHERE id = ?
		ON CONFLICT (skill_id, whale_id) DO UPDATE SET enabled = excluded.enabled`, whaleID, on, id)
	return affectOne(res, err, ErrNotFound)
}

// ClearWhale takes a whale's own switch away, so that it goes with everyone. One
// without is as good.
func (s *Store) ClearWhale(ctx context.Context, id, whaleID int64) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		if _, err := get(ctx, tx, `id = ?`, id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM skill_switches WHERE skill_id = ? AND whale_id = ?`, id, whaleID)
		return err
	})
}

// ForWhale gives the skills a whale has switched on, whole and by name, for
// Compare and Sync.
func (s *Store) ForWhale(ctx context.Context, whaleID int64) (out []Skill, err error) {
	err = s.read(ctx, func(tx *sql.Tx) error {
		is, err := items(ctx, tx, `WHERE coalesce(
			(SELECT enabled FROM skill_switches WHERE skill_id = id AND whale_id = ?), everyone)`, whaleID)
		if err != nil {
			return err
		}
		for _, i := range is {
			k, err := get(ctx, tx, `id = ?`, i.ID)
			if err != nil {
				return err
			}
			out = append(out, k)
		}
		return nil
	})
	slices.SortFunc(out, func(a, b Skill) int { return cmp.Compare(a.Name, b.Name) })
	return out, err
}

// Switches gives the whales with a switch of their own for a skill, and how
// it is set. The others have it when it is for everyone.
func (s *Store) Switches(ctx context.Context, id int64) (map[int64]bool, error) {
	return s.switches(ctx, `SELECT whale_id, enabled FROM skill_switches WHERE skill_id = ?`, id)
}

// OwnSwitches gives the skills a whale has a switch of its own for, and how it
// is set.
func (s *Store) OwnSwitches(ctx context.Context, whaleID int64) (map[int64]bool, error) {
	return s.switches(ctx, `SELECT skill_id, enabled FROM skill_switches WHERE whale_id = ?`, whaleID)
}

func (s *Store) switches(ctx context.Context, query string, of int64) (map[int64]bool, error) {
	rows, err := s.db.QueryContext(ctx, query, of)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		var on bool
		if err := rows.Scan(&id, &on); err != nil {
			return nil, err
		}
		out[id] = on
	}
	return out, rows.Err()
}

// DeleteWhale forgets a whale's switches and drafts, inside the transaction
// that removes the whale. Skills made from its conversation stay.
func (s *Store) DeleteWhale(ctx context.Context, tx *sql.Tx, whaleID int64) error {
	for _, stmt := range []string{
		`DELETE FROM skill_switches WHERE whale_id = ?`,
		`DELETE FROM skill_drafts WHERE whale_id = ?`,
	} {
		if _, err := tx.ExecContext(ctx, stmt, whaleID); err != nil {
			return err
		}
	}
	return nil
}
