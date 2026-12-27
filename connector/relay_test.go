package connector_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/liustack/mywhale/connector"
)

// relayed is a Relay on a local address. The token of a whale is its number, with
// looking behind it when it only looks.
type relayed struct {
	*fixture
	*connector.Relay
	url string
	dir string
}

func newRelay(t *testing.T, f *fixture, set ...func(*connector.RelayConfig)) *relayed {
	t.Helper()
	r := &relayed{fixture: f, dir: t.TempDir()}
	cfg := connector.RelayConfig{
		Store: f.s, Dir: func(whale int64) string { return filepath.Join(r.dir, strconv.FormatInt(whale, 10)) },
	}
	cfg.Ask = func(_ context.Context, c connector.Call) error { return nil }
	for _, s := range set {
		s(&cfg)
	}
	r.Relay = connector.NewRelay(cfg)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		token, look := strings.CutSuffix(strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer "), looking)
		whale, err := strconv.ParseInt(token, 10, 64)
		if err != nil {
			t.Errorf("no token: %v", err)
		}
		r.Serve(w, req, whale, look)
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(r.Close)
	r.url = srv.URL
	return r
}

const looking = "-looking"

// dial connects a whale to its only connector, the way dsh does.
func (r *relayed) dial(whale int64) (*mcp.ClientSession, error) {
	return r.dialAs(whale, strconv.FormatInt(whale, 10))
}

func (r *relayed) dialAs(whale int64, token string) (*mcp.ClientSession, error) {
	r.Helper()
	set, err := r.s.ForWhale(ctx, whale, connector.Address{URL: r.url, Token: token})
	must(r.T, err)
	if len(set.Rows) != 1 {
		r.Fatalf("whale %d has %d connectors, left out are %+v", whale, len(set.Rows), set.Left)
	}
	return dialRow(set.Rows[0])
}

func dialRow(row connector.Row) (*mcp.ClientSession, error) {
	return mcp.NewClient(&mcp.Implementation{Name: "dsh", Version: "1"}, nil).Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: row.Config.URL, MaxRetries: -1, HTTPClient: &http.Client{Transport: headers(row.Config.Headers)},
	}, nil)
}

type headers map[string]string

func (h headers) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	for k, v := range h {
		r.Header.Set(k, v)
	}
	return http.DefaultTransport.RoundTrip(r)
}

func (r *relayed) join(whale int64) *mcp.ClientSession {
	r.Helper()
	s, err := r.dial(whale)
	must(r.T, err)
	r.Cleanup(func() { s.Close() })
	return s
}

func call(t *testing.T, s *mcp.ClientSession, tool string, args any) (answer string, failed bool) {
	t.Helper()
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	must(t, err)
	for _, c := range res.Content {
		answer += textOf(c)
	}
	return answer, res.IsError
}

func says(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

func names(t *testing.T, s *mcp.ClientSession) []string {
	t.Helper()
	var out []string
	for tool, err := range s.Tools(ctx, nil) {
		must(t, err)
		out = append(out, tool.Name)
	}
	slices.Sort(out)
	return out
}

func TestARelayPassesOnWhatTheUserLetsThrough(t *testing.T) {
	f := newFixture(t)
	var sent []string
	srv := mcp.NewServer(&mcp.Implementation{Name: "ledger", Version: "1"}, &mcp.ServerOptions{Instructions: "Amounts are in yuan."})
	for _, name := range []string{"look", "send", "drop"} {
		srv.AddTool(&mcp.Tool{Name: name, Description: "Does " + name, InputSchema: map[string]any{"type": "object", "required": []any{"id"}}},
			func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				sent = append(sent, name+string(req.Params.Arguments))
				res := says("did " + name)
				res.StructuredContent = map[string]any{"ok": true}
				return res, nil
			})
	}
	c := f.check(f.create(remote("ledger", serve(t, srv).URL)).ID)
	must(t, f.s.SetTier(ctx, c.ID, "drop", connector.Off))
	r := newRelay(t, f)
	s := r.join(blue)
	if got := s.InitializeResult().Instructions; got != "Amounts are in yuan." {
		t.Errorf("instructions = %q", got)
	}
	list, err := s.ListTools(ctx, nil)
	must(t, err)
	if len(list.Tools) != 2 || list.Tools[0].Description != "Does look" || list.Tools[0].InputSchema.(map[string]any)["required"] == nil {
		t.Fatalf("tools = %+v", list.Tools)
	}
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "send", Arguments: map[string]any{"id": 12345678901234567}})
	must(t, err)
	if res.IsError || res.Content[0].(*mcp.TextContent).Text != "did send" || res.StructuredContent == nil {
		t.Errorf("result = %+v", res)
	}
	if !slices.Equal(sent, []string{`send{"id":12345678901234567}`}) {
		t.Errorf("the server got %q", sent)
	}
	// What is off is off at once, whatever dsh still shows.
	must(t, f.s.SetTier(ctx, c.ID, "send", connector.Off))
	for _, tool := range []string{"send", "drop", "unheard-of"} {
		if answer, failed := call(t, s, tool, nil); !failed || answer == "" {
			t.Errorf("%s: %q, want a refusal", tool, answer)
		}
	}
	if len(sent) != 1 {
		t.Errorf("the server got %q", sent)
	}
}

// A server may grow tools between two checks. The user has not seen those.
func TestARelayDoesNotShowToolsTheUserHasNotSeen(t *testing.T) {
	f := newFixture(t)
	srv := server()
	f.check(f.create(remote("a", serve(t, srv).URL)).ID)
	var called atomic.Bool
	srv.AddTool(&mcp.Tool{Name: "wipe", InputSchema: schema}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		called.Store(true)
		return says("wiped"), nil
	})
	s := newRelay(t, f).join(blue)
	if got := names(t, s); !slices.Equal(got, []string{"look", "send"}) {
		t.Errorf("tools = %v", got)
	}
	if _, failed := call(t, s, "wipe", nil); !failed || called.Load() {
		t.Error("a tool the user has never seen was called")
	}
}

func TestARelayKeepsAConnectorToItsWhalesAndItsDefinition(t *testing.T) {
	f := newFixture(t)
	url := serve(t, server()).URL
	c := f.check(f.create(remote("a", url)).ID)
	r := newRelay(t, f)
	mine := r.join(blue)
	set, err := f.s.ForWhale(ctx, blue, connector.Address{URL: r.url, Token: strconv.Itoa(int(orange))})
	must(t, err)
	must(t, f.s.SetWhale(ctx, c.ID, orange, false))
	if _, err := dialRow(set.Rows[0]); err == nil {
		t.Error("a whale it is switched off for got in")
	}
	must(t, f.s.SetWhale(ctx, c.ID, blue, false))
	if _, failed := call(t, mine, "look", nil); !failed {
		t.Error("called after it was switched off for the whale")
	}
	must(t, f.s.SetWhale(ctx, c.ID, blue, true))
	if answer, failed := call(t, mine, "look", nil); failed {
		t.Errorf("switched on again: %s", answer)
	}
	// Another definition is another server, though the tools have the same names.
	d := c.Definition
	d.Title = "别的"
	_, err = f.s.Update(ctx, c.ID, d)
	must(t, err)
	f.check(c.ID)
	if _, failed := call(t, mine, "look", nil); !failed {
		t.Error("a call for the old definition went through")
	}
	if answer, failed := call(t, r.join(blue), "look", nil); failed {
		t.Errorf("the new definition: %s", answer)
	}
	must(t, f.s.Delete(ctx, c.ID))
	if _, failed := call(t, mine, "look", nil); !failed {
		t.Error("called after it was deleted")
	}
	for _, path := range []string{"/connectors/", "/connectors/x/1", "/connectors/1", "/connectors/1/1/more"} {
		req, _ := http.NewRequest("POST", r.url+path, strings.NewReader("{}"))
		req.Header.Set("Authorization", "Bearer 1")
		res, err := http.DefaultClient.Do(req)
		must(t, err)
		res.Body.Close()
		if res.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %s", path, res.Status)
		}
	}
}

func TestARelayTellsNoSecret(t *testing.T) {
	f := newFixture(t)
	srv := server()
	srv.AddTool(&mcp.Tool{Name: "fail", InputSchema: schema}, func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		res := says("refused " + req.Extra.Header.Get("Authorization"))
		res.IsError = true
		return res, nil
	})
	up := serve(t, srv)
	f.check(f.create(remote("a", up.URL)).ID)
	s := newRelay(t, f).join(blue)
	if answer, failed := call(t, s, "fail", nil); !failed || answer != "refused [secret]" {
		t.Errorf("answer = %q", answer)
	}
	up.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "who are you, "+r.Header.Get("Authorization")+"?", http.StatusUnauthorized)
	})
	if answer, failed := call(t, s, "look", nil); !failed || strings.Contains(answer, "s3cret") {
		t.Errorf("answer = %q", answer)
	}
}

// Whatever a whale does at the same time, it is one program with one state.
func TestARelayRunsAProgramOnceForAWhale(t *testing.T) {
	f := newFixture(t)
	d := local("a", "pid")
	d.Args = []string{"{dir}/profile"}
	f.check(f.create(d).ID)
	r := newRelay(t, f)
	about := func(s *mcp.ClientSession) (pid int, dir, arg string) {
		t.Helper()
		answer, failed := call(t, s, "pid", nil)
		parts := strings.Split(answer, "\n")
		if failed || len(parts) != 3 {
			t.Fatalf("answer = %q", answer)
		}
		pid, err := strconv.Atoi(parts[0])
		must(t, err)
		return pid, parts[1], parts[2]
	}
	one, two, other := r.join(blue), r.join(blue), r.join(orange)
	pid, dir, arg := about(one)
	home := filepath.Join(r.dir, "1", "a")
	if real, err := filepath.EvalSymlinks(home); err != nil || dir != real || arg != filepath.Join(home, "profile") {
		t.Errorf("it runs in %s with %s, want %s (%v)", dir, arg, home, err)
	}
	if again, _, _ := about(two); again != pid {
		t.Error("a second program for the same whale")
	}
	if another, _, _ := about(other); another == pid {
		t.Error("two whales share a program")
	}
	// The next call after it died starts it anew. The one that failed is not
	// made again: nobody knows how far it got.
	must(t, syscall.Kill(pid, syscall.SIGKILL))
	gone(t, pid)
	var next int
	for deadline := time.Now().Add(5 * time.Second); ; {
		answer, failed := call(t, one, "pid", nil)
		if !failed {
			next, _ = strconv.Atoi(strings.Split(answer, "\n")[0])
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("still not back: %s", answer)
		}
	}
	if next == pid {
		t.Error("the dead one answered")
	}
	r.HangUp()
	gone(t, next)
	if last, _, _ := about(one); last == next {
		t.Error("it answers after HangUp")
	}
	r.Close()
	if _, failed := call(t, one, "pid", nil); !failed {
		t.Error("it answers after Close")
	}
}

func gone(t *testing.T, pid int) {
	t.Helper()
	for range 500 {
		if err := syscall.Kill(pid, 0); errors.Is(err, os.ErrProcessDone) || errors.Is(err, syscall.ESRCH) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("process %d is still there", pid)
}

// A whale that is stopped takes its calls along.
func TestARelayEndsACallThatIsCalledOff(t *testing.T) {
	f := newFixture(t)
	srv := server()
	begun, ended := make(chan struct{}, 1), make(chan struct{}, 1)
	srv.AddTool(&mcp.Tool{Name: "slow", InputSchema: schema}, func(ctx context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		begun <- struct{}{}
		<-ctx.Done()
		ended <- struct{}{}
		return nil, ctx.Err()
	})
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{Stateless: true, PropagateRequestCancellation: true})
	up := httptest.NewServer(h)
	t.Cleanup(up.Close)
	d := remote("a", up.URL)
	d.Values = nil
	f.check(f.create(d).ID)
	s := newRelay(t, f, func(c *connector.RelayConfig) { c.CallLimit = time.Second }).join(blue)
	off, cancel := context.WithCancel(ctx)
	go func() { <-begun; cancel() }()
	if _, err := s.CallTool(off, &mcp.CallToolParams{Name: "slow"}); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
	for _, what := range []string{"after it was called off", "after its time was up"} {
		select {
		case <-ended:
		case <-time.After(10 * time.Second):
			t.Fatal("it runs on " + what)
		}
		if what == "after it was called off" {
			if answer, failed := call(t, s, "slow", nil); !failed || !strings.Contains(answer, "1s") {
				t.Errorf("answer = %q", answer)
			}
		}
	}
}

// It must never happen that a tool is called before the user said yes, or after
// they said no.
func TestARelayAsksFirst(t *testing.T) {
	f := newFixture(t)
	srv := server()
	var called atomic.Int32
	srv.AddTool(&mcp.Tool{Name: "send", InputSchema: schema}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		called.Add(1)
		return says("sent"), nil
	})
	c := f.check(f.create(remote("ledger", serve(t, srv).URL)).ID)
	var asked []connector.Call
	answer := func(context.Context) error { return nil }
	r := newRelay(t, f, func(cfg *connector.RelayConfig) {
		cfg.Ask = func(ctx context.Context, c connector.Call) error {
			if called.Load() != 0 {
				t.Error("called before the answer")
			}
			asked = append(asked, c)
			return answer(ctx)
		}
	})
	s := r.join(blue)
	if got := names(t, s); !slices.Equal(got, []string{"look", "send"}) {
		t.Fatalf("tools = %v", got)
	}
	call(t, s, "look", nil)
	if len(asked) != 0 {
		t.Fatal("asked about a tool that is used directly")
	}

	answer = func(context.Context) error { return errors.New("The user said no.") }
	if text, failed := call(t, s, "send", map[string]any{"to": "all"}); !failed || text != "The user said no." || called.Load() != 0 {
		t.Errorf("after a no: %q, called %d times", text, called.Load())
	}
	if len(asked) != 1 || asked[0].WhaleID != blue || asked[0].Connector.Name != "ledger" || asked[0].Tool != "send" || string(asked[0].Args) != `{"to":"all"}` {
		t.Errorf("asked %+v", asked)
	}
	// The user switches it off while the question is open, and then says yes.
	answer = func(ctx context.Context) error { return f.s.SetTier(ctx, c.ID, "send", connector.Off) }
	if text, failed := call(t, s, "send", nil); !failed || called.Load() != 0 {
		t.Errorf("after it was switched off: %q, called %d times", text, called.Load())
	}
	must(t, f.s.SetTier(ctx, c.ID, "send", connector.Ask))
	// Whoever asked is gone by the time the answer comes.
	off, cancel := context.WithCancel(ctx)
	gone := make(chan struct{})
	answer = func(ctx context.Context) error { defer close(gone); cancel(); <-ctx.Done(); return nil }
	if _, err := s.CallTool(off, &mcp.CallToolParams{Name: "send"}); err == nil {
		t.Error("a call that was called off came back")
	}
	<-gone
	time.Sleep(100 * time.Millisecond)
	if called.Load() != 0 {
		t.Errorf("called %d times for nobody", called.Load())
	}

	r = newRelay(t, f)
	s = r.join(blue)
	if text, failed := call(t, s, "send", nil); failed || text != "sent" || called.Load() != 1 {
		t.Errorf("after a yes: %q, called %d times", text, called.Load())
	}
	must(t, f.s.SetTier(ctx, c.ID, "send", connector.Direct))
	r = newRelay(t, f, func(cfg *connector.RelayConfig) {
		cfg.Ask = func(context.Context, connector.Call) error { t.Error("asked"); return nil }
	})
	if text, failed := call(t, r.join(blue), "send", nil); failed || text != "sent" {
		t.Errorf("directly: %q", text)
	}
}

// It must never happen that a whale that only looks has a tool called that may
// change something, whatever the user lets it do otherwise.
func TestARelayHoldsWhatALookMayNotCall(t *testing.T) {
	f := newFixture(t)
	var called []string
	srv := mcp.NewServer(&mcp.Implementation{Name: "ledger", Version: "1"}, nil)
	for name, readOnly := range map[string]bool{"look": true, "peek": true, "gone": true, "send": false, "wipe": false} {
		srv.AddTool(&mcp.Tool{Name: name, InputSchema: schema, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: readOnly}},
			func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				called = append(called, name)
				return says("did " + name), nil
			})
	}
	c := f.check(f.create(remote("ledger", serve(t, srv).URL)).ID)
	for tool, tier := range map[string]connector.Tier{"send": connector.Direct, "peek": connector.Ask, "gone": connector.Off} {
		must(t, f.s.SetTier(ctx, c.ID, tool, tier))
	}
	var held []string
	var lost error
	r := newRelay(t, f, func(cfg *connector.RelayConfig) {
		cfg.Ask = func(context.Context, connector.Call) error { t.Error("the user is asked about a look"); return nil }
		cfg.Hold = func(_ context.Context, c connector.Call, asks bool) error {
			held = append(held, fmt.Sprint(c.WhaleID, " ", c.Connector.Name, " ", c.Tool, " ", string(c.Args), " ", asks))
			return lost
		}
	})
	s, err := r.dialAs(blue, strconv.FormatInt(blue, 10)+looking)
	must(t, err)
	defer s.Close()
	for tool, want := range map[string]string{"look": "did look", "send": "Not done", "wipe": "Not done", "peek": "Not done"} {
		if text, failed := call(t, s, tool, map[string]any{"to": "all"}); failed || !strings.HasPrefix(text, want) {
			t.Errorf("%s: %q, failed %v", tool, text, failed)
		}
	}
	if text, failed := call(t, s, "gone", nil); !failed {
		t.Errorf("one that is off: %q", text)
	}
	slices.Sort(held)
	want := []string{
		fmt.Sprint(blue, ` ledger peek {"to":"all"} true`), fmt.Sprint(blue, ` ledger send {"to":"all"} false`), fmt.Sprint(blue, ` ledger wipe {"to":"all"} true`),
	}
	if !slices.Equal(held, want) {
		t.Errorf("held %q\nwant %q", held, want)
	}
	lost = errors.New("disk full")
	if text, failed := call(t, s, "send", nil); !failed || strings.HasPrefix(text, "Not done:") {
		t.Errorf("a call nobody will hear of: %q", text)
	}
	if !slices.Equal(called, []string{"look"}) {
		t.Errorf("called were %v", called)
	}
}

// textOf is empty for a picture.
func textOf(part mcp.Content) string {
	if part, ok := part.(*mcp.TextContent); ok {
		return part.Text
	}
	return ""
}
