package tools_test

import (
	"strings"
	"testing"

	"github.com/liustack/mywhale/tools"
)

func TestSkillList(t *testing.T) {
	e := newEnv(t)
	s := e.session(1)
	e.ok(s, "skill_list", args{}, "ListSkills", tools.Caller{WhaleID: 1}, nil, "No skills are kept in this app. Those installed on this computer the skill tool has.")
	e.fake.skills = []tools.Skill{
		{ID: 3, Name: "weekly-report", Title: "写周报", Description: "Writes\nthe weekly report.", InForce: true},
		{ID: 5, Name: "invoices", Title: "理发票", Description: "Sorts invoices."},
	}
	e.ok(s, "skill_list", args{}, "ListSkills", tools.Caller{WhaleID: 1}, nil,
		"#3 weekly-report, \"写周报\": Writes the weekly report.\n#5 invoices, \"理发票\" (cannot be loaded right now): Sorts invoices.")
}

func TestSkillDraft(t *testing.T) {
	e := newEnv(t)
	s := e.kit(1)
	in := func(change args) args {
		out := args{"title": "写周报", "name": "weekly-report", "description": "Writes it.", "body": "1. Look."}
		for k, v := range change {
			out[k] = v
		}
		return out
	}
	want := tools.SkillDraft{Title: "写周报", Name: "weekly-report", Description: "Writes it.", Body: "1. Look."}
	const answer = "The user sees the draft on a card. It is not in effect and you do not have it unless they agree. Tell them in a sentence what it covers, and do not repeat its text."
	e.ok(s, "skill_draft", in(nil), "DraftSkill", tools.Caller{WhaleID: 1}, want, answer)
	if !strings.Contains(e.fake.raw, `"1. Look."`) {
		t.Errorf("the backend saw the arguments %q", e.fake.raw)
	}
	want.Files, want.Improves, want.DraftID = []tools.SkillFile{{Path: "a.md", Text: "x"}}, 3, 4
	e.ok(s, "skill_draft", in(args{"files": []args{{"path": "a.md", "text": "x"}}, "improves": 3, "draft_id": 4}),
		"DraftSkill", tools.Caller{WhaleID: 1}, want, answer)
	many := make([]args, tools.MaxSkillFiles+1)
	e.rejects(s,
		bad{"skill_draft", in(args{"title": ""}), "title is required"},
		bad{"skill_draft", in(args{"name": strings.Repeat("a", tools.MaxSkillName+1)}), "name is too long"},
		bad{"skill_draft", in(args{"description": ""}), "description is required"},
		bad{"skill_draft", in(args{"body": strings.Repeat("a", tools.MaxSkillBody+1)}), "body is too long"},
		bad{"skill_draft", in(args{"files": many}), "at most"},
		bad{"skill_draft", in(args{"files": []args{{"path": "", "text": "x"}}}), "path of file 1 is required"},
		bad{"skill_draft", in(args{"files": []args{{"path": "a", "text": strings.Repeat("a", tools.MaxSkillFile+1)}}}), "text of file 1 is too long"},
		bad{"skill_draft", in(args{"improves": -1}), "improves must be"},
		bad{"skill_draft", in(args{"draft_id": -1}), "draft_id must be"},
	)
}
