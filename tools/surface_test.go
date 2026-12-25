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

	"github.com/liustack/mywhale/tools"
)

var update = flag.Bool("update", false, "rewrite testdata/surface.json")

// Everything the model reads about the tools is a prompt. It is pinned here so
// that a change to it is made on purpose.
func TestPromptSurface(t *testing.T) {
	e := newEnv(t)
	s := e.session(1)
	list, err := s.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	type pinned struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Input       any    `json:"input"`
	}
	var all []pinned
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
		all = append(all, pinned{tool.Name, tool.Description, tool.InputSchema})
	}
	if got := tools.Names(); !slices.Equal(got, names) {
		t.Errorf("Names gives %v, served are %v", got, names)
	}
	want := []string{
		"folder_request", "history_read", "history_search", "memory_search", "memory_update", "memory_write", "present",
		"routine_create", "routine_delete", "routine_list", "routine_run_now", "routine_update",
		"skill_draft", "skill_list",
		"task_finish", "task_list", "task_progress", "task_start", "whale_ask", "whale_list", "whale_propose", "whale_take_on",
	}
	if !slices.Equal(names, want) {
		t.Errorf("tools %v\nwant %v", names, want)
	}
	instructions := s.InitializeResult().Instructions
	if len(instructions) > 32768 {
		t.Errorf("instructions are %d bytes, dsh takes 32768", len(instructions))
	}

	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	// The fingerprint is pinned with what it stands for: whoever changes the
	// tools gives every whale a new session.
	if again := newEnv(t).srv.Fingerprint(); again != e.srv.Fingerprint() {
		t.Error("two servers with the same tools have different fingerprints")
	}
	if err := enc.Encode(map[string]any{"fingerprint": e.srv.Fingerprint(), "instructions": strings.Split(instructions, "\n"), "tools": all}); err != nil {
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
				e.srv.Connected(1)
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
