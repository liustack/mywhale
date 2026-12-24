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
