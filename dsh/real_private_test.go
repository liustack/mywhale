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
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/liustack/mywhale/dsh"
	"github.com/liustack/mywhale/engine"
)

// fakeDeepSeek answers dsh in place of DeepSeek and keeps what it was sent.
type fakeDeepSeek struct {
	*httptest.Server
	mu   sync.Mutex
	sent []string
	// play, when set, answers a model call. It gets the text of the request.
	play func(w *modelReply, request string)
}

// modelReply writes the answer to one model call.
type modelReply struct {
	http.ResponseWriter
	begun bool
	next  int
}

func (m *modelReply) event(e string) {
	if !m.begun {
		m.begun = true
		m.Header().Set("Content-Type", "text/event-stream")
		m.event(`{"type":"message_start","message":{"id":"m","type":"message","role":"assistant","model":"deepseek-flash","content":[],"stop_reason":null,"usage":{"input_tokens":5,"output_tokens":1}}}`)
	}
	var kind struct{ Type string }
	json.Unmarshal([]byte(e), &kind)
	fmt.Fprintf(m, "event: %s\ndata: %s\n\n", kind.Type, e)
	m.ResponseWriter.(http.Flusher).Flush()
}

func (m *modelReply) block(start, delta string) {
	m.event(fmt.Sprintf(`{"type":"content_block_start","index":%d,"content_block":%s}`, m.next, start))
	m.event(fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":%s}`, m.next, delta))
	m.event(fmt.Sprintf(`{"type":"content_block_stop","index":%d}`, m.next))
	m.next++
}

func (m *modelReply) say(text string) {
	m.block(`{"type":"text","text":""}`, fmt.Sprintf(`{"type":"text_delta","text":%q}`, text))
}

func (m *modelReply) call(tool, args string) {
	m.block(fmt.Sprintf(`{"type":"tool_use","id":"call-%d-%s","name":%q,"input":{}}`, time.Now().UnixNano(), tool, tool),
		fmt.Sprintf(`{"type":"input_json_delta","partial_json":%q}`, args))
}

func (m *modelReply) end(reason string) {
	m.event(fmt.Sprintf(`{"type":"message_delta","delta":{"stop_reason":%q},"usage":{"output_tokens":2}}`, reason))
	m.event(`{"type":"message_stop"}`)
}

func (m *modelReply) refuse(status int, kind string) {
	m.WriteHeader(status)
	fmt.Fprintf(m, `{"type":"error","error":{"type":%q,"message":"made up"}}`, kind)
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
		m := &modelReply{ResponseWriter: w}
		if f.play != nil {
			f.play(m, string(body))
			return
		}
		m.say("你好")
		m.end("end_turn")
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

// fakeModel is the real dsh with a model we play ourselves. The login is made
// up, so nothing real is at stake and nothing is paid.
func fakeModel(t *testing.T, drop string) (*realDSH, *fakeDeepSeek) {
	t.Helper()
	r := realConfig(t)
	fake := newFakeDeepSeek(t)
	r.cfg.CredentialsFile = filepath.Join(filepath.Dir(r.cfg.DataDir), "fake.yaml")
	login := "version: 1\nrecords:\n  deepseek-account-platform/default:\n    kind: grant\n    payload:\n      version: 1\n      token: fake-token\n      issuer: " + fake.URL + "\n"
	if err := os.WriteFile(r.cfg.CredentialsFile, []byte(login), 0o600); err != nil {
		t.Fatal(err)
	}
	r.cfg.Launcher = redirected{to: fake.URL, drop: drop}
	// DeepSeek decides whether an account gets web_search. The fake one does not.
	r.cfg.Whales[0].Tools = []string{"bash", "job_list", "job_output", "job_kill", "read", "write", "ask_user_question", dsh.ToolPrefix + "memory_search"}
	return r, fake
}

// attached finds where dsh told the model that a file of the user is.
var attached = regexp.MustCompile(`/[^"\\\s<>]*/attachments/v1/files/[^"\\\s<>]*bill\.txt`)

// workAway has the model do a long task with the tools whose results name
// files: in its folder, by relative and by absolute path, and with a file the
// user sent. It gives what has to show up in the requests for that to have
// happened.
func workAway(t *testing.T, r *realDSH, c *dsh.Client, fake *fakeDeepSeek) []string {
	t.Helper()
	// As package engine lays it out.
	dir := filepath.Join(dsh.WorkDir(r.cfg.Whales[0].Home), "tasks", "1")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	written := filepath.Join(dir, "written.txt")
	args := func(kv map[string]string) string {
		data, err := json.Marshal(kv)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	step := 0 // the calls of one session come one after the other
	fake.play = func(w *modelReply, request string) {
		steps := []func(){
			func() {
				w.call("bash", args(map[string]string{"command": "pwd; echo made-by-bash > bash.txt; cat bash.txt; ls /no-such-place", "description": "x"}))
			},
			func() { w.call("write", args(map[string]string{"file_path": written, "content": "made-by-write"})) },
			func() { w.call("read", args(map[string]string{"file_path": written})) },
			func() { w.call("read", args(map[string]string{"file_path": attached.FindString(request)})) },
			func() { w.call("read", args(map[string]string{"file_path": "not-there.txt"})) },
		}
		if step == len(steps) {
			w.say("做完了")
			w.end("end_turn")
			return
		}
		steps[step]()
		step++
		w.end("tool_use")
	}
	s, err := c.NewSession(realContext(t), dsh.SessionOptions{Whale: r.cfg.Whales[0].ID, WorkDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	brief := engine.TaskText(engine.TaskBrief{ID: 1, Title: "整理发票", Brief: "把发票归好", Dir: dir, Home: dir}, time.UTC)
	id, err := s.Send(realContext(t), dsh.Prompt{Text: brief, Files: []dsh.File{{Name: "bill.txt", Data: []byte("sent-by-the-user")}}})
	if err != nil {
		t.Fatal(err)
	}
	if answer, end, _ := until(t, s, id); answer != "做完了" {
		t.Fatalf("answer = %q, %+v", answer, end)
	}
	return []string{"long task #1", dir, "made-by-bash", "made-by-write", "sent-by-the-user", "/attachments/v1/files/"}
}

// By default dsh tells the model where it is installed, which gives the user's
// name away. This looks at what really leaves the machine, for a chat and for a
// long task that uses tools. Everything of ours lies where cmd/mywhale puts it,
// below /Users/Shared. Uploads of session logs are not covered: dsh only makes
// them to deepseek.com itself.
func TestRealRequestsHoldNothingPrivate(t *testing.T) {
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	leaks := func(t *testing.T, drop string) []string {
		r, fake := fakeModel(t, drop)
		c := realStart(t, r.cfg)
		if answer, end, _ := say(t, realSession(t, c), "你好"); answer != "你好" {
			t.Fatalf("answer = %q, %+v", answer, end)
		}
		seen := workAway(t, r, c, fake)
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
		for _, what := range seen {
			if !slices.ContainsFunc(fake.sent, func(req string) bool { return strings.Contains(req, what) }) {
				t.Errorf("no request holds %q, the test looks in the wrong place", what)
			}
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
