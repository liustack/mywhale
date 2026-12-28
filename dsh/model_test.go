package dsh_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/liustack/mywhale/dsh"
	"github.com/liustack/mywhale/dsh/dshtest"
)

func TestModelsAreThoseTheAccountHas(t *testing.T) {
	srv := dshtest.New(t)
	c := startClient(t, srv.Config(plainWhale()))
	want := []dsh.Model{
		{ID: "a", Name: "Model A", Efforts: []dsh.Effort{{ID: "low", Name: "Low"}, {ID: "max", Name: "Max"}}, DefaultEffort: "low"},
		{ID: "b", Name: "Model B"},
	}
	srv.Offer(dshtest.Offered{Model: want[0]}, dshtest.Offered{Model: want[1]})
	got, err := c.Models(testContext(t))
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("models are %+v, %v, want %+v", got, err, want)
	}
	srv.Offer()
	if got, err := c.Models(testContext(t)); err != nil || len(got) != 0 {
		t.Errorf("an account without models has %+v, %v", got, err)
	}
}

// The bill names the model that did the work, also when it changed between two
// turns of one session, and after another process took the session up.
func TestASessionGoesOnWithAnotherModel(t *testing.T) {
	srv := dshtest.New(t)
	c, s := start(t, srv)
	bill := func(s *dsh.Session, want string) {
		t.Helper()
		send(t, s, "嗨")
		if used, _ := next[dsh.UsageReported](t, s); used.Model != want {
			t.Errorf("the bill is for %q, want %q", used.Model, want)
		}
		next[dsh.TurnEnded](t, s)
	}
	bill(s, "deepseek-flash")
	if err := s.SetModel(testContext(t), "deepseek-v4-pro", "max"); err != nil {
		t.Fatal(err)
	}
	bill(s, "deepseek-v4-pro")
	if model, effort := srv.Model(s.ID()); model != "deepseek-v4-pro" || effort != "max" {
		t.Errorf("the session has %s %s", model, effort)
	}
	if err := s.SetModel(testContext(t), "deepseek-v4-pro", ""); err != nil {
		t.Fatal(err)
	}
	if _, effort := srv.Model(s.ID()); effort != "" {
		t.Errorf("without an effort it has %s, want the default one", effort)
	}
	c.Close(testContext(t))

	c = startClient(t, srv.Config(plainWhale()))
	again, err := c.OpenSession(testContext(t), s.ID(), dsh.FromNow)
	if err != nil {
		t.Fatal(err)
	}
	bill(again, "deepseek-v4-pro")
	if srv.Starts() != 2 {
		t.Errorf("dsh was started %d times, want the 2 of this test", srv.Starts())
	}
}

func TestAModelTheAccountDoesNotHave(t *testing.T) {
	srv := dshtest.New(t)
	_, s := start(t, srv)
	for _, pick := range [][2]string{{"gone", ""}, {"deepseek-flash", "enormous"}} {
		if err := s.SetModel(testContext(t), pick[0], pick[1]); !errors.Is(err, dsh.ErrModelUnavailable) {
			t.Errorf("%v: %v, want ErrModelUnavailable", pick, err)
		}
	}
	if model, effort := srv.Model(s.ID()); model != "deepseek-flash" || effort != "" {
		t.Errorf("the session has %s %q after it was refused", model, effort)
	}
	for _, code := range []string{"MODEL_UNSUPPORTED", "CLIENT_UPGRADE_REQUIRED", "UNSUPPORTED_REASONING_EFFORT"} {
		srv.OnPrompt(func(turn *dshtest.Turn) { turn.Fail(code, "no", 0) })
		send(t, s, "嗨")
		if end, _ := next[dsh.TurnEnded](t, s); end.Err == nil || end.Err.Kind != dsh.ModelUnavailable {
			t.Errorf("%s ended as %+v", code, end.Err)
		}
	}
}

func TestPicturesForAModelThatTakesNone(t *testing.T) {
	srv := dshtest.New(t)
	_, s := start(t, srv)
	if err := s.SetModel(testContext(t), "deepseek-v4-pro", ""); err != nil {
		t.Fatal(err)
	}
	_, err := s.Send(testContext(t), dsh.Prompt{Text: "看", Images: []dsh.Image{{Name: "a.png", MediaType: "image/png", Data: []byte("x")}}})
	if !errors.Is(err, dsh.ErrNoPictures) {
		t.Errorf("sending a picture: %v, want ErrNoPictures", err)
	}
	if n := len(srv.Prompts()); n != 0 {
		t.Errorf("%d prompts were taken", n)
	}
}
