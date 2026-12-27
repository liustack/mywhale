package routine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrOfferNotFound = errors.New("routine: no such offer")
	ErrOfferOpen     = errors.New("routine: an offer of this whale waits already")
	ErrOfferClosed   = errors.New("routine: the offer is settled already")
	ErrOfferDeclined = errors.New("routine: the user turned the same down before")
	ErrOfferOnce     = errors.New("routine: an offer is for something that comes again")
)

// OfferStatus is where an offer stands.
type OfferStatus string

const (
	OfferOpen     OfferStatus = "open"
	OfferTaken    OfferStatus = "taken"
	OfferDeclined OfferStatus = "declined"
)

// Offer is a routine a whale suggests. It is only words: nothing comes up until
// the user takes it, which makes a Routine. What they turned down is kept, so
// that it is not brought up again.
type Offer struct {
	ID      int64
	WhaleID int64
	Spec
	// Outside says that the whale had read something from outside, such as a web
	// page, when it suggested this.
	Outside   bool
	Status    OfferStatus
	RoutineID int64 // what became of it, 0 unless it was taken
	CreatedAt time.Time
}

// Same says whether two are the same thing to the user: they are called the
// same, or do the same at the same times.
func (o Offer) Same(spec Spec) bool {
	like := func(a, b string) bool {
		return strings.EqualFold(strings.Join(strings.Fields(a), " "), strings.Join(strings.Fields(b), " "))
	}
	a, b := o.Trigger, spec.Trigger
	return like(o.Title, spec.Title) || like(o.Prompt, spec.Prompt) && like(o.Remind, spec.Remind) && a.Cron == b.Cron && a.Watch == b.Watch
}

// Offer puts a routine on offer. A whale has one waiting at a time.
func (s *Store) Offer(ctx context.Context, whaleID int64, spec Spec, outside bool) (Offer, error) {
	if err := s.validate(spec, Trigger{}); err != nil {
		return Offer{}, err
	}
	if !spec.Trigger.At.IsZero() || spec.Trigger.Once {
		return Offer{}, ErrOfferOnce
	}
	data, err := json.Marshal(spec)
	if err != nil {
		return Offer{}, err
	}
	var out Offer
	err = s.write(ctx, func(tx *sql.Tx) error {
		all, err := selectOffers(ctx, tx, `whale_id = ?`, whaleID)
		if err != nil {
			return err
		}
		for _, o := range all {
			switch {
			case o.Status == OfferOpen:
				return ErrOfferOpen
			case o.Status == OfferDeclined && o.Same(spec):
				return ErrOfferDeclined
			}
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO routine_offers (whale_id, spec, outside, status, created_at) VALUES (?, ?, ?, ?, ?)`,
			whaleID, string(data), outside, OfferOpen, s.now().UnixMilli())
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		out, err = getOffer(ctx, tx, id)
		return err
	})
	return out, err
}

// GetOffer returns one offer.
func (s *Store) GetOffer(ctx context.Context, id int64) (Offer, error) {
	return getOffer(ctx, s.db, id)
}

// Offers lists those of a whale with a status, the oldest first.
func (s *Store) Offers(ctx context.Context, whaleID int64, status OfferStatus) ([]Offer, error) {
	return selectOffers(ctx, s.db, `whale_id = ? AND status = ?`, whaleID, status)
}

// DeclineOffer turns an open one down.
func (s *Store) DeclineOffer(ctx context.Context, id int64) (Offer, error) {
	var out Offer
	err := s.write(ctx, func(tx *sql.Tx) (err error) {
		out, err = settleOffer(ctx, tx, id, OfferDeclined, 0)
		return err
	})
	return out, err
}

// TakeOffer makes the routine, as the user left it, and settles the offer, both
// or neither. there is as for Create, and a paused one is off as with Draft.
func (s *Store) TakeOffer(ctx context.Context, id int64, spec Spec, there Files, paused bool) (Routine, error) {
	if err := s.validate(spec, Trigger{}); err != nil {
		return Routine{}, err
	}
	var out Routine
	err := s.write(ctx, func(tx *sql.Tx) error {
		o, err := getOffer(ctx, tx, id)
		if err != nil {
			return err
		}
		if out, err = s.add(ctx, tx, o.WhaleID, 0, spec, there, paused); err != nil {
			return err
		}
		_, err = settleOffer(ctx, tx, id, OfferTaken, out.ID)
		return err
	})
	return out, err
}

func settleOffer(ctx context.Context, tx *sql.Tx, id int64, status OfferStatus, routineID int64) (Offer, error) {
	o, err := getOffer(ctx, tx, id)
	if err != nil {
		return Offer{}, err
	}
	if o.Status != OfferOpen {
		return Offer{}, ErrOfferClosed
	}
	if _, err := tx.ExecContext(ctx, `UPDATE routine_offers SET status = ?, routine_id = ? WHERE id = ?`, status, routineID, id); err != nil {
		return Offer{}, err
	}
	return getOffer(ctx, tx, id)
}

func getOffer(ctx context.Context, q querier, id int64) (Offer, error) {
	all, err := selectOffers(ctx, q, `id = ?`, id)
	if err != nil {
		return Offer{}, err
	}
	if len(all) == 0 {
		return Offer{}, ErrOfferNotFound
	}
	return all[0], nil
}

func selectOffers(ctx context.Context, q querier, where string, args ...any) ([]Offer, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, whale_id, spec, outside, status, routine_id, created_at FROM routine_offers WHERE `+where+` ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Offer
	for rows.Next() {
		var o Offer
		var spec string
		var created int64
		if err := rows.Scan(&o.ID, &o.WhaleID, &spec, &o.Outside, &o.Status, &o.RoutineID, &created); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(spec), &o.Spec); err != nil {
			return nil, fmt.Errorf("routine: offer %d: %w", o.ID, err)
		}
		o.CreatedAt = fromMillis(created)
		out = append(out, o)
	}
	return out, rows.Err()
}
