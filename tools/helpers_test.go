package tools_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/liustack/mywhale/tools"
)

var zone = time.FixedZone("CST", 8*3600)

// 2026-12-25 is a Friday.
var friday = time.Date(2026, 12, 25, 14, 30, 0, 0, zone)

type link struct {
	whale     int64
	set       tools.Set
	connected bool
}

type env struct {
	t    *testing.T
	fake *fake
	srv  *tools.Server
	url  string

	mu     sync.Mutex
	logged []string
	links  []link
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{t: t, fake: &fake{}}
	e.srv = tools.New(tools.Config{
		Backend:  e.fake,
		Location: zone,
		Log: func(err error) {
			e.mu.Lock()
			defer e.mu.Unlock()
			e.logged = append(e.logged, err.Error())
		},
		OnConnection: func(whale int64, set tools.Set, connected bool) {
			e.mu.Lock()
			defer e.mu.Unlock()
			e.links = append(e.links, link{whale, set, connected})
		},
	})
	hs := httptest.NewServer(e.srv)
	t.Cleanup(hs.Close)
	e.url = hs.URL
	return e
}

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	if b != "" {
		r.Header.Set("Authorization", "Bearer "+string(b))
	}
	return http.DefaultTransport.RoundTrip(r)
}

func (e *env) dial(token, version string) (*mcp.ClientSession, error) {
	return e.dialAt(e.url, token, version)
}

func (e *env) dialAt(url, token, version string) (*mcp.ClientSession, error) {
	c := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	return c.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:   url,
		HTTPClient: &http.Client{Transport: bearer(token)},
	}, &mcp.ClientSessionOptions{ProtocolVersion: version})
}

func (e *env) session(whale int64) *mcp.ClientSession { return e.at(e.url, whale) }

// task is a session of a long task of the whale.
func (e *env) task(whale int64) *mcp.ClientSession {
	return e.at(tools.URL(e.url, tools.ForTask, tools.Standing), whale)
}

// kit is a session with the tools that are loaded on demand.
func (e *env) kit(whale int64) *mcp.ClientSession { return e.at(tools.KitURL(e.url), whale) }

func (e *env) at(url string, whale int64) *mcp.ClientSession {
	e.t.Helper()
	s, err := e.dialAt(url, e.srv.Grant(whale), "")
	if err != nil {
		e.t.Fatalf("connect: %v", err)
	}
	e.t.Cleanup(func() { s.Close() })
	return s
}

func invoke(t *testing.T, s *mcp.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	var b strings.Builder
	for _, c := range res.Content {
		b.WriteString(c.(*mcp.TextContent).Text)
	}
	return b.String(), res.IsError
}

type args = map[string]any

// ok checks one good call: what reaches the backend and what the model reads.
func (e *env) ok(s *mcp.ClientSession, name string, in args, method string, caller tools.Caller, arg any, want string) {
	e.t.Helper()
	e.fake.calls = nil
	got, isErr := invoke(e.t, s, name, in)
	if isErr {
		e.t.Fatalf("%s: unexpected error %q", name, got)
	}
	if len(e.fake.calls) != 1 {
		e.t.Fatalf("%s: want one backend call, got %v", name, e.fake.calls)
	}
	if c := e.fake.calls[0]; c.Method != method || c.Caller != caller || !reflect.DeepEqual(c.Arg, arg) {
		e.t.Errorf("%s: backend got\n %s %+v %#v\nwant\n %s %+v %#v", name, c.Method, c.Caller, c.Arg, method, caller, arg)
	}
	if got != want {
		e.t.Errorf("%s: model reads\n%q\nwant\n%q", name, got, want)
	}
}

type bad struct {
	tool string
	in   args
	want string // part of the message
}

// rejects checks that a bad call is explained and never reaches the backend.
func (e *env) rejects(s *mcp.ClientSession, cases ...bad) {
	e.t.Helper()
	for _, c := range cases {
		e.fake.calls = nil
		got, isErr := invoke(e.t, s, c.tool, c.in)
		if !isErr || !strings.Contains(got, c.want) {
			e.t.Errorf("%s %v: got error=%v %q, want it to mention %q", c.tool, c.in, isErr, got, c.want)
		}
		if len(e.fake.calls) != 0 {
			e.t.Errorf("%s %v: reached the backend", c.tool, c.in)
		}
	}
}
