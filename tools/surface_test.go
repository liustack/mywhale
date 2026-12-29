package tools_test

import (
	"context"
	"encoding/json"
	"flag"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/liustack/mywhale/tools"
)

var update = flag.Bool("update", false, "rewrite testdata/surface.json")

// Everything the model reads about the tools is a prompt. It is pinned here so
// that a change to it is made on purpose.
func TestPromptSurface(t *testing.T) {
	e := newEnv(t)
	type pinned struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Input       any    `json:"input"`
	}
	type side struct {
		Fingerprint   string   `json:"fingerprint"`
		Instructions  []string `json:"instructions"`
		Tools         []pinned `json:"tools"`
		ToolsOnDemand []pinned `json:"tools_on_demand"`
	}
	look := func(s *mcp.ClientSession, k tools.Whom, set tools.Set, want ...string) []pinned {
		t.Helper()
		list, err := s.ListTools(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		var out []pinned
		for _, tool := range list.Tools {
			names = append(names, tool.Name)
			out = append(out, pinned{tool.Name, tool.Description, tool.InputSchema})
		}
		if got := tools.For(k, set); !slices.Equal(got, names) {
			t.Errorf("For gives %v, served are %v", got, names)
		}
		if !slices.Equal(names, want) {
			t.Errorf("%d %s has the tools %v\nwant %v", k, set, names, want)
		}
		for _, tool := range out {
			if set != tools.OnDemand {
				break
			}
			// Until it is loaded this is all there is of it.
			first, rest, _ := strings.Cut(tool.Description, "\n")
			if n := utf8.RuneCountInString(first); n > tools.MaxFirstLine || !strings.HasPrefix(first, "Use ") || rest == "" {
				t.Errorf("%s: the first line has %d characters and has to say in %d when to use it: %q", tool.Name, n, tools.MaxFirstLine, first)
			}
		}
		return out
	}
	both := []string{"folder_request", "history_read", "history_search", "memory_search", "present", "whale_ask", "whale_list"}
	chat, task := e.session(1), e.at(tools.URL(e.url, tools.ForTask, tools.Standing), 2)
	surface := map[string]side{}
	for name, x := range map[string]struct {
		k                tools.Whom
		s, kit           *mcp.ClientSession
		standing, onCall []string
	}{
		"chat": {tools.ForChat, chat, e.kit(3),
			append(slices.Clone(both), "memory_update", "memory_write", "routine_delete", "routine_list", "routine_run_now", "stay_quiet", "task_answer", "task_continue", "task_list", "task_start", "whale_take_on"),
			[]string{"connector_offer", "follow_up", "goal_missed", "goal_reached", "goal_stuck", "page_check", "routine_create", "routine_propose", "routine_update", "task_stop", "trash_put", "whale_propose"}},
		"task": {tools.ForTask, task, e.at(tools.URL(e.url, tools.ForTask, tools.OnDemand), 4),
			append(slices.Clone(both), "task_finish", "task_progress"),
			[]string{"connector_offer", "page_check", "trash_put"}},
	} {
		slices.Sort(x.standing)
		v := side{Fingerprint: e.srv.Fingerprint(x.k), Instructions: strings.Split(x.s.InitializeResult().Instructions, "\n")}
		v.Tools = look(x.s, x.k, tools.Standing, x.standing...)
		v.ToolsOnDemand = look(x.kit, x.k, tools.OnDemand, x.onCall...)
		if n := len(x.s.InitializeResult().Instructions); n > 32768 {
			t.Errorf("%s: instructions are %d bytes, dsh takes 32768", name, n)
		}
		if more := x.kit.InitializeResult().Instructions; more != "" {
			t.Errorf("%s: the tools to load have instructions of their own, outside the fingerprint: %q", name, more)
		}
		// The fingerprint is pinned with what it stands for: whoever changes the
		// standing tools gives every whale a new session.
		if again := newEnv(t).srv.Fingerprint(x.k); again != v.Fingerprint {
			t.Errorf("%s: two servers with the same tools have different fingerprints", name)
		}
		surface[name] = v
	}

	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(surface); err != nil {
		t.Fatal(err)
	}
	const file = "testdata/surface.json"
	if *update {
		if err := os.WriteFile(file, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	old, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(old) != b.String() {
		t.Errorf("what the model reads changed. You are changing a prompt: read it as a model that has never seen the app, " +
			"then run go test ./tools -run TestPromptSurface -update and review the diff.")
	}
}

func TestHundredCallsAtOnce(t *testing.T) {
	e := newEnv(t)
	one, two := e.session(1), e.session(2)
	e.fake.calls = nil
	var wg sync.WaitGroup
	for i := range 100 {
		wg.Go(func() {
			s := one
			if i%2 == 1 {
				s = two
			}
			switch i % 10 {
			case 0:
				e.srv.Connected(1, tools.Standing)
				if _, err := s.ListTools(context.Background(), nil); err != nil {
					t.Error(err)
				}
				invoke(t, s, "task_list", args{})
			case 1:
				e.srv.Disconnect(2)
				invoke(t, s, "whale_list", args{})
			default:
				// The query says which whale asked.
				q := "1"
				if i%2 == 1 {
					q = "2"
				}
				invoke(t, s, "memory_search", args{"query": q})
			}
		})
	}
	wg.Wait()
	if len(e.fake.calls) != 100 {
		t.Fatalf("%d calls reached the backend", len(e.fake.calls))
	}
	for _, c := range e.fake.calls {
		if q, ok := c.Arg.(tools.MemoryQuery); ok && q.Query != []string{"", "1", "2"}[c.Caller.WhaleID] {
			t.Errorf("whale %d was given the call of whale %s", c.Caller.WhaleID, q.Query)
		}
	}
}
