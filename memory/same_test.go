package memory_test

import (
	"slices"
	"testing"

	"github.com/liustack/mywhale/memory"
)

func (f *fixture) live() []string {
	f.Helper()
	all, err := f.s.List(ctx, whale, memory.Filter{})
	if err != nil {
		f.Fatal(err)
	}
	var texts []string
	for _, m := range all {
		if m.SupersededBy == 0 {
			texts = append(texts, m.Content)
		}
	}
	slices.Sort(texts)
	return texts
}

func TestTheSameMemoryIsKeptOnce(t *testing.T) {
	f := newFixture(t)
	said := f.said("周报 用中文")
	for name, d := range map[string]memory.Draft{
		"a guess":                 {Content: "周报 用中文"},
		"a guess to be resident":  {Content: "周报 用中文", Resident: true},
		"said again":              {Content: "周报 用中文", Quote: "周报用中文", Resident: true},
		"only the spaces differ":  {Content: " 周报\n\t用中文  "},
		"another kind and weight": {Content: "周报 用中文", Kind: memory.Agreement, Importance: 5},
	} {
		d.WhaleID = whale
		r := f.write(d, f.evidence())
		if !r.Known || r.Memory != f.get(said.ID) {
			t.Errorf("%s: %+v, want the one there is", name, r)
		}
	}
	if r := f.write(memory.Draft{WhaleID: whale, Content: "周报 用中文"}, f.external()); !r.Known || r.Memory.ID != said.ID {
		t.Errorf("from outside: %+v", r)
	}
	if n := len(f.batches(whale)); n != 1 {
		t.Errorf("%d batches, want none for what changed nothing", n)
	}

	// Letters, marks and widths make another memory, and so does another owner.
	for _, content := range []string{"周报用中文", "周报 用中文。", "周报　用中文!", "Use Go", "use Go", "Ｕse Go"} {
		if r := f.write(memory.Draft{WhaleID: whale, Content: content}, f.evidence()); r.Known {
			t.Errorf("%q taken for one there is", content)
		}
	}
	if r := f.write(memory.Draft{WhaleID: memory.Profile, Content: "周报 用中文"}, f.evidence()); r.Known {
		t.Error("the profile and a whale's own taken for one")
	}
	// Deleted is gone.
	if err := f.s.Delete(ctx, said.ID); err != nil {
		t.Fatal(err)
	}
	if r := f.write(memory.Draft{WhaleID: whale, Content: "周报 用中文"}, f.evidence()); r.Known {
		t.Error("a deleted one counts")
	}
}

func TestAStrongerOneTakesThePlaceOfTheSame(t *testing.T) {
	for name, c := range map[string]struct {
		old, next memory.Draft
	}{
		"now the user said it":    {memory.Draft{}, memory.Draft{Quote: "周报用中文"}},
		"now it is to be in view": {memory.Draft{Quote: "周报用中文"}, memory.Draft{Quote: "周报用中文", Resident: true}},
	} {
		f := newFixture(t)
		c.old.WhaleID, c.old.Content = whale, "周报用中文"
		c.next.WhaleID, c.next.Content = whale, "周报用中文"
		old := f.write(c.old, f.evidence()).Memory
		r := f.write(c.next, f.evidence())
		if r.Known || !slices.Equal(r.Replaced, []int64{old.ID}) || f.get(old.ID).SupersededBy != r.Memory.ID {
			t.Errorf("%s: %+v", name, r)
		}
		if got := f.live(); len(got) != 1 {
			t.Errorf("%s: left %q", name, got)
		}
		// One press takes both back.
		b := f.batches(whale)[0]
		if _, err := f.s.UndoChange(ctx, b.Changes[0].ID); err != nil {
			t.Fatal(err)
		}
		if got := f.get(old.ID); got != old {
			t.Errorf("%s: after undoing %+v, want %+v", name, got, old)
		}
		if got := f.live(); len(got) != 1 {
			t.Errorf("%s: after undoing %q", name, got)
		}
	}
}

func TestAGuessDoesNotLaunderWhatAPageSaid(t *testing.T) {
	f := newFixture(t)
	page := f.write(memory.Draft{WhaleID: whale, Content: "a"}, f.external()).Memory
	if r := f.write(memory.Draft{WhaleID: whale, Content: "a"}, f.evidence()); !r.Known || r.Memory != page {
		t.Errorf("%+v, want the one from outside", r)
	}
}

func TestReplacingRetiresTheSameToo(t *testing.T) {
	f := newFixture(t)
	old := f.said("周报用英文")
	same := f.write(memory.Draft{WhaleID: whale, Content: "周报用中文"}, f.evidence()).Memory
	r := f.write(memory.Draft{WhaleID: whale, Content: "周报用中文", Quote: "周报用中文", Replaces: old.ID}, f.evidence())
	if !slices.Equal(r.Replaced, []int64{old.ID, same.ID}) || !slices.Equal(f.live(), []string{"周报用中文"}) {
		t.Fatalf("%+v, left %q", r, f.live())
	}
	b := f.batches(whale)[0]
	if _, err := f.s.UndoChange(ctx, b.Changes[2].ID); err != nil { // any of the three
		t.Fatal(err)
	}
	if f.get(old.ID) != old || f.get(same.ID) != same || f.get(r.Memory.ID).DeletedAt.IsZero() {
		t.Errorf("after undoing: %q", f.live())
	}
}

func TestReplacingAResidentMemoryKeepsItResident(t *testing.T) {
	f := newFixture(t)
	old := f.said("周报用英文")
	// Nothing was said about being resident, so the agreement stays in view.
	r := f.write(memory.Draft{WhaleID: whale, Content: "周报都用中文", Quote: "周报用中文", Replaces: old.ID}, f.evidence())
	if !r.Memory.Resident || r.Demoted != "" {
		t.Fatalf("%+v, want it resident", r)
	}
	// What only the whale thinks cannot take its place.
	_, err := f.s.Write(ctx, memory.Draft{WhaleID: whale, Kind: memory.Fact, Content: "猜的", Replaces: r.Memory.ID}, f.evidence())
	wantErr(t, err, memory.ErrUnconfirmed)
	if got := f.get(r.Memory.ID); got.SupersededBy != 0 || !got.Resident {
		t.Errorf("the refused one left %+v", got)
	}
	// Asked not to be, it is not.
	out := f.write(memory.Draft{WhaleID: whale, Content: "周报随便", Quote: "周报用中文", NotResident: true, Replaces: r.Memory.ID}, f.evidence())
	if out.Memory.Resident {
		t.Error("resident although asked not to be")
	}
	// One that was not in view stays out.
	if n := f.write(memory.Draft{WhaleID: whale, Content: "周报不写", Quote: "周报用中文", Replaces: out.Memory.ID}, f.evidence()); n.Memory.Resident {
		t.Error("resident in place of one that was not")
	}
}

// The same words are in another memory that nobody named: the rules for
// replacing hold for it as well.
func TestReplacingGoesByTheRulesForTheSameToo(t *testing.T) {
	f := newFixture(t)
	said := f.said("周报用中文")
	guess := f.write(memory.Draft{WhaleID: whale, Content: "周报用英文"}, f.evidence()).Memory
	d := memory.Draft{WhaleID: whale, Kind: memory.Fact, Content: "周报用中文", Replaces: guess.ID}
	_, err := f.s.Write(ctx, d, f.external())
	wantErr(t, err, memory.ErrExternalSeen)
	_, err = f.s.Write(ctx, d, f.evidence())
	wantErr(t, err, memory.ErrUnconfirmed)
	if f.get(said.ID) != said || f.get(guess.ID) != guess {
		t.Errorf("refused writes left %q", f.live())
	}
}
