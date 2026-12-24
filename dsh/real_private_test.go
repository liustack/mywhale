//go:build dsh

package dsh_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/liustack/mywhale/dsh"
)

// fakeDeepSeek answers dsh in place of DeepSeek and keeps what it was sent.
type fakeDeepSeek struct {
	*httptest.Server
	mu   sync.Mutex
	sent []string
}

func newFakeDeepSeek(t *testing.T) *fakeDeepSeek {
	f := &fakeDeepSeek{}
	f.Server = httptest.NewServer(f)
	t.Cleanup(f.Close)
	return f
}

func (f *fakeDeepSeek) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.sent = append(f.sent, r.Method+" "+r.URL.String()+"\n"+fmt.Sprint(r.Header)+"\n"+string(body))
	f.mu.Unlock()
	switch {
	case strings.Contains(r.URL.Path, "/models"):
		io.WriteString(w, `{"data":[{"id":"deepseek-flash","output_modalities":["text"],"api_capabilities":{"anthropic_messages":{"system_prompt_update":"in-history"}}}]}`)
	case strings.Contains(r.URL.Path, "messages"):
		w.Header().Set("Content-Type", "text/event-stream")
		for _, e := range []string{
			`{"type":"message_start","message":{"id":"m","type":"message","role":"assistant","model":"deepseek-flash","content":[],"stop_reason":null,"usage":{"input_tokens":5,"output_tokens":1}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"你好"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}`,
			`{"type":"message_stop"}`,
		} {
			var kind struct{ Type string }
			json.Unmarshal([]byte(e), &kind)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind.Type, e)
		}
	default:
		io.WriteString(w, `{}`)
	}
}

// redirected runs dsh with our patch as it is, except that everything meant for
// DeepSeek goes to a fake one. keep drops rows of the patch by ID.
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

// By default dsh tells the model where it is installed, which gives the user's
// name away. This looks at what really leaves the machine. Uploads of session
// logs are not covered: dsh only makes them to deepseek.com itself.
func TestRealRequestsHoldNothingPrivate(t *testing.T) {
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	leaks := func(t *testing.T, drop string) []string {
		r := realConfig(t)
		fake := newFakeDeepSeek(t)
		// Made up, so nothing real is at stake.
		r.cfg.CredentialsFile = filepath.Join(filepath.Dir(r.cfg.DataDir), "fake.yaml")
		if err := os.WriteFile(r.cfg.CredentialsFile, []byte("version: 1\nrecords:\n  deepseek-account-platform/default:\n    kind: grant\n    payload:\n      version: 1\n      token: fake-token\n      issuer: "+fake.URL+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		r.cfg.Launcher = redirected{to: fake.URL, drop: drop}
		// DeepSeek decides whether an account gets web_search. The fake one does not.
		r.cfg.Whales[0].Tools = []string{"bash", "read", "write", dsh.ToolPrefix + "memory_search"}
		c := realStart(t, r.cfg)
		if answer, end, _ := say(t, realSession(t, c), "你好"); answer != "你好" {
			t.Fatalf("answer = %q, %+v", answer, end)
		}
		c.Close(context.Background())
		fake.mu.Lock()
		defer fake.mu.Unlock()
		var found []string
		asked := false
		for _, req := range fake.sent {
			asked = asked || strings.Contains(req, "你是小蓝")
			for _, private := range []string{me.Username, me.HomeDir, r.cfg.Command[1], "dsh_session_log", toolToken} {
				if i := strings.Index(req, private); i >= 0 {
					found = append(found, private+" in "+req[max(0, i-80):min(len(req), i+80)])
				}
			}
		}
		if !asked {
			t.Fatal("no request with the persona was seen, the test looks in the wrong place")
		}
		return found
	}
	for _, l := range leaks(t, "") {
		t.Errorf("dsh sent %s", l)
	}
	// The test has to be able to find a leak.
	if len(leaks(t, "harness-dev-context")) == 0 {
		t.Error("with harness-dev-context on nothing was found, so the test proves nothing")
	}
}
