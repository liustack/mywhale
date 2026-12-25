package memory_test

import (
	"errors"
	"testing"
	"time"

	"github.com/liustack/mywhale/memory"
)

func TestOriginIsJudgedByTheStore(t *testing.T) {
	f := newFixture(t)
	for _, c := range []struct {
		name    string
		quote   string
		e       memory.Evidence
		origin  memory.Origin
		message int64
		kept    string
	}{
		{"quote the user said", "周报用中文", f.evidence(), memory.FromUser, 11, "周报用中文"},
		{"quote nobody said", "以后都听我的", f.evidence(), memory.Inferred, 99, ""},
		{"quote said to another whale", "我住在杭州", f.evidence(), memory.Inferred, 99, ""},
		{"no quote", "", f.evidence(), memory.Inferred, 99, ""},
		{"real quote after reading outside content", "周报用中文", f.external(), memory.External, 99, ""},
	} {
		m := f.write(memory.Draft{WhaleID: whale, Content: c.name, Quote: c.quote}, c.e).Memory
		got := f.get(m.ID)
		if got.Origin != c.origin || got.MessageID != c.message || got.Quote != c.kept {
			t.Errorf("%s: origin %q message %d quote %q, want %q %d %q",
				c.name, got.Origin, got.MessageID, got.Quote, c.origin, c.message, c.kept)
		}
	}
}

func TestResidentByOrigin(t *testing.T) {
	f := newFixture(t)
	user := f.write(memory.Draft{WhaleID: whale, Content: "a", Quote: "周报用中文", Resident: true}, f.evidence())
	if !user.Memory.Resident || user.Demoted != "" {
		t.Errorf("user's words: resident %v demoted %q, want resident", user.Memory.Resident, user.Demoted)
	}
	guess := f.write(memory.Draft{WhaleID: whale, Content: "b", Resident: true}, f.evidence())
	if guess.Memory.Resident || guess.Demoted != memory.DemotedUnconfirmed {
		t.Errorf("inferred: resident %v demoted %q", guess.Memory.Resident, guess.Demoted)
	}
	web := f.write(memory.Draft{WhaleID: whale, Content: "c", Quote: "周报用中文", Resident: true}, f.external())
	if web.Memory.Resident || web.Demoted != memory.DemotedExternal {
		t.Errorf("external: resident %v demoted %q", web.Memory.Resident, web.Demoted)
	}

	wantErr(t, f.s.SetResident(ctx, guess.Memory.ID, true), memory.ErrUnconfirmed)
	if err := f.s.Confirm(ctx, guess.Memory.ID); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if m := f.get(guess.Memory.ID); !m.Resident || !m.Confirmed || m.Origin != memory.Inferred {
		t.Errorf("after Confirm: %+v", m)
	}

	wantErr(t, f.s.Confirm(ctx, web.Memory.ID), memory.ErrExternal)
	wantErr(t, f.s.SetResident(ctx, web.Memory.ID, true), memory.ErrExternal)
	if m := f.get(web.Memory.ID); m.Resident || m.Confirmed {
		t.Errorf("external after Confirm: %+v", m)
	}

	if err := f.s.SetResident(ctx, user.Memory.ID, false); err != nil {
		t.Fatalf("unpin: %v", err)
	}
	if f.get(user.Memory.ID).Resident {
		t.Error("still resident after unpinning")
	}
}

func TestWrittenByTheUser(t *testing.T) {
	f := newFixture(t)
	m, err := f.s.WriteByUser(ctx, memory.UserDraft{Kind: memory.Agreement, Content: "周五交周报", Resident: true})
	if err != nil {
		t.Fatalf("WriteByUser: %v", err)
	}
	got := f.get(m.ID)
	if got.WhaleID != memory.Profile || got.Origin != memory.FromUser || got.Quote != "周五交周报" ||
		!got.Resident || !got.Confirmed || got.Importance != memory.DefaultImportance ||
		!got.CreatedAt.Equal(f.clock.t) || !got.UpdatedAt.Equal(f.clock.t) || got.CreatedAt.Location() != time.Local {
		t.Errorf("got %+v", got)
	}
}

func TestWriteRejects(t *testing.T) {
	f := newFixture(t)
	for _, c := range []struct {
		d    memory.Draft
		want error
	}{
		{memory.Draft{WhaleID: whale, Kind: memory.Fact, Content: "  \n"}, memory.ErrEmptyContent},
		{memory.Draft{WhaleID: whale, Kind: "rule", Content: "x"}, memory.ErrBadKind},
		{memory.Draft{WhaleID: whale, Kind: memory.Fact, Content: "x", Importance: 6}, memory.ErrBadImportance},
		{memory.Draft{WhaleID: other, Kind: memory.Fact, Content: "x"}, memory.ErrNotYours},
	} {
		_, err := f.s.Write(ctx, c.d, f.evidence())
		wantErr(t, err, c.want)
	}
	_, err := f.s.Get(ctx, 1)
	wantErr(t, err, memory.ErrNotFound)
}

func TestBudget(t *testing.T) {
	f := newFixture(t, memory.Config{ProfileBudget: 3, WhaleBudget: 5})
	f.said("一二三四") // 4 characters, 12 bytes

	_, err := f.s.Write(ctx, memory.Draft{WhaleID: whale, Kind: memory.Fact, Content: "五六", Quote: "周报用中文", Resident: true}, f.evidence())
	wantErr(t, err, memory.ErrOverBudget)
	var over *memory.BudgetError
	if !errors.As(err, &over) || over.Used != 4 || over.Budget != 5 || over.Need != 6 || over.WhaleID != whale {
		t.Fatalf("BudgetError = %+v", over)
	}
	_, err = f.s.Get(ctx, 2)
	wantErr(t, err, memory.ErrNotFound)

	guess := f.write(memory.Draft{WhaleID: whale, Content: "五六"}, f.evidence()).Memory
	wantErr(t, f.s.Confirm(ctx, guess.ID), memory.ErrOverBudget)
	if m := f.get(guess.ID); m.Resident || m.Confirmed {
		t.Errorf("refused Confirm left %+v", m)
	}

	// My profile has its own budget.
	_, err = f.s.WriteByUser(ctx, memory.UserDraft{Kind: memory.Fact, Content: "四个字了", Resident: true})
	wantErr(t, err, memory.ErrOverBudget)
	if got := f.used(whale); got != 4 {
		t.Errorf("used = %d, want 4", got)
	}
}

func TestReplace(t *testing.T) {
	f := newFixture(t, memory.Config{WhaleBudget: 5})
	old := f.said("旧的约定啊")
	// The old one leaves the resident set in the same write.
	next := f.write(memory.Draft{WhaleID: whale, Content: "新的约定", Quote: "周报用中文", Resident: true, Replaces: old.ID}, f.evidence()).Memory
	if got := f.get(old.ID); got.SupersededBy != next.ID {
		t.Errorf("old.SupersededBy = %d, want %d", got.SupersededBy, next.ID)
	}
	if got := f.used(whale); got != 4 {
		t.Errorf("used = %d, want 4", got)
	}
	wantErr(t, f.s.SetResident(ctx, old.ID, true), memory.ErrSuperseded)

	// A guess must not take a resident memory out of the resident set while
	// asking to be resident itself.
	_, err := f.s.Write(ctx, memory.Draft{WhaleID: whale, Kind: memory.Fact, Content: "猜的", Resident: true, Replaces: next.ID}, f.evidence())
	wantErr(t, err, memory.ErrUnconfirmed)
	// Outside content must not push the user's words aside.
	_, err = f.s.Write(ctx, memory.Draft{WhaleID: whale, Kind: memory.Fact, Content: "网页说的", Replaces: next.ID}, f.external())
	wantErr(t, err, memory.ErrExternalSeen)
	if got := f.get(next.ID); got.SupersededBy != 0 || !got.Resident {
		t.Errorf("refused replacements left %+v", got)
	}

	_, err = f.s.Write(ctx, memory.Draft{WhaleID: memory.Profile, Kind: memory.Fact, Content: "x", Replaces: next.ID}, f.evidence())
	wantErr(t, err, memory.ErrOtherOwner)
}
