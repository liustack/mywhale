package memory

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Errors of an offer.
var (
	ErrOfferNotFound = errors.New("memory: no such offer")
	ErrOfferOpen     = errors.New("memory: an offer of this whale waits already")
	ErrOfferClosed   = errors.New("memory: the offer is settled already")
	ErrOfferDeclined = errors.New("memory: the user turned the same down before")
)

// OfferStatus is where an offer stands.
type OfferStatus string

// The statuses.
const (
	OfferOpen     OfferStatus = "open"
	OfferTaken    OfferStatus = "taken"
	OfferDeclined OfferStatus = "declined"
	OfferUndone   OfferStatus = "undone"  // taken, and then taken back
	OfferDropped  OfferStatus = "dropped" // another version came, or the user said so in the chat
)

// Offer is how a job is done, which a whale asks to keep and the user has not
// said to. It is only words: no whale goes by it until the user takes it.
type Offer struct {
	ID        int64
	WhaleID   int64 // whose suggestion it is
	Owner     int64 // WhaleID or Profile
	Job       string
	Content   string
	Full      string
	Aliases   string
	Replaces  int64  // 0 for none
	Was       string // the line it would replace, as it read then
	WasFull   string
	Outside   bool // written after reading something the user did not write
	MessageID int64
	Status    OfferStatus
	MemoryID  int64 // what became of it
	CreatedAt time.Time

	change int64 // that made the memory
}

// turnedDown says whether the user has been asked this before and said no. One
// about a job a whale has no way for stands for all others about it. One that
// would change the way there is stands only for that change.
func (o Offer) turnedDown(m Memory, replaces int64) bool {
	if o.Status != OfferDeclined && o.Status != OfferUndone {
		return false
	}
	same := func(a, b string) bool { return slices.Equal(strings.Fields(a), strings.Fields(b)) }
	return same(o.Full, m.Full) || o.Replaces == 0 && replaces == 0 && strings.EqualFold(o.Job, m.Job)
}

// Offer asks the user whether a job is to be done like this from now on. A
// whale has one offer waiting at a time, and another version of it takes its
// place.
func (s *Store) Offer(ctx context.Context, d Draft, e Evidence) (Offer, error) {
	if d.WhaleID != Profile && d.WhaleID != e.Speaker {
		return Offer{}, ErrNotYours
	}
	m := Memory{WhaleID: d.WhaleID, Kind: d.Kind, Content: d.Content, Job: d.Job, Full: d.Full}
	if err := checkFull(&m); err != nil {
		return Offer{}, err
	}
	if m.Full == "" {
		return Offer{}, ErrNoFull
	}
	if strings.TrimSpace(m.Content) == "" {
		return Offer{}, ErrEmptyContent
	}
	if !e.ExternalSeen {
		m.Aliases = aliasText(d.Aliases)
	}
	// Who brings it up themselves may have changed their mind.
	asked := false
	if strings.TrimSpace(d.Quote) != "" && e.MessageID != 0 {
		id, ok, err := e.Quotes.FindUserQuote(ctx, e.Speaker, d.Quote)
		if err != nil {
			return Offer{}, err
		}
		asked = ok && id == e.MessageID
	}
	var out Offer
	err := s.change(ctx, e.Speaker, func(t *txn) error {
		var was Memory
		if d.Replaces != 0 {
			var err error
			if was, err = t.live(d.Replaces); err != nil {
				return err
			}
			if was.WhaleID != m.WhaleID {
				return ErrOtherOwner
			}
		}
		if err := t.oneJob(m, e.Speaker, d.Replaces); err != nil {
			return err
		}
		used, err := usage(ctx, t.tx, m.WhaleID)
		if err != nil {
			return err
		}
		need := used + utf8.RuneCountInString(m.Content)
		if was.Resident {
			need -= utf8.RuneCountInString(was.Content)
		}
		if need > s.budget(m.WhaleID) && need > used {
			return &BudgetError{WhaleID: m.WhaleID, Used: used, Need: need, Budget: s.budget(m.WhaleID)}
		}
		all, err := offers(ctx, t.tx, `whale_id = ?`, e.Speaker)
		if err != nil {
			return err
		}
		for _, o := range all {
			switch {
			case o.Status == OfferOpen && !strings.EqualFold(o.Job, m.Job):
				return ErrOfferOpen
			case !asked && o.turnedDown(m, d.Replaces):
				return ErrOfferDeclined
			}
		}
		if _, err := t.dropOffers(e.Speaker, m.Job); err != nil {
			return err
		}
		var id int64
		if err := t.tx.QueryRowContext(ctx, `INSERT INTO memory_offers (whale_id, owner_id, job, content, full_text, aliases,
			replaces, was_content, was_full, outside, message_id, status, memory_id, change_id, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 0, ?) RETURNING id`, e.Speaker, m.WhaleID, m.Job, m.Content, m.Full, m.Aliases,
			d.Replaces, was.Content, was.Full, e.ExternalSeen, e.MessageID, OfferOpen, millis(t.now)).Scan(&id); err != nil {
			return err
		}
		out, err = offer(ctx, t.tx, id)
		return err
	})
	return out, err
}

// dropOffers closes the open offers of a whale about a job, and says which.
func (t *txn) dropOffers(whale int64, job string) ([]int64, error) {
	open, err := offers(t.ctx, t.tx, `whale_id = ? AND status = ?`, whale, OfferOpen)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for _, o := range open {
		if !strings.EqualFold(o.Job, job) {
			continue
		}
		ids = append(ids, o.ID)
		if err := t.settle(o.ID, OfferDropped, 0, 0); err != nil {
			return nil, err
		}
	}
	return ids, nil
}

func (t *txn) settle(id int64, status OfferStatus, memoryID, change int64) error {
	_, err := t.tx.ExecContext(t.ctx, `UPDATE memory_offers SET status = ?, memory_id = ?, change_id = ? WHERE id = ?`, status, memoryID, change, id)
	return err
}

// openOffer is an offer nobody has said anything to.
func (t *txn) openOffer(id int64) (Offer, error) {
	o, err := offer(t.ctx, t.tx, id)
	if err == nil && o.Status != OfferOpen {
		err = ErrOfferClosed
	}
	return o, err
}

// GetOffer returns one offer.
func (s *Store) GetOffer(ctx context.Context, id int64) (Offer, error) {
	return offer(ctx, s.db, id)
}

// Offers lists those of a whale with a status, the oldest first.
func (s *Store) Offers(ctx context.Context, whaleID int64, status OfferStatus) ([]Offer, error) {
	return offers(ctx, s.db, `whale_id = ? AND status = ?`, whaleID, status)
}

// DeclineOffer is the user turning an offer down.
func (s *Store) DeclineOffer(ctx context.Context, id int64) error {
	return s.change(ctx, -1, func(t *txn) error {
		if _, err := t.openOffer(id); err != nil {
			return err
		}
		return t.settle(id, OfferDeclined, 0, 0)
	})
}

// TakeOffer is the user saying yes to an offer, which saves it. They did not say
// it themselves, so it is the whale's own, confirmed. When the memory it would
// replace has changed since, nothing is.
func (s *Store) TakeOffer(ctx context.Context, id int64) (Memory, error) {
	var m Memory
	err := s.change(ctx, -1, func(t *txn) error {
		o, err := t.openOffer(id)
		if err != nil {
			return err
		}
		m = Memory{
			WhaleID: o.Owner, Kind: Agreement, Content: o.Content, Aliases: o.Aliases, Job: o.Job, Full: o.Full,
			Origin: Inferred, MessageID: o.MessageID, Resident: true, Confirmed: true,
		}
		var replaces []int64
		if o.Replaces != 0 {
			was, err := get(ctx, t.tx, o.Replaces)
			if err != nil {
				return err
			}
			if !was.DeletedAt.IsZero() || was.SupersededBy != 0 || was.Content != o.Was || was.Full != o.WasFull {
				return &ConflictError{was.ID}
			}
			replaces = []int64{was.ID}
		}
		if err := t.oneJob(m, o.WhaleID, o.Replaces); err != nil {
			return err
		}
		if m, err = t.add(m, replaces...); err != nil {
			return err
		}
		var change int64
		if err := t.tx.QueryRowContext(ctx, `SELECT id FROM memory_changes WHERE memory_id = ? AND op = 'add'`, m.ID).Scan(&change); err != nil {
			return err
		}
		return t.settle(id, OfferTaken, m.ID, change)
	})
	if err != nil {
		return Memory{}, err
	}
	return m, nil
}

// UndoOffer takes back what TakeOffer saved, by the rules of UndoChange.
func (s *Store) UndoOffer(ctx context.Context, id int64) error {
	_, err := s.revert(ctx, func(t *txn) ([]Change, error) {
		o, err := offer(ctx, t.tx, id)
		if err != nil {
			return nil, err
		}
		if o.Status != OfferTaken {
			return nil, ErrOfferClosed
		}
		if err := t.settle(id, OfferUndone, o.MemoryID, o.change); err != nil {
			return nil, err
		}
		return t.line(o.change)
	})
	return err
}

func offer(ctx context.Context, q querier, id int64) (Offer, error) {
	all, err := offers(ctx, q, `id = ?`, id)
	if err != nil {
		return Offer{}, err
	}
	if len(all) == 0 {
		return Offer{}, ErrOfferNotFound
	}
	return all[0], nil
}

func offers(ctx context.Context, q querier, where string, args ...any) ([]Offer, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, whale_id, owner_id, job, content, full_text, aliases, replaces, was_content, was_full,
		outside, message_id, status, memory_id, change_id, created_at FROM memory_offers WHERE `+where+` ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Offer
	for rows.Next() {
		var o Offer
		var created int64
		if err := rows.Scan(&o.ID, &o.WhaleID, &o.Owner, &o.Job, &o.Content, &o.Full, &o.Aliases, &o.Replaces, &o.Was, &o.WasFull,
			&o.Outside, &o.MessageID, &o.Status, &o.MemoryID, &o.change, &created); err != nil {
			return nil, err
		}
		o.CreatedAt = fromMillis(created)
		out = append(out, o)
	}
	return out, rows.Err()
}
