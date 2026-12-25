//go:build dsh

package dsh_test

import (
	"context"
	"encoding/json"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/dsh"
	"github.com/liustack/mywhale/dsh/dshtest"
	"github.com/liustack/mywhale/engine"
)

// fakeModel is the real dsh with a model we play ourselves. The login is made
// up, so nothing real is at stake and nothing is paid.
func fakeModel(t *testing.T, drop string) (*realDSH, *dshtest.Model) {
	t.Helper()
	r := bareConfig(t)
	fake := dshtest.NewModel(t)
	r.cfg.CredentialsFile = filepath.Join(filepath.Dir(r.cfg.DataDir), "fake.yaml")
	if err := fake.Login(r.cfg.CredentialsFile); err != nil {
		t.Fatal(err)
	}
	r.cfg.Launcher = fake.Launcher(drop)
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
func workAway(t *testing.T, r *realDSH, c *dsh.Client, fake *dshtest.Model) []string {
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
	fake.Play = func(w *dshtest.Reply, request string) {
		steps := []func(){
			func() {
				w.Call("bash", args(map[string]string{"command": "pwd; echo made-by-bash > bash.txt; cat bash.txt; ls /no-such-place", "description": "x"}))
			},
			func() { w.Call("write", args(map[string]string{"file_path": written, "content": "made-by-write"})) },
			func() { w.Call("read", args(map[string]string{"file_path": written})) },
			func() { w.Call("read", args(map[string]string{"file_path": attached.FindString(request)})) },
			func() { w.Call("read", args(map[string]string{"file_path": "not-there.txt"})) },
		}
		if step == len(steps) {
			w.Say("做完了")
			w.End("end_turn")
			return
		}
		steps[step]()
		step++
		w.End("tool_use")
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
		sent := fake.Sent()
		var found []string
		asked := false
		for _, req := range sent {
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
			if !slices.ContainsFunc(sent, func(req string) bool { return strings.Contains(req, what) }) {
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
