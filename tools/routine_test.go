package tools_test

import (
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/tools"
)

// The fake time zone has the name CST, which is not an IANA name, so these
// results show it as it is.
func TestRoutineCreate(t *testing.T) {
	e := newEnv(t)
	s := e.session(1)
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
		bad{"routine_create", args{"title": "t", "cron": cron}, "prompt is required"},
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
	}
	e.ok(s, "routine_list", args{}, "ListRoutines", tools.Caller{WhaleID: 1}, nil,
		"#2 News, cron 0 9 * * * (Asia/Shanghai), next Fri 2026-12-25 14:30. Told: Sum up the news\n"+
			"#3 Call, once at Fri 2026-12-25 14:30, paused. Told: "+strings.Repeat("a", tools.ListExcerpt)+" [cut]\n"+
			"#4 Inbox, when /in/*.pdf changes. Told: p")
	e.fake.routines = nil
	e.ok(s, "routine_list", args{}, "ListRoutines", tools.Caller{WhaleID: 1}, nil, "You have no routines.")
}

func ptr[T any](v T) *T { return &v }

func TestRoutineUpdate(t *testing.T) {
	e := newEnv(t)
	s := e.session(1)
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
	e.rejects(s,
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
