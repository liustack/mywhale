package tools_test

import (
	"strings"
	"testing"

	"github.com/liustack/mywhale/tools"
)

func TestGoalReached(t *testing.T) {
	e := newEnv(t)
	s := e.kit(1)
	c := tools.Caller{WhaleID: 1}
	e.ok(s, "goal_reached", args{"summary": "1.4 is out", "evidence": []args{
		{"kind": "command", "command": "gh release view v1.4.0", "output": "v1.4.0"},
		{"kind": "task", "task": 7},
	}}, "ProposeReached", c, tools.Reached{Summary: "1.4 is out", Evidence: []tools.Evidence{
		{Kind: "command", Command: "gh release view v1.4.0", Output: "v1.4.0"}, {Kind: "task", Task: 7},
	}}, "The user sees a card. It counts as done only once they agree. Until then, do not say it is done.")
	e.ok(s, "goal_reached", args{"summary": "Tickets booked"}, "ProposeReached", c, tools.Reached{Summary: "Tickets booked"},
		"The user sees a card. It counts as done only once they agree. Until then, do not say it is done.")
	e.rejects(s,
		bad{"goal_reached", args{}, "summary is required"},
		bad{"goal_reached", args{"summary": "s", "evidence": []args{{"kind": "task"}}}, "task is required"},
		bad{"goal_reached", args{"summary": "s", "evidence": []args{{"kind": "guess"}}}, "kind must be one of file, command, link, task"},
		bad{"goal_reached", args{"summary": strings.Repeat("a", tools.MaxSummary+1)}, "summary is too long"},
	)
}
