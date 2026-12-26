package tools_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/liustack/mywhale/tools"
)

func post(t *testing.T, url, auth string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest("POST", url, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(body)
}

func TestBadTokensGet401(t *testing.T) {
	e := newEnv(t)
	revoked := e.srv.Grant(1)
	e.srv.Revoke(1)
	replaced := e.srv.Grant(2)
	current := e.srv.Grant(2)
	for name, auth := range map[string]string{
		"missing": "", "wrong": "Bearer nope", "no scheme": current,
		"revoked": "Bearer " + revoked, "replaced": "Bearer " + replaced,
	} {
		if code, body := post(t, e.url, auth); code != 401 || body != "" {
			t.Errorf("%s: got %d %q, want 401 and nothing else", name, code, body)
		}
	}
	if code, _ := post(t, e.url, "Bearer "+current); code != 200 {
		t.Errorf("current token: got %d", code)
	}
}

func TestEachTokenIsItsOwnWhale(t *testing.T) {
	e := newEnv(t)
	one, two := e.session(1), e.session(2)
	for _, c := range []struct {
		s     int64
		whale int64
	}{{1, 1}, {2, 2}, {1, 1}} {
		s := one
		if c.s == 2 {
			s = two
		}
		e.fake.calls = nil
		invoke(t, s, "memory_search", args{"query": "x"})
		if got := e.fake.calls[0].Caller; got != (tools.Caller{WhaleID: c.whale}) {
			t.Errorf("session of whale %d reached the backend as %+v", c.whale, got)
		}
	}
}

func TestStartListensOnLoopback(t *testing.T) {
	e := newEnv(t)
	url, err := e.srv.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer e.srv.Close()
	if !strings.HasPrefix(url, "http://127.0.0.1:") {
		t.Fatalf("url %q", url)
	}
	e.url = url
	e.session(1)
}

// dsh prefers 2026-07-28 and may fall back to older versions.
func TestProtocolVersionsAndConnection(t *testing.T) {
	for _, version := range []string{"2026-07-28", "2025-11-25", "2025-06-18"} {
		t.Run(version, func(t *testing.T) {
			e := newEnv(t)
			s, err := e.dial(e.srv.Grant(7), version)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if got := s.InitializeResult().ProtocolVersion; got != version {
				t.Errorf("negotiated %s", got)
			}
			if !strings.Contains(s.InitializeResult().Instructions, "history_search") {
				t.Errorf("instructions %q", s.InitializeResult().Instructions)
			}
			if e.srv.Connected(7, tools.Standing) || len(e.links) != 0 {
				t.Fatal("connected before the tools were listed")
			}
			if _, err := s.ListTools(context.Background(), nil); err != nil {
				t.Fatal(err)
			}
			if !e.srv.Connected(7, tools.Standing) || e.srv.Connected(8, tools.Standing) {
				t.Errorf("Connected(7)=%v Connected(8)=%v", e.srv.Connected(7, tools.Standing), e.srv.Connected(8, tools.Standing))
			}
			if want := []link{{7, tools.Standing, true}}; !slices.Equal(e.links, want) {
				t.Errorf("notified %v, want %v", e.links, want)
			}
		})
	}
}

func TestConnectionEnds(t *testing.T) {
	e := newEnv(t)
	tokens := map[int64]string{}
	list := func(whale int64) {
		if tokens[whale] == "" {
			tokens[whale] = e.srv.Grant(whale)
		}
		s, err := e.dial(tokens[whale], "")
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		if _, err := s.ListTools(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
	}
	list(1)
	list(1) // no second notice
	e.srv.Disconnect(1)
	e.srv.Disconnect(1)
	list(1) // the token is still good
	e.srv.Revoke(1)
	list(2)
	e.srv.Grant(2) // a new token means the old client is gone
	list(3)
	e.srv.Close()
	const set = tools.Standing
	want := []link{{1, set, true}, {1, set, false}, {1, set, true}, {1, set, false}, {2, set, true}, {2, set, false}, {3, set, true}, {3, set, false}}
	if !slices.Equal(e.links, want) {
		t.Errorf("notified %v\nwant %v", e.links, want)
	}
	if e.srv.Connected(3, tools.Standing) {
		t.Error("still connected after Close")
	}
}

// A whale that has listed the tools of one server has not listed those of the
// other: each is told of on its own.
func TestTheTwoServersConnectOnTheirOwn(t *testing.T) {
	e := newEnv(t)
	token := e.srv.Grant(1)
	list := func(url string) {
		t.Helper()
		s, err := e.dialAt(url, token, "")
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		if _, err := s.ListTools(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
	}
	list(e.url)
	if !e.srv.Connected(1, tools.Standing) || e.srv.Connected(1, tools.OnDemand) {
		t.Error("the tools to load count as there before they were listed")
	}
	list(tools.KitURL(e.url))
	if !e.srv.Connected(1, tools.OnDemand) {
		t.Error("the tools to load were listed and do not count as there")
	}
	e.srv.Disconnect(1)
	want := []link{{1, tools.Standing, true}, {1, tools.OnDemand, true}, {1, tools.Standing, false}, {1, tools.OnDemand, false}}
	if !slices.Equal(e.links, want) {
		t.Errorf("notified %v\nwant %v", e.links, want)
	}
	if code, body := post(t, tools.KitURL(e.url), "Bearer nope"); code != 401 || body != "" {
		t.Errorf("a wrong token: %d %q", code, body)
	}
}

func TestRefusalReachesTheModelAsIs(t *testing.T) {
	e := newEnv(t)
	e.fake.err = fmt.Errorf("memory: %w", tools.Refusal("常驻记忆已用 5800/6000 字，先合并旧的再写"))
	got, isErr := invoke(t, e.session(1), "memory_write", args{"kind": "fact", "content": "x"})
	if !isErr || got != "常驻记忆已用 5800/6000 字，先合并旧的再写" {
		t.Errorf("got error=%v %q", isErr, got)
	}
	if len(e.logged) != 0 {
		t.Errorf("a refusal is not a fault, logged %v", e.logged)
	}
}

func TestInternalErrorsStayInside(t *testing.T) {
	e := newEnv(t)
	e.fake.err = errors.New("sql: no such column secret_path")
	token := e.srv.Grant(3)
	s, err := e.dial(token, "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, isErr := invoke(t, s, "memory_search", args{"query": "x"})
	if !isErr || !strings.HasPrefix(got, "Internal error") || strings.Contains(got, "secret") {
		t.Errorf("got error=%v %q", isErr, got)
	}
	if len(e.logged) != 1 || !strings.Contains(e.logged[0], "secret_path") ||
		!strings.Contains(e.logged[0], "memory_search") || !strings.Contains(e.logged[0], "whale 3") {
		t.Errorf("logged %q", e.logged)
	}
	if strings.Contains(e.logged[0], token) {
		t.Error("token in the log")
	}
}
