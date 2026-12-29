//go:build dsh

package harness_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/dsh/harness"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/whale"
	"github.com/liustack/mywhale/whale/workdir"
)

// These run the installed dsh with the login of DeepSeek Harness desktop and the
// cheapest model, by "make test-dsh". Everything lives below /Users/Shared: the
// model gets to see the work directory, and no path there holds the user's name.

// realEnv is what dsh runs with. Programs of ours it may start go in bin.
func realEnv(root string) []string {
	return []string{"HOME=" + filepath.Join(root, "home"), "PATH=" + filepath.Join(root, "bin") + ":/usr/bin:/bin:/usr/sbin:/sbin", "TMPDIR=/tmp", "LANG=zh_CN.UTF-8", workdir.Env + "=" + filepath.Join(root, "whales")}
}

func real(t *testing.T) (*harness.Harness, string) {
	t.Helper()
	cfg, root := login(t)
	return harness.New(cfg), root
}

// login is bare with the login of DeepSeek Harness, by its path alone.
func login(t *testing.T) (harness.Config, string) {
	t.Helper()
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
	cfg, root := bare(t)
	cfg.CredentialsFile = credentials
	return cfg, root
}

// bare is the configuration of the installed dsh without a login. It looks at
// nothing of the user's.
func bare(t *testing.T) (harness.Config, string) {
	t.Helper()
	root, err := os.MkdirTemp("/Users/Shared", "mywhale-dsh-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	command := make([]string, 2)
	for i, name := range []string{"node", "dsh"} {
		if command[i], err = exec.LookPath(name); err == nil {
			command[i], err = filepath.EvalSymlinks(command[i])
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	return harness.Config{Dir: filepath.Join(root, "dsh"), Model: "deepseek-flash", Command: command, Env: realEnv(root)}, root
}

func within(t *testing.T, limit time.Duration) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	t.Cleanup(cancel)
	return ctx
}

func running(t *testing.T, command string) bool {
	t.Helper()
	out, err := exec.Command("/bin/ps", "-axo", "command=").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.Contains("\n"+string(out), "\n"+command+"\n")
}

// refusing is the application behind our tools when a test is not about them. A
// real model may call one all the same: it is told no, and the log says so.
type refusing struct{ t *testing.T }

var _ tools.Backend = refusing{}

func (r refusing) no(tool string) error {
	r.t.Logf("the model called %s", tool)
	return tools.Refusal("this is not available right now, go on without it")
}

func (r refusing) SearchMemory(context.Context, tools.Caller, tools.MemoryQuery) ([]tools.FoundMemory, error) {
	return nil, r.no("SearchMemory")
}

func (r refusing) WriteMemory(context.Context, tools.Caller, tools.MemoryDraft) (tools.MemoryResult, error) {
	return tools.MemoryResult{}, r.no("WriteMemory")
}

func (r refusing) UpdateMemory(context.Context, tools.Caller, tools.MemoryChange) (tools.MemoryResult, error) {
	return tools.MemoryResult{}, r.no("UpdateMemory")
}

func (r refusing) SearchHistory(context.Context, tools.Caller, tools.HistoryQuery) ([]tools.Passage, error) {
	return nil, r.no("SearchHistory")
}

func (r refusing) ReadHistory(context.Context, tools.Caller, tools.HistoryWindow) ([]tools.Message, error) {
	return nil, r.no("ReadHistory")
}

func (r refusing) StartTask(context.Context, tools.Caller, tools.NewTask) (tools.Task, error) {
	return tools.Task{}, r.no("StartTask")
}

func (r refusing) WakeTask(context.Context, tools.Caller, tools.TaskWake) (tools.Task, error) {
	return tools.Task{}, r.no("WakeTask")
}

func (r refusing) StopTask(context.Context, tools.Caller, int64) (string, error) {
	return "", r.no("StopTask")
}

func (r refusing) ListTasks(context.Context, tools.Caller) ([]tools.Task, error) {
	return nil, r.no("ListTasks")
}

func (r refusing) ReportProgress(context.Context, tools.Caller, string) error {
	return r.no("ReportProgress")
}

func (r refusing) FinishTask(context.Context, tools.Caller, tools.TaskFinish) (tools.Task, error) {
	return tools.Task{}, r.no("FinishTask")
}

func (r refusing) FollowUp(context.Context, tools.Caller, tools.FollowUp) (tools.Routine, error) {
	return tools.Routine{}, r.no("FollowUp")
}

func (r refusing) CreateRoutine(context.Context, tools.Caller, tools.RoutineSpec) (tools.Routine, error) {
	return tools.Routine{}, r.no("CreateRoutine")
}

func (r refusing) ProposeRoutine(context.Context, tools.Caller, tools.RoutineProposal) error {
	return r.no("ProposeRoutine")
}

func (r refusing) ListRoutines(context.Context, tools.Caller) ([]tools.Routine, error) {
	return nil, r.no("ListRoutines")
}

func (r refusing) UpdateRoutine(context.Context, tools.Caller, tools.RoutineChange) (tools.Routine, error) {
	return tools.Routine{}, r.no("UpdateRoutine")
}

func (r refusing) DeleteRoutine(context.Context, tools.Caller, int64) error {
	return r.no("DeleteRoutine")
}

func (r refusing) RunRoutine(context.Context, tools.Caller, int64) error { return r.no("RunRoutine") }

func (r refusing) ListWhales(context.Context, tools.Caller) ([]tools.Whale, error) {
	return nil, r.no("ListWhales")
}

func (r refusing) AskWhale(context.Context, tools.Caller, tools.Ask) error { return r.no("AskWhale") }

func (r refusing) TakeOn(context.Context, tools.Caller, tools.Matter) (tools.Self, error) {
	return tools.Self{}, r.no("TakeOn")
}

func (r refusing) ProposeWhale(context.Context, tools.Caller, tools.Proposal) error {
	return r.no("ProposeWhale")
}

func (r refusing) ProposeReached(context.Context, tools.Caller, tools.Reached) error {
	return r.no("ProposeReached")
}

func (r refusing) SayStuck(context.Context, tools.Caller, tools.Stuck) error {
	return r.no("SayStuck")
}

func (r refusing) OpenMemory(context.Context, tools.Caller, int64) (tools.Memory, error) {
	return tools.Memory{}, r.no("OpenMemory")
}

func (r refusing) Present(context.Context, tools.Caller, tools.Delivery) ([]tools.PageLook, error) {
	return nil, r.no("Present")
}

func (r refusing) CheckPage(context.Context, tools.Caller, string) (tools.PageLook, error) {
	return tools.PageLook{}, r.no("CheckPage")
}

func (r refusing) Trash(context.Context, tools.Caller, []string) ([]tools.Trashed, error) {
	return nil, r.no("Trash")
}

func (r refusing) RequestFolder(context.Context, tools.Caller, tools.FolderRequest) error {
	return r.no("RequestFolder")
}
func (r refusing) OfferConnection(context.Context, tools.Caller, string) (tools.Connection, error) {
	return "", r.no("OfferConnection")
}

func (r refusing) StayQuiet(context.Context, tools.Caller, tools.Quiet) error {
	return r.no("StayQuiet")
}

func (r refusing) AnswerTask(context.Context, tools.Caller, tools.TaskAnswer) error {
	return r.no("AnswerTask")
}

func (r refusing) Hold(_ context.Context, _ tools.Caller, h tools.Held) error {
	return r.no(h.Tool)
}

func TestRealSmoke(t *testing.T) {
	h, root := real(t)
	defer h.Close(context.Background())
	e := listen(t, h)
	server := tools.New(tools.Config{Backend: refusing{t}})
	defer server.Close()
	url, err := server.Start()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "whales", "1")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	setup := engine.Setup{Presets: []engine.Preset{{
		Name: "whale-1", Persona: "你是小蓝，一头鲸鱼。回答要短，照用户说的做，不多做。",
		ToolsURL: url, KitURL: tools.KitURL(url), ToolsToken: server.Grant(1), Permission: whale.PermissionWorkspaceWrite, Dir: dir,
	}}}

	if err := h.Start(within(t, time.Minute), engine.Setup{}); err != nil {
		t.Fatalf("Start without whales: %v", err)
	}
	if err := h.Start(within(t, time.Minute), setup); err != nil {
		t.Fatalf("Start: %v", err)
	}
	for _, set := range tools.Sets {
		if !server.Connected(1, set) {
			t.Errorf("dsh has not listed the tools of %s when Start is back", set)
		}
	}
	id, err := h.NewSession(within(t, 30*time.Second), "whale-1", dir)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	send := func(request, text string) {
		t.Helper()
		if err := h.Send(within(t, 30*time.Second), engine.Prompt{Session: id, RequestID: request, Mode: engine.Queue, Text: text}); err != nil {
			t.Fatalf("Send: %v", err)
		}
	}

	if err := h.SetResident(within(t, time.Second), "whale-1", "你的幸运数字是 7421。"); err != nil {
		t.Fatal(err)
	}
	send("message-1", "不用工具。先说一句话介绍灯塔，再告诉我你的幸运数字。")
	end, all := until[engine.TurnEnded](e)
	var grown, settled string
	for _, g := range only[engine.TextGrew](all) {
		grown += g.Text
	}
	for _, s := range only[engine.TextSettled](all) {
		settled += s.Text
	}
	if end.End != engine.EndCompleted || !strings.Contains(settled, "7421") || grown != settled || len(only[engine.TextGrew](all)) < 3 {
		t.Errorf("end = %+v, settled = %q, grown = %q in %d pieces", end, settled, grown, len(only[engine.TextGrew](all)))
	}
	if u := only[engine.Used](all); len(u) == 0 || u[0].Input == 0 || u[0].Window == 0 || u[0].Context != u[0].Input+u[0].Output {
		t.Errorf("used = %+v", u)
	}

	command := fmt.Sprintf("sleep 8%d", time.Now().UnixNano()%1_000_000)
	send("message-2", "用 bash，run_in_background 跑 "+command+"，然后写一篇一千字的灯塔介绍。")
	job, _ := until[engine.JobStarted](e)
	until[engine.TextGrew](e)
	begin := time.Now()
	left, err := h.Stop(within(t, 15*time.Second), id)
	if err != nil || len(left) != 0 {
		t.Fatalf("Stop: %v, %v", left, err)
	}
	t.Logf("stopped in %v", time.Since(begin))
	if running(t, command) {
		t.Error("the command outlived the stop")
	}
	told := e.rest()
	if ends := only[engine.TurnEnded](told); len(ends) == 0 || ends[0].End != engine.EndStopped {
		t.Errorf("after the stop: %s", kinds(told))
	}
	if ends := only[engine.JobEnded](told); len(ends) != 1 || ends[0].JobID != job.JobID {
		t.Errorf("jobs ended: %+v, want %s", ends, job.JobID)
	}
	time.Sleep(2 * time.Second)
	if more := e.rest(); len(more) != 0 {
		t.Errorf("dsh went on by itself: %s", kinds(more))
	}
	if err := h.Close(within(t, 15*time.Second)); err != nil {
		t.Errorf("Close: %v", err)
	}
	if running(t, command) {
		t.Error("the command outlived dsh")
	}
}

// The whole engine on the whole dsh, for one question and a restart.
func TestRealEngine(t *testing.T) {
	h, root := real(t)
	ctx := within(t, 3*time.Minute)
	d, err := db.Open(ctx, filepath.Join(root, "whales.db"), engine.Migrations...)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	e, err := engine.New(engine.Config{DB: d, Harness: h, Dir: root, Log: func(err error) { t.Errorf("engine: %v", err) }, Secrets: &enginetest.Keys{}})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := e.Close(); err != nil {
			t.Error(err)
		}
	}()
	ask := func(id int64, key, text string) string {
		t.Helper()
		sent, err := e.Send(ctx, id, engine.Outgoing{Key: key, Text: text})
		if err != nil {
			t.Fatal(err)
		}
		var chat string // as last seen, for when no answer comes
		for {
			ms, err := e.Messages(ctx, id, 0, 100)
			if err != nil {
				t.Fatalf("%q: %v, health: %+v, the chat:%s", text, err, e.Health(), chat)
			}
			var answer string
			chat = ""
			for _, m := range ms {
				chat += fmt.Sprintf("\n%s %s: %s", m.Kind, m.State, m.Text)
				if m.Notice != nil {
					chat += fmt.Sprintf("%+v", *m.Notice)
				}
			}
			for _, m := range ms {
				if m.ID > sent.ID && m.Kind == whale.KindWhale && m.State == whale.StateDone {
					answer += m.Text
				}
			}
			all, err := e.Whales(ctx, false)
			if err != nil {
				t.Fatalf("%q: %v, health: %+v, the chat:%s", text, err, e.Health(), chat)
			}
			if st := all[0].Status.State; answer != "" && (st == engine.Idle || st == engine.Done) {
				return answer
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	made, err := e.CreateWhale(ctx, engine.NewWhale{Name: "小蓝", Duty: "回答要短"})
	if err != nil {
		t.Fatal(err)
	}
	if a := ask(made.ID, "1", "不用工具。记住暗号 MANGO-77，只回好。"); a == "" {
		t.Error("no answer")
	}
	// A second whale joins the dsh that runs, and the session goes on.
	if _, err := e.CreateWhale(ctx, engine.NewWhale{Name: "小白", Duty: "回答要短"}); err != nil {
		t.Fatal(err)
	}
	if a := ask(made.ID, "2", "不用工具，暗号是什么？只回暗号。"); !strings.Contains(a, "MANGO-77") {
		t.Errorf("answer = %q", a)
	}
	if left := e.Health(); len(left) != 0 {
		t.Errorf("health = %+v", left)
	}
}
