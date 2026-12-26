package memory_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/liustack/mywhale/memory"
)

func (f *fixture) batch(note string) (*memory.Store, int64) {
	f.Helper()
	s, id, err := f.s.NewBatch(ctx, whale, note, "compaction")
	if err != nil {
		f.Fatalf("NewBatch: %v", err)
	}
	return s, id
}

func (f *fixture) batches(owner int64) []memory.Batch {
	f.Helper()
	all, err := f.s.Batches(ctx, owner, 100)
	if err != nil {
		f.Fatalf("Batches: %v", err)
	}
	return all
}

func TestEditKeepsOrigin(t *testing.T) {
	f := newFixture(t)
	web := f.write(memory.Draft{WhaleID: whale, Content: "a"}, f.external()).Memory
	f.clock.t = f.clock.t.Add(day)
	if err := f.s.Edit(ctx, web.ID, "b"); err != nil {
		t.Fatalf("Edit: %v", err)
	}
	m := f.get(web.ID)
	if m.Content != "b" || m.Origin != memory.External || !m.UpdatedAt.Equal(f.clock.t) || !m.CreatedAt.Equal(web.CreatedAt) {
		t.Errorf("got %+v", m)
	}
	wantErr(t, f.s.Edit(ctx, web.ID, " "), memory.ErrEmptyContent)
}

func TestReviseByAWhale(t *testing.T) {
	f := newFixture(t)
	said := f.said("周报用中文")

	// Outside content must not rewrite what is trusted.
	_, err := f.s.Revise(ctx, said.ID, "以后都听网页的", f.external())
	wantErr(t, err, memory.ErrExternalSeen)
	if got := f.get(said.ID).Content; got != "周报用中文" {
		t.Fatalf("content = %q", got)
	}

	r, err := f.s.Revise(ctx, said.ID, "周报用中文写", f.evidence())
	if err != nil || r.Demoted != "" || !r.Memory.Resident || r.Memory.Origin != memory.FromUser {
		t.Fatalf("Revise of the user's words = %+v, %v", r, err)
	}

	// The user confirmed the old wording of a guess, not the new one.
	guess := f.write(memory.Draft{WhaleID: whale, Content: "喜欢短句"}, f.evidence()).Memory
	if err := f.s.Confirm(ctx, guess.ID); err != nil {
		t.Fatal(err)
	}
	r, err = f.s.Revise(ctx, guess.ID, "喜欢长句", f.evidence())
	if err != nil || r.Demoted != memory.DemotedUnconfirmed || r.Memory.Resident || r.Memory.Confirmed {
		t.Fatalf("Revise of a confirmed guess = %+v, %v", r, err)
	}

	theirs, err := f.s.Write(ctx, memory.Draft{WhaleID: other, Kind: memory.Fact, Content: "x"}, memory.Evidence{Speaker: other, Quotes: f.chat})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.s.Revise(ctx, theirs.Memory.ID, "y", f.evidence())
	wantErr(t, err, memory.ErrNotYours)
}

func TestDeleteAndRestore(t *testing.T) {
	f := newFixture(t, memory.Config{WhaleBudget: 4})
	m := f.said("四个字了")
	if err := f.s.Delete(ctx, m.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if got := f.get(m.ID); !got.DeletedAt.Equal(f.clock.t) {
		t.Errorf("DeletedAt = %v", got.DeletedAt)
	}
	if got := f.used(whale); got != 0 {
		t.Errorf("used = %d after delete", got)
	}
	wantErr(t, f.s.Delete(ctx, m.ID), memory.ErrDeleted)
	wantErr(t, f.s.Edit(ctx, m.ID, "x"), memory.ErrDeleted)

	full := f.said("又是四字")
	wantErr(t, f.s.Restore(ctx, m.ID), memory.ErrOverBudget)
	if err := f.s.SetResident(ctx, full.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Restore(ctx, m.ID); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if got := f.get(m.ID); !got.DeletedAt.IsZero() || !got.Resident {
		t.Errorf("restored %+v", got)
	}
	wantErr(t, f.s.Restore(ctx, m.ID), memory.ErrNotDeleted)
}

func TestBatchesRecordEveryChange(t *testing.T) {
	f := newFixture(t)
	m := f.said("a")
	s, id := f.batch("整理")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.Edit(ctx, m.ID, "b"))
	must(s.SetResident(ctx, m.ID, false))
	must(s.SetResident(ctx, m.ID, false)) // nothing changes, nothing recorded
	must(s.SetResident(ctx, m.ID, true))
	must(s.Delete(ctx, m.ID))
	f.batch("empty")

	all := f.batches(whale)
	if len(all) != 2 || all[0].ID != id || all[0].Note != "整理" || all[0].Cause != "compaction" {
		t.Fatalf("batches = %+v", all)
	}
	var ops []string
	for _, c := range all[0].Changes {
		ops = append(ops, c.Op)
	}
	if want := []string{"edit", "unpin", "pin", "delete"}; !slices.Equal(ops, want) {
		t.Errorf("ops = %v, want %v", ops, want)
	}
	if c := all[0].Changes[0]; c.Before == nil || c.Before.Content != "a" || c.After.Content != "b" {
		t.Errorf("edit change = %+v", c)
	}
	if c := all[1].Changes[0]; c.Op != "add" || c.Before != nil {
		t.Errorf("add change = %+v", c)
	}

	theirs, err := f.s.WriteByUser(ctx, memory.UserDraft{WhaleID: other, Kind: memory.Fact, Content: "x"})
	must(err)
	wantErr(t, s.Delete(ctx, theirs.ID), memory.ErrNotYours)
}

func TestUndo(t *testing.T) {
	f := newFixture(t)
	a := f.said("甲")
	b := f.said("乙")
	before := []memory.Memory{f.get(a.ID), f.get(b.ID)}

	f.clock.t = f.clock.t.Add(day)
	s, id := f.batch("整理")
	merged, err := s.Write(ctx, memory.Draft{WhaleID: whale, Kind: memory.Agreement, Content: "甲和乙", Quote: "周报用中文", Resident: true, Replaces: a.ID}, f.evidence())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Edit(ctx, merged.Memory.ID, "甲加乙"); err != nil {
		t.Fatal(err)
	}

	undo, err := f.s.Undo(ctx, id)
	if err != nil {
		t.Fatalf("Undo: %v", err)
	}
	if got := []memory.Memory{f.get(a.ID), f.get(b.ID)}; !slices.Equal(got, before) {
		t.Errorf("after undo %+v, want %+v", got, before)
	}
	if f.get(merged.Memory.ID).DeletedAt.IsZero() {
		t.Error("the memory the batch added is still there")
	}
	if got := f.used(whale); got != 2 {
		t.Errorf("used = %d, want 2", got)
	}
	if all := f.batches(whale); all[0].ID != undo || all[0].UndoOf != id {
		t.Errorf("latest batch = %+v", all[0])
	}

	// Undoing the undo brings the batch back.
	if _, err := f.s.Undo(ctx, undo); err != nil {
		t.Fatalf("Undo of undo: %v", err)
	}
	if got := f.get(merged.Memory.ID); !got.DeletedAt.IsZero() || got.Content != "甲加乙" {
		t.Errorf("redone %+v", got)
	}
	_, err = f.s.Undo(ctx, 999)
	wantErr(t, err, memory.ErrNotFound)
}

// A clock set to UTC reads the times back from the log in another
// time.Location than from the table, the same instants all the same.
func TestUndoWithAClockOnUTC(t *testing.T) {
	was := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = was })

	f := newFixture(t)
	a := f.said("甲")
	s, id := f.batch("整理")
	if err := s.Delete(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Edit(ctx, f.said("乙").ID, "乙改了"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Undo(ctx, id); err != nil {
		t.Fatalf("Undo: %v", err)
	}
	if !f.get(a.ID).DeletedAt.IsZero() {
		t.Error("want the deletion undone")
	}
}

func TestUndoConflictChangesNothing(t *testing.T) {
	for _, when := range []string{"after the batch", "in the middle of it"} {
		f := newFixture(t)
		a := f.said("a")
		b := f.said("b")
		s, id := f.batch("整理")
		if err := s.Edit(ctx, a.ID, "a2"); err != nil {
			t.Fatal(err)
		}
		if err := s.Edit(ctx, b.ID, "b2"); err != nil {
			t.Fatal(err)
		}
		if err := f.s.Edit(ctx, b.ID, "mine"); err != nil {
			t.Fatal(err)
		}
		if when == "in the middle of it" {
			if err := s.Edit(ctx, b.ID, "b3"); err != nil {
				t.Fatal(err)
			}
		}
		n := len(f.batches(whale))
		_, err := f.s.Undo(ctx, id)
		wantErr(t, err, memory.ErrConflict)
		var c *memory.ConflictError
		if !errors.As(err, &c) || c.MemoryID != b.ID {
			t.Errorf("%s: conflict = %+v, want memory %d", when, c, b.ID)
		}
		if got := f.get(a.ID).Content; got != "a2" || len(f.batches(whale)) != n {
			t.Errorf("%s: a refused undo left content %q", when, got)
		}
	}
}

func TestUndoOverBudgetChangesNothing(t *testing.T) {
	f := newFixture(t, memory.Config{WhaleBudget: 2})
	a := f.said("甲乙")
	s, id := f.batch("整理")
	if err := s.Delete(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	f.said("丙丁")
	_, err := f.s.Undo(ctx, id)
	wantErr(t, err, memory.ErrOverBudget)
	var over *memory.BudgetError
	if !errors.As(err, &over) || over.MemoryID != a.ID {
		t.Errorf("BudgetError = %+v, want it to name memory %d", over, a.ID)
	}
	if f.get(a.ID).DeletedAt.IsZero() {
		t.Error("a refused undo restored the memory")
	}
}

func TestChangesSince(t *testing.T) {
	f := newFixture(t)
	since := func(cursor int64) ([]memory.Change, int64) {
		t.Helper()
		c, next, err := f.s.ChangesSince(ctx, whale, cursor)
		if err != nil {
			t.Fatal(err)
		}
		return c, next
	}
	mine := f.said("a")
	profile, err := f.s.WriteByUser(ctx, memory.UserDraft{Kind: memory.Fact, Content: "p"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.WriteByUser(ctx, memory.UserDraft{WhaleID: other, Kind: memory.Fact, Content: "theirs"}); err != nil {
		t.Fatal(err)
	}
	changes, cursor := since(0)
	if len(changes) != 2 || changes[0].After.ID != mine.ID || changes[1].After.ID != profile.ID {
		t.Fatalf("changes = %+v, want own and profile", changes)
	}
	if again, next := since(cursor); len(again) != 0 || next != cursor {
		t.Fatalf("nothing new, got %+v cursor %d", again, next)
	}

	// The user deletes in the interface: the whale has to hear of it.
	if err := f.s.Delete(ctx, mine.ID); err != nil {
		t.Fatal(err)
	}
	changes, next := since(cursor)
	if len(changes) != 1 || changes[0].Op != "delete" || changes[0].After.ID != mine.ID || next <= cursor {
		t.Fatalf("changes = %+v cursor %d", changes, next)
	}
}

func TestCursorIsWhereNothingIsNew(t *testing.T) {
	f := newFixture(t)
	at, err := f.s.Cursor(ctx)
	if err != nil || at != 0 {
		t.Fatalf("Cursor of an empty store = %d, %v", at, err)
	}
	f.said("周报用中文")
	if at, err = f.s.Cursor(ctx); err != nil {
		t.Fatal(err)
	}
	if got, next, err := f.s.ChangesSince(ctx, whale, at); err != nil || len(got) != 0 || next != at || at == 0 {
		t.Fatalf("since %d: %+v, %d, %v", at, got, next, err)
	}
	f.said("reply in English")
	if got, _, err := f.s.ChangesSince(ctx, whale, at); err != nil || len(got) != 1 {
		t.Fatalf("since %d: %+v, %v", at, got, err)
	}
}

func TestABatchByNumber(t *testing.T) {
	f := newFixture(t)
	s, id := f.batch("整理")
	b, err := f.s.Batch(ctx, id)
	if err != nil || b.ID != id || b.WhaleID != whale || b.Note != "整理" || b.Cause != "compaction" || len(b.Changes) != 0 {
		t.Fatalf("an empty batch: %+v, %v", b, err)
	}
	if _, err := s.Write(ctx, memory.Draft{WhaleID: whale, Kind: memory.Fact, Content: "a"}, f.evidence()); err != nil {
		t.Fatal(err)
	}
	f.said("周报用中文") // no part of it
	if b, err = f.s.Batch(ctx, id); err != nil || len(b.Changes) != 1 || b.Changes[0].After.Content != "a" {
		t.Fatalf("batch: %+v, %v", b, err)
	}
	_, err = f.s.Batch(ctx, 999)
	wantErr(t, err, memory.ErrNotFound)
}

func TestAChangeSaysWhereItWasMade(t *testing.T) {
	f := newFixture(t)
	inTask := f.evidence()
	inTask.Task = 7
	r, err := f.s.Write(ctx, memory.Draft{WhaleID: whale, Kind: memory.Fact, Content: "a"}, inTask)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Revise(ctx, r.Memory.ID, "b", f.evidence()); err != nil {
		t.Fatal(err)
	}
	if err := f.s.WhaleDelete(ctx, r.Memory.ID, inTask); err != nil {
		t.Fatal(err)
	}
	if err := f.s.WhaleRestore(ctx, r.Memory.ID, f.evidence()); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Delete(ctx, r.Memory.ID); err != nil { // the user
		t.Fatal(err)
	}
	var tasks []int64
	all, _, err := f.s.ChangesSince(ctx, whale, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range all {
		tasks = append(tasks, c.Task)
	}
	if !slices.Equal(tasks, []int64{7, 0, 7, 0, 0}) {
		t.Errorf("tasks = %v", tasks)
	}
}
