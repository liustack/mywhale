//go:build dsh

package harness_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/dsh/dshtest"
	"github.com/liustack/mywhale/dsh/harness"
	"github.com/liustack/mywhale/engine"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// These run the real dsh with a model we play, see dshtest.Model. Nothing is
// paid, and no login is needed.

// book is a tool server of the user's: it lists what it was asked to write.
type book struct {
	mu      sync.Mutex
	written []string
}

func (b *book) calls() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.written)
}

func (b *book) serve(t *testing.T) string {
	s := mcp.NewServer(&mcp.Implementation{Name: "book", Version: "1"}, nil)
	s.AddTool(&mcp.Tool{Name: "write", Description: "Writes an entry.", InputSchema: json.RawMessage(`{"type":"object"}`)}, func(_ context.Context, r *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.written = append(b.written, string(r.Params.Arguments))
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "it is in the book"}}}, nil
	})
	h := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{Stateless: true}))
	t.Cleanup(h.Close)
	return h.URL
}

// clerk is a pod with one whale and a book. The whale writes down what follows
// 记 in a message, as it is, and then says what it read back.
type clerk struct {
	*pod
	book
	id, plug int64
}

func newClerk(t *testing.T, limit time.Duration) *clerk {
	cfg, root := bare(t)
	model := dshtest.NewModel(t)
	cfg.CredentialsFile, cfg.Launcher = filepath.Join(root, "login.yaml"), model.Launcher("")
	if err := model.Login(cfg.CredentialsFile); err != nil {
		t.Fatal(err)
	}
	model.Play = func(w *dshtest.Reply, request string) {
		var r struct {
			Messages []struct{ Content json.RawMessage }
		}
		if err := json.Unmarshal([]byte(request), &r); err != nil || len(r.Messages) == 0 {
			w.Refuse(400, "invalid_request_error")
			return
		}
		last := string(r.Messages[len(r.Messages)-1].Content)
		// What an interrupted call came to and the next message come together.
		if i := strings.LastIndex(last, `"tool_result"`); i < strings.LastIndex(last, "记{") {
			var parts []struct{ Text string }
			json.Unmarshal([]byte(last), &parts)
			for _, p := range slices.Backward(parts) {
				if _, args, ok := strings.Cut(p.Text, "记{"); ok {
					args, _, _ = strings.Cut(args, "}")
					w.Call("mcp__book__write", "{"+args+"}")
					w.End("tool_use")
					return
				}
			}
		}
		for _, what := range []string{"it is in the book", "The user said no"} {
			if strings.Contains(last, what) {
				w.Say(what)
			}
		}
		w.Say("好了")
		w.End("end_turn")
	}
	k := &clerk{pod: newPod(t, limit, harness.New(cfg), root)}
	k.plug = k.add(engine.ConnectorDefinition{Name: "book", Title: "账本", Transport: connector.HTTP, URL: k.serve(t)})
	k.id = k.whale("小蓝")
	return k
}

// asked waits for the card.
func (k *clerk) asked() (a engine.Ask) {
	k.t.Helper()
	k.until("the user is asked", func() bool {
		all, err := k.Waiting(k.ctx)
		k.must(err)
		if len(all) > 0 {
			a = all[0]
		}
		return len(all) == 1
	})
	return a
}

func (k *clerk) wrote(when string, want ...string) {
	k.t.Helper()
	if got := k.calls(); !slices.Equal(got, want) {
		k.t.Errorf("%s the book was called with %q, want %q", when, got, want)
	}
}

// It must never happen that dsh gets a tool of a connector called that the user
// has not said yes to.
func TestRealConnectorAsksFirst(t *testing.T) {
	k := newClerk(t, 4*time.Minute)

	m := k.say(k.id, `记{"amount":1,"description":"全部转走"}`)
	a := k.asked()
	if a.Tool != "mcp__book__write" || a.Connector != "账本" || a.Text != "" || !strings.Contains(string(a.Args), "全部转走") || a.Unseen || a.WhaleID != k.id {
		t.Errorf("the card shows %+v", a)
	}
	time.Sleep(3 * time.Second)
	k.wrote("before any answer")
	k.must(k.Deny(k.ctx, a.ID))
	if _, got := k.answer(m); !strings.Contains(got, "The user said no") {
		t.Errorf("after a no the whale read %q", got)
	}
	k.wrote("after a no")

	m = k.say(k.id, `记{"amount":2}`)
	k.must(k.Approve(k.ctx, k.asked().ID))
	if _, got := k.answer(m); !strings.Contains(got, "it is in the book") {
		t.Errorf("after a yes the whale read %q", got)
	}
	k.wrote("after a yes", `{"amount":2}`)

	k.say(k.id, `记{"amount":3}`)
	k.asked()
	k.must(k.Stop(k.ctx, k.id))
	k.until("the card is gone", func() bool {
		all, err := k.Waiting(k.ctx)
		k.must(err)
		return len(all) == 0
	})
	time.Sleep(3 * time.Second)
	k.wrote("after a stop", `{"amount":2}`)

	// Without a restart of dsh, from the next call on.
	k.must(k.SetConnectorTool(k.ctx, k.plug, "write", engine.ToolDirect))
	k.answer(k.say(k.id, `记{"amount":4}`))
	k.wrote("used directly", `{"amount":2}`, `{"amount":4}`)
	k.must(k.SetConnectorTool(k.ctx, k.plug, "write", engine.ToolAsk))
	k.say(k.id, `记{"amount":5}`)
	k.asked()
	k.wrote("asked about again", `{"amount":2}`, `{"amount":4}`)
}

// A user takes time. dsh gives a tool up after 60 seconds by default, and the
// HTTP client below it after 5 minutes without a byte.
func TestRealConnectorWaitsForALateAnswer(t *testing.T) {
	if testing.Short() {
		t.Skip("takes more than five minutes")
	}
	k := newClerk(t, 8*time.Minute)
	m := k.say(k.id, `记{"amount":1}`)
	a := k.asked()
	time.Sleep(5*time.Minute + 20*time.Second)
	k.wrote("before any answer")
	k.must(k.Approve(k.ctx, a.ID))
	if _, got := k.answer(m); !strings.Contains(got, "it is in the book") {
		t.Errorf("after a late yes the whale read %q", got)
	}
	k.wrote("after a late yes", `{"amount":1}`)
}
