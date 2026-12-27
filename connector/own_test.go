package connector_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/liustack/mywhale/connector"
)

// ours has a fixture whose Calendar is a server that says who calls.
func ours(t *testing.T, more ...string) *fixture {
	t.Helper()
	f := newFixture(t)
	f.own(func(key string, whale int64) (*mcp.Server, error) {
		s := server(more...)
		s.AddTool(&mcp.Tool{Name: "who", InputSchema: schema, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return says(key + " " + string(rune('0'+whale))), nil
		})
		return s, nil
	})
	return f
}

func (f *fixture) own(own func(string, int64) (*mcp.Server, error)) {
	f.s = connector.NewStore(f.db, connector.Config{Now: time.Now, Secrets: f.keys, Own: own})
}

func TestARelayCallsWhatTheApplicationHasItself(t *testing.T) {
	f := ours(t)
	c, err := f.s.AddBuiltin(ctx, connector.Calendar, true)
	must(t, err)
	if c = f.check(c.ID); !c.Ready() || c.Name != "mac-calendar" || len(c.Tools) != 3 {
		t.Fatalf("the check gave %+v", c)
	}
	asked := 0
	r := newRelay(t, f, func(cfg *connector.RelayConfig) {
		cfg.Ask = func(context.Context, connector.Call) error { asked++; return errors.New("no") }
	})
	for whale, want := range map[int64]string{blue: "mac-calendar 1", orange: "mac-calendar 2"} {
		s := r.join(whale)
		// The line stays open after the time to connect is over.
		for range 2 {
			if got, failed := call(t, s, "who", nil); failed || got != want {
				t.Errorf("whale %d got %q", whale, got)
			}
		}
	}
	if _, failed := call(t, r.join(blue), "send", nil); !failed || asked != 1 {
		t.Errorf("asked %d times about a tool that changes something", asked)
	}
	if left, err := os.ReadDir(r.dir); err != nil || len(left) != 0 {
		t.Errorf("it has folders: %v, %v", left, err)
	}
}

func TestANewVersionOfOursIsSeenAfterACheck(t *testing.T) {
	f := ours(t)
	c, err := f.s.AddBuiltin(ctx, connector.Reminders, true)
	must(t, err)
	f.check(c.ID)
	must(t, f.s.SetTier(ctx, c.ID, "look", connector.Off))
	f.own(func(string, int64) (*mcp.Server, error) { return server("extra"), nil })
	if set := f.check(c.ID).Tools; len(set) != 3 || set[0].Name != "extra" || set[1].Tier != connector.Off {
		t.Errorf("tools are %+v", set)
	}
	f.own(func(string, int64) (*mcp.Server, error) { return nil, errors.New("not in this one") })
	if c := f.check(c.ID); c.Ready() || c.Problem != "not in this one" {
		t.Errorf("it is %+v", c)
	}
	f.own(nil)
	if c := f.check(c.ID); !strings.Contains(c.Problem, "no mac-reminders") {
		t.Errorf("it is %+v", c)
	}
}

func TestNobodyElseMakesOneOfOurs(t *testing.T) {
	f := ours(t)
	d := connector.Definition{Name: "mine", Title: "Mine", Transport: connector.Own}
	_, err := f.s.Create(ctx, connector.New{Definition: d})
	wantErr(t, err, connector.ErrDefinition)
	c := f.create(remote("notes", "https://example.com/mcp"))
	_, err = f.s.Update(ctx, c.ID, d)
	wantErr(t, err, connector.ErrDefinition)
}
