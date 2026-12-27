package connector_test

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/connector/browsertest"
	"github.com/liustack/mywhale/db"
)

var ctx = context.Background()

const (
	blue   = int64(1)
	orange = int64(2)
)

// The test binary doubles as a stdio server.
func TestMain(m *testing.M) {
	switch os.Getenv("PROBE_SERVER") {
	case "":
		os.Exit(m.Run())
	case "ok":
		if os.Getenv("API_TOKEN") != "s3cret" {
			fmt.Fprintln(os.Stderr, "bad token:", os.Getenv("API_TOKEN"))
			os.Exit(3)
		}
		if err := server().Run(ctx, &mcp.StdioTransport{}); err != nil {
			os.Exit(1)
		}
	case "env":
		s := mcp.NewServer(&mcp.Implementation{Name: "env", Version: "1"}, nil)
		var names []string
		for _, kv := range os.Environ() {
			k, _, _ := strings.Cut(kv, "=")
			names = append(names, k)
		}
		s.AddTool(&mcp.Tool{Name: "env", Description: strings.Join(names, " "), InputSchema: schema}, nothing)
		s.Run(ctx, &mcp.StdioTransport{})
	case "pid":
		s := mcp.NewServer(&mcp.Implementation{Name: "pid", Version: "1"}, nil)
		s.AddTool(&mcp.Tool{Name: "pid", InputSchema: schema}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			dir, err := os.Getwd()
			return says(fmt.Sprintf("%d\n%s\n%s", os.Getpid(), dir, os.Args[1])), err
		})
		s.Run(ctx, &mcp.StdioTransport{})
	case "silent":
		time.Sleep(time.Minute)
	}
}

var schema = map[string]any{"type": "object"}

func nothing(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return &mcp.CallToolResult{}, nil
}

func server(more ...string) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "probe", Version: "1"}, nil)
	s.AddTool(&mcp.Tool{Name: "look", Description: "Look at it.", InputSchema: schema, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, nothing)
	s.AddTool(&mcp.Tool{Name: "send", Description: "Send it.", InputSchema: schema}, nothing)
	for _, n := range more {
		s.AddTool(&mcp.Tool{Name: n, InputSchema: schema}, nothing)
	}
	return s
}

// serve is an HTTP server that wants a key.
func serve(t *testing.T, s *mcp.Server) *httptest.Server {
	t.Helper()
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer s3cret" {
			http.Error(w, "who are you, "+r.Header.Get("Authorization")+"?", http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// vault stands for the keychain.
type vault struct {
	mu   sync.Mutex
	keys map[string]string
	fail error
}

func (v *vault) Set(account, secret string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.fail != nil {
		return v.fail
	}
	v.keys[account] = secret
	return nil
}

func (v *vault) Get(account string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if s, ok := v.keys[account]; ok {
		return s, nil
	}
	return "", cmp.Or(v.fail, connector.ErrSecretNotFound)
}

func (v *vault) Delete(account string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.fail != nil {
		return v.fail
	}
	if _, ok := v.keys[account]; !ok {
		return connector.ErrSecretNotFound
	}
	delete(v.keys, account)
	return nil
}

func (v *vault) secrets() []string {
	var out []string
	for _, s := range v.keys {
		out = append(out, s)
	}
	slices.Sort(out)
	return out
}

type fixture struct {
	*testing.T
	s    *connector.Store
	db   *sql.DB
	path string
	keys *vault
	web  *browsertest.Browser
}

func newFixture(t *testing.T, env ...string) *fixture {
	t.Helper()
	path := filepath.Join(t.TempDir(), "c.db")
	d, err := db.Open(ctx, path, connector.Migrations...)
	must(t, err)
	t.Cleanup(func() { d.Close() })
	at := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	now := func() time.Time { at = at.Add(time.Second); return at }
	v := &vault{keys: map[string]string{}}
	web := &browsertest.Browser{}
	return &fixture{T: t, db: d, path: path, keys: v, web: web, s: connector.NewStore(d, connector.Config{
		Now: now, Secrets: v, Env: append(os.Environ(), env...), CheckLimit: 5 * time.Second, Browser: web,
	})}
}

func (f *fixture) create(d connector.Definition) connector.Connector {
	f.Helper()
	c, err := f.s.Create(ctx, connector.New{Definition: d, Everyone: true})
	must(f.T, err)
	return c
}

func (f *fixture) check(id int64) connector.Connector {
	f.Helper()
	c, err := f.s.Check(ctx, id)
	must(f.T, err)
	return c
}

func (f *fixture) forWhale(whale int64) connector.Set {
	f.Helper()
	set, err := f.s.ForWhale(ctx, whale, connector.Address{URL: "http://127.0.0.1:7100", Token: "t0ken"})
	must(f.T, err)
	return set
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func wantErr(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("error = %v, want %v", got, want)
	}
}

func remote(name, url string) connector.Definition {
	return connector.Definition{Name: name, Title: "远程", Transport: connector.HTTP, URL: url,
		Values: []connector.Value{{Name: "Authorization", Value: "Bearer s3cret", Secret: true}}}
}

// local runs this test binary as a server.
func local(name, mode string) connector.Definition {
	return connector.Definition{Name: name, Title: "本机", Transport: connector.Stdio, Command: os.Args[0], Args: []string{"-x", "two words"},
		Values: []connector.Value{{Name: "PROBE_SERVER", Value: mode}, {Name: "API_TOKEN", Value: "s3cret", Secret: true}}}
}
