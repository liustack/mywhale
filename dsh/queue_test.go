package dsh_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/liustack/mywhale/dsh"
	"github.com/liustack/mywhale/dsh/dshtest"
)

func sendAs(t *testing.T, s *dsh.Session, id string, steer bool) {
	t.Helper()
	if _, err := s.Send(testContext(t), dsh.Prompt{RequestID: id, Text: id, Steer: steer}); err != nil {
		t.Fatalf("Send %s: %v", id, err)
	}
}

func TestTurnStartedNamesWhatItAnswers(t *testing.T) {
	srv := dshtest.New(t)
	jobs := make(chan *dshtest.Job, 1)
	srv.OnPrompt(func(turn *dshtest.Turn) {
		if turn.Notice == "" {
			jobs <- turn.Background("sleep 5")
		}
		turn.Say("好")
	})
	_, s := start(t, srv)
	sendAs(t, s, "a", false)
	if e, _ := next[dsh.TurnStarted](t, s); !slices.Equal(e.RequestIDs, []string{"a"}) {
		t.Errorf("RequestIDs = %q, want a", e.RequestIDs)
	}
	next[dsh.TurnEnded](t, s)
	(<-jobs).Finish("completed", "exit code: 0")
	if e, _ := next[dsh.TurnStarted](t, s); len(e.RequestIDs) != 0 {
		t.Errorf("RequestIDs = %q for a turn dsh began by itself", e.RequestIDs)
	}
}

// dsh leaves what waits alone when a turn fails or is stopped, and takes it
// along with the next prompt.
func TestPromptThatMissedItsTurnWaitsForTheNextOne(t *testing.T) {
	for _, fail := range []bool{true, false} {
		srv := dshtest.New(t)
		reached, release := make(chan struct{}), make(chan struct{})
		srv.OnPrompt(func(turn *dshtest.Turn) {
			if turn.Prompt != "a" {
				return
			}
			close(reached)
			turn.Hold(release)
			turn.Fail("INVALID_REQUEST", "no", 400)
		})
		_, s := start(t, srv)
		sendAs(t, s, "a", false)
		<-reached
		sendAs(t, s, "b", true)
		if fail {
			close(release)
		} else if _, err := s.Stop(testContext(t), dsh.StopOptions{}); err != nil {
			t.Fatal(err)
		}
		next[dsh.TurnEnded](t, s)
		report, err := s.Stop(testContext(t), dsh.StopOptions{})
		if err != nil || !slices.Equal(report.Queued, []string{"b"}) {
			t.Errorf("fail=%v: report = %+v, %v, want b waiting", fail, report, err)
		}
		sendAs(t, s, "c", false)
		if e, _ := next[dsh.TurnStarted](t, s); !slices.Equal(e.RequestIDs, []string{"b", "c"}) {
			t.Errorf("fail=%v: RequestIDs = %q, want b and c", fail, e.RequestIDs)
		}
	}
}

func TestStopEmptiesTheQueue(t *testing.T) {
	srv := dshtest.New(t)
	reached := make(chan struct{})
	srv.OnPrompt(func(turn *dshtest.Turn) {
		if turn.Prompt == "a" {
			turn.Background("sleep 100")
			close(reached)
			turn.BashForever("sleep 200")
		}
	})
	_, s := start(t, srv)
	sendAs(t, s, "a", false)
	<-reached
	sendAs(t, s, "b", true)
	sendAs(t, s, "c", false)
	srv.LoseAnswer("session/updateQueue")
	report, err := s.Stop(testContext(t), dsh.StopOptions{Background: true, DropQueue: true})
	slices.Sort(report.Queued)
	if err != nil || len(report.Running) != 0 || !slices.Equal(report.Queued, []string{"b", "c"}) {
		t.Fatalf("report = %+v, %v, want b and c dropped", report, err)
	}
	next[dsh.TurnEnded](t, s)
	sendAs(t, s, "d", false)
	_, events := next[dsh.PromptTaken](t, s)
	var last dsh.TurnStarted
	for _, e := range only[dsh.TurnStarted](events) {
		last = e
	}
	if !slices.Equal(last.RequestIDs, []string{"d"}) {
		t.Errorf("RequestIDs = %q, want only d, not even the news of the killed command", last.RequestIDs)
	}
}

func TestOpenSessionFromNowSkipsHistory(t *testing.T) {
	srv := dshtest.New(t)
	cfg := srv.Config(plainWhale())
	c := startClient(t, cfg)
	s, err := c.NewSession(testContext(t), dsh.SessionOptions{Whale: "xiaolan"})
	if err != nil {
		t.Fatal(err)
	}
	for range 60 {
		sendAs(t, s, "", false)
		next[dsh.TurnEnded](t, s)
	}
	srv.Crash()
	<-c.Done()
	s, err = startClient(t, cfg).OpenSession(testContext(t), s.ID(), dsh.FromNow)
	if err != nil {
		t.Fatal(err)
	}
	sendAs(t, s, "new", false)
	end, events := next[dsh.TurnEnded](t, s)
	if _, first := events[0].(dsh.TurnStarted); !first || !slices.Equal(end.RequestIDs, []string{"new"}) {
		t.Errorf("events = %s, want only the new turn", kinds(events))
	}
}

func TestSyncWaitsUntilEverythingIsHandled(t *testing.T) {
	srv := dshtest.New(t)
	_, s := start(t, srv)
	handled := make(chan dsh.Event, 100)
	go func() {
		for {
			e, err := s.Next(context.Background())
			if err != nil {
				return
			}
			time.Sleep(5 * time.Millisecond)
			handled <- e
		}
	}()
	sendAs(t, s, "a", false)
	if _, err := s.Stop(testContext(t), dsh.StopOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := s.Sync(testContext(t)); err != nil {
		t.Fatalf("Sync: %v", err)
	}
	var events []dsh.Event
	for len(handled) > 0 {
		events = append(events, <-handled)
	}
	if len(only[dsh.TurnEnded](events)) != 1 {
		t.Errorf("Sync came back after %s, before the end of the turn", kinds(events))
	}

	// Nobody reads any more, so it has to give in with its context.
	_, idle := start(t, dshtest.New(t))
	sendAs(t, idle, "a", false)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := idle.Sync(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Sync without a reader: %v", err)
	}
}

func TestQuestionNamesItsCall(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) { turn.Ask(dsh.Question{ID: "q", Text: "?"}) })
	_, s := start(t, srv)
	send(t, s, "问")
	ask, events := next[dsh.QuestionAsked](t, s)
	calls := only[dsh.ToolStarted](events)
	if len(calls) != 1 || ask.CallID != calls[0].CallID {
		t.Errorf("question = %+v, calls before it = %+v", ask, calls)
	}
}

func TestCompactionIsPaidFor(t *testing.T) {
	srv := dshtest.New(t)
	_, s := start(t, srv)
	send(t, s, "聊")
	next[dsh.TurnEnded](t, s)
	if err := s.Compact(testContext(t)); err != nil {
		t.Fatal(err)
	}
	_, events := next[dsh.CompactionEnded](t, s)
	if used := only[dsh.UsageReported](events); len(used) != 1 || !used[0].Compaction || used[0].Output == 0 {
		t.Errorf("usage = %+v, want that of the summary", used)
	}
}

func TestStoppedAnswerIsMarked(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) { turn.Say("说到一半"); turn.Hold(nil) })
	_, s := start(t, srv)
	send(t, s, "说")
	next[dsh.TextDelta](t, s)
	if _, err := s.Stop(testContext(t), dsh.StopOptions{}); err != nil {
		t.Fatal(err)
	}
	if m, _ := next[dsh.AssistantMessage](t, s); !m.Interrupted || m.Text != "说到一半" {
		t.Errorf("message = %+v", m)
	}
}

// dsh takes a request id once and then says yes to it for ever, also when the
// prompt was thrown away unread.
func TestWithdrawnPromptDoesNotPassForSent(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) {
		if turn.Prompt == "a" {
			turn.Hold(nil)
		}
	})
	cfg := srv.Config(plainWhale())
	c := startClient(t, cfg)
	s, err := c.NewSession(testContext(t), dsh.SessionOptions{Whale: "xiaolan"})
	if err != nil {
		t.Fatal(err)
	}
	again := func(when string, id string, want error) {
		t.Helper()
		if _, err := s.Send(testContext(t), dsh.Prompt{RequestID: id, Text: id}); !errors.Is(err, want) {
			t.Errorf("%s: Send %s again: %v, want %v", when, id, err, want)
		}
	}
	sendAs(t, s, "a", false)
	sendAs(t, s, "b", false)
	if err := s.Withdraw(testContext(t), "b"); err != nil {
		t.Fatal(err)
	}
	again("withdrawn", "b", dsh.ErrPromptWithdrawn)
	again("being answered", "a", nil)
	sendAs(t, s, "c", true)
	if _, err := s.Stop(testContext(t), dsh.StopOptions{DropQueue: true}); err != nil {
		t.Fatal(err)
	}
	again("dropped", "c", dsh.ErrPromptWithdrawn)
	srv.Crash()
	<-c.Done()
	if s, err = startClient(t, cfg).OpenSession(testContext(t), s.ID(), dsh.FromNow); err != nil {
		t.Fatal(err)
	}
	again("after a restart", "b", dsh.ErrPromptWithdrawn)
	again("after a restart", "c", dsh.ErrPromptWithdrawn)
}

// The played dsh loses what the real one does, see TestRealQueueAfterACrash.
func TestQueueAfterACrash(t *testing.T) {
	for name, c := range map[string]struct {
		after time.Duration
		want  []string
	}{"killed at once": {0, nil}, "killed later": {dshtest.WriteLag, []string{"b", "c"}}} {
		t.Run(name, func(t *testing.T) {
			srv := dshtest.New(t)
			srv.OnPrompt(func(turn *dshtest.Turn) { turn.Hold(nil) })
			cfg := srv.Config(plainWhale())
			client := startClient(t, cfg)
			s, err := client.NewSession(testContext(t), dsh.SessionOptions{Whale: "xiaolan"})
			if err != nil {
				t.Fatal(err)
			}
			sendAs(t, s, "a", false)
			next[dsh.PromptTaken](t, s)
			sendAs(t, s, "b", false)
			sendAs(t, s, "c", true)
			time.Sleep(c.after)
			srv.Crash()
			<-client.Done()
			if s, err = startClient(t, cfg).OpenSession(testContext(t), s.ID(), dsh.FromNow); err != nil {
				t.Fatal(err)
			}
			queued, err := s.Queued(testContext(t))
			if slices.Sort(queued); err != nil || !slices.Equal(queued, c.want) {
				t.Errorf("queued = %q, %v, want %q", queued, err, c.want)
			}
		})
	}
}
