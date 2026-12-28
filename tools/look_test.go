package tools_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/liustack/mywhale/tools"
)

// looks gives a session of a whale that only looks, with each set of tools.
func (e *env) looks(whale int64) map[tools.Set]*mcp.ClientSession {
	e.t.Helper()
	token := e.srv.GrantLook(whale)
	out := map[tools.Set]*mcp.ClientSession{}
	for set, url := range map[tools.Set]string{tools.Standing: e.url, tools.OnDemand: tools.KitURL(e.url)} {
		s, err := e.dialAt(url, token, "")
		if err != nil {
			e.t.Fatalf("connect: %v", err)
		}
		e.t.Cleanup(func() { s.Close() })
		out[set] = s
	}
	return out
}

func served(t *testing.T, s *mcp.ClientSession) []string {
	t.Helper()
	list, err := s.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
	}
	return names
}

// passes are the tools of ours that change nothing. A new tool is not among them
// until somebody has decided so, here and in the package.
var passes = map[string]args{
	"memory_search": {"query": "x"}, "history_search": {"query": "x"}, "history_read": {"id": 1},
	"task_list": {}, "routine_list": {}, "whale_list": {}, "skill_list": {},
	"connector_offer": {"which": "calendar"},
}

// It must never happen that a whale that only looks changes anything with a tool
// of ours, whichever it calls.
func TestALookReachesNothingThatChanges(t *testing.T) {
	e := newEnv(t)
	for set, s := range e.looks(1) {
		for _, name := range served(t, s) {
			e.fake.calls = nil
			in := passes[name]
			if name == tools.WouldDo {
				in = args{"kind": "other", "what": "x"}
			}
			answer, failed := invoke(t, s, name, in)
			var reached []string
			for _, c := range e.fake.calls {
				if c.Method != "Hold" {
					reached = append(reached, c.Method)
				}
				if !c.Caller.Look || c.Caller.WhaleID != 1 {
					t.Errorf("%s of %s: the backend hears of %+v", name, set, c.Caller)
				}
			}
			if _, may := passes[name]; may {
				if len(reached) != 1 || failed {
					t.Errorf("%s only looks, and gave %q", name, answer)
				}
			} else if len(reached) > 0 || !strings.Contains(answer, "trial run") {
				// Held before anything else looks at the call.
				t.Errorf("%s was done: %v, %q", name, reached, answer)
			}
		}
	}
}

func TestALookIsToldWhatWasNotDone(t *testing.T) {
	e := newEnv(t)
	s := e.looks(1)
	const not = "Not done: this is a trial run"
	for _, c := range []struct {
		set    tools.Set
		tool   string
		in     args
		held   bool
		asks   bool
		answer string
	}{
		{tools.Standing, "whale_ask", args{"whale_id": 2, "message": "x"}, true, false, not},
		{tools.OnDemand, "trash_put", args{"paths": []string{"/tmp/a"}}, true, false, not},
		{tools.Standing, "folder_request", args{"path": "/tmp", "reason": "x"}, true, true, not},
		{tools.Standing, "would_do", args{"kind": "command", "what": "git push"}, true, false, not},
		// About the trial itself, which has its own end.
		{tools.Standing, "task_progress", args{"task_id": 1, "note": "x"}, false, false, "trial run"},
		{tools.Standing, "task_finish", args{"task_id": 1, "summary": "x", "evidence": []any{}}, false, false, "last message"},
		// What no long task can do is no part of what would have happened.
		{tools.Standing, "task_start", args{"title": "x", "brief": "x"}, false, false, "long task"},
		{tools.Standing, "memory_write", args{"kind": "fact", "content": "x"}, false, false, "long task"},
		{tools.Standing, "memory_update", args{"id": 1, "action": "delete"}, false, false, "long task"},
		{tools.OnDemand, "routine_create", args{"title": "x", "prompt": "x", "cron": "0 9 * * *"}, false, false, "long task"},
		{tools.OnDemand, "routine_propose", args{"title": "x", "prompt": "x", "cron": "0 9 * * *"}, false, false, "long task"},
	} {
		e.fake.calls = nil
		answer, _ := invoke(t, s[c.set], c.tool, c.in)
		if !strings.Contains(answer, c.answer) {
			t.Errorf("%s answers %q", c.tool, answer)
		}
		if !c.held {
			if len(e.fake.calls) != 0 {
				t.Errorf("%s: %+v", c.tool, e.fake.calls)
			}
			continue
		}
		if len(e.fake.calls) != 1 || e.fake.calls[0].Method != "Hold" {
			t.Errorf("%s: %+v", c.tool, e.fake.calls)
			continue
		}
		if h := e.fake.calls[0].Arg.(tools.Held); h.Tool != c.tool || h.Asks != c.asks || len(h.Args) == 0 {
			t.Errorf("%s is noted as %+v", c.tool, h)
		}
	}
	if answer, failed := invoke(t, s[tools.Standing], "would_do", args{"kind": "email", "what": "x"}); !failed || !strings.Contains(answer, "kind must be one of") {
		t.Errorf("a kind there is not: %q", answer)
	}
	// Without a note nobody would know of it, so the whale is not told to go on.
	e.fake.err = errors.New("disk full")
	if answer, failed := invoke(t, s[tools.Standing], "whale_ask", args{"whale_id": 2, "message": "x"}); !failed || strings.Contains(answer, not) {
		t.Errorf("a note that was lost: %q", answer)
	}
}

func TestOnlyALookHasWouldDo(t *testing.T) {
	e := newEnv(t)
	look := e.looks(1)[tools.Standing]
	s := e.session(1)
	if names := served(t, s); slices.Contains(names, tools.WouldDo) || slices.Contains(tools.Names(tools.Standing), tools.WouldDo) {
		t.Error("every whale is shown would_do")
	}
	if !slices.Contains(served(t, look), tools.WouldDo) {
		t.Error("a look is not shown would_do")
	}
	if answer, failed := invoke(t, s, tools.WouldDo, args{"kind": "command", "what": "ls"}); !failed || len(e.fake.calls) != 0 {
		t.Errorf("would_do outside a trial: %q, %v", answer, e.fake.calls)
	}
	// Both sessions of a whale go on side by side, and go together.
	if !e.srv.Connected(1, tools.Standing) || !e.srv.LookConnected(1, tools.Standing) || e.srv.LookConnected(1, tools.OnDemand) {
		t.Error("the two of a whale are not told apart")
	}
	e.srv.Grant(1)
	if !e.srv.LookConnected(1, tools.Standing) {
		t.Error("a new token for the whale ends its look")
	}
	e.srv.Disconnect(1)
	if e.srv.LookConnected(1, tools.Standing) {
		t.Error("a look is there without dsh")
	}
	token := e.srv.GrantLook(3)
	e.srv.Revoke(3)
	if code, _ := post(t, e.url, "Bearer "+token); code != 401 {
		t.Errorf("a look outlives its whale: %d", code)
	}
}
