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

// dsh writes its question in English, with a word on what it is. The engine is
// told the name of the application and has its own words for what can be said.
func TestQuestionsAboutAppsAreInTheTermsOfTheEngine(t *testing.T) {
	srv := dshtest.New(t)
	got := make(chan string, 3)
	srv.OnPrompt(func(turn *dshtest.Turn) { got <- turn.AskApp("Notes"); turn.Say("好了") })
	f := operating(t, srv)
	id := f.session("whale-1")
	for i, c := range []struct{ say, want string }{
		{engine.AppOnce, "Allow for this session"}, {engine.AppDeny, "Deny"}, {engine.AppAlways, "Always allow"},
	} {
		f.send(id, "message-"+c.say, engine.Queue)
		q, all := until[engine.QuestionAsked](f.ear)
		if i == 0 {
			if len(q.Questions) != 1 || q.Questions[0].App != "Notes" || q.Questions[0].Text != "" {
				t.Fatalf("asked %+v", q)
			}
			var labels []string
			for _, o := range q.Questions[0].Choices {
				labels = append(labels, o.Label)
			}
			if !slices.Equal(labels, []string{engine.AppOnce, engine.AppAlways, engine.AppDeny}) {
				t.Errorf("choices = %q", labels)
			}
		}
		if calls := only[engine.ToolStarted](all); len(calls) != 1 || calls[0].CallID != q.CallID {
			t.Errorf("the question is about call %q, want that of %+v", q.CallID, calls)
		}
		err := f.h.Answer(testContext(t), q.AskID, []engine.Answer{{QuestionID: q.Questions[0].ID, Choices: []string{c.say}}})
		if err != nil {
			t.Fatal(err)
		}
		if chosen := <-got; chosen != c.want {
			t.Errorf("%s went to dsh as %q, want %q", c.say, chosen, c.want)
		}
		until[engine.TurnEnded](f.ear)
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
