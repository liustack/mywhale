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

func TestDraftBecomesASkill(t *testing.T) {
	s, _ := openStore(t)
	d := start(t, s, skill.NewDraft{Hint: "只要流程"})
	if d.State != skill.DraftWriting || d.Hint != "只要流程" {
		t.Fatalf("got %+v", d)
	}
	_, err := s.AcceptDraft(ctx, d.ID, content("a"), true)
	wantErr(t, err, skill.ErrDraftState)

	// What the model writes is judged. A bad try leaves the draft open.
	_, err = s.FillDraft(ctx, d.ID, skill.Content{Name: "../x"})
	wantErr(t, err, skill.ErrContent)
	taken := create(t, s, content("taken"))
	_, err = s.FillDraft(ctx, d.ID, content("taken"))
	wantErr(t, err, skill.ErrNameTaken)
	d, err = s.FillDraft(ctx, d.ID, content("report"))
	must(t, err)
	if d.State != skill.DraftReady || d.Content.Name != "report" {
		t.Fatalf("got %+v", d)
	}
	_, err = s.FillDraft(ctx, d.ID, content("again"))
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
	d, err := s.FillDraft(ctx, d.ID, c)
	must(t, err)
	got, err := s.AcceptDraft(ctx, d.ID, d.Content, false)
	must(t, err)
	if got.ID != k.ID || got.Body != "更好" || !got.Everyone {
		t.Fatalf("got %+v", got)
	}

	// The user changed the skill while the draft was written: do not write
	// over that.
	d = start(t, s, skill.NewDraft{SkillID: k.ID})
	d, err = s.FillDraft(ctx, d.ID, c)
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
	_, err := s.FillDraft(ctx, ready.ID, content("a"))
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
