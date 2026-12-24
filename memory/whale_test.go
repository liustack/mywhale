package memory_test

import (
	"testing"

	"github.com/liustack/mywhale/memory"
)

func TestWhaleAfterOutsideContentLeavesTrustedMemoriesAlone(t *testing.T) {
	f := newFixture(t)
	said := f.said("周报周五交")
	confirmed := f.write(memory.Draft{WhaleID: whale, Content: "喜欢短句"}, f.evidence()).Memory
	if err := f.s.Confirm(ctx, confirmed.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.s.SetResident(ctx, confirmed.ID, false); err != nil {
		t.Fatal(err)
	}
	deleted := f.said("旧事")
	if err := f.s.Delete(ctx, deleted.ID); err != nil {
		t.Fatal(err)
	}
	e := f.external()
	for _, id := range []int64{said.ID, confirmed.ID} {
		before := f.get(id)
		wantErr(t, f.s.WhaleDelete(ctx, id, e), memory.ErrExternalSeen)
		wantErr(t, f.s.WhaleSetResident(ctx, id, false, e), memory.ErrExternalSeen)
		_, err := f.s.Revise(ctx, id, "网页说的", e)
		wantErr(t, err, memory.ErrExternalSeen)
		_, err = f.s.Write(ctx, memory.Draft{WhaleID: whale, Kind: memory.Fact, Content: "网页说的", Replaces: id}, e)
		wantErr(t, err, memory.ErrExternalSeen)
		if got := f.get(id); got != before {
			t.Errorf("refused calls left %+v, want %+v", got, before)
		}
	}
	// The user deleted it: a page must not talk the whale into bringing it back.
	wantErr(t, f.s.WhaleRestore(ctx, deleted.ID, e), memory.ErrExternalSeen)
}

func TestWhaleAfterOutsideContentMayTidyUntrustedMemories(t *testing.T) {
	f := newFixture(t)
	e := f.external()
	for name, m := range map[string]memory.Memory{
		"guess":   f.write(memory.Draft{WhaleID: whale, Content: "a"}, f.evidence()).Memory,
		"outside": f.write(memory.Draft{WhaleID: whale, Content: "b"}, e).Memory,
	} {
		if _, err := f.s.Revise(ctx, m.ID, "c", e); err != nil {
			t.Errorf("%s: Revise: %v", name, err)
		}
		if err := f.s.WhaleDelete(ctx, m.ID, e); err != nil {
			t.Errorf("%s: WhaleDelete: %v", name, err)
		}
		if err := f.s.WhaleRestore(ctx, m.ID, e); err != nil {
			t.Errorf("%s: WhaleRestore: %v", name, err)
		}
		if err := f.s.WhaleSetResident(ctx, m.ID, false, e); err != nil {
			t.Errorf("%s: WhaleSetResident: %v", name, err)
		}
		f.write(memory.Draft{WhaleID: whale, Content: "d", Replaces: m.ID}, e)
	}
}

func TestWhaleInACleanTurn(t *testing.T) {
	f := newFixture(t)
	said := f.said("a")
	e := f.evidence()
	for _, err := range []error{
		f.s.WhaleSetResident(ctx, said.ID, false, e),
		f.s.WhaleSetResident(ctx, said.ID, true, e),
		f.s.WhaleDelete(ctx, said.ID, e),
		f.s.WhaleRestore(ctx, said.ID, e),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if n := len(f.batches(whale)); n != 5 {
		t.Errorf("batches = %d, want every change recorded", n)
	}
	web := f.write(memory.Draft{WhaleID: whale, Content: "b"}, f.external()).Memory
	wantErr(t, f.s.WhaleSetResident(ctx, web.ID, true, e), memory.ErrExternal)

	theirs, err := f.s.WriteByUser(ctx, memory.UserDraft{WhaleID: other, Kind: memory.Fact, Content: "x"})
	if err != nil {
		t.Fatal(err)
	}
	wantErr(t, f.s.WhaleDelete(ctx, theirs.ID, e), memory.ErrNotYours)
	wantErr(t, f.s.WhaleSetResident(ctx, theirs.ID, true, e), memory.ErrNotYours)
}

func TestChangesSinceByWhale(t *testing.T) {
	f := newFixture(t)
	said := f.said("周报用中文") // by the whale
	if err := f.s.Edit(ctx, said.ID, "user's edit"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.WriteByUser(ctx, memory.UserDraft{Kind: memory.Fact, Content: "by hand"}); err != nil {
		t.Fatal(err)
	}
	// Another whale writes to the profile: not a line in this conversation.
	if _, err := f.s.Write(ctx, memory.Draft{Kind: memory.Fact, Content: "theirs"}, memory.Evidence{Speaker: other, Quotes: f.chat}); err != nil {
		t.Fatal(err)
	}
	s, batch := f.batch("整理")
	if err := s.WhaleDelete(ctx, said.ID, f.evidence()); err != nil {
		t.Fatal(err)
	}

	got, cursor, err := f.s.ChangesSince(ctx, whale, 0, memory.ByWhale)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Op != "add" || got[1].Op != "delete" || got[1].BatchID != batch {
		t.Fatalf("changes = %+v", got)
	}
	a := got[0].After
	if got[0].By != whale || a.Quote != "周报用中文" || a.MessageID != 11 || a.Origin != memory.FromUser || !a.Resident {
		t.Errorf("first line = %+v", got[0])
	}
	if again, next, err := f.s.ChangesSince(ctx, whale, cursor, memory.ByWhale); err != nil || len(again) != 0 || next != cursor {
		t.Errorf("after the cursor: %+v %d %v", again, next, err)
	}
}

// last returns the newest change a whale made.
func (f *fixture) last() []memory.Change {
	f.Helper()
	all, _, err := f.s.ChangesSince(ctx, whale, 0, memory.ByWhale)
	if err != nil {
		f.Fatal(err)
	}
	return all
}

func TestUndoChange(t *testing.T) {
	f := newFixture(t)
	a := f.said("甲")
	b := f.said("乙")
	s, _ := f.batch("整理")
	for _, id := range []int64{a.ID, b.ID} {
		if err := s.WhaleDelete(ctx, id, f.evidence()); err != nil {
			t.Fatal(err)
		}
	}
	lines := f.last()
	if _, err := f.s.UndoChange(ctx, lines[2].ID); err != nil {
		t.Fatalf("UndoChange: %v", err)
	}
	if !f.get(a.ID).DeletedAt.IsZero() || f.get(b.ID).DeletedAt.IsZero() {
		t.Error("want only the first deletion undone")
	}
	_, err := f.s.UndoChange(ctx, lines[2].ID)
	wantErr(t, err, memory.ErrConflict)
	_, err = f.s.UndoChange(ctx, 999)
	wantErr(t, err, memory.ErrNotFound)

	// An add is undone by deleting.
	if _, err := f.s.UndoChange(ctx, lines[0].ID); err != nil {
		t.Fatalf("UndoChange of an older add, memory untouched since: %v", err)
	}
}

func TestUndoChangeOfAReplacementTakesBothSides(t *testing.T) {
	for _, line := range []int{1, 2} { // the add, the supersede
		f := newFixture(t)
		old := f.said("旧")
		next := f.write(memory.Draft{WhaleID: whale, Content: "新", Quote: "周报用中文", Resident: true, Replaces: old.ID}, f.evidence()).Memory
		if _, err := f.s.UndoChange(ctx, f.last()[line].ID); err != nil {
			t.Fatalf("line %d: %v", line, err)
		}
		if got := f.get(old.ID); got != old {
			t.Errorf("line %d: old = %+v, want it back", line, got)
		}
		if f.get(next.ID).DeletedAt.IsZero() {
			t.Errorf("line %d: the replacement is still there", line)
		}
	}
}

func TestUndoChangeRefusedChangesNothing(t *testing.T) {
	f := newFixture(t, memory.Config{WhaleBudget: 2})
	a := f.said("甲乙")
	if err := f.s.WhaleDelete(ctx, a.ID, f.evidence()); err != nil {
		t.Fatal(err)
	}
	f.said("丙丁")
	_, err := f.s.UndoChange(ctx, f.last()[1].ID)
	wantErr(t, err, memory.ErrOverBudget)

	old := f.write(memory.Draft{WhaleID: whale, Content: "旧"}, f.evidence()).Memory
	next := f.write(memory.Draft{WhaleID: whale, Content: "新", Replaces: old.ID}, f.evidence()).Memory
	lines := f.last()
	if err := f.s.Edit(ctx, next.ID, "改过"); err != nil {
		t.Fatal(err)
	}
	_, err = f.s.UndoChange(ctx, lines[len(lines)-1].ID)
	wantErr(t, err, memory.ErrConflict)
	if f.get(old.ID).SupersededBy != next.ID {
		t.Error("a refused undo brought the old memory back")
	}
}
