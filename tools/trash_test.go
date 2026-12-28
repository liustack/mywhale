package tools_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/liustack/mywhale/tools"
)

func TestTrashPut(t *testing.T) {
	e := newEnv(t)
	s := e.kit(1)
	two := args{"paths": []string{"/a/old.png", "/b/new.txt"}, "task_id": 3}
	e.fake.trashed = []tools.Trashed{{Path: "/a/old.png", As: "old 2.png"}, {Path: "/b/new.txt", As: "new.txt"}}
	e.ok(s, "trash_put", two, "Trash", tools.Caller{WhaleID: 1, TaskID: 3}, []string{"/a/old.png", "/b/new.txt"},
		"In the Trash now, 2 of 2. The app has seen them there, and your commands cannot look into the Trash:\n- /a/old.png, called old 2.png there\n- /b/new.txt, called new.txt there")

	many := make([]string, tools.MaxFiles+1)
	for i := range many {
		many[i] = "/a"
	}
	e.rejects(s,
		bad{"trash_put", args{}, "paths is required"},
		bad{"trash_put", args{"paths": []string{}}, "paths is required"},
		bad{"trash_put", args{"paths": many}, "at most"},
		bad{"trash_put", args{"paths": []string{"old.png"}}, "must be an absolute path"},
	)
}

// Each path is told apart, and nothing sends the whale back to rm.
func TestTrashPutTellsWhatWasNotMoved(t *testing.T) {
	e := newEnv(t)
	s := e.kit(1)
	in := args{"paths": []string{"/a/old.png", "/b/new.txt"}}
	e.fake.trashed = []tools.Trashed{{Path: "/a/old.png", As: "old.png"}, {Path: "/b/new.txt", Why: "you may not write there."}}
	answer, refused := invoke(t, s, "trash_put", in)
	const rest = "\nDo not use rm on these instead, nor any other way to delete them. Tell the user what was not moved and why."
	if want := "In the Trash now, 1 of 2. The app has seen them there, and your commands cannot look into the Trash:\n- /a/old.png, called old.png there\nNOT moved, 1 of 2:\n- /b/new.txt: you may not write there." + rest; refused || answer != want {
		t.Errorf("refused %v, %q, want %q", refused, answer, want)
	}

	e.fake.trashed[0] = tools.Trashed{Path: "/a/old.png", Why: "there is nothing at this path."}
	answer, refused = invoke(t, s, "trash_put", in)
	if !refused || strings.Contains(answer, "In the Trash") || !strings.Contains(answer, "/a/old.png: there is nothing") || !strings.HasSuffix(answer, rest) {
		t.Errorf("refused %v, %q", refused, answer)
	}

	e.fake.err = errors.New("disk full")
	if answer, refused = invoke(t, s, "trash_put", in); !refused || strings.Contains(answer, "In the Trash") {
		t.Errorf("refused %v, %q", refused, answer)
	}
}

// The user may take hours to answer. Node.js, which dsh runs on, gives up after
// five minutes on an answer that has not begun, and not on a stream that is kept
// alive.
func TestAnOnDemandToolMayWaitForTheUser(t *testing.T) {
	e := newEnv(t)
	e.fake.trashed = []tools.Trashed{{Path: "/a", As: "a"}}
	req, err := http.NewRequest("POST", tools.KitURL(e.url), strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"trash_put","arguments":{"paths":["/a"]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", "Bearer "+e.srv.Grant(1))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if got := res.Header.Get("Content-Type"); res.StatusCode != 200 || !strings.HasPrefix(got, "text/event-stream") {
		t.Errorf("it answers %d with %q, want a stream", res.StatusCode, got)
	}
}

// Nobody goes on waiting for the user about a call that dsh gave up.
func TestAnOnDemandCallEndsWithWhoeverMadeIt(t *testing.T) {
	e := newEnv(t)
	s := e.kit(1)
	began, over := make(chan struct{}), make(chan error, 1)
	e.fake.trash = func(ctx context.Context) error {
		close(began)
		<-ctx.Done()
		over <- ctx.Err()
		return ctx.Err()
	}
	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		<-began
		cancel()
	}()
	if _, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "trash_put", Arguments: args{"paths": []string{"/a"}}}); err == nil {
		t.Error("the call was answered")
	}
	if err := <-over; !errors.Is(err, context.Canceled) {
		t.Errorf("the tool heard %v", err)
	}
}
