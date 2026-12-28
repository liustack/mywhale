package engine_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/skill"
	"github.com/liustack/mywhale/whale"
)

func weekly(body string) engine.SkillContent {
	return engine.SkillContent{Name: "weekly", Title: "周报", Description: "写周报时用", Body: body}
}

func newSkill(w *enginetest.World, c engine.SkillContent, everyone bool) engine.Skill {
	w.T.Helper()
	k, err := w.CreateSkill(ctx, engine.NewSkill{Content: c, Everyone: everyone})
	w.Must(err)
	return k
}

// use gives how a whale stands to a skill.
func use(w *enginetest.World, whaleID, skillID int64) engine.SkillUse {
	w.T.Helper()
	all, err := w.WhaleSkills(ctx, whaleID)
	w.Must(err)
	for _, u := range all.Uses {
		if u.SkillID == skillID {
			return u
		}
	}
	w.T.Fatalf("no skill %d", skillID)
	return engine.SkillUse{}
}

func ill(w *enginetest.World, whaleID int64, p engine.Problem) string {
	w.T.Helper()
	for _, x := range w.Health() {
		if x.WhaleID == whaleID && x.Problem == p {
			return x.Detail
		}
	}
	return ""
}

func skillFile(w *enginetest.World, whaleID int64, name string) string {
	w.T.Helper()
	all, err := w.WhaleSkills(ctx, whaleID)
	w.Must(err)
	return filepath.Join(all.Dir, name, "SKILL.md")
}

// It must never happen that a skill counts as in force before dsh offers it.
func TestASkillIsInForceOnlyOnceDshOffersIt(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, other := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		k := newSkill(w, weekly("先列要点"), false)
		if u := use(w, id, k.ID); u.State != engine.SkillOff {
			t.Errorf("before it is switched on: %+v", u)
		}
		w.Must(w.SetSkillForWhale(ctx, k.ID, id, true))
		w.Sleep(time.Minute)
		if u := use(w, id, k.ID); u.State != engine.SkillWaiting {
			t.Errorf("nobody has asked dsh: %+v", u)
		}
		w.Say(id, "在吗")
		w.Sleep(3 * time.Second)
		if u := use(w, id, k.ID); u.State != engine.SkillInForce {
			t.Errorf("dsh offers it: %+v", u)
		}
		if u := use(w, other, k.ID); u.State != engine.SkillOff {
			t.Errorf("the other whale: %+v", u)
		}
		starts := len(w.Dsh.Starts())
		w.Dsh.Faults.SkillsLag = 3 * time.Second
		_, err := w.UpdateSkill(ctx, k.ID, weekly("先问重点"))
		w.Must(err)
		if u := use(w, id, k.ID); u.State != engine.SkillWaiting {
			t.Errorf("the new text: %+v", u)
		}
		text, err := os.ReadFile(skillFile(w, id, "weekly"))
		w.Must(err)
		contains(t, "the file", string(text), "先问重点")
		w.Events()
		w.Must(w.SetSkillForWhale(ctx, k.ID, id, false))
		w.Sleep(time.Minute)
		if u := use(w, id, k.ID); u.State != engine.SkillOff {
			t.Errorf("switched off: %+v", u)
		}
		if _, err := os.Stat(skillFile(w, id, "weekly")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("its file: %v", err)
		}
		if n := len(w.Dsh.Starts()); n != starts {
			t.Errorf("dsh was started again for a skill")
		}
		seen := false
		for _, e := range w.Events() {
			seen = seen || e.Kind == engine.SkillsChanged
		}
		if !seen {
			t.Error("no event")
		}
	})
}

// dsh leaves a skill it cannot read out without a word. The user hears which.
func TestASkillThatDoesNotReachAWhaleIsNamed(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Say(id, "在吗")
		w.Dsh.Faults.SkillsDrop = []string{"weekly"}
		k := newSkill(w, weekly("先列要点"), true)
		w.Sleep(time.Minute)
		if u := use(w, id, k.ID); u.State != engine.SkillFailed || u.Cause != engine.SkillNotTaken {
			t.Errorf("dsh leaves it out: %+v", u)
		}
		if got := ill(w, id, engine.SkillMissing); got != "weekly" {
			t.Errorf("health says %q", got)
		}
		w.Dsh.Faults.SkillsDrop = nil
		w.Must(w.TryAgain(ctx, engine.SkillMissing))
		w.Sleep(time.Minute)
		if u := use(w, id, k.ID); u.State != engine.SkillInForce || ill(w, id, engine.SkillMissing) != "" {
			t.Errorf("after trying again: %+v, health %q", u, ill(w, id, engine.SkillMissing))
		}

		w.Must(os.WriteFile(skillFile(w, id, "weekly"), []byte("别人写的"), 0o600))
		if u := use(w, id, k.ID); u.State != engine.SkillFailed || u.Cause != engine.SkillTampered {
			t.Errorf("a changed file: %+v", u)
		}
		w.Must(w.TryAgain(ctx, engine.SkillMissing))
		w.Sleep(time.Minute)
		if u := use(w, id, k.ID); u.State != engine.SkillInForce {
			t.Errorf("mended: %+v", u)
		}
	})
}

func TestAFolderThatCannotBeWrittenIsToldAndStaysWithItsWhale(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, other := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		w.Say(id, "在吗")
		w.Say(other, "在吗")
		all, err := w.WhaleSkills(ctx, id)
		w.Must(err)
		w.Must(os.Chmod(all.Dir, 0o500))
		defer os.Chmod(all.Dir, 0o700)
		k := newSkill(w, weekly("先列要点"), true)
		w.Sleep(time.Minute)
		if u := use(w, id, k.ID); u.State != engine.SkillFailed || u.Cause != engine.SkillNotWritten || u.Detail == "" {
			t.Errorf("not written: %+v", u)
		}
		if u := use(w, other, k.ID); u.State != engine.SkillInForce {
			t.Errorf("the other whale: %+v", u)
		}
		if ill(w, id, engine.SkillMissing) == "" || len(w.Logged()) == 0 {
			t.Error("nobody is told")
		}
		uses, err := w.SkillUses(ctx, k.ID)
		w.Must(err)
		if len(uses) != 2 || uses[0].State != engine.SkillFailed || uses[1].State != engine.SkillInForce {
			t.Errorf("by whale: %+v", uses)
		}
	})
}

// lastTold gives what a whale was sent last in its chat.
func lastTold(w *enginetest.World, id int64) string {
	w.T.Helper()
	all := w.Dsh.Chat(id)
	if len(all) == 0 {
		w.T.Fatal("the whale was told nothing")
	}
	return all[len(all)-1].Text
}

func draftOf(body string) args {
	return args{"title": "周报", "name": "weekly", "description": "写周报时用", "body": body}
}

// It must never happen that a skill takes effect without the user agreeing.
func TestADraftedSkillTakesEffectOnlyWhenTheUserAgrees(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, other := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		w.Say(other, "在吗")
		got, refused := whaleTool(w, id, nil, "skill_draft", draftOf("先列要点"))
		if refused {
			t.Fatal(got)
		}
		w.Sleep(time.Hour)
		none := func(when string) {
			t.Helper()
			all, err := w.Skills(ctx)
			w.Must(err)
			if _, err := os.Stat(skillFile(w, id, "weekly")); len(all) != 0 || !errors.Is(err, os.ErrNotExist) {
				t.Errorf("%s there is a skill: %+v, %v", when, all, err)
			}
		}
		none("before a yes")
		a := w.Waits()
		contains(t, "the card", string(a.Args), "先列要点", "weekly")
		w.Restart()
		w.Kill()
		none("after a restart")
		w.Must(w.Deny(ctx, w.Waits().ID))
		none("after a no")
		if ds, err := w.SkillDrafts(ctx); err != nil || len(ds) != 0 {
			t.Errorf("drafts after a no: %+v, %v", ds, err)
		}
		w.Say(id, "再来")
		contains(t, "it is told", lastTold(w, id), "weekly", "did not agree")

		whaleTool(w, id, nil, "skill_draft", draftOf("先问重点"))
		w.Must(w.Approve(ctx, w.Waits().ID))
		w.Sleep(time.Minute)
		all, err := w.Skills(ctx)
		w.Must(err)
		if len(all) != 1 || !all[0].Everyone {
			t.Fatalf("skills: %+v", all)
		}
		// Like one the user wrote, it goes to every whale: each reads when to use it.
		if u, o := use(w, id, all[0].ID), use(w, other, all[0].ID); u.State != engine.SkillInForce || o.State == engine.SkillOff {
			t.Errorf("the whale %+v, the other %+v", u, o)
		}
		got, _ = whaleTool(w, id, nil, "skill_list", args{})
		contains(t, "its own list", got, "weekly", "周报")
		got, _ = whaleTool(w, other, nil, "skill_list", args{})
		contains(t, "the list of the other", got, "weekly")
	})
}

func TestTheUserAsksForASkill(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		first := w.Say(id, "周报先列要点再展开")
		last := w.Say(id, "就这样")
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			a := draftOf("先列要点")
			a["draft_id"] = 1
			if answer, refused := turn.Ours("skill_draft", a); refused {
				t.Error(answer)
			}
			turn.Say("写好了")
		})
		d, err := w.AskForSkill(ctx, id, engine.SkillAsk{From: first.ID, To: last.ID, Hint: "写周报"})
		w.Must(err)
		p := w.Dsh.Chat(id)[2].Text
		contains(t, "the whale is asked", p, "skill_draft", "写周报", "messages #1 to #3", "draft_id 1")
		if d, _ = draft(w, d.ID); d.State != skill.DraftReady {
			t.Fatalf("draft: %+v", d)
		}
		w.Must(w.Approve(ctx, w.Waits().ID))
		all, err := w.Skills(ctx)
		w.Must(err)
		if len(all) != 1 || !all[0].Everyone {
			t.Fatalf("skills: %+v", all)
		}
		k := all[0]
		if want := (skill.Source{WhaleID: id, FromID: first.ID, ToID: last.ID}); k.Source != want {
			t.Errorf("it comes from %+v, want %+v", k.Source, want)
		}
		if ws, err := w.Waiting(ctx); err != nil || len(ws) != 0 {
			t.Errorf("still waiting: %+v, %v", ws, err)
		}

		// A whale that writes nothing leaves a draft that says so.
		d, err = w.AskForSkill(ctx, id, engine.SkillAsk{From: last.ID, Improves: k.ID})
		w.Must(err)
		if d, _ = draft(w, d.ID); d.State != skill.DraftFailed || d.Problem != engine.DraftNotWritten {
			t.Errorf("nothing was written: %+v", d)
		}
		w.Must(w.DropSkillDraft(ctx, d.ID))
		if _, ok := draft(w, d.ID); ok {
			t.Error("the draft is still there")
		}
	})
}

// Nobody asks the user whether it is a new skill or a better one: the whale
// sees that itself, for a draft the app asked for too.
func TestTheWhaleImprovesASkillWhenAskedForADraft(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := newSkill(w, weekly("先列要点"), false)
		said := w.Say(id, "周报结论放最前面")
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			a := draftOf("结论放最前面")
			a["draft_id"] = 1
			if answer, refused := turn.Ours("skill_draft", a); !refused {
				t.Errorf("a second skill of that name: %s", answer)
			}
			a["improves"] = 99
			if answer, refused := turn.Ours("skill_draft", a); !refused || !strings.Contains(answer, "no skill #99") {
				t.Errorf("a skill that is not there: %s", answer)
			}
			a["improves"] = k.ID
			if answer, refused := turn.Ours("skill_draft", a); refused {
				t.Error(answer)
			}
			turn.Say("写好了")
		})
		d, err := w.AskForSkill(ctx, id, engine.SkillAsk{From: said.ID})
		w.Must(err)
		w.Settle()
		if d, _ = draft(w, d.ID); d.State != skill.DraftReady || d.SkillID != k.ID {
			t.Fatalf("draft: %+v", d)
		}
		w.Must(w.Approve(ctx, w.Waits().ID))
		got, err := w.Skill(ctx, k.ID)
		w.Must(err)
		if all, err := w.Skills(ctx); err != nil || len(all) != 1 || got.Body != "结论放最前面" || got.Everyone {
			t.Errorf("skills: %+v, %+v, %v", all, got, err)
		}
	})
}

// What the user writes in the window of the skills is said to the main whale,
// word for word. It makes no skill: that takes the yes on the card as ever.
func TestTeachingIsSaidToTheMainWhale(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小蓝", "")
		id := w.NewWhale("阿白", "")
		w.Must(w.SetPrimary(ctx, id))
		w.Sleep(time.Minute)
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			if answer, refused := turn.Ours("skill_draft", draftOf("结论放最前面")); refused {
				t.Error(answer)
			}
			turn.Say("写好了")
		})
		const words = "周报先写结论，不超过一页"
		m, err := w.TeachSkill(ctx, "key", words)
		w.Must(err)
		w.Settle()
		if m.WhaleID != id || m.Kind != whale.KindUser || m.Text != words {
			t.Errorf("in the chat: %+v", m)
		}
		told := lastTold(w, id)
		contains(t, "the whale is told", told, "<mywhale-note>", "skill_draft", "</mywhale-note>\n\n"+words)
		if all, err := w.Skills(ctx); err != nil || len(all) != 0 {
			t.Errorf("before a yes: %+v, %v", all, err)
		}
		w.Must(w.Approve(ctx, w.Waits().ID))
		all, err := w.Skills(ctx)
		w.Must(err)
		if len(all) != 1 || all[0].Source.WhaleID != id || all[0].Source.FromID != m.ID {
			t.Errorf("skills: %+v, taught in #%d", all, m.ID)
		}

		// Said once more in other words, it is still teaching.
		again, err := w.TeachSkill(ctx, "other", "月报也一样")
		w.Must(err)
		_, err = w.Rewrite(ctx, again.ID, engine.Outgoing{Key: "third", Text: "月报不超过两页"})
		w.Must(err)
		w.Settle()
		contains(t, "after it is rewritten", lastTold(w, id), "skill_draft", "月报不超过两页")
		w.Say(id, "在吗")
		if told := lastTold(w, id); strings.Contains(told, "skill_draft") {
			t.Errorf("the next message is teaching too: %s", told)
		}
		if _, err := w.TeachSkill(ctx, "empty", " \n"); !errors.Is(err, engine.ErrEmpty) {
			t.Errorf("nothing to teach: %v", err)
		}
	})
}

func draft(w *enginetest.World, id int64) (engine.SkillDraft, bool) {
	w.T.Helper()
	all, err := w.SkillDrafts(ctx)
	w.Must(err)
	for _, d := range all {
		if d.ID == id {
			return d, true
		}
	}
	return engine.SkillDraft{}, false
}

func TestWhatASkillDraftIsRefusedFor(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := newSkill(w, engine.SkillContent{Name: "taken", Title: "有了", Description: "x", Body: "x"}, true)
		with := func(more args) args {
			a := draftOf("正文")
			for key, v := range more {
				a[key] = v
			}
			return a
		}
		for _, c := range []struct {
			name string
			in   args
			want []string
		}{
			{"a bad name", with(args{"name": "Weekly Report"}), []string{"cannot be a skill yet", "name"}},
			{"a name that is taken", with(args{"name": "taken"}), []string{"a skill called taken", "improves"}},
			{"no such skill", with(args{"improves": 99}), []string{"no skill #99", "skill_list"}},
			{"no such draft", with(args{"draft_id": 99}), []string{"draft #99", "draft_id"}},
		} {
			got, refused := whaleTool(w, id, nil, "skill_draft", c.in)
			if !refused {
				t.Errorf("%s went through: %s", c.name, got)
			}
			contains(t, c.name, got, c.want...)
		}
		if ds, err := w.SkillDrafts(ctx); err != nil || len(ds) != 0 {
			t.Errorf("left behind: %+v, %v", ds, err)
		}
		// The same name again stands in for the draft before. Others add up to a
		// few.
		whaleTool(w, id, nil, "skill_draft", with(args{"body": "头一稿"}))
		whaleTool(w, id, nil, "skill_draft", with(args{"body": "第二稿"}))
		contains(t, "the only card", string(w.Waits().Args), "第二稿")
		whaleTool(w, id, nil, "skill_draft", with(args{"name": "taken", "improves": k.ID}))
		whaleTool(w, id, nil, "skill_draft", with(args{"name": "third"}))
		got, refused := whaleTool(w, id, nil, "skill_draft", with(args{"name": "fourth"}))
		if !refused {
			t.Errorf("a fourth card: %s", got)
		}
		if ds, err := w.SkillDrafts(ctx); err != nil || len(ds) != 3 {
			t.Errorf("%d drafts, %v", len(ds), err)
		}
	})
}

func TestALongTaskDraftsNoSkill(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		var got string
		var refused bool
		w.StartTask(id, "归发票", func(turn *enginetest.Turn) {
			got, refused = turn.Ours("skill_draft", draftOf("正文"))
		})
		w.Sleep(time.Minute)
		if !refused || !strings.Contains(got, "long task") {
			t.Errorf("answer: %s", got)
		}
	})
}

// A whale that had a switch of its own can go with everyone again, now and
// whenever that changes.
func TestASkillGoesWithEveryoneAgain(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := newSkill(w, weekly("先列要点"), true)
		is := func(when string, state engine.SkillState, own bool) {
			t.Helper()
			if u := use(w, id, k.ID); u.State != state || u.Own != own {
				t.Errorf("%s: %+v", when, u)
			}
		}
		is("for everyone", engine.SkillWaiting, false)
		w.Must(w.SetSkillForWhale(ctx, k.ID, id, false))
		is("switched off for one", engine.SkillOff, true)
		w.Must(w.SkillFollowsEveryone(ctx, k.ID, id))
		is("with everyone again", engine.SkillWaiting, false)
		if _, err := os.Stat(skillFile(w, id, "weekly")); err != nil {
			t.Errorf("its file: %v", err)
		}
		w.Must(w.SetSkillForEveryone(ctx, k.ID, false))
		is("nobody has it", engine.SkillOff, false)
		if err := w.SkillFollowsEveryone(ctx, 99, id); !errors.Is(err, skill.ErrNotFound) {
			t.Errorf("no such skill: %v", err)
		}
		if err := w.SkillFollowsEveryone(ctx, k.ID, 99); !errors.Is(err, whale.ErrWhaleNotFound) {
			t.Errorf("no such whale: %v", err)
		}
	})
}
