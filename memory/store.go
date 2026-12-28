package memory

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Config of a Store. Budgets count the characters of resident memories.
type Config struct {
	ProfileBudget int           // for "my profile"
	WhaleBudget   int           // for each whale
	HalfLife      time.Duration // of recency in Search, 0 for 30 days
}

// Store reads and writes memories. Every change is recorded in a batch.
type Store struct {
	db  *sql.DB
	now func() time.Time
	cfg Config

	batch      int64 // the open batch, 0 for one per call
	batchWhale int64
}

// NewStore returns a store on a database that has Migrations applied.
func NewStore(d *sql.DB, now func() time.Time, cfg Config) *Store {
	if cfg.HalfLife == 0 {
		cfg.HalfLife = 30 * 24 * time.Hour
	}
	return &Store{db: d, now: now, cfg: cfg}
}

func (s *Store) budget(owner int64) int {
	if owner == Profile {
		return s.cfg.ProfileBudget
	}
	return s.cfg.WhaleBudget
}

// Write saves what a whale asks to remember. The origin, and with it whether
// the memory may be resident, is decided from the evidence.
//
// The same words are kept once. A draft that says more than the memory there
// is, as the user now said it, or it is to be resident, or it replaces another
// one, takes its place. Any other writes nothing.
func (s *Store) Write(ctx context.Context, d Draft, e Evidence) (Result, error) {
	if d.WhaleID != Profile && d.WhaleID != e.Speaker {
		return Result{}, ErrNotYours
	}
	m := Memory{
		WhaleID: d.WhaleID, Kind: d.Kind, Content: d.Content, Aliases: aliasText(d.Aliases),
		Importance: d.Importance, Origin: Inferred, MessageID: e.MessageID, Resident: d.Resident,
		Job: d.Job, Full: d.Full,
	}
	if err := checkFull(&m); err != nil {
		return Result{}, err
	}
	switch {
	case e.ExternalSeen:
		// Outside content must not plant ways to find a memory either.
		m.Origin, m.Aliases = External, ""
	case strings.TrimSpace(d.Quote) != "":
		// Looked up before the transaction: the finder reads the same database.
		id, ok, err := e.Quotes.FindUserQuote(ctx, e.Speaker, d.Quote)
		if err != nil {
			return Result{}, err
		}
		if ok {
			m.Origin, m.MessageID, m.Quote = FromUser, id, d.Quote
		}
	}
	if m.Full != "" {
		if !agreed(m, e) {
			return Result{}, ErrNotAgreed
		}
		m.Resident = true
	}
	var res Result
	if m.Resident {
		switch m.Origin {
		case External:
			m.Resident, res.Demoted = false, DemotedExternal
		case Inferred:
			m.Resident, res.Demoted = false, DemotedUnconfirmed
		}
	}
	err := s.change(ctx, e.Speaker, func(t *txn) error {
		same, err := t.same(m)
		if err != nil {
			return err
		}
		var old []Memory
		if d.Replaces != 0 {
			named, err := t.live(d.Replaces)
			if err != nil {
				return err
			}
			switch {
			case named.WhaleID != m.WhaleID:
				return ErrOtherOwner
			case named.Full != "" && m.Full == "":
				return &ReplaceError{named.ID, ErrHasFull}
			case named.Full != "" && !named.Resident:
				m.Resident = false // the user took it out of view
			}
			old = append(old, named)
			same = slices.DeleteFunc(same, func(s Memory) bool { return s.ID == named.ID })
		} else if i := slices.IndexFunc(same, func(s Memory) bool { return !stronger(m, s) && !tellsMore(m, s) }); i >= 0 {
			res.Memory, res.Known = same[i], true
			return nil
		}
		if m.Full != "" {
			if err := t.oneJob(m, e.Speaker, d.Replaces); err != nil {
				return err
			}
		}
		for _, o := range append(old, same...) {
			if m.Full == "" {
				m.Job, m.Full = o.Job, o.Full
			}
			if e.ExternalSeen && trusted(o) {
				return &ReplaceError{o.ID, ErrExternalSeen}
			}
			if o.Resident && !d.NotResident {
				if m.Origin != FromUser {
					return &ReplaceError{o.ID, ErrUnconfirmed}
				}
				m.Resident = true
			}
			res.Replaced = append(res.Replaced, o.ID)
		}
		t.by, t.task = e.Speaker, e.Task
		if res.Memory, err = t.add(m, res.Replaced...); err != nil || d.Full == "" {
			return err
		}
		res.Dropped, err = t.dropOffers(e.Speaker, m.Job)
		return err
	})
	if err != nil {
		return Result{}, err
	}
	return res, nil
}

// aliasText folds the ways to refer to a memory into the text of its column,
// one to a line, dropping blank ones. Lines, not spaces, so that a phrase of
// one is not found across two.
func aliasText(aliases []string) string {
	kept := make([]string, 0, len(aliases))
	for _, a := range aliases {
		if a = strings.TrimSpace(a); a != "" {
			kept = append(kept, a)
		}
	}
	return strings.Join(kept, "\n")
}

// stronger says whether m says more than old, which has the same words. A guess
// is no better than what a page said: it may well come from there.
func stronger(m, old Memory) bool {
	return m.Origin == FromUser && !trusted(old) || m.Resident && !old.Resident
}

// tellsMore says whether m has another full text than old, which has the same
// line. One without any leaves the one there is.
func tellsMore(m, old Memory) bool {
	return m.Full != "" && (m.Full != old.Full || m.Job != old.Job)
}

// WriteByUser saves what the user typed into the interface. It is the user's
// own words, so the quote is the content.
func (s *Store) WriteByUser(ctx context.Context, d UserDraft) (Memory, error) {
	m := Memory{
		WhaleID: d.WhaleID, Kind: d.Kind, Content: d.Content, Importance: d.Importance,
		Origin: FromUser, Quote: d.Content, Resident: d.Resident, Confirmed: true,
	}
	err := s.change(ctx, d.WhaleID, func(t *txn) error {
		if d.Replaces != 0 {
			old, err := t.live(d.Replaces)
			if err != nil {
				return err
			}
			if old.WhaleID != d.WhaleID {
				return ErrOtherOwner
			}
		}
		var replaces []int64
		if d.Replaces != 0 {
			replaces = []int64{d.Replaces}
		}
		var err error
		m, err = t.add(m, replaces...)
		return err
	})
	if err != nil {
		return Memory{}, err
	}
	return m, nil
}

// Confirm is the user vouching for a memory in the interface, which makes it
// resident. Never call it for the model.
func (s *Store) Confirm(ctx context.Context, id int64) error {
	return s.update(ctx, id, "pin", func(m *Memory) error {
		if m.Origin == External {
			return ErrExternal
		}
		m.Confirmed, m.Resident = true, true
		return nil
	})
}

// SetResident is the user pinning a memory or taking it out of the resident set.
func (s *Store) SetResident(ctx context.Context, id int64, resident bool) error {
	return s.change(ctx, -1, func(t *txn) error {
		return t.setResident(id, resident, func(Memory) error { return nil })
	})
}

func (t *txn) setResident(id int64, resident bool, may func(Memory) error) error {
	op := "unpin"
	if resident {
		op = "pin"
	}
	return t.update(id, op, func(m *Memory) error {
		if err := may(*m); err != nil {
			return err
		}
		if resident {
			if m.Origin == External {
				return ErrExternal
			}
			if m.Origin == Inferred && !m.Confirmed {
				return ErrUnconfirmed
			}
		}
		m.Resident = resident
		return nil
	})
}

// update changes one memory that is neither deleted nor replaced.
func (s *Store) update(ctx context.Context, id int64, op string, edit func(*Memory) error) error {
	return s.change(ctx, -1, func(t *txn) error { return t.update(id, op, edit) })
}

func (t *txn) update(id int64, op string, edit func(*Memory) error) error {
	old, err := t.live(id)
	if err != nil {
		return err
	}
	m := old
	if err := edit(&m); err != nil {
		return err
	}
	return t.save(op, old, m)
}

// Get returns one memory, deleted and replaced ones included.
func (s *Store) Get(ctx context.Context, id int64) (Memory, error) {
	return get(ctx, s.db, id)
}

// Usage returns how many characters of its resident budget an owner uses.
func (s *Store) Usage(ctx context.Context, owner int64) (used, budget int, err error) {
	used, err = usage(ctx, s.db, owner)
	return used, s.budget(owner), err
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

const columns = `id, whale_id, kind, content, aliases, job, full_text, origin, message_id, quote, resident,
	confirmed, importance, created_at, updated_at, superseded_by, deleted_at`

// active is the condition of a memory that is neither deleted nor replaced.
const active = `deleted_at = 0 AND superseded_by = 0`

func list(ctx context.Context, q querier, tail string, args ...any) ([]Memory, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+columns+` FROM memories `+tail, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var all []Memory
	for rows.Next() {
		var m Memory
		var created, updated, deleted int64
		if err := rows.Scan(&m.ID, &m.WhaleID, &m.Kind, &m.Content, &m.Aliases, &m.Job, &m.Full, &m.Origin, &m.MessageID,
			&m.Quote, &m.Resident, &m.Confirmed, &m.Importance, &created, &updated,
			&m.SupersededBy, &deleted); err != nil {
			return nil, err
		}
		m.CreatedAt, m.UpdatedAt, m.DeletedAt = fromMillis(created), fromMillis(updated), fromMillis(deleted)
		all = append(all, m)
	}
	return all, rows.Err()
}

func get(ctx context.Context, q querier, id int64) (Memory, error) {
	all, err := list(ctx, q, `WHERE id = ?`, id)
	if err != nil {
		return Memory{}, err
	}
	if len(all) == 0 {
		return Memory{}, ErrNotFound
	}
	return all[0], nil
}

// usage counts in Go: length() of SQLite stops at a NUL.
func usage(ctx context.Context, q querier, owner int64) (int, error) {
	all, err := list(ctx, q, `WHERE whale_id = ? AND resident AND `+active, owner)
	used := 0
	for _, m := range all {
		used += utf8.RuneCountInString(m.Content)
	}
	return used, err
}

// 0 stands for no time.
func millis(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func fromMillis(ms int64) time.Time {
	if ms == 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms) // as everywhere, in the zone of the user's clock
}

// txn is one write: the memories it saves are logged in one batch, and the
// budgets of their owners are checked before it commits.
type txn struct {
	ctx        context.Context
	tx         *sql.Tx
	now        time.Time
	batch      int64
	batchWhale int64 // -1 for the owner of the first memory saved
	by         int64 // the whale making the change, 0 for the user
	task       int64 // the long task it does so in, 0 for none
	used       map[int64]int
}

// change runs f in one transaction. whale is who the change is made by, and
// matters when no batch is open.
func (s *Store) change(ctx context.Context, whale int64, f func(*txn) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	t := &txn{
		ctx: ctx, tx: tx, now: fromMillis(s.now().UnixMilli()),
		batch: s.batch, batchWhale: whale, used: map[int64]int{},
	}
	if s.batch != 0 {
		t.batchWhale = s.batchWhale
	}
	if err := f(t); err != nil {
		return err
	}
	owners := make([]int64, 0, len(t.used))
	for owner := range t.used {
		owners = append(owners, owner)
	}
	slices.Sort(owners)
	for _, owner := range owners {
		need, err := usage(ctx, tx, owner)
		if err != nil {
			return err
		}
		// Only growth is refused, so an owner over a lowered budget can
		// still shrink.
		if need > s.budget(owner) && need > t.used[owner] {
			return &BudgetError{WhaleID: owner, Used: t.used[owner], Need: need, Budget: s.budget(owner)}
		}
	}
	return tx.Commit()
}

// live returns a memory that may still be changed.
func (t *txn) live(id int64) (Memory, error) {
	m, err := get(t.ctx, t.tx, id)
	switch {
	case err != nil:
		return Memory{}, err
	case !m.DeletedAt.IsZero():
		return Memory{}, ErrDeleted
	case m.SupersededBy != 0:
		return Memory{}, ErrSuperseded
	}
	return m, nil
}

// same returns the memories of the owner of m that say the very same, whatever
// the spaces between the words.
func (t *txn) same(m Memory) ([]Memory, error) {
	all, err := list(t.ctx, t.tx, `WHERE whale_id = ? AND `+active+` ORDER BY id`, m.WhaleID)
	words := strings.Fields(m.Content)
	return slices.DeleteFunc(all, func(o Memory) bool {
		return !slices.Equal(strings.Fields(o.Content), words)
	}), err
}

// touch notes what an owner used before this write changes it.
func (t *txn) touch(owner int64) error {
	if _, ok := t.used[owner]; ok {
		return nil
	}
	used, err := usage(t.ctx, t.tx, owner)
	t.used[owner] = used
	return err
}

// add inserts m and retires the memories it replaces.
func (t *txn) add(m Memory, replaces ...int64) (Memory, error) {
	if strings.TrimSpace(m.Content) == "" {
		return m, ErrEmptyContent
	}
	if m.Kind != Fact && m.Kind != Agreement && m.Kind != Correction {
		return m, ErrBadKind
	}
	if m.Importance == 0 {
		m.Importance = DefaultImportance
	}
	if m.Importance < MinImportance || m.Importance > MaxImportance {
		return m, ErrBadImportance
	}
	if err := t.touch(m.WhaleID); err != nil {
		return m, err
	}
	m.CreatedAt, m.UpdatedAt = t.now, t.now
	err := t.tx.QueryRowContext(t.ctx, `INSERT INTO memories
		(whale_id, kind, content, aliases, job, full_text, origin, message_id, quote, resident, confirmed,
		 importance, created_at, updated_at, superseded_by, deleted_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 0) RETURNING id`,
		m.WhaleID, m.Kind, m.Content, m.Aliases, m.Job, m.Full, m.Origin, m.MessageID, m.Quote, m.Resident,
		m.Confirmed, m.Importance, millis(m.CreatedAt), millis(m.UpdatedAt)).Scan(&m.ID)
	if err != nil {
		return m, err
	}
	if err := t.log("add", nil, m); err != nil {
		return m, err
	}
	for _, id := range replaces {
		old, err := get(t.ctx, t.tx, id)
		if err != nil {
			return m, err
		}
		next := old
		next.SupersededBy = m.ID
		if err := t.save("supersede", old, next); err != nil {
			return m, err
		}
	}
	return m, nil
}

// save writes what may change of a memory and logs it. Saving a memory as it
// is does nothing.
func (t *txn) save(op string, old, m Memory) error {
	if old == m {
		return nil
	}
	if err := t.touch(m.WhaleID); err != nil {
		return err
	}
	_, err := t.tx.ExecContext(t.ctx, `UPDATE memories SET kind = ?, content = ?, aliases = ?, job = ?, full_text = ?, resident = ?,
		confirmed = ?, importance = ?, updated_at = ?, superseded_by = ?, deleted_at = ?
		WHERE id = ?`,
		m.Kind, m.Content, m.Aliases, m.Job, m.Full, m.Resident, m.Confirmed, m.Importance, millis(m.UpdatedAt),
		m.SupersededBy, millis(m.DeletedAt), m.ID)
	if err != nil {
		return err
	}
	return t.log(op, &old, m)
}

func (t *txn) log(op string, before *Memory, after Memory) error {
	if t.batch != 0 && after.WhaleID != Profile && after.WhaleID != t.batchWhale {
		return ErrNotYours
	}
	if t.batch == 0 {
		if t.batchWhale < 0 {
			t.batchWhale = after.WhaleID
		}
		id, err := insertBatch(t.ctx, t.tx, t.batchWhale, "", "", 0, t.now)
		if err != nil {
			return err
		}
		t.batch = id
	}
	var was sql.NullString
	if before != nil {
		j, err := json.Marshal(before)
		if err != nil {
			return err
		}
		was = sql.NullString{String: string(j), Valid: true}
	}
	is, err := json.Marshal(after)
	if err != nil {
		return err
	}
	_, err = t.tx.ExecContext(t.ctx, `INSERT INTO memory_changes
		(batch_id, memory_id, whale_id, op, before, after, created_at, by_whale, by_task)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.batch, after.ID, after.WhaleID, op, was, string(is), millis(t.now), t.by, t.task)
	return err
}

type execer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func insertBatch(ctx context.Context, q execer, whale int64, note, cause string, undoOf int64, at time.Time) (int64, error) {
	var id int64
	err := q.QueryRowContext(ctx, `INSERT INTO memory_batches (whale_id, note, cause, undo_of, created_at)
		VALUES (?, ?, ?, ?, ?) RETURNING id`, whale, note, cause, undoOf, millis(at)).Scan(&id)
	return id, err
}
