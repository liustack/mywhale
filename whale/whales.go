package whale

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/liustack/mywhale/db"
)

var (
	ErrWhaleNotFound = errors.New("whale: no such whale")
	ErrEmptyName     = errors.New("whale: the name is empty")
	ErrNameTaken     = errors.New("whale: another whale has this name")
	ErrPrimaryWhale  = errors.New("whale: the primary whale cannot be deleted")
	ErrPrimaryStays  = errors.New("whale: the primary whale cannot be wrapped up")
	ErrBadPermission = errors.New("whale: unknown permission")
	ErrBadOrder      = errors.New("whale: the order must list every whale once")
)

var whalesMigration = db.Migration{ID: "whale/0001-whales", Stmts: []string{
	// name_key is the name folded to one case: names are how whales are
	// told apart when one hands work to another.
	`CREATE TABLE whales (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		name_key TEXT NOT NULL UNIQUE,
		duty TEXT NOT NULL,
		avatar_shape TEXT NOT NULL,
		avatar_color TEXT NOT NULL,
		is_primary INTEGER NOT NULL,
		pinned INTEGER NOT NULL DEFAULT 0,
		hidden INTEGER NOT NULL DEFAULT 0,
		notify INTEGER NOT NULL DEFAULT 1,
		permission TEXT NOT NULL,
		position INTEGER NOT NULL,
		created_at INTEGER NOT NULL
	)`,
	`CREATE UNIQUE INDEX whales_one_primary ON whales (is_primary) WHERE is_primary = 1`,
	`CREATE TABLE whale_folders (
		id INTEGER PRIMARY KEY,
		whale_id INTEGER NOT NULL,
		path TEXT NOT NULL
	)`,
	`CREATE INDEX whale_folders_whale ON whale_folders (whale_id)`,
}}

// Permission is how far a whale may act on the computer.
type Permission string

const (
	PermissionReadOnly       Permission = "read-only"
	PermissionWorkspaceWrite Permission = "workspace-write"
	PermissionFull           Permission = "full"
)

func (p Permission) valid() bool {
	return p == PermissionReadOnly || p == PermissionWorkspaceWrite || p == PermissionFull
}

type Whale struct {
	ID         int64
	Name       string
	Duty       string
	NameByUser bool // or else by a whale or the application, see TakeOn
	DutyByUser bool // or else in the words of a whale, and nobody's when empty
	// DutyKind and DoneWhen are how the goal counts, empty when nobody said.
	DutyKind DutyKind
	DoneWhen string
	// CountsByUser says that the user set the kind and DoneWhen.
	CountsByUser bool
	// ReachedAt is when the user agreed that the goal is done, zero while it is
	// not. ReachedBy is the request they agreed to, 0 when they chose it while
	// archiving.
	ReachedAt  time.Time
	ReachedBy  int64
	Look       Look
	Primary    bool
	Pinned     bool
	Hidden     bool
	Notify     bool
	Permission Permission
	Model      Model // of its own, zero for the one all have
	Folders    []string
	Position   int
	CreatedAt  time.Time
}

// NewWhale is what a whale is created with. An empty Permission means
// PermissionWorkspaceWrite. An empty Look is made from Seed, or else from the
// name, with a sea that no other whale has as long as there is one.
type NewWhale struct {
	Name       string
	Duty       string
	ByWhale    bool // the name and the duty are a whale's words and not the user's
	// DutyOfApp says that the duty is in the words of the application, as that
	// of the first whale is, and not the user's.
	DutyOfApp bool
	Look       Look
	Seed       string
	Key        string // of what it is made for, the same one again gives the whale there is
	Permission Permission
	Folders    []string
}

// WhaleUpdate changes the fields that are not nil.
type WhaleUpdate struct {
	Name       *string
	Duty       *string
	DutyKind   *DutyKind
	DoneWhen   *string
	Look       *Look
	Pinned     *bool
	Notify     *bool
	Permission *Permission
	Model      *Model
	Folders    *[]string
}

// foldName gives the trimmed name and the key that makes it unique. Going
// through upper case first joins letters with two lower forms, such as σ and ς.
func foldName(name string) (trimmed, key string, err error) {
	trimmed = strings.TrimSpace(name)
	if trimmed == "" {
		return "", "", ErrEmptyName
	}
	return trimmed, strings.ToLower(strings.ToUpper(trimmed)), nil
}

// checkNameFree fails when a whale other than self holds the key.
func checkNameFree(ctx context.Context, q querier, key string, self int64) error {
	var n int
	if err := q.QueryRowContext(ctx, `SELECT count(*) FROM whales WHERE name_key = ? AND id <> ?`, key, self).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return ErrNameTaken
	}
	return nil
}

// CreateWhale adds a whale at the end of the list. The first one is the
// primary whale.
func (s *Store) CreateWhale(ctx context.Context, n NewWhale) (Whale, error) {
	name, key, err := foldName(n.Name)
	if err != nil {
		return Whale{}, err
	}
	if utf8.RuneCountInString(name) > MaxName {
		return Whale{}, ErrNameTooLong
	}
	if n.Permission == "" {
		n.Permission = PermissionWorkspaceWrite
	}
	if !n.Permission.valid() {
		return Whale{}, ErrBadPermission
	}
	if n.Look != (Look{}) {
		if err := n.Look.check(); err != nil {
			return Whale{}, err
		}
	}
	var w Whale
	err = s.write(ctx, func(tx *sql.Tx) error {
		if n.Key != "" {
			if w, err = getWhale(ctx, tx, `made_for = ?`, n.Key); !errors.Is(err, ErrWhaleNotFound) {
				return err
			}
		}
		if err := checkNameFree(ctx, tx, key, 0); err != nil {
			return err
		}
		if n.Look == (Look{}) {
			var err error
			if n.Look, err = newLook(ctx, tx, cmp.Or(n.Seed, name)); err != nil {
				return err
			}
		}
		id, err := nextID(ctx, tx)
		if err != nil {
			return err
		}
		if err := insertWhale(ctx, tx, Whale{
			ID: id, Name: name, Duty: n.Duty, NameByUser: !n.ByWhale, DutyByUser: !n.ByWhale && !n.DutyOfApp && n.Duty != "",
			Look: n.Look, Permission: n.Permission, CreatedAt: s.now(),
		}, key, n.Key); err != nil {
			return err
		}
		if err := setFolders(ctx, tx, id, n.Folders); err != nil {
			return err
		}
		w, err = getWhale(ctx, tx, `id = ?`, id)
		return err
	})
	return w, err
}

// insertWhale puts one at the end of the list. madeFor is the key of what it is
// made for, if there is one.
func insertWhale(ctx context.Context, tx *sql.Tx, w Whale, key, madeFor string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO whales
		(id, name, name_key, duty, name_by_user, duty_by_user, made_for, look_version, look_seed, look_sea, is_primary, permission, position, created_at)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NOT EXISTS (SELECT 1 FROM whales), ?, coalesce(max(position), 0) + 1, ? FROM whales`,
		w.ID, w.Name, key, w.Duty, w.NameByUser, w.DutyByUser, madeFor, w.Look.Version, w.Look.Seed, w.Look.Sea, w.Permission, w.CreatedAt.UnixMilli())
	return err
}

func setFolders(ctx context.Context, tx *sql.Tx, whaleID int64, folders []string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM whale_folders WHERE whale_id = ?`, whaleID); err != nil {
		return err
	}
	for _, path := range folders {
		if _, err := tx.ExecContext(ctx, `INSERT INTO whale_folders (whale_id, path) VALUES (?, ?)`, whaleID, path); err != nil {
			return err
		}
	}
	return nil
}

const whaleColumns = `id, name, duty, name_by_user, duty_by_user, duty_kind, done_when, counts_by_user, reached_at, reached_by,
	look_version, look_seed, look_sea, is_primary, pinned, hidden, notify, permission, model, effort, position, created_at`

func scanWhales(ctx context.Context, q querier, tail string, args ...any) ([]Whale, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+whaleColumns+` FROM whales `+tail, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ws []Whale
	for rows.Next() {
		var w Whale
		var created, reached int64
		if err := rows.Scan(&w.ID, &w.Name, &w.Duty, &w.NameByUser, &w.DutyByUser, &w.DutyKind, &w.DoneWhen, &w.CountsByUser, &reached, &w.ReachedBy,
			&w.Look.Version, &w.Look.Seed, &w.Look.Sea, &w.Primary, &w.Pinned, &w.Hidden, &w.Notify, &w.Permission, &w.Model.ID, &w.Model.Effort, &w.Position, &created); err != nil {
			return nil, err
		}
		w.CreatedAt = time.UnixMilli(created)
		if reached != 0 {
			w.ReachedAt = time.UnixMilli(reached)
		}
		ws = append(ws, w)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range ws {
		if ws[i].Folders, err = folders(ctx, q, ws[i].ID); err != nil {
			return nil, err
		}
	}
	return ws, nil
}

func folders(ctx context.Context, q querier, whaleID int64) ([]string, error) {
	rows, err := q.QueryContext(ctx, `SELECT path FROM whale_folders WHERE whale_id = ? ORDER BY id`, whaleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func getWhale(ctx context.Context, q querier, where string, arg any) (Whale, error) {
	ws, err := scanWhales(ctx, q, `WHERE `+where, arg)
	if err != nil {
		return Whale{}, err
	}
	if len(ws) == 0 {
		return Whale{}, ErrWhaleNotFound
	}
	return ws[0], nil
}

func checkWhale(ctx context.Context, q querier, id int64) error {
	var n int
	if err := q.QueryRowContext(ctx, `SELECT count(*) FROM whales WHERE id = ?`, id).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrWhaleNotFound
	}
	return nil
}

func (s *Store) Whale(ctx context.Context, id int64) (w Whale, err error) {
	err = s.read(ctx, func(tx *sql.Tx) error {
		w, err = getWhale(ctx, tx, `id = ?`, id)
		return err
	})
	return w, err
}

// WhaleByName finds a whale the way names are kept unique: outer space and
// case do not count.
func (s *Store) WhaleByName(ctx context.Context, name string) (w Whale, err error) {
	_, key, err := foldName(name)
	if err != nil {
		return Whale{}, err
	}
	err = s.read(ctx, func(tx *sql.Tx) error {
		w, err = getWhale(ctx, tx, `name_key = ?`, key)
		return err
	})
	return w, err
}

// WhaleByKey finds the whale that was made for something, see NewWhale.Key.
func (s *Store) WhaleByKey(ctx context.Context, key string) (w Whale, err error) {
	err = s.read(ctx, func(tx *sql.Tx) error {
		w, err = getWhale(ctx, tx, `made_for = ?`, key)
		return err
	})
	return w, err
}

// Whales lists the pinned whales first, the rest in their order.
func (s *Store) Whales(ctx context.Context, includeHidden bool) (ws []Whale, err error) {
	err = s.read(ctx, func(tx *sql.Tx) error {
		ws, err = scanWhales(ctx, tx, `WHERE hidden = 0 OR ? ORDER BY pinned DESC, position, id`, includeHidden)
		return err
	})
	return ws, err
}

// UpdateWhale changes a whale for the user. A name or a duty they change is
// theirs from then on.
func (s *Store) UpdateWhale(ctx context.Context, id int64, u WhaleUpdate) error {
	if u.Permission != nil && !u.Permission.valid() {
		return ErrBadPermission
	}
	if u.Model != nil && !u.Model.Valid() {
		return ErrBadModel
	}
	if u.Look != nil {
		if err := u.Look.check(); err != nil {
			return err
		}
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		was, err := getWhale(ctx, tx, `id = ?`, id)
		if err != nil {
			return err
		}
		w := was
		set(&w.Name, u.Name)
		set(&w.Duty, u.Duty)
		set(&w.DutyKind, u.DutyKind)
		set(&w.DoneWhen, u.DoneWhen)
		set(&w.Look, u.Look)
		set(&w.Pinned, u.Pinned)
		set(&w.Notify, u.Notify)
		set(&w.Permission, u.Permission)
		set(&w.Model, u.Model)
		w.Name = strings.TrimSpace(w.Name)
		w.NameByUser = w.NameByUser || w.Name != was.Name
		w.DutyByUser = w.DutyByUser || w.Duty != was.Duty
		w.CountsByUser = w.CountsByUser || w.DutyKind != was.DutyKind || w.DoneWhen != was.DoneWhen
		if err := updateWhale(ctx, tx, was, &w); err != nil {
			return err
		}
		if u.Folders != nil {
			return setFolders(ctx, tx, id, *u.Folders)
		}
		return nil
	})
}

// updateWhale writes a whale that was read before, all but its folders and
// when it was reached, which only goes once it is another goal.
func updateWhale(ctx context.Context, tx *sql.Tx, was Whale, w *Whale) error {
	if !w.DutyKind.valid() {
		return ErrBadDutyKind
	}
	if w.Primary && (w.DutyKind != was.DutyKind || w.DoneWhen != was.DoneWhen) {
		return ErrPrimaryKept
	}
	if w.DoneWhen != was.DoneWhen && utf8.RuneCountInString(w.DoneWhen) > MaxDoneWhen {
		return ErrDoneWhenTooLong
	}
	startsAgain(was, w)
	name, key, err := foldName(w.Name)
	if err != nil {
		return err
	}
	if name != was.Name && utf8.RuneCountInString(name) > MaxName {
		return ErrNameTooLong
	}
	if err := checkNameFree(ctx, tx, key, w.ID); err != nil {
		return err
	}
	w.Name = name
	reached := int64(0)
	if w.Reached() {
		reached = w.ReachedAt.UnixMilli()
	}
	_, err = tx.ExecContext(ctx, `UPDATE whales SET name = ?, name_key = ?, duty = ?, name_by_user = ?, duty_by_user = ?,
		duty_kind = ?, done_when = ?, counts_by_user = ?, reached_at = ?, reached_by = ?, look_version = ?,
		look_seed = ?, look_sea = ?, pinned = ?, notify = ?, permission = ?, model = ?, effort = ? WHERE id = ?`,
		name, key, w.Duty, w.NameByUser, w.DutyByUser, w.DutyKind, w.DoneWhen, w.CountsByUser, reached, w.ReachedBy,
		w.Look.Version, w.Look.Seed, w.Look.Sea, w.Pinned, w.Notify, w.Permission, w.Model.ID, w.Model.Effort, w.ID)
	return err
}

func set[T any](dst, src *T) {
	if src != nil {
		*dst = *src
	}
}

// WrapUp hides a whale whose matter is over. With done its goal counts as
// reached, unless it is already: by the card that said so when card is not 0,
// by the user alone otherwise. also writes what others keep of that, in the same
// transaction.
func (s *Store) WrapUp(ctx context.Context, id int64, done bool, card int64, also func(tx *sql.Tx) error) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		w, err := getWhale(ctx, tx, `id = ?`, id)
		if err != nil {
			return err
		}
		switch {
		case w.Primary:
			return ErrPrimaryStays
		case done && !w.HasGoal():
			return ErrNoGoal
		case done && w.Kept():
			return ErrKept
		}
		if _, err := tx.ExecContext(ctx, `UPDATE whales SET hidden = 1 WHERE id = ?`, id); err != nil {
			return err
		}
		if done && !w.Reached() {
			if _, err := tx.ExecContext(ctx, `UPDATE whales SET reached_at = ?, reached_by = ? WHERE id = ?`, s.now().UnixMilli(), card, id); err != nil {
				return err
			}
		}
		return also(tx)
	})
}

// ComeBack shows a whale again and says whether it was hidden.
func (s *Store) ComeBack(ctx context.Context, id int64) (was bool, err error) {
	err = s.write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE whales SET hidden = 0 WHERE id = ? AND hidden = 1`, id)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		was = n > 0
		return err
	})
	return was && err == nil, err
}

// SetPrimary makes id the primary whale in place of the one that was.
func (s *Store) SetPrimary(ctx context.Context, id int64) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		if err := checkWhale(ctx, tx, id); err != nil {
			return err
		}
		// The one that was took anything on. It does not start to look for
		// something of its own now.
		if _, err := tx.ExecContext(ctx, `UPDATE whales SET is_primary = 0, duty_by_user = duty_by_user OR duty = '' WHERE is_primary = 1 AND id <> ?`, id); err != nil {
			return err
		}
		// Its goal has no end from now on, see Kept.
		_, err := tx.ExecContext(ctx, `UPDATE whales SET is_primary = 1, hidden = 0, reached_at = 0, reached_by = 0 WHERE id = ?`, id)
		return err
	})
}

// Reorder sets the order of the list. ids holds every whale once, hidden
// ones too, so that none is left at a place nobody chose.
func (s *Store) Reorder(ctx context.Context, ids []int64) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM whales`).Scan(&n); err != nil {
			return err
		}
		if n != len(ids) {
			return ErrBadOrder
		}
		seen := make(map[int64]bool, len(ids))
		for i, id := range ids {
			if seen[id] {
				return ErrBadOrder
			}
			seen[id] = true
			res, err := tx.ExecContext(ctx, `UPDATE whales SET position = ? WHERE id = ?`, i+1, id)
			if err := affectOne(res, err, ErrBadOrder); err != nil {
				return err
			}
		}
		return nil
	})
}

// DeleteWhale removes the whale and all this package holds of it, in the
// caller's transaction, so that other packages can remove theirs with it.
func (s *Store) DeleteWhale(ctx context.Context, tx *sql.Tx, id int64) error {
	w, err := getWhale(ctx, tx, `id = ?`, id)
	if err != nil {
		return err
	}
	if w.Primary {
		return ErrPrimaryWhale
	}
	for _, stmt := range []string{
		`DELETE FROM message_attachments WHERE message_id IN (SELECT id FROM messages WHERE whale_id = ?)`,
		`DELETE FROM messages WHERE whale_id = ?`,
		`DELETE FROM segments WHERE whale_id = ?`,
		`DELETE FROM drafts WHERE whale_id = ?`,
		`DELETE FROM whale_folders WHERE whale_id = ?`,
		`DELETE FROM whales WHERE id = ?`,
	} {
		if _, err := tx.ExecContext(ctx, stmt, id); err != nil {
			return err
		}
	}
	return nil
}
