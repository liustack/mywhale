package enginetest

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/liustack/mywhale/connector"
)

// Keys stands in for the keychain. The zero value is empty.
type Keys struct {
	mu     sync.Mutex
	keys   map[string]string
	locked bool
}

// Lock has the keychain give nothing out, or lets it again.
func (k *Keys) Lock(on bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.locked = on
}

func (k *Keys) Set(account, secret string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.keys == nil {
		k.keys = map[string]string{}
	}
	k.keys[account] = secret
	return nil
}

func (k *Keys) Get(account string) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.locked {
		return "", errors.New("the keychain is locked")
	}
	if s, ok := k.keys[account]; ok {
		return s, nil
	}
	return "", connector.ErrSecretNotFound
}

func (k *Keys) Delete(account string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, ok := k.keys[account]; !ok {
		return connector.ErrSecretNotFound
	}
	delete(k.keys, account)
	return nil
}

// All gives the secrets kept.
func (k *Keys) All() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Sorted(maps.Values(k.keys))
}

// Servers stands in for tool servers on the network. The zero value has none.
type Servers struct {
	mu    sync.Mutex
	all   map[string]http.Handler
	calls []string
}

var _ http.RoundTripper = (*Servers)(nil)

// Up starts a server with these tools at https://<name>.test/mcp, in place of
// one that is there. With a key it wants that as Authorization. A tool with look:
// in front of its name says that it changes nothing, one with keep: that it only
// adds, and only to what it keeps itself.
func (s *Servers) Up(name, key string, tools ...string) (url string) {
	srv := mcp.NewServer(&mcp.Implementation{Name: name, Version: "test"}, nil)
	for _, t := range tools {
		t, look := strings.CutPrefix(t, "look:")
		says := &mcp.ToolAnnotations{ReadOnlyHint: look}
		t, keep := strings.CutPrefix(t, "keep:")
		if keep {
			no := false
			says.DestructiveHint, says.OpenWorldHint = &no, &no
		}
		srv.AddTool(&mcp.Tool{Name: t, Description: "Does " + t, InputSchema: map[string]any{"type": "object"}, Annotations: says},
			func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				s.mu.Lock()
				defer s.mu.Unlock()
				s.calls = append(s.calls, name+" "+t+" "+string(req.Params.Arguments))
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: t + " done"}}}, nil
			})
	}
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.all == nil {
		s.all = map[string]http.Handler{}
	}
	s.all[name+".test"] = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if key != "" && r.Header.Get("Authorization") != key {
			http.Error(w, "wrong key "+r.Header.Get("Authorization"), http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	})
	return "https://" + name + ".test/mcp"
}

// Calls gives what the tools were called with since the last time, such as
// "ledger write {}".
func (s *Servers) Calls() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.calls
	s.calls = nil
	return out
}

// Down takes a server away.
func (s *Servers) Down(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.all, name+".test")
}

func (s *Servers) RoundTrip(r *http.Request) (*http.Response, error) {
	s.mu.Lock()
	h := s.all[r.URL.Host]
	s.mu.Unlock()
	if h == nil {
		return nil, errors.New("no server at " + r.URL.Host)
	}
	r = r.Clone(r.Context())
	if r.Body == nil {
		r.Body = http.NoBody
	}
	return serve(h, r), nil
}
