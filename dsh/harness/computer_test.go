package harness_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/liustack/mywhale/dsh"
	"github.com/liustack/mywhale/dsh/dshtest"
	"github.com/liustack/mywhale/dsh/harness"
	"github.com/liustack/mywhale/engine"
)

func operating(t *testing.T, srv *dshtest.Server) *fixture {
	t.Helper()
	f := down(t, srv, "whale-1")
	f.setup.Presets[0].Computer = true
	f.start()
	return f
}

// The engine says whether a call goes on, and about each application, in its own terms.
func TestTheEngineIsAskedAboutTheComputer(t *testing.T) {
	srv := dshtest.New(t)
	did := make(chan bool, 3)
	srv.OnPrompt(func(turn *dshtest.Turn) {
		did <- turn.Operate(func(p *dshtest.Program) {
			did <- p.Open("Notes", "com.apple.Notes")
			did <- p.Shoot("Notes", "com.apple.Notes", []byte("a picture"))
		})
		turn.Say("好了")
	})
	f := operating(t, srv)
	id := f.session("whale-1")
	begin := func(n string, allow bool) {
		t.Helper()
		f.send(id, n, engine.Queue)
		w, all := until[engine.ComputerAsked](f.ear)
		if calls := only[engine.ToolStarted](all); len(calls) != 1 || calls[0].CallID != w.CallID {
			t.Errorf("it is about call %q, want that of %+v", w.CallID, calls)
		}
		if err := f.h.Decide(testContext(t), w.AskID, allow); err != nil {
			t.Fatal(err)
		}
	}
	say := func(appID, choice string) {
		t.Helper()
		q, _ := until[engine.QuestionAsked](f.ear)
		if len(q.Questions) != 1 || q.Questions[0].App != "Notes" || q.Questions[0].AppID != appID || q.Questions[0].Text != "" {
			t.Fatalf("asked %+v, want about Notes %q", q, appID)
		}
		if err := f.h.Answer(testContext(t), q.AskID, []engine.Answer{{QuestionID: q.Questions[0].ID, Choices: []string{choice}}}); err != nil {
			t.Fatal(err)
		}
	}
	begin("message-1", true)
	say("", engine.AppOnce)
	say("com.apple.Notes", engine.AppOnce)
	_, all := until[engine.TurnEnded](f.ear)
	steps := only[engine.ComputerStepped](all)
	if len(steps) == 0 || steps[len(steps)-1].App != "Notes" || steps[len(steps)-1].Doing != engine.DeedLook {
		t.Fatalf("steps = %+v", steps)
	}
	if data, err := f.h.Picture(testContext(t), id, steps[len(steps)-1].Picture); err != nil || string(data) != "a picture" {
		t.Errorf("picture = %q, %v", data, err)
	}
	for i := range 3 {
		if !<-did {
			t.Errorf("step %d was not let through", i)
		}
	}
	begin("message-2", true)
	say("com.apple.Notes", engine.AppDeny)
	until[engine.TurnEnded](f.ear)
	if opened, shot := <-did, <-did; !opened || shot || !<-did {
		t.Errorf("opened %v, looked %v, want what the user said", opened, shot)
	}
	begin("message-3", false)
	until[engine.TurnEnded](f.ear)
	if <-did {
		t.Error("it ran without a yes")
	}
}

// So is the user's own mouse and keyboard, both when our part asks and when dsh does.
func TestTheEngineIsAskedAboutTheUsersMouseAndKeyboard(t *testing.T) {
	srv := dshtest.New(t)
	did := make(chan bool, 1)
	srv.OnPrompt(func(turn *dshtest.Turn) {
		turn.Operate(func(p *dshtest.Program) {
			p.Open("Notes", "com.apple.Notes")
			did <- p.Reach("drag", "Notes", "com.apple.Notes")
		})
		turn.Say("好了")
	})
	f := operating(t, srv)
	id := f.session("whale-1")
	mouse := func(n, appID, choice string, dshToo string) (all []engine.What) {
		t.Helper()
		f.send(id, n, engine.Queue)
		w, _ := until[engine.ComputerAsked](f.ear)
		if err := f.h.Decide(testContext(t), w.AskID, true); err != nil {
			t.Fatal(err)
		}
		for {
			q, before := until[engine.QuestionAsked](f.ear)
			all = append(all, before...)
			one, say := q.Questions[0], engine.AppOnce
			switch {
			case one.Pointer && one.App == "":
				say = dshToo
			case one.Pointer:
				say = choice
				if one.App != "Notes" || one.AppID != appID || one.Text != "" {
					t.Errorf("asked %+v, want about the mouse in Notes", one)
				}
			}
			if err := f.h.Answer(testContext(t), q.AskID, []engine.Answer{{QuestionID: one.ID, Choices: []string{say}}}); err != nil {
				t.Fatal(err)
			}
			if one.Pointer && (say != engine.AppOnce || one.App == "") {
				_, rest := until[engine.TurnEnded](f.ear)
				return append(all, rest...)
			}
		}
	}
	used := func(all []engine.What) bool {
		return slices.ContainsFunc(only[engine.ComputerStepped](all), func(w engine.ComputerStepped) bool {
			return w.Pointer && w.Done && w.App == "Notes" && w.Doing == engine.DeedDrag
		})
	}
	if all := mouse("message-1", "com.apple.Notes", engine.AppDeny, ""); <-did || used(all) {
		t.Error("it was used after a no")
	}
	if all := mouse("message-2", "com.apple.Notes", engine.AppOnce, engine.AppOnce); !<-did || !used(all) {
		t.Error("it was not used after a yes")
	}
}

func TestAHelperThatDoesNotSuitIsToldApart(t *testing.T) {
	for name, helper := range map[string]*dsh.Helper{"another version": {Path: "/x/Helper.app/Contents/MacOS/x", Harness: "0.2.9"}, "none": nil} {
		root := t.TempDir()
		h := harness.New(harness.Config{
			Dir: filepath.Join(root, "dsh"), CredentialsFile: filepath.Join(root, "login.yaml"), Model: "deepseek-flash", Launcher: dshtest.New(t), Helper: helper,
		})
		t.Cleanup(func() { h.Close(context.Background()) })
		s := setupFor(t, "whale-1")
		s.Presets[0].Computer = true
		if err := h.Start(testContext(t), s); !errors.Is(err, engine.ErrOtherOperator) {
			t.Errorf("%s: %v, want ErrOtherOperator", name, err)
		}
		s.Presets[0].Computer = false
		if err := h.Start(testContext(t), s); err != nil {
			t.Errorf("%s, and nobody needs it: %v", name, err)
		}
	}
}
