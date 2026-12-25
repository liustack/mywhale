//go:build dsh

package dshtest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/liustack/mywhale/dsh"
)

// Model answers the real dsh in place of DeepSeek and keeps what it was sent.
// The login is made up, so nothing real is at stake and nothing is paid.
type Model struct {
	*httptest.Server
	// Play, when set, answers a model call. It gets the text of the request. Set
	// it while no call can come.
	Play func(w *Reply, request string)

	mu   sync.Mutex
	sent []string
}

// NewModel starts one that says 你好 to everything.
func NewModel(t *testing.T) *Model {
	m := &Model{}
	m.Server = httptest.NewServer(m)
	t.Cleanup(m.Close)
	return m
}

// Sent is every request so far: the first line, the headers, the body.
func (m *Model) Sent() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.sent)
}

// Login writes a credentials file that dsh takes with Launcher.
func (m *Model) Login(file string) error {
	return os.WriteFile(file, []byte("version: 1\nrecords:\n  deepseek-account-platform/default:\n    kind: grant\n    payload:\n      version: 1\n      token: fake-token\n      issuer: "+m.URL+"\n"), 0o600)
}

// Launcher runs dsh with our patch as it is, except that everything meant for
// DeepSeek goes to m. It leaves out the row of the patch with the ID drop.
func (m *Model) Launcher(drop string) dsh.Launcher { return redirected{to: m.URL, drop: drop} }

func (m *Model) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	m.mu.Lock()
	m.sent = append(m.sent, r.Method+" "+r.URL.String()+"\n"+fmt.Sprint(r.Header)+"\n"+string(body))
	m.mu.Unlock()
	switch {
	case strings.Contains(r.URL.Path, "/models"):
		io.WriteString(w, `{"data":[{"id":"deepseek-flash","output_modalities":["text"],"api_capabilities":{"anthropic_messages":{"system_prompt_update":"in-history"}}}]}`)
	case strings.Contains(r.URL.Path, "messages"):
		a := &Reply{ResponseWriter: w}
		if m.Play != nil {
			m.Play(a, string(body))
			return
		}
		a.Say("你好")
		a.End("end_turn")
	default:
		io.WriteString(w, `{}`)
	}
}

// Reply writes the answer to one model call.
type Reply struct {
	http.ResponseWriter
	begun bool
	next  int
}

func (r *Reply) event(e string) {
	if !r.begun {
		r.begun = true
		r.Header().Set("Content-Type", "text/event-stream")
		r.event(`{"type":"message_start","message":{"id":"m","type":"message","role":"assistant","model":"deepseek-flash","content":[],"stop_reason":null,"usage":{"input_tokens":5,"output_tokens":1}}}`)
	}
	var kind struct{ Type string }
	json.Unmarshal([]byte(e), &kind)
	fmt.Fprintf(r, "event: %s\ndata: %s\n\n", kind.Type, e)
	r.ResponseWriter.(http.Flusher).Flush()
}

func (r *Reply) block(start, delta string) {
	r.event(fmt.Sprintf(`{"type":"content_block_start","index":%d,"content_block":%s}`, r.next, start))
	r.event(fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":%s}`, r.next, delta))
	r.event(fmt.Sprintf(`{"type":"content_block_stop","index":%d}`, r.next))
	r.next++
}

func (r *Reply) Say(text string) {
	r.block(`{"type":"text","text":""}`, fmt.Sprintf(`{"type":"text_delta","text":%q}`, text))
}

// Call has the model call a tool, by the name dsh shows it.
func (r *Reply) Call(tool, args string) {
	r.block(fmt.Sprintf(`{"type":"tool_use","id":"call-%d-%s","name":%q,"input":{}}`, time.Now().UnixNano(), tool, tool),
		fmt.Sprintf(`{"type":"input_json_delta","partial_json":%q}`, args))
}

// End ends the reply: tool_use after calls, else end_turn.
func (r *Reply) End(reason string) {
	r.event(fmt.Sprintf(`{"type":"message_delta","delta":{"stop_reason":%q},"usage":{"output_tokens":2}}`, reason))
	r.event(`{"type":"message_stop"}`)
}

// Refuse answers with an error instead.
func (r *Reply) Refuse(status int, kind string) {
	r.WriteHeader(status)
	fmt.Fprintf(r, `{"type":"error","error":{"type":%q,"message":"made up"}}`, kind)
}

type redirected struct {
	dsh.Exec
	to   string
	drop string
}

func (l redirected) Launch(ctx context.Context, c dsh.Config, patchFile string) (dsh.Process, error) {
	data, err := os.ReadFile(patchFile)
	if err != nil {
		return nil, err
	}
	var rows []map[string]any
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, err
	}
	out := []map[string]any{
		{"id": "deepseek-account", "config": map[string]any{
			"platformOrigin": l.to, "harnessOrigin": l.to, "inferenceOrigin": l.to, "allowLoopbackHttp": true, "logoutMaxRetries": 0,
		}},
		{"id": "llm-deepseek-account", "config": map[string]any{"baseURL": l.to}},
	}
	for _, r := range rows {
		if r["id"] != l.drop || l.drop == "" {
			out = append(out, r)
		}
	}
	if data, err = json.Marshal(out); err != nil {
		return nil, err
	}
	if err := os.WriteFile(patchFile, data, 0o600); err != nil {
		return nil, err
	}
	return l.Exec.Launch(ctx, c, patchFile)
}
