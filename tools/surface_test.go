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
	surface := map[tools.Set][]pinned{}
	look := func(s *mcp.ClientSession, set tools.Set, want ...string) {
		t.Helper()
		list, err := s.ListTools(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, tool := range list.Tools {
			names = append(names, tool.Name)
			surface[set] = append(surface[set], pinned{tool.Name, tool.Description, tool.InputSchema})
		}
		if got := tools.Names(set); !slices.Equal(got, names) {
			t.Errorf("Names gives %v, served are %v", got, names)
		}
		if !slices.Equal(names, want) {
			t.Errorf("%s has the tools %v\nwant %v", set, names, want)
		}
	}
	s, kit := e.session(1), e.kit(2)
	look(s, tools.Standing,
		"folder_request", "history_read", "history_search", "memory_search", "memory_update", "memory_write", "present",
		"routine_delete", "routine_list", "routine_run_now", "skill_list",
		"task_continue", "task_finish", "task_list", "task_progress", "task_start", "whale_ask", "whale_list", "whale_take_on")
	look(kit, tools.OnDemand, "connector_offer", "goal_missed", "goal_reached", "goal_stuck", "page_check", "routine_create", "routine_propose", "routine_update", "skill_draft", "trash_put", "whale_propose")
	for _, tool := range surface[tools.OnDemand] {
		// Until it is loaded this is all there is of it.
		first, rest, _ := strings.Cut(tool.Description, "\n")
		if n := utf8.RuneCountInString(first); n > tools.MaxFirstLine || !strings.HasPrefix(first, "Use ") || rest == "" {
			t.Errorf("%s: the first line has %d characters and has to say in %d when to use it: %q", tool.Name, n, tools.MaxFirstLine, first)
		}
	}
	instructions := s.InitializeResult().Instructions
	if len(instructions) > 32768 {
		t.Errorf("instructions are %d bytes, dsh takes 32768", len(instructions))
	}
	if more := kit.InitializeResult().Instructions; more != "" {
		t.Errorf("the tools to load have instructions of their own, outside the fingerprint: %q", more)
	}

	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	// The fingerprint is pinned with what it stands for: whoever changes the
	// standing tools gives every whale a new session.
	if again := newEnv(t).srv.Fingerprint(); again != e.srv.Fingerprint() {
		t.Error("two servers with the same tools have different fingerprints")
	}
	if err := enc.Encode(map[string]any{
		"fingerprint": e.srv.Fingerprint(), "instructions": strings.Split(instructions, "\n"),
		"tools": surface[tools.Standing], "tools_on_demand": surface[tools.OnDemand],
	}); err != nil {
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
