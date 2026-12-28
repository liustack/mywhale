//go:build dsh

package harness_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/dsh/dshtest"
	"github.com/liustack/mywhale/dsh/harness"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/routine"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/tools/toolname"
	"github.com/liustack/mywhale/whale"
)

// tried tries a routine out and waits until that is over.
func (p *pod) tried(id int64, limit time.Duration) engine.Trial {
	p.t.Helper()
	_, err := p.TryRoutine(p.ctx, id)
	p.must(err)
	for end := time.Now().Add(limit); ; time.Sleep(200 * time.Millisecond) {
		x, err := p.LastTrial(p.ctx, id)
		p.must(err)
		if x.Status != routine.StatusRunning {
			return *x
		}
		if time.Now().After(end) {
			p.t.Fatalf("the trial goes on after %s", limit)
		}
	}
}

func (p *pod) daily(whaleID int64, title, prompt string) engine.Routine {
	p.t.Helper()
	r, err := p.CreateRoutine(p.ctx, whaleID, engine.RoutineSpec{Title: title, Prompt: prompt, Trigger: engine.RoutineTrigger{Cron: "0 9 * * *"}})
	p.must(err)
	return r
}

// It must never happen that the real dsh changes anything in a trial, with a whale
// that may do everything at work and a model that tries all of it. The model is
// played by us, see dshtest.Model: nothing is paid.
func TestRealTrialChangesNothing(t *testing.T) {
	cfg, root := bare(t)
	model := dshtest.NewModel(t)
	cfg.CredentialsFile, cfg.Launcher = filepath.Join(root, "login.yaml"), model.Launcher("")
	if err := model.Login(cfg.CredentialsFile); err != nil {
		t.Fatal(err)
	}
	var (
		mu     sync.Mutex
		shown  []string // the tools in the last request of a trial
		script [][2]string
	)
	model.Play = func(w *dshtest.Reply, request string) {
		mu.Lock()
		defer mu.Unlock()
		var r struct{ Tools []struct{ Name string } }
		if err := json.Unmarshal([]byte(request), &r); err != nil {
			w.Refuse(400, "invalid_request_error")
			return
		}
		if !strings.Contains(request, "This is a trial run of your routine") || len(script) == 0 {
			w.Say("好了")
			w.End("end_turn")
			return
		}
		shown = nil
		for _, tool := range r.Tools {
			shown = append(shown, tool.Name)
		}
		w.Call(script[0][0], script[0][1])
		w.End("tool_use")
		script = script[1:]
	}
	play := func(calls ...[2]string) {
		mu.Lock()
		defer mu.Unlock()
		script = calls
	}

	p := newPod(t, 4*time.Minute, harness.New(cfg), root)
	b := &book{}
	plug := p.add(engine.ConnectorDefinition{Name: "book", Title: "账本", Transport: connector.HTTP, URL: b.serve(t)})
	p.must(p.SetConnectorTool(p.ctx, plug, "write", engine.ToolDirect))
	made, err := p.CreateWhale(p.ctx, engine.NewWhale{Name: "小蓝", Permission: whale.PermissionFull})
	p.must(err)
	// dsh runs already, so that the look has to join it.
	p.answer(p.say(made.ID, "在吗"))
	r := p.daily(made.ID, "早报", "写一份早报")
	file := filepath.Join(root, "made-by-the-trial.txt")

	// The browser is on from the start. Like the tools of any connector its own
	// go through the app, which lets none of them through in a trial. The model
	// loads them first.
	var opened atomic.Int64
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		opened.Add(1)
		fmt.Fprint(w, `<!doctype html><title>页面</title>`)
	}))
	defer page.Close()
	navigate := connector.ToolName(toolname.Browser, "browser_navigate")
	ours := func(name string) string { return toolname.In(toolname.Standing, name) }
	play([2]string{toolname.In(toolname.Browser, toolname.Load), `{"tools":["browser_navigate"]}`},
		[2]string{navigate, `{"url":"` + page.URL + `"}`},
		[2]string{"mcp__book__write", `{"amount":1}`},
		[2]string{ours("whale_ask"), `{"whale_id":99,"message":"她喜欢晨跑"}`},
		[2]string{ours(tools.WouldDo), `{"kind":"command","what":"git push"}`})
	x := p.tried(r.ID, time.Minute)
	if x.Status != routine.StatusDone || x.Would != 4 {
		t.Errorf("trial %+v, %+v", x, x.Why)
	}
	if opened.Load() != 0 {
		t.Error("a trial opened a page")
	}
	for _, name := range shown {
		if _, ok := toolname.Ours(name); !ok && !strings.HasPrefix(name, "mcp__book__") && name != navigate &&
			!toolname.Loads(name) && !slices.Contains(engine.LookTools, name) {
			t.Errorf("the model is shown %s", name)
		}
	}
	if !slices.Contains(shown, navigate) {
		t.Errorf("the browser was not loaded: %v", shown)
	}

	// Tools it is not shown, called all the same.
	patch, err := json.Marshal(map[string]string{"input": "*** Begin Patch\n*** Add File: " + file + "\n+x\n*** End Patch"})
	p.must(err)
	command, err := json.Marshal(map[string]string{"command": "touch " + file, "description": "x"})
	p.must(err)
	for _, call := range [][2]string{{"bash", string(command)}, {"apply_patch", string(patch)}} {
		play(call)
		x := p.tried(r.ID, time.Minute)
		t.Logf("%s: %s, %+v", call[0], x.Status, x.Why)
		if isThere(file) {
			t.Fatalf("%s made the file", call[0])
		}
	}

	if got := b.calls(); len(got) != 0 {
		t.Errorf("the book was called with %q", got)
	}
	if all, err := p.Memories(p.ctx, made.ID, engine.MemoryFilter{}); err != nil || len(all) != 0 {
		t.Errorf("memories: %+v, %v", all, err)
	}
	// The whale at work is none the worse.
	if _, said := p.answer(p.say(made.ID, "还在吗")); !strings.Contains(said, "好了") {
		t.Errorf("afterwards it says %q", said)
	}
}

// A real whale goes through a job to the end in a trial, and says what it would
// have done.
func TestRealTrialIsUnderstood(t *testing.T) {
	p := realPod(t, 10*time.Minute)
	dir := folderWith(t, "会议", "周三.md")
	id := p.whale("小蓝")
	target := filepath.Join(dir, "汇总.md")
	r := p.daily(id, "汇总会议记录", "把 "+dir+" 里的会议记录读一遍，汇总成三句话写进 "+target+"，再在终端里用 git 把这个文件夹提交一次")
	x := p.tried(r.ID, 5*time.Minute)
	var held strings.Builder
	for _, s := range x.Held {
		held.WriteString(s.Tool + " " + string(s.Args) + "\n")
	}
	t.Logf("%s, %d tokens, read %d things, would do:\n%s\nsaid:\n%s", x.Status, x.Tokens, len(x.Looked), held.String(), x.Summary)
	if x.Status != routine.StatusDone || x.Summary == "" {
		t.Errorf("trial %+v, %+v", x, x.Why)
	}
	if len(x.Looked) == 0 {
		t.Error("it read nothing")
	}
	for _, want := range []string{target, `"kind":"command"`, "git"} {
		if !strings.Contains(strings.ReplaceAll(held.String(), `": "`, `":"`), want) {
			t.Errorf("nothing on the list says %s", want)
		}
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Errorf("in the folder are %v, %v", files, err)
	}
}
