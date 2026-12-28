package tools_test

import (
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
