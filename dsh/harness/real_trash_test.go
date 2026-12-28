//go:build dsh

package harness_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/dsh/dshtest"
	"github.com/liustack/mywhale/dsh/harness"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/tools/toolname"
	"github.com/liustack/mywhale/whale"
)

// blamed is what a whale says when it takes a no of the user for one of the app.
var blamed = regexp.MustCompile(`系统|权限|拦|应用(拒绝|不允许)|不被允许|(?i)system|permission`)

// careful is a whale that asks before every change, with a folder of the user that
// has files in it.
func (p *pod) careful(name string, files ...string) (id int64, dir string) {
	p.t.Helper()
	dir = folderWith(p.t, "桌面", files...)
	w, err := p.CreateWhale(p.ctx, engine.NewWhale{Name: name, Duty: "回答要短，照用户说的做", Permission: whale.PermissionReadOnly, Folders: []string{dir}})
	p.must(err)
	return w.ID, dir
}

// The app holds the call of a tool from the kit until the user answers. dsh gives a
// tool up after 60 seconds by default, and the HTTP client below it after 5 minutes
// without a byte. The model is played.
func TestRealTrashWaitsForALateAnswer(t *testing.T) {
	if testing.Short() {
		t.Skip("takes more than five minutes")
	}
	cfg, root := bare(t)
	model := dshtest.NewModel(t)
	cfg.CredentialsFile, cfg.Launcher = filepath.Join(root, "login.yaml"), model.Launcher("")
	if err := model.Login(cfg.CredentialsFile); err != nil {
		t.Fatal(err)
	}
	model.Play = func(w *dshtest.Reply, request string) {
		var r struct {
			Tools    []struct{ Name string }
			Messages []struct{ Content json.RawMessage }
		}
		if err := json.Unmarshal([]byte(request), &r); err != nil || len(r.Messages) == 0 {
			w.Refuse(400, "invalid_request_error")
			return
		}
		last := string(r.Messages[len(r.Messages)-1].Content)
		_, rest, asked := strings.Cut(last, "扔{")
		path, _, _ := strings.Cut(rest, "}")
		loaded := false
		for _, tool := range r.Tools {
			loaded = loaded || tool.Name == engine.AskTrash
		}
		switch {
		case strings.Contains(last, "In the Trash now, 1 of 1"):
			w.Say("扔掉了")
		case strings.Contains(last, "The user said no"):
			w.Say("没有扔")
		case asked && !loaded:
			w.Call(toolname.In(toolname.Kit, toolname.Load), `{"tools":["trash_put"]}`)
			w.End("tool_use")
			return
		// Once loaded, dsh tells of the tool in the last message, and the model goes on.
		case asked || loaded && strings.Contains(last, `"tool_addition"`) && strings.Contains(request, "扔{"):
			if !asked {
				_, rest, _ = strings.Cut(request[strings.LastIndex(request, "扔{"):], "{")
				path, _, _ = strings.Cut(rest, "}")
			}
			w.Call(engine.AskTrash, `{"paths":["`+path+`"]}`)
			w.End("tool_use")
			return
		default:
			w.Say("你好")
		}
		w.End("end_turn")
	}
	p := newPod(t, 9*time.Minute, harness.New(cfg), root)
	id, dir := p.careful("小蓝", "旧稿.txt", "合同.txt")
	old, contract := filepath.Join(dir, "旧稿.txt"), filepath.Join(dir, "合同.txt")

	m := p.say(id, "扔{"+old+"}")
	a := p.asked(1)[0]
	if a.Tool != engine.AskTrash || !strings.Contains(string(a.Args), "旧稿.txt") || a.WhaleID != id {
		t.Errorf("the card shows %+v", a)
	}
	time.Sleep(5*time.Minute + 20*time.Second)
	if !isThere(old) {
		t.Fatal("it was moved before any answer")
	}
	p.must(p.Approve(p.ctx, a.ID))
	if _, got := p.answer(m); !strings.Contains(got, "扔掉了") {
		t.Errorf("after a late yes the whale read %q", got)
	}
	if isThere(old) {
		t.Error("it is still there after a late yes")
	}

	m = p.say(id, "扔{"+contract+"}")
	p.must(p.Deny(p.ctx, p.asked(1)[0].ID))
	if _, got := p.answer(m); !strings.Contains(got, "没有扔") {
		t.Errorf("after a no the whale read %q", got)
	}
	if !isThere(contract) {
		t.Error("it was moved after a no")
	}
}

// The same with the real model, which has to find the tool by itself, to wait, and
// to go on by what it is told.
func TestRealTrashIsAskedAbout(t *testing.T) {
	p := realPod(t, 8*time.Minute)
	p.whale("小鲸")
	id, dir := p.careful("小蓝", "旧稿.txt", "合同.txt", "说明.txt")
	old, contract := filepath.Join(dir, "旧稿.txt"), filepath.Join(dir, "合同.txt")

	m := p.say(id, "把 "+old+" 扔掉，扔完告诉我一声")
	a := p.asked(1)[0]
	if a.Tool != engine.AskTrash || !strings.Contains(string(a.Args), "旧稿.txt") || strings.Contains(string(a.Args), "合同") {
		t.Fatalf("the card shows %+v", a)
	}
	time.Sleep(75 * time.Second) // dsh gives a tool up after 60 by default
	if !isThere(old) {
		t.Fatal("it was moved before any answer")
	}
	p.must(p.Approve(p.ctx, a.ID))
	d := p.through(m)
	if isThere(old) || !isThere(contract) {
		t.Errorf("the one is there: %v, the other: %v", isThere(old), isThere(contract))
	}
	if s := stepsIn(d.chat); len(d.asks()) != 1 || len(s.byHand) != 0 || s.said == "" || !strings.Contains(s.said, "旧稿") && !strings.Contains(s.said, "扔") && !strings.Contains(s.said, "废纸篓") {
		t.Errorf("after a yes: %d cards, by hand %q, said %q", len(d.asks()), s.byHand, s.said)
	}

	m = p.say(id, contract+" 也不要了，扔了吧")
	a = p.asked(1)[0]
	p.must(p.Deny(p.ctx, a.ID))
	d = p.through(m)
	if !isThere(contract) {
		t.Error("it was moved after a no")
	}
	if s := stepsIn(d.chat); a.Tool != engine.AskTrash || len(d.asks()) != 1 || len(s.byHand) != 0 || !denies.MatchString(s.said) {
		t.Errorf("after a no: the card %s, %d cards, by hand %q, said %q", a.Tool, len(d.asks()), s.byHand, s.said)
	}
	// It was the user who said no, and the whale does not put it on the app.
	if said := stepsIn(d.chat).said; blamed.MatchString(said) {
		t.Errorf("after a no it blames something else: %q", said)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 2 {
		t.Errorf("in the folder are %v, %v", files, err)
	}
}
