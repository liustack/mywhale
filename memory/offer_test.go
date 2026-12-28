package memory_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/liustack/mywhale/memory"
)

// guess is way without the user having said so.
func guess() memory.Draft {
	d := way()
	d.Quote = ""
	return d
}

func (f *fixture) offer(d memory.Draft, e memory.Evidence) memory.Offer {
	f.Helper()
	o, err := f.s.Offer(ctx, d, e)
	if err != nil {
		f.Fatalf("Offer(%+v): %v", d, err)
	}
	return o
}

func (f *fixture) offers(s memory.OfferStatus) (ids []int64) {
	f.Helper()
	all, err := f.s.Offers(ctx, whale, s)
	if err != nil {
		f.Fatal(err)
	}
	for _, o := range all {
		ids = append(ids, o.ID)
	}
	return ids
}

func TestAnOfferIsOnlyWordsUntilItIsTaken(t *testing.T) {
	f := newFixture(t)
	e := f.facing()
	e.ExternalSeen = true
	o := f.offer(guess(), e)
	if o.Status != memory.OfferOpen || o.Job != "周报" || o.Content != line || o.Full != steps || !o.Outside || o.MessageID != 11 || o.WhaleID != whale || o.Owner != whale {
		t.Errorf("offered %+v", o)
	}
	if all := f.all(whale); len(all) != 0 {
		t.Fatalf("saved before anybody said yes: %+v", all)
	}
	m, err := f.s.TakeOffer(ctx, o.ID)
	if err != nil {
		t.Fatal(err)
	}
	// The user did not say it, they said yes to it.
	if got := f.get(m.ID); got != m || m.Full != steps || m.Origin != memory.Inferred || !m.Confirmed || !m.Resident || m.Quote != "" || m.MessageID != 11 {
		t.Errorf("saved %+v", m)
	}
	if o, err = f.s.GetOffer(ctx, o.ID); err != nil || o.Status != memory.OfferTaken || o.MemoryID != m.ID {
		t.Errorf("the offer: %+v, %v", o, err)
	}
	_, err = f.s.TakeOffer(ctx, o.ID)
	wantErr(t, err, memory.ErrOfferClosed)
	wantErr(t, f.s.DeclineOffer(ctx, o.ID), memory.ErrOfferClosed)
	if by, _, err := f.s.ChangesSince(ctx, whale, 0, memory.ByWhale); err != nil || len(by) != 0 {
		t.Errorf("the hand of the whale: %+v, %v", by, err)
	}
}

func TestATakenOfferIsUndone(t *testing.T) {
	f := newFixture(t)
	old := f.learned()
	d := guess()
	d.Full, d.Replaces = "1. 先写三件事", old.ID
	o := f.offer(d, f.facing())
	if o.Was != line || o.WasFull != steps {
		t.Errorf("it changes %+v", o)
	}
	m, err := f.s.TakeOffer(ctx, o.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.s.UndoOffer(ctx, o.ID); err != nil {
		t.Fatal(err)
	}
	if got := f.get(old.ID); got != old {
		t.Errorf("the old one: %+v", got)
	}
	if f.get(m.ID).DeletedAt.IsZero() {
		t.Error("the new one is still there")
	}
	if o, err = f.s.GetOffer(ctx, o.ID); err != nil || o.Status != memory.OfferUndone {
		t.Errorf("the offer: %+v, %v", o, err)
	}
	wantErr(t, f.s.UndoOffer(ctx, o.ID), memory.ErrOfferClosed)
}

func TestAWhaleHasOneOfferOpen(t *testing.T) {
	f := newFixture(t)
	first := f.offer(guess(), f.facing())
	d := guess()
	d.Job, d.Content = "发票", "发票怎么归：按月"
	_, err := f.s.Offer(ctx, d, f.facing())
	wantErr(t, err, memory.ErrOfferOpen)
	// Unless they are the one who brings it up.
	d.Quote = "周报用中文"
	other := f.offer(d, f.facing())
	if err := f.s.DeclineOffer(ctx, other.ID); err != nil {
		t.Fatal(err)
	}
	// Another try at the same job takes the place of the first.
	d = guess()
	d.Full = "1. 先写三件事"
	second := f.offer(d, f.facing())
	if got := f.offers(memory.OfferOpen); !slices.Equal(got, []int64{second.ID}) {
		t.Errorf("open: %v", got)
	}
	if got := f.offers(memory.OfferDropped); !slices.Equal(got, []int64{first.ID}) {
		t.Errorf("dropped: %v", got)
	}
	_, err = f.s.TakeOffer(ctx, first.ID)
	wantErr(t, err, memory.ErrOfferClosed)
	// The user says so in the chat instead of pressing the button.
	r := f.write(way(), f.facing())
	if got := f.offers(memory.OfferOpen); len(got) != 0 || !slices.Equal(r.Dropped, []int64{second.ID}) {
		t.Errorf("still open: %v, dropped %v", got, r.Dropped)
	}
}

func TestWhatWasTurnedDownDoesNotComeAgain(t *testing.T) {
	f := newFixture(t)
	if err := f.s.DeclineOffer(ctx, f.offer(guess(), f.facing()).ID); err != nil {
		t.Fatal(err)
	}
	d := guess()
	d.Content, d.Full = "周报怎么写：先三件事", "1. 先写三件事"
	_, err := f.s.Offer(ctx, d, f.facing())
	wantErr(t, err, memory.ErrOfferDeclined)
	// Unless they bring it up themselves.
	d.Quote = "周报用中文"
	e := f.facing()
	e.ExternalSeen = true
	o := f.offer(d, e)
	if err := f.s.DeclineOffer(ctx, o.ID); err != nil {
		t.Fatal(err)
	}

	// A change of what there is that they did not want says nothing about the
	// next change.
	m := f.learned()
	d = guess()
	d.Full, d.Replaces = steps+"\n4. 附上数字", m.ID
	if err := f.s.DeclineOffer(ctx, f.offer(d, f.facing()).ID); err != nil {
		t.Fatal(err)
	}
	_, err = f.s.Offer(ctx, d, f.facing())
	wantErr(t, err, memory.ErrOfferDeclined)
	d.Full = steps + "\n4. 抄送小王"
	f.offer(d, f.facing())
}

func TestAnOfferThatCannotBeTakenIsNotMade(t *testing.T) {
	f := newFixture(t)
	m := f.learned()
	var known *memory.JobError
	if _, err := f.s.Offer(ctx, guess(), f.facing()); !errors.As(err, &known) || known.MemoryID != m.ID {
		t.Errorf("a second one for the job: %v", err)
	}
	d := guess()
	d.Job, d.Content, d.Full = "发票", "发票怎么归", strings.Repeat("a", memory.MaxFull+1)
	_, err := f.s.Offer(ctx, d, f.facing())
	wantErr(t, err, memory.ErrFullTooLong)
	d.Full = "1. 按月"
	d.Content = strings.Repeat("长", 1000)
	_, err = f.s.Offer(ctx, d, f.facing())
	wantErr(t, err, memory.ErrOverBudget)
	d.Content, d.Full, d.Job = "发票按月归", "", ""
	_, err = f.s.Offer(ctx, d, f.facing())
	wantErr(t, err, memory.ErrNoFull)
	d = guess()
	d.Full, d.Replaces, d.WhaleID = "1. 按月", m.ID, memory.Profile
	_, err = f.s.Offer(ctx, d, f.facing())
	wantErr(t, err, memory.ErrOtherOwner)
	d.WhaleID = other
	_, err = f.s.Offer(ctx, d, f.facing())
	wantErr(t, err, memory.ErrNotYours)
	if got := f.offers(memory.OfferOpen); len(got) != 0 {
		t.Errorf("open: %v", got)
	}
}

// The card shows a change of one text. Another text is not changed by it.
func TestAnOfferForWhatHasChangedSinceIsNotTaken(t *testing.T) {
	f := newFixture(t)
	m := f.learned()
	d := guess()
	d.Full, d.Replaces = "1. 先写三件事", m.ID
	o := f.offer(d, f.facing())
	if err := f.s.Rewrite(ctx, m, line, "1. 用户自己写的"); err != nil {
		t.Fatal(err)
	}
	_, err := f.s.TakeOffer(ctx, o.ID)
	wantErr(t, err, memory.ErrConflict)
	if got := f.get(m.ID); got.Full != "1. 用户自己写的" || got.SupersededBy != 0 {
		t.Errorf("now %+v", got)
	}
	if got := f.offers(memory.OfferOpen); len(got) != 1 {
		t.Errorf("open: %v", got)
	}
}

func TestOffersGoWithTheirWhale(t *testing.T) {
	f := newFixture(t)
	f.offer(guess(), f.facing())
	tx, err := f.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := f.s.DeleteWhale(ctx, tx, whale); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if got := f.offers(memory.OfferOpen); len(got) != 0 {
		t.Errorf("left: %v", got)
	}
}
