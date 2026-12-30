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

func TestGoalStuckAndMissed(t *testing.T) {
	e := newEnv(t)
	s := e.kit(1)
	c := tools.Caller{WhaleID: 1}
	e.ok(s, "goal_stuck", args{"where": "Signing the build", "need": "The certificate on your other Mac"}, "SayStuck", c,
		tools.Stuck{What: "Signing the build", Need: "The certificate on your other Mac"},
		"The user sees a card. It closes when they answer. Wait for them, and do not ask again in the chat.")
	e.ok(s, "goal_missed", args{"what": "The card was not checked by the 5th"}, "SayStuck", c,
		tools.Stuck{Missed: true, What: "The card was not checked by the 5th"},
		"The user sees a card with what did not hold and what you need. It closes when they answer. Do not ask for the same in words: go on with what you can do without it.")
	e.rejects(s,
		bad{"goal_stuck", args{"where": "here"}, "need is required"},
		bad{"goal_stuck", args{"need": "a key"}, "where is required"},
		bad{"goal_missed", args{}, "what is required"},
		bad{"goal_stuck", args{"where": strings.Repeat("a", tools.MaxStuck+1), "need": "n"}, "where is too long"},
		bad{"goal_missed", args{"what": "w", "need": strings.Repeat("a", tools.MaxStuck+1)}, "need is too long"},
	)
}
