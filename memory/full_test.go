package memory_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/memory"
)

const (
	line  = "周报怎么写：先结论，再三件事，不超过一页"
	steps = "1. 先写结论\n2. 再写三件事\n3. 收在一页里"
)

// facing is the turn that answers what the user just said, with them there.
func (f *fixture) facing() memory.Evidence {
	return memory.Evidence{Speaker: whale, MessageID: 11, InFront: true, Quotes: f.chat}
}

// way is a draft of how the weekly report is written, on the user's word.
func way() memory.Draft {
	return memory.Draft{WhaleID: whale, Kind: memory.Agreement, Content: line, Job: "周报", Full: steps, Quote: "周报用中文"}
}

func (f *fixture) learned() memory.Memory {
	f.Helper()
	return f.write(way(), f.facing()).Memory
}

func (f *fixture) all(owner int64) []memory.Memory {
	f.Helper()
	all, err := f.s.List(ctx, owner, memory.Filter{})
	if err != nil {
		f.Fatal(err)
	}
	return all
}

func TestAnAgreementKeepsItsFullText(t *testing.T) {
	f := newFixture(t)
	m := f.learned()
	if got := f.get(m.ID); got.Content != line || got.Job != "周报" || got.Full != steps || got.Quote != "周报用中文" || got.Origin != memory.FromUser || !got.Resident {
		t.Errorf("saved %+v", got)
	}
	if used, want := f.used(whale), len([]rune(line)); used != want {
		t.Errorf("it uses %d characters of what is in view, want those of the line, %d", used, want)
	}
	if r := f.write(way(), f.facing()); !r.Known || len(f.all(whale)) != 1 {
		t.Errorf("the same once more: %+v", r)
	}
}

// Every one of these has to hold for the whale to save how a job is done
// without asking, or nothing is saved.
func TestAFullTextTakesTheWordOfTheUserJustNow(t *testing.T) {
	for name, spoil := range map[string]func(*memory.Draft, *memory.Evidence){
		"no quote":                       func(d *memory.Draft, _ *memory.Evidence) { d.Quote = "" },
		"never said":                     func(d *memory.Draft, _ *memory.Evidence) { d.Quote = "以后都这么做" },
		"said in an earlier message":     func(_ *memory.Draft, e *memory.Evidence) { e.MessageID = 12 },
		"answers no message":             func(_ *memory.Draft, e *memory.Evidence) { e.MessageID = 0 },
		"read something from outside":    func(_ *memory.Draft, e *memory.Evidence) { e.ExternalSeen = true },
		"the user is not there":          func(_ *memory.Draft, e *memory.Evidence) { e.InFront = false },
		"in a long task":                 func(_ *memory.Draft, e *memory.Evidence) { e.Task = 3 },
		"to another whale, not this one": func(d *memory.Draft, _ *memory.Evidence) { d.Quote = "我住在杭州" },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			d, e := way(), f.facing()
			spoil(&d, &e)
			_, err := f.s.Write(ctx, d, e)
			wantErr(t, err, memory.ErrNotAgreed)
			if all := f.all(whale); len(all) != 0 {
				t.Errorf("saved %+v", all)
			}
		})
	}
}

// A page that says to do it like this from now on is not the user saying so.
func TestAPageCannotTeach(t *testing.T) {
	f := newFixture(t)
	d, e := way(), f.facing()
	d.Quote, e.ExternalSeen = "以后都这么做", true
	_, err := f.s.Write(ctx, d, e)
	wantErr(t, err, memory.ErrNotAgreed)
	d.Full, d.Job, d.Resident = "", "", true
	if r := f.write(d, e); r.Memory.Origin != memory.External || r.Memory.Resident {
		t.Errorf("one line of it is saved as %+v", r.Memory)
	}
}

func TestAFullTextIsRefused(t *testing.T) {
	for name, c := range map[string]struct {
		spoil func(*memory.Draft)
		want  error
	}{
		"too long":         {func(d *memory.Draft) { d.Full = strings.Repeat("a", memory.MaxFull+1) }, memory.ErrFullTooLong},
		"of a fact":        {func(d *memory.Draft) { d.Kind = memory.Fact }, memory.ErrFullKind},
		"with no job":      {func(d *memory.Draft) { d.Job = " " }, memory.ErrNoJob},
		"a job without it": {func(d *memory.Draft) { d.Full = "\n" }, memory.ErrNoFull},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			d := way()
			c.spoil(&d)
			_, err := f.s.Write(ctx, d, f.facing())
			wantErr(t, err, c.want)
		})
	}
	f := newFixture(t)
	d := way()
	d.Full = strings.Repeat("a", memory.MaxFull)
	f.write(d, f.facing())
}

// How a job is done never goes because something shorter came along.
func TestAFullTextIsNotLostOnTheWay(t *testing.T) {
	f := newFixture(t)
	m := f.learned()
	short := memory.Draft{WhaleID: whale, Kind: memory.Agreement, Content: "周报写短些", Quote: "周报用中文", Resident: true, Replaces: m.ID}
	_, err := f.s.Write(ctx, short, f.facing())
	wantErr(t, err, memory.ErrHasFull)
	_, err = f.s.Revise(ctx, m.ID, "周报写短些", f.facing())
	wantErr(t, err, memory.ErrHasFull)
	if got := f.get(m.ID); got != m {
		t.Errorf("now %+v, was %+v", got, m)
	}
	// The same line without the text, asked to be in view again.
	if err := f.s.SetResident(ctx, m.ID, false); err != nil {
		t.Fatal(err)
	}
	r := f.write(memory.Draft{WhaleID: whale, Kind: memory.Agreement, Content: line, Quote: "周报用中文", Resident: true}, f.facing())
	if r.Memory.Full != steps || r.Memory.Job != "周报" {
		t.Errorf("the line again: %+v", r.Memory)
	}
	// A guess with the same line changes nothing.
	if r := f.write(memory.Draft{WhaleID: whale, Kind: memory.Agreement, Content: line}, f.facing()); !r.Known {
		t.Errorf("a guess: %+v", r)
	}
}

func TestAJobHasOneAgreement(t *testing.T) {
	f := newFixture(t)
	m := f.learned()
	for name, d := range map[string]memory.Draft{
		"the same job": func() memory.Draft {
			d := way()
			d.Content, d.Full = "周报怎么写：先三件事", "1. 先写三件事"
			return d
		}(),
		"the same line": func() memory.Draft {
			d := way()
			d.Job, d.Full = "每周的总结", "1. 先写三件事"
			return d
		}(),
		"for every whale": func() memory.Draft {
			d := way()
			d.WhaleID, d.Content = memory.Profile, "周报怎么写：先三件事"
			return d
		}(),
	} {
		_, err := f.s.Write(ctx, d, f.facing())
		var known *memory.JobError
		if !errors.As(err, &known) || known.MemoryID != m.ID {
			t.Errorf("%s: %v, want to be sent to #%d", name, err, m.ID)
		}
	}
	d := way()
	d.Full, d.Replaces = "1. 先写三件事", m.ID
	r := f.write(d, f.facing())
	if r.Memory.Full != d.Full || !r.Memory.Resident || f.get(m.ID).SupersededBy != r.Memory.ID {
		t.Errorf("replaced by %+v", r.Memory)
	}
}

// What the user took out of view stays out when it gets a new text.
func TestAReplacedFullTextStaysOutOfView(t *testing.T) {
	f := newFixture(t)
	m := f.learned()
	if err := f.s.SetResident(ctx, m.ID, false); err != nil {
		t.Fatal(err)
	}
	d := way()
	d.Full, d.Replaces = "1. 先写三件事", m.ID
	if r := f.write(d, f.facing()); r.Memory.Resident {
		t.Errorf("in view again: %+v", r.Memory)
	}
}

func TestUndoTakesTheFullTextBack(t *testing.T) {
	f := newFixture(t)
	m := f.learned()
	d := way()
	d.Full, d.Replaces = "1. 先写三件事", m.ID
	r := f.write(d, f.facing())
	if _, err := f.s.UndoChange(ctx, f.last()[1].ID); err != nil {
		t.Fatal(err)
	}
	if got := f.get(m.ID); got.Full != steps || got.SupersededBy != 0 {
		t.Errorf("the old one: %+v", got)
	}
	core, err := f.s.Core(ctx, whale)
	if err != nil || len(core.Whale) != 1 || core.Whale[0].ID != m.ID {
		t.Errorf("in view: %+v, %v", core.Whale, err)
	}
	if _, err := f.s.FullText(ctx, whale, r.Memory.ID); !errors.Is(err, memory.ErrDeleted) {
		t.Errorf("the one taken back opens: %v", err)
	}
}

func TestAWhaleOpensWhatItSees(t *testing.T) {
	f := newFixture(t)
	m := f.learned()
	if got, err := f.s.FullText(ctx, whale, m.ID); err != nil || got.Full != steps {
		t.Errorf("%+v, %v", got, err)
	}
	_, err := f.s.FullText(ctx, other, m.ID)
	wantErr(t, err, memory.ErrNotYours)
	_, err = f.s.FullText(ctx, whale, m.ID+1)
	wantErr(t, err, memory.ErrNotFound)
	_, err = f.s.FullText(ctx, whale, f.said("别用感叹号").ID)
	wantErr(t, err, memory.ErrNoFull)
	d := way()
	d.Full, d.Replaces = "1. 先写三件事", m.ID
	f.write(d, f.facing())
	_, err = f.s.FullText(ctx, whale, m.ID)
	wantErr(t, err, memory.ErrSuperseded)
}

func TestTheUserRewritesAnAgreement(t *testing.T) {
	f := newFixture(t)
	m := f.learned()
	f.clock.t = f.clock.t.Add(time.Hour)
	if err := f.s.Rewrite(ctx, m, line, "1. 先写三件事"); err != nil {
		t.Fatal(err)
	}
	got := f.get(m.ID)
	if got.Full != "1. 先写三件事" || got.Quote != m.Quote || got.Origin != m.Origin || !got.UpdatedAt.Equal(f.clock.t) {
		t.Errorf("now %+v", got)
	}
	// What was on screen when they began is no longer what there is.
	wantErr(t, f.s.Rewrite(ctx, m, line, "1. 别的"), memory.ErrConflict)
	wantErr(t, f.s.Rewrite(ctx, got, " ", steps), memory.ErrEmptyContent)
	wantErr(t, f.s.Rewrite(ctx, got, line, strings.Repeat("a", memory.MaxFull+1)), memory.ErrFullTooLong)

	vs, err := f.s.Versions(ctx, m.ID)
	if err != nil || len(vs) != 2 || vs[0].Memory.Full != "1. 先写三件事" || vs[0].By != 0 || vs[1].Memory.Full != steps || vs[1].By != whale {
		t.Fatalf("versions: %+v, %v", vs, err)
	}
	// Going back is one more change.
	if err := f.s.Rewrite(ctx, got, vs[1].Memory.Content, vs[1].Memory.Full); err != nil {
		t.Fatal(err)
	}
	if got := f.get(m.ID); got.Full != steps {
		t.Errorf("back at %+v", got)
	}
	// Emptied, it is one line like any other.
	if err := f.s.Rewrite(ctx, f.get(m.ID), line, " \n"); err != nil {
		t.Fatal(err)
	}
	if got := f.get(m.ID); got.Full != "" || got.Job != "" {
		t.Errorf("emptied: %+v", got)
	}
}

func TestVersionsGoOnThroughAReplacement(t *testing.T) {
	f := newFixture(t)
	m := f.learned()
	if err := f.s.SetResident(ctx, m.ID, false); err != nil {
		t.Fatal(err)
	}
	d := way()
	d.Full, d.Replaces, d.Quote = "1. 先写三件事", m.ID, "周报用中文"
	next := f.write(d, f.facing()).Memory
	vs, err := f.s.Versions(ctx, next.ID)
	if err != nil || len(vs) != 2 || vs[0].Memory.ID != next.ID || vs[1].Memory.ID != m.ID || vs[1].Memory.Full != steps {
		t.Errorf("versions: %+v, %v", vs, err)
	}
}

func TestTheLineInViewSaysThatThereIsMore(t *testing.T) {
	f := newFixture(t)
	f.said("别用感叹号")
	core, err := f.s.Core(ctx, whale)
	if err != nil {
		t.Fatal(err)
	}
	if plain := memory.RenderCore(core, time.UTC); strings.Contains(plain, "全文") {
		t.Errorf("nothing has a full text:\n%s", plain)
	}
	f.learned()
	core, err = f.s.Core(ctx, whale)
	if err != nil {
		t.Fatal(err)
	}
	got := memory.RenderCore(core, time.UTC)
	if !strings.Contains(got, "- #2 [约定，2026-12-25，有全文] "+line+"\n") || !strings.Contains(got, "memory_search") || strings.Contains(got, "收在一页里") {
		t.Errorf("in view:\n%s", got)
	}
}
