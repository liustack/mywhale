package tools_test

import (
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/tools"
)

// A suggestion makes nothing, and the whale is told so.
func TestRoutinePropose(t *testing.T) {
	e := newEnv(t)
	s := e.kit(1)
	c := tools.Caller{WhaleID: 1}
	e.ok(s, "routine_propose", args{"title": "News", "prompt": "Sum up the news", "cron": "0 9 * * 1-5", "not_like": []int{3}},
		"ProposeRoutine", c, tools.RoutineProposal{Title: "News", Prompt: "Sum up the news", Trigger: tools.Trigger{Cron: "0 9 * * 1-5"}, NotLike: []int64{3}},
		"The user has a card to take it or leave it. Nothing is set up yet, so do not say it is. You are told what they chose with a later message. Do not wait for it.")
	e.ok(s, "routine_propose", args{"title": "Rent", "remind": "Pay the rent", "cron": "0 9 1 * *"},
		"ProposeRoutine", c, tools.RoutineProposal{Title: "Rent", Remind: "Pay the rent", Trigger: tools.Trigger{Cron: "0 9 1 * *"}},
		"The user has a card to take it or leave it. Nothing is set up yet, so do not say it is. You are told what they chose with a later message. Do not wait for it.")
	e.rejects(s,
		bad{"routine_propose", args{"title": "t", "prompt": "p"}, "exactly one of cron and watch_folder"},
		bad{"routine_propose", args{"title": "t", "cron": "0 9 * * *"}, "exactly one of prompt and remind"},
		bad{"routine_propose", args{"title": "t", "remind": "r", "watch_folder": "/in"}, "files looked at when they come"},
	)
}

// The fake time zone has the name CST, which is not an IANA name, so these
// results show it as it is.
func TestRoutineCreate(t *testing.T) {
	e := newEnv(t)
	s := e.kit(1)
	c := tools.Caller{WhaleID: 1}
	e.fake.routine = tools.Routine{ID: 2, Next: friday}
	e.ok(s, "routine_create", args{"title": "News", "prompt": "Sum up the news", "cron": "0  9 * * 1-5",
		"token_limit": 5000, "skip_after_minutes": 120},
		"CreateRoutine", c, tools.RoutineSpec{Title: "News", Prompt: "Sum up the news",
			Trigger: tools.Trigger{Cron: "0 9 * * 1-5"}, TokenLimit: 5000, StaleAfter: 2 * time.Hour},
		"Created routine #2. Next run Fri 2026-12-25 14:30.")
	e.fake.routine = tools.Routine{ID: 3, Next: friday}
	e.ok(s, "routine_create", args{"title": "Call", "prompt": "Remind", "at": "2026-12-28 09:00"},
		"CreateRoutine", c, tools.RoutineSpec{Title: "Call", Prompt: "Remind",
			Trigger: tools.Trigger{At: time.Date(2026, 12, 28, 9, 0, 0, 0, zone)}},
		"Created routine #3. Next run Fri 2026-12-25 14:30.")
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	e.fake.calls = nil
	invoke(t, s, "routine_create", args{"title": "Call", "prompt": "p", "at": "2026-12-28 09:00", "timezone": "Europe/Berlin"})
	got := e.fake.calls[0].Arg.(tools.RoutineSpec)
	if want := time.Date(2026, 12, 28, 9, 0, 0, 0, berlin); !got.Trigger.At.Equal(want) || got.Timezone != "Europe/Berlin" {
		t.Errorf("got %v in %q", got.Trigger.At, got.Timezone)
	}
	e.fake.routine = tools.Routine{ID: 4}
	e.ok(s, "routine_create", args{"title": "Inbox", "prompt": "File it", "watch_folder": "/in", "watch_pattern": "*.pdf"},
		"CreateRoutine", c, tools.RoutineSpec{Title: "Inbox", Prompt: "File it",
			Trigger: tools.Trigger{Folder: "/in", Pattern: "*.pdf"}},
		"Created routine #4.")

	const closed = " It can only show while the app is open. If it comes due while the app is closed, it shows when the app is next opened, with the time it was for. Tell the user this in one short sentence."
	e.fake.routine = tools.Routine{ID: 5, Next: friday, RoutineSpec: tools.RoutineSpec{Remind: "Call"}}
	e.ok(s, "routine_create", args{"title": "Landlord", "remind": " Call the landlord ", "at": "2026-12-28 09:00"},
		"CreateRoutine", c, tools.RoutineSpec{Title: "Landlord", Remind: "Call the landlord",
			Trigger: tools.Trigger{At: time.Date(2026, 12, 28, 9, 0, 0, 0, zone)}},
		"Created routine #5, a reminder. Next run Fri 2026-12-25 14:30."+closed)
	e.fake.routine = tools.Routine{ID: 6}
	e.ok(s, "routine_create", args{"title": "Scan", "prompt": "Read it", "watch_folder": "/in", "watch_once": true},
		"CreateRoutine", c, tools.RoutineSpec{Title: "Scan", Prompt: "Read it", Trigger: tools.Trigger{Folder: "/in", Once: true}},
		"Created routine #6.")
	e.ok(s, "routine_create", args{"title": "Scan", "prompt": "Read it", "watch_folder": "/in", "watch_until": "2026-12-28 15:00"},
		"CreateRoutine", c, tools.RoutineSpec{Title: "Scan", Prompt: "Read it",
			Trigger: tools.Trigger{Folder: "/in", Once: true, Until: time.Date(2026, 12, 28, 15, 0, 0, 0, zone)}},
		"Created routine #6.")

	base := func(more args) args {
		m := args{"title": "t", "prompt": "p"}
		for k, v := range more {
			m[k] = v
		}
		return m
	}
	long := func(n int) string { return strings.Repeat("a", n+1) }
	cron := "0 9 * * *"
	e.rejects(s,
		bad{"routine_create", args{"prompt": "p", "cron": cron}, "title is required"},
		bad{"routine_create", args{"title": "t", "cron": cron}, "exactly one of prompt and remind"},
		bad{"routine_create", base(args{"remind": "Call", "cron": cron}), "exactly one of prompt and remind"},
		bad{"routine_create", args{"title": "t", "remind": long(tools.MaxRemind), "cron": cron}, "remind is too long"},
		bad{"routine_create", args{"title": "t", "remind": "r", "watch_folder": "/in"}, "files looked at when they come, give prompt"},
		bad{"routine_create", args{"title": "t", "remind": "r", "cron": cron, "token_limit": 5}, "nothing is spent"},
		bad{"routine_create", args{"title": "t", "remind": "r", "cron": cron, "skip_after_minutes": 5}, "always shown once the app is open"},
		bad{"routine_create", base(args{"cron": cron, "watch_once": true}), "watch_once only goes with watch_folder"},
		bad{"routine_create", base(args{"at": "2026-12-28 09:00", "watch_until": "2026-12-28 15:00"}), "watch_until only goes with watch_folder"},
		bad{"routine_create", base(args{"watch_folder": "/in", "watch_until": "15:00"}), "watch_until must be a time like"},
		bad{"routine_create", base(args{"title": long(tools.MaxTitle), "cron": cron}), "title is too long"},
		bad{"routine_create", base(args{"prompt": long(tools.MaxPrompt), "cron": cron}), "prompt is too long"},
		bad{"routine_create", base(nil), "exactly one of cron, at, watch_folder"},
		bad{"routine_create", base(args{"cron": cron, "at": "2026-12-28 09:00"}), "exactly one of"},
		bad{"routine_create", base(args{"cron": "0 9 * *"}), "cron must have five fields"},
		bad{"routine_create", base(args{"cron": "0 0 9 * * *"}), "cron must have five fields"},
		bad{"routine_create", base(args{"cron": long(tools.MaxCron)}), "cron is too long"},
		bad{"routine_create", base(args{"at": "tomorrow"}), "at must be a time like 2026-12-25 09:00"},
		bad{"routine_create", base(args{"watch_folder": "in"}), "watch_folder must be an absolute path"},
		bad{"routine_create", base(args{"cron": cron, "watch_pattern": "*"}), "watch_pattern only goes with watch_folder"},
		bad{"routine_create", base(args{"watch_folder": "/in", "watch_pattern": "[a"}), "watch_pattern is not a valid"},
		bad{"routine_create", base(args{"cron": cron, "timezone": "Beijing"}), "timezone must be"},
		bad{"routine_create", base(args{"cron": cron, "token_limit": -1}), "token_limit must be"},
		bad{"routine_create", base(args{"cron": cron, "skip_after_minutes": -1}), "skip_after_minutes must be"},
	)
}

func TestRoutineList(t *testing.T) {
	e := newEnv(t)
	s := e.session(1)
	e.fake.routines = []tools.Routine{
		{ID: 2, RoutineSpec: tools.RoutineSpec{Title: "News", Prompt: "Sum up\nthe news", Trigger: tools.Trigger{Cron: "0 9 * * *"}, Timezone: "Asia/Shanghai"}, Next: friday},
		{ID: 3, RoutineSpec: tools.RoutineSpec{Title: "Call", Prompt: strings.Repeat("a", tools.ListExcerpt+1), Trigger: tools.Trigger{At: friday}}, Paused: true},
		{ID: 4, RoutineSpec: tools.RoutineSpec{Title: "Inbox", Prompt: "p", Trigger: tools.Trigger{Folder: "/in", Pattern: "*.pdf"}}},
		{ID: 5, RoutineSpec: tools.RoutineSpec{Title: "Rent", Remind: "Pay\nthe rent", Trigger: tools.Trigger{At: friday}}, Paused: true, Finished: true},
		{ID: 6, RoutineSpec: tools.RoutineSpec{Title: "Scan", Prompt: "p", Trigger: tools.Trigger{Folder: "/in", Once: true, Until: friday}}},
	}
	e.ok(s, "routine_list", args{}, "ListRoutines", tools.Caller{WhaleID: 1}, nil,
		"#2 News, cron 0 9 * * * (Asia/Shanghai), next Fri 2026-12-25 14:30. Told: Sum up the news\n"+
			"#3 Call, once at Fri 2026-12-25 14:30, paused. Told: "+strings.Repeat("a", tools.ListExcerpt)+" [cut]\n"+
			"#4 Inbox, when /in/*.pdf changes. Told: p\n"+
			"#5 Rent, once at Fri 2026-12-25 14:30, done. Reminds the user: Pay the rent\n"+
			"#6 Scan, when /in changes, once, until Fri 2026-12-25 14:30 at the latest. Told: p")
	e.fake.routines = nil
	e.ok(s, "routine_list", args{}, "ListRoutines", tools.Caller{WhaleID: 1}, nil, "You have no routines.")
}

func ptr[T any](v T) *T { return &v }

func TestRoutineUpdate(t *testing.T) {
	e := newEnv(t)
	s := e.kit(1)
	c := tools.Caller{WhaleID: 1}
	e.fake.routine = tools.Routine{ID: 2, Paused: true}
	e.ok(s, "routine_update", args{"id": 2, "paused": true},
		"UpdateRoutine", c, tools.RoutineChange{ID: 2, Paused: ptr(true)}, "Updated routine #2. It is paused.")
	e.fake.routine = tools.Routine{ID: 2, Next: friday}
	e.ok(s, "routine_update", args{"id": 2, "paused": false, "title": "T", "prompt": "P", "cron": "0 8 * * *",
		"timezone": "Asia/Shanghai", "token_limit": 0, "skip_after_minutes": 0},
		"UpdateRoutine", c, tools.RoutineChange{ID: 2, Paused: ptr(false), Title: ptr("T"), Prompt: ptr("P"),
			Trigger: &tools.Trigger{Cron: "0 8 * * *"}, Timezone: ptr("Asia/Shanghai"),
			TokenLimit: ptr(int64(0)), StaleAfter: ptr(time.Duration(0))},
		"Updated routine #2. Next run Fri 2026-12-25 14:30.")
	e.ok(s, "routine_update", args{"id": 2, "remind": "Call", "token_limit": 0},
		"UpdateRoutine", c, tools.RoutineChange{ID: 2, Remind: ptr("Call"), TokenLimit: ptr(int64(0))}, "Updated routine #2. Next run Fri 2026-12-25 14:30.")
	e.rejects(s,
		bad{"routine_update", args{"id": 2, "remind": "r", "prompt": "p"}, "at most one of prompt and remind"},
		bad{"routine_update", args{"id": 2, "remind": ""}, "remind is required"},
		bad{"routine_update", args{"id": 2, "remind": "r", "watch_folder": "/in"}, "remind goes with cron or at"},
		bad{"routine_update", args{"id": 2, "watch_once": true}, "watch_once only goes with watch_folder"},
		bad{"routine_update", args{"paused": true}, "id is required"},
		bad{"routine_update", args{"id": 2}, "nothing to change"},
		bad{"routine_update", args{"id": 2, "title": " "}, "title is required"},
		bad{"routine_update", args{"id": 2, "prompt": ""}, "prompt is required"},
		bad{"routine_update", args{"id": 2, "cron": "* *"}, "cron must have five fields"},
		bad{"routine_update", args{"id": 2, "cron": "0 8 * * *", "watch_folder": "/in"}, "at most one of"},
		bad{"routine_update", args{"id": 2, "watch_pattern": "*"}, "watch_pattern only goes with watch_folder"},
		bad{"routine_update", args{"id": 2, "timezone": "Local"}, "timezone must be"},
		bad{"routine_update", args{"id": 2, "token_limit": -5}, "token_limit must be"},
	)
}

func TestRoutineDeleteAndRunNow(t *testing.T) {
	e := newEnv(t)
	s := e.session(1)
	c := tools.Caller{WhaleID: 1}
	e.ok(s, "routine_delete", args{"id": 2}, "DeleteRoutine", c, int64(2), "Deleted routine #2.")
	e.ok(s, "routine_run_now", args{"id": 2}, "RunRoutine", c, int64(2),
		"Routine #2 is queued to run now. It runs on its own, do not wait for it.")
	e.rejects(s,
		bad{"routine_delete", args{}, "id is required"},
		bad{"routine_run_now", args{"id": -1}, "id must be"},
	)
}

func TestFollowUp(t *testing.T) {
	e := newEnv(t)
	s := e.kit(1)
	c := tools.Caller{WhaleID: 1}
	e.fake.routine = tools.Routine{ID: 7, Next: friday}
	e.ok(s, "follow_up", args{"title": "Reply", "at": "2026-12-28 09:00", "what": " See whether they wrote back "},
		"FollowUp", c, tools.FollowUp{Title: "Reply", What: "See whether they wrote back", At: time.Date(2026, 12, 28, 9, 0, 0, 0, zone)},
		"Set follow-up #7 for Fri 2026-12-25 14:30. You are woken then in this chat with what you wrote.")
	e.rejects(s,
		bad{"follow_up", args{"title": "t", "at": "2026-12-28 09:00"}, "what is required"},
		bad{"follow_up", args{"title": "t", "what": "w"}, "at"},
		bad{"follow_up", args{"title": "t", "what": "w", "at": "soon"}, "at"},
	)
}
