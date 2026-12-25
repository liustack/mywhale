//go:build dsh

package dsh_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/liustack/mywhale/dsh"
)

// These tests run the installed dsh with the login of DeepSeek Harness desktop
// and the cheapest model. Run them with "make test-dsh".
//
// The model gets to see the work directory. So everything lives below
// /Users/Shared, where no path contains the user's name. HOME is a temporary
// directory too, and ~/.dsh is only read, by dsh itself.

type realDSH struct {
	cfg   dsh.Config
	calls atomic.Int32 // to our tool server
}

func realConfig(t *testing.T) *realDSH {
	t.Helper()
	r := bareConfig(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	credentials := filepath.Join(home, ".dsh", ".credentials.yaml")
	before, err := os.Stat(credentials)
	if err != nil {
		t.Fatalf("sign in with DeepSeek Harness first: %v", err)
	}
	t.Cleanup(func() {
		after, err := os.Stat(credentials)
		if err != nil || !os.SameFile(before, after) || after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
			t.Errorf("the credentials file changed: %v", err)
		}
	})
	r.cfg.CredentialsFile = credentials
	return r
}

// bareConfig is realConfig without a login, and looks at nothing of the user's.
func bareConfig(t *testing.T) *realDSH {
	t.Helper()
	root, err := os.MkdirTemp("/Users/Shared", "mywhale-dsh-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })

	path, err := exec.LookPath("dsh")
	if err != nil {
		t.Fatal(err)
	}
	if path, err = filepath.EvalSymlinks(path); err != nil {
		t.Fatal(err)
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	r := &realDSH{}
	tools := httptest.NewServer(http.HandlerFunc(r.serveTools))
	t.Cleanup(tools.Close)
	whale := dsh.Whale{
		ID: "xiaolan", Name: "小蓝", Persona: "你是小蓝，一头鲸鱼。回答要短，照用户说的做，不多做。占位符写作 {{name}}。",
		Home: filepath.Join(root, "whales", "xiaolan"), Permission: dsh.WorkspaceWrite,
		Tools: []string{
			"bash", "job_list", "job_output", "job_kill", "read", "read_image", "write", "edit", "apply_patch",
			"glob", "grep", "ask_user_question", "web_search", "web_fetch", dsh.ToolPrefix + "memory_search",
		},
		ToolServer: &dsh.ToolServer{URL: tools.URL + "/mcp", Token: toolToken},
	}
	if err := dsh.WriteBriefing(whale.Home, whale.ID, "你的幸运数字是 7421。"); err != nil {
		t.Fatal(err)
	}
	r.cfg = dsh.Config{
		DataDir: filepath.Join(root, "dsh"), RulesDir: filepath.Join(root, "rules"),
		Model: "deepseek-flash", Whales: []dsh.Whale{whale},
		Command: []string{node, path},
		Env:     []string{"HOME=" + filepath.Join(root, "home"), "PATH=/usr/bin:/bin:/usr/sbin:/sbin", "TMPDIR=/tmp", "LANG=zh_CN.UTF-8"},
	}
	return r
}

const toolToken = "integration-test-token"

func (r *realDSH) serveTools(w http.ResponseWriter, req *http.Request) {
	if req.Header.Get("Authorization") != "Bearer "+toolToken {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	var m struct {
		ID     json.RawMessage
		Method string
		Params struct{ ProtocolVersion string }
	}
	if req.Method != http.MethodPost || json.NewDecoder(req.Body).Decode(&m) != nil {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var result any
	switch m.Method {
	case "initialize":
		result = map[string]any{"protocolVersion": m.Params.ProtocolVersion, "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "test", "version": "1"}}
	case "tools/list":
		result = map[string]any{"tools": []any{map[string]any{"name": "memory_search", "description": "Search long-term memory.", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"query": map[string]any{"type": "string"}}}}}}
	case "tools/call":
		r.calls.Add(1)
		result = map[string]any{"content": []any{map[string]any{"type": "text", "text": "备用钥匙在蓝色花盆下面。"}}}
	default:
		if m.ID == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32601, "message": "unknown method"}})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": result})
}

func realContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(cancel)
	return ctx
}

func realStart(t *testing.T, cfg dsh.Config) *dsh.Client {
	t.Helper()
	c, err := dsh.Start(realContext(t), cfg)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { c.Close(context.Background()) })
	return c
}

func realSession(t *testing.T, c *dsh.Client) *dsh.Session {
	t.Helper()
	s, err := c.NewSession(realContext(t), dsh.SessionOptions{Whale: "xiaolan"})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	return s
}

// say sends text and returns everything until the turn that answers it ends.
func say(t *testing.T, s *dsh.Session, text string) (string, dsh.TurnEnded, []dsh.Event) {
	t.Helper()
	ctx := realContext(t)
	id, err := s.Send(ctx, dsh.Prompt{Text: text})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	return until(t, s, id)
}

func until(t *testing.T, s *dsh.Session, id string) (string, dsh.TurnEnded, []dsh.Event) {
	t.Helper()
	ctx := realContext(t)
	var events []dsh.Event
	for {
		e, err := s.Next(ctx)
		if err != nil {
			t.Fatalf("Next: %v after %s", err, kinds(events))
		}
		events = append(events, e)
		if end, ok := e.(dsh.TurnEnded); ok && slices.Contains(end.RequestIDs, id) {
			var answer string
			for _, m := range only[dsh.AssistantMessage](events) {
				answer += m.Text
			}
			return answer, end, events
		}
	}
}

func await[E dsh.Event](t *testing.T, s *dsh.Session, ok func(E) bool) E {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	var seen []dsh.Event
	for {
		e, err := s.Next(ctx)
		if err != nil {
			t.Fatalf("Next: %v, waiting for %T after %+v", err, *new(E), slices.DeleteFunc(seen, isDelta))
		}
		seen = append(seen, e)
		if want, is := e.(E); is && ok(want) {
			return want
		}
	}
}

func isDelta(e dsh.Event) bool {
	switch e.(type) {
	case dsh.TextDelta, dsh.ReasoningDelta:
		return true
	}
	return false
}

func TestRealTurn(t *testing.T) {
	r := realConfig(t)
	s := realSession(t, realStart(t, r.cfg))
	answer, end, events := say(t, s, "不用工具。先说一句话介绍灯塔，再告诉我你的幸运数字。")
	if end.Outcome != dsh.Completed || !strings.Contains(answer, "7421") {
		t.Errorf("end = %+v, answer = %q, want the number from the briefing", end, answer)
	}
	if n := len(only[dsh.TextDelta](events)); n < 3 {
		t.Errorf("the answer came in %d pieces, want it word by word", n)
	}
	written := deltas(events)
	for _, m := range only[dsh.AssistantMessage](events) {
		if m.Text != "" && written[m.Attempt] != m.Text {
			t.Errorf("deltas = %q, message = %q", written[m.Attempt], m.Text)
		}
	}
	answer, _, _ = say(t, s, "用记忆工具查备用钥匙在哪。")
	if r.calls.Load() == 0 || !strings.Contains(answer, "花盆") {
		t.Errorf("our tool was called %d times, answer = %q", r.calls.Load(), answer)
	}
}

func TestRealStop(t *testing.T) {
	r := realConfig(t)
	s := realSession(t, realStart(t, r.cfg))
	mark := fmt.Sprint(time.Now().UnixNano() % 1_000_000)
	bgCmd, fgCmd := "sleep 8"+mark, "sleep 9"+mark
	id, err := s.Send(realContext(t), dsh.Prompt{Text: "用 bash：先用 run_in_background 跑 " + bgCmd + "，然后马上再前台跑 " + fgCmd + "。命令照抄。"})
	if err != nil {
		t.Fatal(err)
	}
	await(t, s, func(e dsh.BackgroundStarted) bool { return true })
	await(t, s, func(e dsh.ToolStarted) bool { return strings.Contains(e.Arguments, fgCmd) })
	waitRunning(t, fgCmd, true)

	begin := time.Now()
	report, err := s.Stop(realContext(t), dsh.StopOptions{})
	if err != nil {
		t.Fatalf("Stop: %v", err)
	}
	t.Logf("stopped in %v, still running: %+v", time.Since(begin), report.Running)
	if running(t, fgCmd) {
		t.Error("the foreground command outlived the stop")
	}
	if len(report.Running) != 1 || !strings.Contains(report.Running[0].Label, bgCmd) || !running(t, bgCmd) {
		t.Errorf("Running = %+v, want the background command", report.Running)
	}
	if _, end, _ := until(t, s, id); end.Outcome != dsh.Stopped {
		t.Errorf("end = %+v", end)
	}
	report, err = s.Stop(realContext(t), dsh.StopOptions{Background: true})
	if err != nil || len(report.Running) != 0 {
		t.Fatalf("Stop with Background: %+v, %v", report, err)
	}
	if running(t, bgCmd) {
		t.Error("the background command outlived the stop")
	}
}

func running(t *testing.T, command string) bool {
	t.Helper()
	out, err := exec.Command("/bin/ps", "-axo", "command=").Output()
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(out)) {
		if strings.TrimSpace(line) == command {
			return true
		}
	}
	return false
}

func waitRunning(t *testing.T, command string, want bool) {
	t.Helper()
	for range 100 {
		if running(t, command) == want {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("%q: running = %v", command, !want)
}

func TestRealApproval(t *testing.T) {
	r := realConfig(t)
	s := realSession(t, realStart(t, r.cfg))
	// Beside the work directory, so the sandbox blocks it.
	dir := filepath.Dir(r.cfg.DataDir)
	for name, allow := range map[string]bool{"yes.txt": true, "no.txt": false} {
		path := filepath.Join(dir, name)
		id, err := s.Send(realContext(t), dsh.Prompt{Text: "用 write 把 x 写进 " + path + "，被挡住就用同一个工具申请放行一次。被拒绝就停下。"})
		if err != nil {
			t.Fatal(err)
		}
		ask := await(t, s, func(dsh.ApprovalRequested) bool { return true })
		if !strings.Contains(ask.Arguments, name) {
			t.Errorf("request = %+v", ask)
		}
		if _, err := os.Stat(path); err == nil {
			t.Error("the file was written before the approval")
		}
		if err := s.Approve(realContext(t), ask.ID, allow); err != nil {
			t.Fatalf("Approve: %v", err)
		}
		if d := await(t, s, func(dsh.ApprovalDecided) bool { return true }); d.Allowed != allow {
			t.Errorf("decided = %+v, want %v", d, allow)
		}
		until(t, s, id)
		if _, err := os.Stat(path); (err == nil) != allow {
			t.Errorf("allowed %v, but the file exists: %v", allow, err == nil)
		}
	}
}

func TestRealCrashAndResume(t *testing.T) {
	r := realConfig(t)
	c := realStart(t, r.cfg)
	s := realSession(t, c)
	_, end, _ := say(t, s, "记住暗号 MANGO-77，只回好。")
	command := fmt.Sprintf("sleep 7%d", time.Now().UnixNano()%1_000_000)
	if _, err := s.Send(realContext(t), dsh.Prompt{Text: "用 bash 前台跑 " + command}); err != nil {
		t.Fatal(err)
	}
	waitRunning(t, command, true)
	time.Sleep(time.Second) // the command has to be on record

	killDSH(t, r.cfg.DataDir)
	<-c.Done()
	var crash *dsh.CrashError
	if !asCrash(c.Err(), &crash) {
		t.Fatalf("Err = %v, want a *CrashError", c.Err())
	}
	if running(t, command) {
		t.Error("the command outlived the crash")
	}

	c = realStart(t, r.cfg)
	s, err := c.OpenSession(realContext(t), s.ID(), end.Seq)
	if err != nil {
		t.Fatalf("OpenSession: %v", err)
	}
	if e := await(t, s, func(dsh.TurnEnded) bool { return true }); e.Outcome != dsh.Interrupted {
		t.Errorf("end = %+v, want interrupted", e)
	}
	if answer, _, _ := say(t, s, "不用工具，暗号是什么？只回暗号。"); !strings.Contains(answer, "MANGO-77") {
		t.Errorf("answer = %q", answer)
	}
	if err := s.Compact(realContext(t)); err != nil {
		t.Logf("Compact of a short session: %v", err)
	}
	if err := c.Close(realContext(t)); err != nil {
		t.Errorf("Close: %v", err)
	}
	if pid := findDSH(t, r.cfg.DataDir); pid != 0 {
		t.Errorf("dsh %d outlived Close", pid)
	}
}

func asCrash(err error, to **dsh.CrashError) bool {
	c, ok := err.(*dsh.CrashError)
	*to = c
	return ok
}

// findDSH finds the Node.js process, not the watchdog above it.
func findDSH(t *testing.T, dataDir string) int {
	t.Helper()
	out, err := exec.Command("/bin/ps", "-axo", "pid=,command=").Output()
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(out)) {
		var pid int
		if strings.Contains(line, dataDir) && !strings.Contains(line, "/bin/sh") {
			fmt.Sscan(line, &pid)
			return pid
		}
	}
	return 0
}

func killDSH(t *testing.T, dataDir string) {
	t.Helper()
	pid := findDSH(t, dataDir)
	if pid == 0 {
		t.Fatal("dsh is not running")
	}
	syscall.Kill(pid, syscall.SIGKILL)
}

func TestRealSelfCheck(t *testing.T) {
	r := realConfig(t)
	wrong := *r.cfg.Whales[0].ToolServer
	wrong.Token = "wrong"
	good := r.cfg.Whales[0]
	r.cfg.Whales[0].ToolServer = &wrong
	c := realStart(t, r.cfg)
	var preset *dsh.PresetError
	if err := c.WhaleErr("xiaolan"); !errors.As(err, &preset) {
		t.Errorf("wrong tool token: %v, want a %T", err, preset)
	} else if strings.Contains(err.Error(), "wrong") {
		t.Errorf("the error leaks the token: %v", err)
	}
	c.Close(realContext(t))
	r.cfg.Whales[0] = good

	// A login file that others can read makes dsh hang without a word.
	r.cfg.CredentialsFile = filepath.Join(r.cfg.DataDir, "readable.yaml")
	if err := os.WriteFile(r.cfg.CredentialsFile, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	begin := time.Now()
	if _, err := dsh.Start(realContext(t), r.cfg); !isParts(err) {
		t.Errorf("readable credentials: %v, want a *PartsError", err)
	} else if d := time.Since(begin); d > 15*time.Second {
		t.Errorf("it took %v to notice", d)
	}

	r.cfg.CredentialsFile = filepath.Join(r.cfg.DataDir, "none.yaml")
	if _, err := dsh.Start(realContext(t), r.cfg); err != dsh.ErrNotSignedIn {
		t.Errorf("no credentials: %v, want ErrNotSignedIn", err)
	}
}

func isParts(err error) bool { _, ok := err.(*dsh.PartsError); return ok }
