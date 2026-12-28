package skill_test

import (
	"testing"

	"github.com/liustack/mywhale/skill"
)

func start(t *testing.T, s *skill.Store, n skill.NewDraft) skill.Draft {
	t.Helper()
	if n.Source == (skill.Source{}) {
		n.Source = skill.Source{WhaleID: blue, FromID: 5, ToID: 9}
	}
	d, err := s.StartDraft(ctx, n)
	must(t, err)
	return d
}

// A draft that names no skill can turn out to improve one. A bad try decides
// nothing, and one that was started for a skill stays with it.
func TestTheWriterSaysWhichSkillADraftImproves(t *testing.T) {
	s, _ := openStore(t)
	old, other := create(t, s, content("report")), create(t, s, content("other"))
	better := content("report")
	better.Body = "结论放最前面"
	d := start(t, s, skill.NewDraft{})
	_, err := s.FillDraft(ctx, d.ID, skill.Content{Name: "report"}, old.ID)
	wantErr(t, err, skill.ErrContent)
	if d, err = s.Draft(ctx, d.ID); err != nil || d.SkillID != 0 {
		t.Fatalf("after a bad try: %+v, %v", d, err)
	}
	_, err = s.FillDraft(ctx, d.ID, better, 99)
	wantErr(t, err, skill.ErrNotFound)
	d, err = s.FillDraft(ctx, d.ID, better, old.ID)
	must(t, err)
	if d.SkillID != old.ID {
		t.Fatalf("got %+v", d)
	}
	k, err := s.AcceptDraft(ctx, d.ID, d.Content, true)
	must(t, err)
	if k.ID != old.ID || k.Body != better.Body {
		t.Errorf("got %+v", k)
	}

	d = start(t, s, skill.NewDraft{SkillID: old.ID})
	d, err = s.FillDraft(ctx, d.ID, better, other.ID)
	must(t, err)
	if d.SkillID != old.ID {
		t.Errorf("it was started for %d and is now for %d", old.ID, d.SkillID)
	}
}

func TestDraftBecomesASkill(t *testing.T) {
	s, _ := openStore(t)
	d := start(t, s, skill.NewDraft{Hint: "只要流程"})
	if d.State != skill.DraftWriting || d.Hint != "只要流程" {
		t.Fatalf("got %+v", d)
	}
	_, err := s.AcceptDraft(ctx, d.ID, content("a"), true)
	wantErr(t, err, skill.ErrDraftState)

	// What the model writes is judged. A bad try leaves the draft open.
	_, err = s.FillDraft(ctx, d.ID, skill.Content{Name: "../x"}, 0)
	wantErr(t, err, skill.ErrContent)
	taken := create(t, s, content("taken"))
	_, err = s.FillDraft(ctx, d.ID, content("taken"), 0)
	wantErr(t, err, skill.ErrNameTaken)
	d, err = s.FillDraft(ctx, d.ID, content("report"), 0)
	must(t, err)
	if d.State != skill.DraftReady || d.Content.Name != "report" {
		t.Fatalf("got %+v", d)
	}
	_, err = s.FillDraft(ctx, d.ID, content("again"), 0)
	wantErr(t, err, skill.ErrDraftState)
	if items, _ := s.List(ctx); len(items) != 1 || items[0].ID != taken.ID {
		t.Fatalf("a draft is already a skill: %+v", items)
	}

	// The user changed the text before saying yes.
	c := d.Content
	c.Body = "改过的"
	k, err := s.AcceptDraft(ctx, d.ID, c, false)
	must(t, err)
	if k.Body != "改过的" || k.Source != d.Source || k.Everyone {
		t.Fatalf("got %+v", k)
	}
	_, err = s.Draft(ctx, d.ID)
	wantErr(t, err, skill.ErrNotFound)
}

func TestDraftImprovesASkill(t *testing.T) {
	s, _ := openStore(t)
	k := create(t, s, content("a"))
	d := start(t, s, skill.NewDraft{SkillID: k.ID})
	c := content("a")
	c.Body = "更好"
	d, err := s.FillDraft(ctx, d.ID, c, 0)
	must(t, err)
	got, err := s.AcceptDraft(ctx, d.ID, d.Content, false)
	must(t, err)
	if got.ID != k.ID || got.Body != "更好" || !got.Everyone {
		t.Fatalf("got %+v", got)
	}

	// The user changed the skill while the draft was written: do not write
	// over that.
	d = start(t, s, skill.NewDraft{SkillID: k.ID})
	d, err = s.FillDraft(ctx, d.ID, c, 0)
	must(t, err)
	_, err = s.Update(ctx, k.ID, content("a"))
	must(t, err)
	_, err = s.AcceptDraft(ctx, d.ID, d.Content, false)
	wantErr(t, err, skill.ErrChanged)

	_, err = s.StartDraft(ctx, skill.NewDraft{Source: d.Source, SkillID: 99})
	wantErr(t, err, skill.ErrNotFound)
}

func TestDraftNeedsAStretchOfTalk(t *testing.T) {
	s, _ := openStore(t)
	for _, src := range []skill.Source{{}, {WhaleID: blue}, {WhaleID: blue, FromID: 9, ToID: 5}, {FromID: 1, ToID: 2}} {
		_, err := s.StartDraft(ctx, skill.NewDraft{Source: src})
		wantErr(t, err, skill.ErrSource)
	}
}

func TestDraftsThatEndBadly(t *testing.T) {
	s, d := openStore(t)
	failed, cut, ready := start(t, s, skill.NewDraft{}), start(t, s, skill.NewDraft{}), start(t, s, skill.NewDraft{})
	must(t, s.FailDraft(ctx, failed.ID, "no answer"))
	wantErr(t, s.FailDraft(ctx, failed.ID, "again"), skill.ErrDraftState)
	_, err := s.FillDraft(ctx, ready.ID, content("a"), 0)
	must(t, err)
	ids, err := s.Reconcile(ctx)
	must(t, err)
	if len(ids) != 1 || ids[0] != cut.ID {
		t.Fatalf("reconciled %v, want %d", ids, cut.ID)
	}
	ds, err := s.Drafts(ctx)
	must(t, err)
	if len(ds) != 3 || ds[0].ID != ready.ID || ds[1].Problem != skill.Interrupted || ds[1].State != skill.DraftFailed || ds[2].Problem != "no answer" {
		t.Fatalf("drafts = %+v", ds)
	}
	must(t, s.DropDraft(ctx, failed.ID))
	wantErr(t, s.DropDraft(ctx, failed.ID), skill.ErrNotFound)

	tx, err := d.BeginTx(ctx, nil)
	must(t, err)
	must(t, s.DeleteWhale(ctx, tx, blue))
	must(t, tx.Commit())
	if ds, _ := s.Drafts(ctx); len(ds) != 0 {
		t.Fatalf("%d drafts of a whale that is gone", len(ds))
	}
}
