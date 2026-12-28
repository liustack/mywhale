package dsh_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/dsh"
	"github.com/liustack/mywhale/dsh/dshtest"
)

func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func plainWhale() dsh.Whale {
	return dsh.Whale{ID: "xiaolan", Tools: []string{"bash", "job_list", "job_output", "job_kill", "read", "write", "ask_user_question"}}
}

// start runs a client against srv and opens one session.
func start(t *testing.T, srv *dshtest.Server) (*dsh.Client, *dsh.Session) {
	t.Helper()
	c := startClient(t, srv.Config(plainWhale()))
	s, err := c.NewSession(testContext(t), dsh.SessionOptions{Whale: "xiaolan"})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	return c, s
}

func startClient(t *testing.T, cfg dsh.Config) *dsh.Client {
	t.Helper()
	c, err := dsh.Start(testContext(t), cfg)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { c.Close(context.Background()) })
	return c
}

func send(t *testing.T, s *dsh.Session, text string) string {
	t.Helper()
	id, err := s.Send(testContext(t), dsh.Prompt{Text: text})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	return id
}

// next returns events up to and including the first of type E.
func next[E dsh.Event](t *testing.T, s *dsh.Session) (E, []dsh.Event) {
	t.Helper()
	ctx := testContext(t)
	var seen []dsh.Event
	for {
		e, err := s.Next(ctx)
		if err != nil {
			t.Fatalf("Next: %v, waiting for %T after %s", err, *new(E), kinds(seen))
		}
		seen = append(seen, e)
		if want, ok := e.(E); ok {
			return want, seen
		}
	}
}

func kinds(events []dsh.Event) string {
	var out []string
	for _, e := range events {
		k := strings.TrimPrefix(reflect.TypeOf(e).String(), "dsh.")
		if len(out) == 0 || out[len(out)-1] != k {
			out = append(out, k)
		}
	}
	return strings.Join(out, " ")
}

// deltas joins the text written per attempt, without discarded ones.
func deltas(events []dsh.Event) map[string]string {
	out := map[string]string{}
	for _, e := range events {
		switch d := e.(type) {
		case dsh.TextDelta:
			out[d.Attempt] += d.Text
		case dsh.DraftDiscarded:
			delete(out, d.Attempt)
		}
	}
	return out
}

func joined(events []dsh.Event) string {
	var out string
	for _, d := range only[dsh.TextDelta](events) {
		out += d.Text
	}
	return out
}

func only[E dsh.Event](events []dsh.Event) []E {
	var out []E
	for _, e := range events {
		if want, ok := e.(E); ok {
			out = append(out, want)
		}
	}
	return out
}

func TestTurnArrivesPieceByPieceAndInOrder(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) {
		turn.Think("先看", "目录")
		turn.Say("我看", "一下")
		turn.Bash("ls", "a.txt\n")
		turn.Say("有一个", "文件")
	})
	_, s := start(t, srv)
	id := send(t, s, "这里有什么")
	end, events := next[dsh.TurnEnded](t, s)

	want := "TurnStarted PromptTaken ReasoningDelta TextDelta AssistantMessage UsageReported ToolStarted ToolFinished TextDelta AssistantMessage UsageReported TurnEnded"
	if got := kinds(events); got != want {
		t.Errorf("events:\n got %s\nwant %s", got, want)
	}
	if end.Outcome != dsh.Completed || !slices.Equal(end.RequestIDs, []string{id}) {
		t.Errorf("turn ended %s for %v, want completed for [%s]", end.Outcome, end.RequestIDs, id)
	}
	messages := only[dsh.AssistantMessage](events)
	written := deltas(events)
	for _, m := range messages {
		if m.Attempt == "" || written[m.Attempt] != m.Text {
			t.Errorf("deltas of attempt %q = %q, message says %q", m.Attempt, written[m.Attempt], m.Text)
		}
	}
	if messages[0].Reasoning != "先看目录" || messages[1].Text != "有一个文件" {
		t.Errorf("messages = %+v", messages)
	}
	call, result := only[dsh.ToolStarted](events)[0], only[dsh.ToolFinished](events)[0]
	if call.Name != "bash" || !strings.Contains(call.Arguments, `"command":"ls"`) {
		t.Errorf("tool call = %+v", call)
	}
	if result.CallID != call.CallID || result.Text != "a.txt\n" || result.Failed || result.Background {
		t.Errorf("tool result = %+v", result)
	}
	if u := only[dsh.UsageReported](events)[0]; u.Total != 1110 || u.Window != 1048576 {
		t.Errorf("usage = %+v", u)
	}
}

func TestEachWhaleGetsItsOwnPermission(t *testing.T) {
	srv := dshtest.New(t)
	narrow, wide := plainWhale(), plainWhale()
	narrow.ID, narrow.Permission = "narrow", dsh.ReadOnly
	wide.ID, wide.Permission = "wide", dsh.WorkspaceWrite
	c := startClient(t, srv.Config(narrow, wide))
	for _, w := range []dsh.Whale{narrow, wide} {
		s, err := c.NewSession(testContext(t), dsh.SessionOptions{Whale: w.ID})
		if err != nil {
			t.Fatalf("NewSession: %v", err)
		}
		if got := srv.Permission(s.ID()); got != w.Permission {
			t.Errorf("%s has permission %q, want %q", w.ID, got, w.Permission)
		}
	}
}

func TestWorkDirOutsideHomeNeedsConsent(t *testing.T) {
	srv := dshtest.New(t)
	c := startClient(t, srv.Config(plainWhale()))
	ctx, project := testContext(t), t.TempDir()
	if _, err := c.NewSession(ctx, dsh.SessionOptions{Whale: "xiaolan", WorkDir: project}); !errors.Is(err, dsh.ErrOutsideHome) {
		t.Errorf("error = %v, want ErrOutsideHome", err)
	}
	if _, err := c.NewSession(ctx, dsh.SessionOptions{Whale: "xiaolan", WorkDir: project, WithoutBriefing: true}); err != nil {
		t.Errorf("with consent: %v", err)
	}
	if _, err := c.NewSession(ctx, dsh.SessionOptions{Whale: "xiaolan", WorkDir: project + "/none", WithoutBriefing: true}); err == nil {
		t.Error("a missing work directory was accepted")
	}
}

func TestPromptCarriesPicturesAndFiles(t *testing.T) {
	srv := dshtest.New(t)
	_, s := start(t, srv)
	_, err := s.Send(testContext(t), dsh.Prompt{
		Text:   "看看",
		Images: []dsh.Image{{Name: "a.png", MediaType: "image/png", Data: []byte{1, 2}}},
		Files:  []dsh.File{{Name: "b.txt", Data: []byte("x")}},
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if got := srv.Prompts()[0]; got.Text != "看看" || got.Images != 1 || got.Files != 1 {
		t.Errorf("dsh received %+v", got)
	}
}

func TestSteeredPromptJoinsTheRunningTurn(t *testing.T) {
	srv := dshtest.New(t)
	release := make(chan struct{})
	srv.OnPrompt(func(turn *dshtest.Turn) {
		turn.Say("想")
		turn.Hold(release)
		turn.Bash("ls", "")
		turn.Say("好")
	})
	_, s := start(t, srv)
	first := send(t, s, "一")
	next[dsh.TextDelta](t, s)
	second, err := s.Send(testContext(t), dsh.Prompt{Text: "二", Steer: true})
	if err != nil {
		t.Fatal(err)
	}
	close(release)
	if end, _ := next[dsh.TurnEnded](t, s); !slices.Equal(end.RequestIDs, []string{first, second}) {
		t.Errorf("turn answered %v, want both %s and %s", end.RequestIDs, first, second)
	}
}

func TestLostAnswerDoesNotRunAPromptTwice(t *testing.T) {
	srv := dshtest.New(t)
	_, s := start(t, srv)
	srv.LoseAnswer("session/prompt")
	id := send(t, s, "只跑一次")
	if end, _ := next[dsh.TurnEnded](t, s); !slices.Equal(end.RequestIDs, []string{id}) {
		t.Errorf("turn answered %v, want %s", end.RequestIDs, id)
	}
	if got := srv.Prompts(); len(got) != 1 {
		t.Errorf("dsh ran %d prompts, want 1", len(got))
	}
}

func TestReconnectContinuesTheSentenceWhereItBroke(t *testing.T) {
	srv := dshtest.New(t)
	half, rest := make(chan struct{}), make(chan struct{})
	srv.OnPrompt(func(turn *dshtest.Turn) {
		turn.Think("想")
		turn.Say("鲸鱼", "会")
		<-half
		turn.Say("唱歌，") // written while nobody listens
		turn.Hold(rest)
		turn.Say("很", "远")
	})
	_, s := start(t, srv)
	send(t, s, "说说鲸鱼")
	var events []dsh.Event
	for deltasLen := 0; deltasLen < len("鲸鱼会"); {
		d, seen := next[dsh.TextDelta](t, s)
		deltasLen += len(d.Text)
		events = append(events, seen...)
	}
	srv.Disconnect()
	close(half)
	for !strings.Contains(joined(events), "唱歌，") {
		_, seen := next[dsh.TextDelta](t, s)
		events = append(events, seen...)
	}
	close(rest)
	_, more := next[dsh.TurnEnded](t, s)
	events = append(events, more...)
	message := only[dsh.AssistantMessage](events)
	if len(message) != 1 || message[0].Text != "鲸鱼会唱歌，很远" {
		t.Fatalf("messages = %+v", message)
	}
	if got := deltas(events)[message[0].Attempt]; got != message[0].Text {
		t.Errorf("deltas = %q, want every piece exactly once: %q", got, message[0].Text)
	}
}

// A call is told of while it is written, also when we were away for a part of it,
// and nothing is told twice.
func TestReconnectContinuesTheCallWhereItBroke(t *testing.T) {
	srv := dshtest.New(t)
	half, rest := make(chan struct{}), make(chan struct{})
	args := `{"file_path":"/a, \"b\" {.html","mode":{"x":[1,2],"y":3},"content":"<p>, </p>"}`
	first, second := strings.Index(args, `,"mode`)+3, strings.Index(args, `,"content`)+8
	srv.OnPrompt(func(turn *dshtest.Turn) {
		turn.Say("我来写")
		turn.Draft("write", args[:9], args[9:first])
		<-half
		turn.Draft("write", args[first:second])
		turn.Hold(rest)
		turn.Draft("write", args[second:])
		turn.Tool("write", args, "ok")
	})
	_, s := start(t, srv)
	send(t, s, "写个网页")
	one, _ := next[dsh.ToolDrafted](t, s)
	if want := `{"file_path":"/a, \"b\" {.html"}`; one.Name != "write" || one.Arguments != want {
		t.Errorf("draft = %+v, want %s", one, want)
	}
	srv.Disconnect()
	close(half)
	two, _ := next[dsh.ToolDrafted](t, s)
	if want := args[:strings.Index(args, `,"content`)] + "}"; two.CallID != one.CallID || two.Name != "write" || two.Arguments != want {
		t.Errorf("draft after the break = %+v, want %s", two, want)
	}
	close(rest)
	call, more := next[dsh.ToolStarted](t, s)
	if call.CallID != one.CallID || call.Arguments != args {
		t.Errorf("call = %+v, want the one that was drafted", call)
	}
	if again := only[dsh.ToolDrafted](more); len(again) > 0 {
		t.Errorf("told again of what was known: %+v", again)
	}
}

func TestReconnectDeliversWhatWasMissed(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) {
		srv.Disconnect()
		turn.Bash("ls", "a")
		srv.Disconnect()
		turn.Bash("pwd", "b")
		turn.Say("完")
	})
	_, s := start(t, srv)
	for range 5 {
		send(t, s, "跑两条")
		_, events := next[dsh.TurnEnded](t, s)
		if got := len(only[dsh.ToolFinished](events)); got != 2 {
			t.Fatalf("got %d tool results, want 2: %s", got, kinds(events))
		}
		last := int64(-1)
		for _, e := range only[dsh.ToolStarted](events) {
			if e.Seq <= last {
				t.Fatalf("entry %d came after %d", e.Seq, last)
			}
			last = e.Seq
		}
	}
}

func TestStopEndsTheForegroundCommand(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) { turn.BashForever("sleep 100") })
	_, s := start(t, srv)
	send(t, s, "跑")
	next[dsh.ToolStarted](t, s)
	report, err := s.Stop(testContext(t), dsh.StopOptions{})
	if err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if len(report.Running) != 0 || len(report.Queued) != 0 {
		t.Errorf("report = %+v, want nothing left", report)
	}
	if end, _ := next[dsh.TurnEnded](t, s); end.Outcome != dsh.Stopped {
		t.Errorf("turn ended %s, want stopped", end.Outcome)
	}
}

func TestStopReportsWhatItLeavesRunning(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) {
		if turn.Notice != "" {
			return
		}
		turn.Background("npm run dev")
		turn.BashForever("sleep 100")
	})
	_, s := start(t, srv)
	send(t, s, "跑")
	bg, _ := next[dsh.BackgroundStarted](t, s)
	next[dsh.ToolStarted](t, s)
	queued := send(t, s, "还有")

	report, err := s.Stop(testContext(t), dsh.StopOptions{})
	if err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if len(report.Running) != 1 || report.Running[0].ID != bg.Job.ID || report.Running[0].Label != "npm run dev" {
		t.Errorf("Running = %+v, want the background command", report.Running)
	}
	if !slices.Equal(report.Queued, []string{queued}) {
		t.Errorf("Queued = %v, want [%s]", report.Queued, queued)
	}

	if err := s.Withdraw(testContext(t), queued); err != nil {
		t.Errorf("Withdraw: %v", err)
	}
	if err := s.Withdraw(testContext(t), queued); !errors.Is(err, dsh.ErrNotQueued) {
		t.Errorf("second Withdraw: %v, want ErrNotQueued", err)
	}
	report, err = s.Stop(testContext(t), dsh.StopOptions{Background: true})
	if err != nil {
		t.Fatalf("Stop with Background: %v", err)
	}
	if len(report.Running) != 0 || len(report.Queued) != 0 {
		t.Errorf("report = %+v, want nothing left", report)
	}
}

// Ending a background command wakes the model up. A stop that does not see
// this through leaves the whale working.
func TestStopAlsoStopsTheTurnItWakesUp(t *testing.T) {
	srv := dshtest.New(t)
	woken := make(chan struct{}, 1)
	srv.OnPrompt(func(turn *dshtest.Turn) {
		if turn.Notice != "" {
			woken <- struct{}{}
			turn.BashForever("rm -r build")
		}
		turn.Background("sleep 100")
	})
	_, s := start(t, srv)
	send(t, s, "跑")
	next[dsh.TurnEnded](t, s)
	report, err := s.Stop(testContext(t), dsh.StopOptions{Background: true})
	if err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if len(report.Running) != 0 {
		t.Errorf("Running = %+v, want none", report.Running)
	}
	select {
	case <-woken:
	default:
		t.Fatal("the scenario did not wake the model up")
	}
	end, _ := next[dsh.TurnEnded](t, s)
	if end.Outcome != dsh.Stopped {
		t.Errorf("the woken turn ended %s, want stopped", end.Outcome)
	}
}

func TestStopOfAnIdleSessionIsNoError(t *testing.T) {
	_, s := start(t, dshtest.New(t))
	if _, err := s.Stop(testContext(t), dsh.StopOptions{Background: true}); err != nil {
		t.Errorf("Stop: %v", err)
	}
}

func TestStopWithoutConfirmationIsAnError(t *testing.T) {
	srv := dshtest.New(t)
	stuck := make(chan struct{})
	t.Cleanup(func() { close(stuck) })
	srv.OnPrompt(func(turn *dshtest.Turn) {
		turn.Say("想")
		<-stuck // deaf to the stop
	})
	_, s := start(t, srv)
	send(t, s, "跑")
	next[dsh.TextDelta](t, s)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if _, err := s.Stop(ctx, dsh.StopOptions{}); err == nil {
		t.Error("Stop claims success although the turn is still running")
	}
}

// dsh calls none of these tool calls failed.
func TestOnlyACommandThatExitsWithZeroSucceeded(t *testing.T) {
	srv := dshtest.New(t)
	want := []bool{true, false, false, false, false, false, false, false, false}
	srv.OnPrompt(func(turn *dshtest.Turn) {
		if turn.Notice != "" {
			return
		}
		turn.Bash("go test ./a", "ok")
		turn.BashEnds("go test ./b", "FAIL\n[exit code: 1]", "completed", "exit code: 1")
		turn.BashEnds("sleep 9", "[stopped: cancelled by the user]\n[killed by signal: SIGTERM]", "killed", "signal: SIGTERM; cancelled by the user")
		turn.BashEnds("sleep 9", "[timed out after 60000ms]", "killed", "killed before exit; timed out during preparation")
		turn.BashEnds("ls", "[sandbox: the command did not run]", "completed", "exit code: 0; [sandbox: the sandbox runner itself failed under read-only mode]")
		turn.BashEnds("ls", "spawn failed", "failed", "exit code: 0")
		// Of these dsh tells the end after the result, if at all.
		turn.BashPromoted("go test ./c", "ok\n").Finish("completed", "exit code: 0")
		turn.Background("go test ./d").Finish("completed", "exit code: 0")
		turn.Tool("read", "{}", "exit code: 0")
	})
	_, s := start(t, srv)
	send(t, s, "跑")
	_, events := next[dsh.TurnEnded](t, s)
	results := only[dsh.ToolFinished](events)
	if len(results) != len(want) {
		t.Fatalf("results = %+v", results)
	}
	for i, r := range results {
		if r.Succeeded != want[i] || r.Failed {
			t.Errorf("%d: %+v, want succeeded %v and not failed", i, r, want[i])
		}
	}
}

func approvalScript(asked *[]bool) func(*dshtest.Turn) {
	return func(turn *dshtest.Turn) {
		*asked = append(*asked, turn.Approval("write", `{"file_path":"/x"}`, "needs full access"))
		turn.Say("好")
	}
}

func TestApprovalCountsOnce(t *testing.T) {
	for _, allow := range []bool{true, false} {
		t.Run(fmt.Sprint(allow), func(t *testing.T) {
			srv := dshtest.New(t)
			var got []bool
			srv.OnPrompt(approvalScript(&got))
			_, s := start(t, srv)
			send(t, s, "写")
			ask, _ := next[dsh.ApprovalRequested](t, s)
			if ask.Tool != "write" || ask.Arguments != `{"file_path":"/x"}` || ask.Reason != "needs full access" {
				t.Errorf("request = %+v", ask)
			}
			ctx := testContext(t)
			if err := s.Approve(ctx, ask.ID, allow); err != nil {
				t.Fatalf("Approve: %v", err)
			}
			for _, again := range []bool{!allow, allow} {
				if err := s.Approve(ctx, ask.ID, again); !errors.Is(err, dsh.ErrAlreadyAnswered) {
					t.Errorf("second answer %v: %v, want ErrAlreadyAnswered", again, err)
				}
			}
			if err := s.Approve(ctx, "nope", allow); !errors.Is(err, dsh.ErrUnknownRequest) {
				t.Errorf("unknown request: %v, want ErrUnknownRequest", err)
			}
			if decided, _ := next[dsh.ApprovalDecided](t, s); decided.Allowed != allow || decided.CallID != ask.CallID {
				t.Errorf("decided = %+v, want allowed %v", decided, allow)
			}
			next[dsh.TurnEnded](t, s)
			if !slices.Equal(got, []bool{allow}) {
				t.Errorf("dsh took %v, want [%v]", got, allow)
			}
		})
	}
}

func TestStopWithdrawsAnOpenApproval(t *testing.T) {
	srv := dshtest.New(t)
	var got []bool
	srv.OnPrompt(approvalScript(&got))
	_, s := start(t, srv)
	send(t, s, "写")
	ask, _ := next[dsh.ApprovalRequested](t, s)
	if _, err := s.Stop(testContext(t), dsh.StopOptions{}); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if gone, _ := next[dsh.RequestWithdrawn](t, s); gone.ID != ask.ID {
		t.Errorf("withdrawn %s, want %s", gone.ID, ask.ID)
	}
	if err := s.Approve(testContext(t), ask.ID, true); !errors.Is(err, dsh.ErrWithdrawn) {
		t.Errorf("late answer: %v, want ErrWithdrawn", err)
	}
	if len(got) != 0 {
		t.Errorf("the tool ran with %v", got)
	}
}

func TestApprovalSurvivesAReconnect(t *testing.T) {
	srv := dshtest.New(t)
	var got []bool
	srv.OnPrompt(approvalScript(&got))
	_, s := start(t, srv)
	send(t, s, "写")
	ask, _ := next[dsh.ApprovalRequested](t, s)
	srv.Disconnect()
	if err := s.Approve(testContext(t), ask.ID, true); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	_, events := next[dsh.TurnEnded](t, s)
	if again := only[dsh.ApprovalRequested](events); len(again) != 0 {
		t.Errorf("the same request was reported again: %+v", again)
	}
	if !slices.Equal(got, []bool{true}) {
		t.Errorf("dsh took %v, want [true]", got)
	}
}

func TestAnswerLostOnTheWayBackIsNotCalledConfirmed(t *testing.T) {
	srv := dshtest.New(t)
	var got []bool
	srv.OnPrompt(approvalScript(&got))
	_, s := start(t, srv)
	send(t, s, "写")
	ask, _ := next[dsh.ApprovalRequested](t, s)
	srv.LoseAnswer("$events/result")
	if err := s.Approve(testContext(t), ask.ID, true); !errors.Is(err, dsh.ErrUnconfirmed) {
		t.Errorf("Approve: %v, want ErrUnconfirmed", err)
	}
	if decided, _ := next[dsh.ApprovalDecided](t, s); !decided.Allowed {
		t.Error("dsh's own record does not show the approval")
	}
}

func TestQuestionsAreAnsweredOrDeclined(t *testing.T) {
	srv := dshtest.New(t)
	got := make(chan []dsh.Answer, 1)
	question := dsh.Question{ID: "color", Header: "颜色", Text: "红还是蓝", Options: []dsh.Option{{Label: "红"}, {Label: "蓝"}}}
	srv.OnPrompt(func(turn *dshtest.Turn) { got <- turn.Ask(question) })
	_, s := start(t, srv)

	send(t, s, "问我")
	ask, _ := next[dsh.QuestionAsked](t, s)
	if !reflect.DeepEqual(ask.Questions, []dsh.Question{question}) {
		t.Errorf("questions = %+v", ask.Questions)
	}
	want := []dsh.Answer{{ID: "color", Selected: []string{"蓝"}}}
	if err := s.Approve(testContext(t), ask.ID, true); !errors.Is(err, dsh.ErrUnknownRequest) {
		t.Errorf("approving a question: %v, want ErrUnknownRequest", err)
	}
	if err := s.Answer(testContext(t), ask.ID, want); err != nil {
		t.Fatalf("Answer: %v", err)
	}
	if a := <-got; !reflect.DeepEqual(a, want) {
		t.Errorf("the model read %+v, want %+v", a, want)
	}

	send(t, s, "再问")
	ask, _ = next[dsh.QuestionAsked](t, s)
	if err := s.Decline(testContext(t), ask.ID); err != nil {
		t.Fatalf("Decline: %v", err)
	}
	if a := <-got; a != nil {
		t.Errorf("the model read %+v after a decline", a)
	}
}

func TestCompact(t *testing.T) {
	srv := dshtest.New(t)
	release := make(chan struct{})
	srv.OnPrompt(func(turn *dshtest.Turn) {
		switch turn.Prompt {
		case "auto":
			turn.Compact()
		case "wait":
			turn.Say("想")
			turn.Hold(release)
		}
		turn.Say("好")
	})
	_, s := start(t, srv)
	ctx := testContext(t)
	if err := s.Compact(ctx); !errors.Is(err, dsh.ErrNothingToCompact) {
		t.Errorf("empty session: %v, want ErrNothingToCompact", err)
	}
	send(t, s, "auto")
	if e, _ := next[dsh.CompactionEnded](t, s); e.Manual || e.Err != "" {
		t.Errorf("compaction by dsh = %+v, want automatic and without error", e)
	}
	next[dsh.TurnEnded](t, s)
	if err := s.Compact(ctx); err != nil {
		t.Errorf("Compact: %v", err)
	}
	if e, _ := next[dsh.CompactionEnded](t, s); !e.Manual {
		t.Errorf("compaction by us = %+v, want manual", e)
	}
	send(t, s, "wait")
	next[dsh.TextDelta](t, s)
	var refused *dsh.CompactError
	if err := s.Compact(ctx); !errors.As(err, &refused) {
		t.Errorf("during a turn: %v, want a *CompactError", err)
	}
	close(release)
}

func TestFailedTurnsTellWhatToDo(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) {
		code, _, _ := strings.Cut(turn.Prompt, " ")
		if code == "LOGIN" {
			turn.ExpireLogin()
		}
		turn.Say("半句")
		turn.Fail(code, "mock", 400)
	})
	_, s := start(t, srv)
	for code, want := range map[string]dsh.ErrorKind{
		"ACCOUNT_SIGN_IN_REQUIRED": dsh.NotSignedIn, "ACCOUNT_QUOTA": dsh.QuotaExceeded,
		"RATE_LIMIT": dsh.RateLimited, "TRANSPORT": dsh.Offline, "SERVER": dsh.ServerFailed,
		"INVALID_REQUEST": dsh.Refused, "SOMETHING_NEW": dsh.Unknown, "LOGIN": dsh.LoginExpired,
	} {
		send(t, s, code)
		end, events := next[dsh.TurnEnded](t, s)
		if end.Outcome != dsh.Failed || end.Err == nil || end.Err.Kind != want {
			t.Errorf("%s: turn ended %s with %+v, want %s", code, end.Outcome, end.Err, want)
		}
		if left := deltas(events); len(left) != 0 {
			t.Errorf("%s: the failed draft was not taken back: %v", code, left)
		}
	}
}

func TestRetryTakesTheDraftBack(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) {
		turn.Say("半句")
		turn.Retry("TRANSPORT", "cut", 0)
		turn.Say("整句")
	})
	_, s := start(t, srv)
	send(t, s, "说")
	_, events := next[dsh.TurnEnded](t, s)
	if r := only[dsh.Retrying](events); len(r) != 1 || r[0].Cause.Kind != dsh.Offline || r[0].Wait != 500500*time.Microsecond {
		t.Errorf("retries = %+v", r)
	}
	message := only[dsh.AssistantMessage](events)[0]
	if got := deltas(events); len(got) != 1 || got[message.Attempt] != "整句" {
		t.Errorf("deltas = %v, want only the second draft", got)
	}
}

func TestBackgroundCommandIsFollowedToItsEnd(t *testing.T) {
	srv := dshtest.New(t)
	jobs := make(chan *dshtest.Job, 1)
	srv.OnPrompt(func(turn *dshtest.Turn) {
		if turn.Notice == "" {
			jobs <- turn.Background("make")
		}
		turn.Say("好")
	})
	_, s := start(t, srv)
	send(t, s, "跑")
	_, events := next[dsh.TurnEnded](t, s)
	if r := only[dsh.ToolFinished](events)[0]; !r.Background {
		t.Errorf("tool result = %+v, want Background", r)
	}
	started := only[dsh.BackgroundStarted](events)[0]
	(<-jobs).Finish("completed", "exit code: 0")
	ended, _ := next[dsh.BackgroundEnded](t, s)
	if ended.Job != started.Job || ended.Status != "completed" || ended.Detail != "exit code: 0" {
		t.Errorf("ended = %+v, started %+v", ended, started)
	}
	if woken, _ := next[dsh.TurnEnded](t, s); len(woken.RequestIDs) != 0 {
		t.Errorf("the turn dsh started itself claims prompts %v", woken.RequestIDs)
	}
}

func TestCrashIsReportedAndSessionsContinue(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) {
		if turn.Prompt == "后台任务" {
			turn.BashForever("sleep 100")
		}
		turn.Say("在")
	})
	cfg := srv.Config(plainWhale())
	c := startClient(t, cfg)
	s, err := c.NewSession(testContext(t), dsh.SessionOptions{Whale: "xiaolan"})
	if err != nil {
		t.Fatal(err)
	}
	send(t, s, "在吗")
	next[dsh.TurnEnded](t, s)
	lost := send(t, s, "后台任务")
	seen, _ := next[dsh.ToolStarted](t, s)
	waiting := send(t, s, "排队")
	time.Sleep(dshtest.WriteLag) // or it would be lost

	srv.Crash()
	var crash *dsh.CrashError
	if _, err := s.Next(testContext(t)); !errors.As(err, &crash) || crash.ExitCode != 137 {
		t.Fatalf("Next after the crash: %v, want a *CrashError with code 137", err)
	}
	<-c.Done()
	if !errors.As(c.Err(), &crash) {
		t.Fatalf("Err = %v, want a *CrashError", c.Err())
	}
	if _, err := s.Send(testContext(t), dsh.Prompt{Text: "x"}); !errors.As(err, &crash) {
		t.Errorf("Send after the crash: %v, want a *CrashError", err)
	}

	c = startClient(t, cfg)
	s, err = c.OpenSession(testContext(t), s.ID(), seen.Seq)
	if err != nil {
		t.Fatalf("OpenSession: %v", err)
	}
	if s.Whale() != "xiaolan" {
		t.Errorf("Whale = %q", s.Whale())
	}
	end, events := next[dsh.TurnEnded](t, s)
	if end.Outcome != dsh.Interrupted || end.Seq <= seen.Seq {
		t.Errorf("the lost turn ended %+v, want interrupted", end)
	}
	if bg := only[dsh.BackgroundStarted](events); len(bg) != 0 {
		t.Errorf("a command that died with dsh is reported as running: %+v", bg)
	}
	// Only its end lies after the entry we continued from.
	if len(end.RequestIDs) != 0 {
		t.Errorf("RequestIDs = %v, the prompt %s was read before that entry", end.RequestIDs, lost)
	}

	now := send(t, s, "还在吗")
	for _, want := range []string{waiting, now} {
		if end, _ := next[dsh.TurnEnded](t, s); !slices.Equal(end.RequestIDs, []string{want}) {
			t.Errorf("turn answered %v, want %s", end.RequestIDs, want)
		}
	}
}

func TestOpenSessionFetchesAllOfALongHistory(t *testing.T) {
	srv := dshtest.New(t)
	cfg := srv.Config(plainWhale())
	c := startClient(t, cfg)
	s, err := c.NewSession(testContext(t), dsh.SessionOptions{Whale: "xiaolan"})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for i := range 120 {
		ids = append(ids, send(t, s, fmt.Sprint(i)))
		next[dsh.TurnEnded](t, s)
	}
	c.Close(testContext(t))
	c = startClient(t, cfg)
	if s, err = c.OpenSession(testContext(t), s.ID(), -1); err != nil {
		t.Fatalf("OpenSession: %v", err)
	}
	for i, want := range ids {
		if end, _ := next[dsh.TurnEnded](t, s); !slices.Equal(end.RequestIDs, []string{want}) {
			t.Fatalf("turn %d answered %v, want %s", i, end.RequestIDs, want)
		}
	}
	if _, err := c.OpenSession(testContext(t), "session-none", -1); err == nil {
		t.Error("an unknown session was opened")
	}
}

func TestSlowReaderLosesNothingAndApprovalsGetThrough(t *testing.T) {
	srv := dshtest.New(t)
	const calls = 30
	big := strings.Repeat("鲸", 100_000) // 300 KB
	srv.OnPrompt(func(turn *dshtest.Turn) {
		for i := range calls {
			turn.Tool("read", fmt.Sprintf(`{"n":%d}`, i), big)
		}
		turn.Approval("write", `{"file_path":"/x"}`, "why")
		turn.Say("完")
	})
	_, s := start(t, srv)
	send(t, s, "读很多")
	// Nobody reads a single event while 9 MB come in. The approval behind them
	// must get to us all the same. What is asked is that nothing is lost and
	// nothing waits behind the rest, not how fast: with the race detector on a
	// busy machine 9 MB take longer than the limit the other tests share.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	err := dsh.ErrUnknownRequest
	for errors.Is(err, dsh.ErrUnknownRequest) {
		time.Sleep(10 * time.Millisecond)
		err = s.Approve(ctx, srv.Waiting(s.ID()), true)
	}
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	results, answered := 0, false
	for {
		e, err := s.Next(ctx)
		if err != nil {
			t.Fatalf("Next: %v after %d results", err, results)
		}
		switch e := e.(type) {
		case dsh.ApprovalRequested:
			if e.Arguments != `{"file_path":"/x"}` {
				t.Errorf("approval arguments = %q", e.Arguments)
			}
			if results == calls {
				t.Error("the approval waited behind 9 MB of events")
			}
			answered = true
		case dsh.ToolStarted:
			if want := fmt.Sprintf(`{"n":%d}`, results); e.Name == "read" && e.Arguments != want {
				t.Fatalf("call %s came in place of %s", e.Arguments, want)
			}
		case dsh.ToolFinished:
			if e.Text == big {
				results++
			}
		case dsh.TurnEnded:
			if results != calls || !answered {
				t.Fatalf("got %d of %d results, approval seen: %v", results, calls, answered)
			}
			return
		}
	}
}

func TestStartRefusesToRunSick(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*dshtest.Server)
		check func(error) bool
	}{
		{"unknown version", func(s *dshtest.Server) { s.SetVersion("0.4.0-alpha.1") }, func(err error) bool {
			var v *dsh.VersionError
			return errors.As(err, &v) && v.Got == "0.4.0-alpha.1"
		}},
		{"missing part", func(s *dshtest.Server) {
			s.StaySilent()
			s.Warn("dsh: warning: 1 entry did not activate", "sandbox-policy: Error: no such directory")
		}, func(err error) bool {
			var p *dsh.PartsError
			return errors.As(err, &p) && len(p.Warnings) == 2
		}},
		{"signed out", func(s *dshtest.Server) { s.SignOut() }, func(err error) bool { return errors.Is(err, dsh.ErrNotSignedIn) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := dshtest.New(t)
			tc.setup(srv)
			c, err := dsh.Start(testContext(t), srv.Config(plainWhale()))
			if c != nil || !tc.check(err) {
				t.Fatalf("Start = %v, %v", c, err)
			}
		})
	}
}

func TestStartGivesUpOnASilentDSH(t *testing.T) {
	srv := dshtest.New(t)
	srv.StaySilent()
	srv.Warn("waiting for something")
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_, err := dsh.Start(ctx, srv.Config(plainWhale()))
	var silent *dsh.StartError
	if !errors.As(err, &silent) || !strings.Contains(silent.Stderr, "waiting for something") {
		t.Fatalf("Start: %v, want a *StartError with dsh's words", err)
	}
}

// One whale's trouble stays with that whale.
func TestBrokenWhaleLeavesTheOthersAlone(t *testing.T) {
	srv := dshtest.New(t)
	srv.BreakWhale("xiaolan", "initial connection failed")
	other := plainWhale()
	other.ID = "xiaobai"
	c := startClient(t, srv.Config(plainWhale(), other))
	broken := func(err error) bool {
		var p *dsh.PresetError
		return errors.As(err, &p) && p.Whale == "xiaolan" && p.Reason == "initial connection failed"
	}
	if err := c.WhaleErr("xiaolan"); !broken(err) {
		t.Errorf("WhaleErr = %v, want the reason", err)
	}
	if _, err := c.NewSession(testContext(t), dsh.SessionOptions{Whale: "xiaolan"}); !broken(err) {
		t.Errorf("NewSession = %v, want the reason", err)
	}
	if err := c.WhaleErr("xiaobai"); err != nil {
		t.Errorf("WhaleErr of the healthy whale = %v", err)
	}
	s := open(t, c, "xiaobai")
	send(t, s, "在吗")
	next[dsh.TurnEnded](t, s)
}

// named gives a plain whale by another name, with all it takes to be added.
func named(srv *dshtest.Server, id string) dsh.Whale {
	w := plainWhale()
	w.ID = id
	return srv.Config(w).Whales[0]
}

func TestAWhaleIsAddedWhileAnotherIsAtWork(t *testing.T) {
	srv := dshtest.New(t)
	release := make(chan struct{})
	srv.OnPrompt(func(turn *dshtest.Turn) {
		if turn.Prompt == "干活" {
			<-release
		}
		turn.Say("好")
	})
	c, s := start(t, srv)
	send(t, s, "干活")
	fresh := named(srv, "xiaobai")
	if _, err := c.NewSession(testContext(t), dsh.SessionOptions{Whale: "xiaobai"}); err == nil {
		t.Error("a whale nobody added has a session")
	}
	if err := c.AddWhale(testContext(t), fresh); err != nil {
		t.Fatal(err)
	}
	if err := c.WhaleErr("xiaobai"); err != nil {
		t.Error(err)
	}
	other := open(t, c, "xiaobai")
	send(t, other, "在吗")
	if end, _ := next[dsh.TurnEnded](t, other); end.Outcome != dsh.Completed {
		t.Errorf("the new one: %+v", end)
	}
	close(release)
	if end, _ := next[dsh.TurnEnded](t, s); end.Outcome != dsh.Completed {
		t.Errorf("the one at work: %+v", end)
	}
	if err := c.AddWhale(testContext(t), fresh); err == nil {
		t.Error("the same whale was added twice")
	}
}

// A whale that dsh does not take up must not leave a trace, or the next start
// of the others would be with a file nobody checked.
func TestAWhaleThatCannotBeAddedLeavesAllAsItWas(t *testing.T) {
	srv := dshtest.New(t)
	cfg := srv.Config(plainWhale())
	c := startClient(t, cfg)
	patch := func() string {
		data, err := os.ReadFile(filepath.Join(cfg.DataDir, "mywhale.patch.json"))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	was := patch()
	odd := named(srv, "xiaobai")
	odd.Tools = append(slices.Clone(odd.Tools), "web_search")
	if err := c.AddWhale(testContext(t), odd); !errors.Is(err, dsh.ErrNeedsRestart) {
		t.Errorf("one with a tool the others do not have: %v", err)
	}
	srv.StayUnmoved()
	plain := named(srv, "xiaobai")
	short, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if err := c.AddWhale(short, plain); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("one that dsh does not take up: %v", err)
	}
	if patch() != was {
		t.Error("the configuration was not put back")
	}
	if _, err := c.NewSession(testContext(t), dsh.SessionOptions{Whale: "xiaobai"}); err == nil {
		t.Error("it has a session")
	}
}

// The tools a later whale may have are known to dsh from the start, and shown to
// nobody else.
func TestAWhaleIsAddedWithAToolThatWasAnnounced(t *testing.T) {
	srv := dshtest.New(t)
	cfg := srv.Config(plainWhale())
	const later = dsh.ToolPrefix + "would_do"
	cfg.Later = []string{later}
	srv.OnPrompt(func(turn *dshtest.Turn) { turn.Say("好") })
	c := startClient(t, cfg)
	fresh := named(srv, "xiaobai")
	fresh.Tools = append(slices.Clone(fresh.Tools), later)
	fresh.ToolServer = &dsh.ToolServer{URL: "http://127.0.0.1:1/mcp", Token: "x"}
	if err := c.AddWhale(testContext(t), fresh); err != nil {
		t.Fatal(err)
	}
	// A turn fails when the whale is shown a tool it was not given, and when it is
	// not shown one that it was.
	for _, id := range []string{"xiaolan", "xiaobai"} {
		s := open(t, c, id)
		send(t, s, "在吗")
		if end, _ := next[dsh.TurnEnded](t, s); end.Outcome != dsh.Completed {
			t.Errorf("%s: %+v", id, end)
		}
	}
	cfg.Later = []string{"bash"}
	if _, err := cfg.Patch(); err == nil {
		t.Error("a tool of dsh was announced")
	}
}

func TestABrokenWhaleIsAddedAsBroken(t *testing.T) {
	srv := dshtest.New(t)
	srv.BreakWhale("xiaobai", "initial connection failed")
	c := startClient(t, srv.Config(plainWhale()))
	fresh := named(srv, "xiaobai")
	if err := c.AddWhale(testContext(t), fresh); err != nil {
		t.Fatal(err)
	}
	var p *dsh.PresetError
	if err := c.WhaleErr("xiaobai"); !errors.As(err, &p) || p.Reason != "initial connection failed" {
		t.Errorf("WhaleErr = %v", err)
	}
	if err := c.WhaleErr("xiaolan"); err != nil {
		t.Errorf("the other one: %v", err)
	}
}

// DeepSeek decides whether an account gets web_search.
func TestAnOptionalToolMayBeMissing(t *testing.T) {
	srv := dshtest.New(t)
	w := plainWhale()
	w.Tools = append(w.Tools, "web_search")
	w.Optional = []string{"web_search"}
	c := startClient(t, srv.Config(w))
	srv.HideTool("web_search")
	s := open(t, c, "xiaolan")
	send(t, s, "在吗")
	if got, _ := next[dsh.ToolsChecked](t, s); !slices.Equal(got.Missing, []string{"web_search"}) {
		t.Errorf("checked = %+v", got)
	}
	if end, _ := next[dsh.TurnEnded](t, s); end.Outcome != dsh.Completed || c.WhaleErr("xiaolan") != nil {
		t.Errorf("end = %+v, %v", end, c.WhaleErr("xiaolan"))
	}
	w.Optional = []string{"nothing"}
	if _, err := srv.Config(w).Patch(); err == nil {
		t.Error("an optional tool that is not among Tools was taken")
	}
}

// Wrong tools only show once a turn runs. The whale then stops for good, its
// running work included, and the others go on.
func TestWrongToolsStopTheWhale(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*dshtest.Server)
		check func(*dsh.ToolsError) bool
	}{
		{"tool missing", func(s *dshtest.Server) { s.HideTool("write") }, func(e *dsh.ToolsError) bool {
			return slices.Equal(e.Missing, []string{"write"}) && e.Unexpected == nil
		}},
		{"tool too many", func(s *dshtest.Server) { s.AddTool("cua_run_code") }, func(e *dsh.ToolsError) bool {
			return slices.Equal(e.Unexpected, []string{"cua_run_code"}) && e.Missing == nil
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := dshtest.New(t)
			srv.OnPrompt(func(turn *dshtest.Turn) { turn.Say("好") })
			w, other := plainWhale(), plainWhale()
			other.ID, other.Tools = "xiaobai", []string{"read", "cua_run_code"}
			c := startClient(t, srv.Config(w, other))
			s, idle, healthy := open(t, c, "xiaolan"), open(t, c, "xiaolan"), open(t, c, "xiaobai")
			tc.setup(srv)
			srv.OnPrompt(func(turn *dshtest.Turn) {
				if turn.Prompt == "干活" {
					turn.BashForever("sleep 1000")
				}
			})
			send(t, s, "干活")
			check := func(err error) {
				t.Helper()
				var e *dsh.ToolsError
				if !errors.As(err, &e) || e.Whale != "xiaolan" || !tc.check(e) {
					t.Errorf("err = %v", err)
				}
			}
			ended := func(s *dsh.Session) error {
				for {
					if _, err := s.Next(testContext(t)); err != nil {
						return err
					}
				}
			}
			check(ended(s))
			check(ended(idle))
			check(c.WhaleErr("xiaolan"))
			_, err := c.NewSession(testContext(t), dsh.SessionOptions{Whale: "xiaolan"})
			check(err)
			s.Close()
			_, err = c.OpenSession(testContext(t), s.ID(), -1)
			check(err)
			for ctx := testContext(t); srv.Running(s.ID()); {
				if ctx.Err() != nil {
					t.Fatal("the whale with the wrong tools works on")
				}
				time.Sleep(time.Millisecond)
			}

			send(t, healthy, "在吗")
			if end, _ := next[dsh.TurnEnded](t, healthy); end.Outcome != dsh.Completed || c.Err() != nil {
				t.Errorf("end = %+v, Err = %v, the other whale should not notice", end, c.Err())
			}
		})
	}
}

func kitWhale() dsh.Whale {
	w := plainWhale()
	w.Kit = &dsh.Kit{
		ToolServer: dsh.ToolServer{URL: "http://127.0.0.1:1/kit", Token: "kit-token"},
		Tools:      []string{"mcp__mywhale-kit__routine_create", "mcp__mywhale-kit__skill_draft"},
	}
	return w
}

// The tools of the kit are not there at first, and are once the model has loaded
// them. Neither is wrong.
func TestToolsOfTheKitComeWhenTheyAreLoaded(t *testing.T) {
	srv := dshtest.New(t)
	c := startClient(t, srv.Config(kitWhale()))
	s := open(t, c, "xiaolan")
	const load, create = "mcp__mywhale-kit__load_tools", "mcp__mywhale-kit__routine_create"
	var before, after []string
	srv.OnPrompt(func(turn *dshtest.Turn) {
		before = turn.Shown()
		turn.Load("routine_create")
		after = turn.Shown()
	})
	send(t, s, "提醒我")
	if end, _ := next[dsh.TurnEnded](t, s); end.Outcome != dsh.Completed || c.WhaleErr("xiaolan") != nil {
		t.Fatalf("end = %+v, %v", end, c.WhaleErr("xiaolan"))
	}
	if !slices.Contains(before, load) || slices.Contains(before, create) || !slices.Contains(after, create) || slices.Contains(after, "mcp__mywhale-kit__skill_draft") {
		t.Errorf("shown %v, and then %v", before, after)
	}
}

// Without what loads them the model could never get at the tools of the kit. And
// a tool of the kit that is not known to be one is a tool too many.
func TestAKitThatIsNotAsItShouldBeStopsTheWhale(t *testing.T) {
	for name, tc := range map[string]struct {
		setup               func(*dshtest.Server)
		missing, unexpected []string
	}{
		"nothing to load with": {func(s *dshtest.Server) { s.HideTool("mcp__mywhale-kit__load_tools") }, []string{"mcp__mywhale-kit__load_tools"}, nil},
		"a tool nobody listed": {func(s *dshtest.Server) { s.AddTool("mcp__mywhale-kit__format_disk") }, nil, []string{"mcp__mywhale-kit__format_disk"}},
	} {
		t.Run(name, func(t *testing.T) {
			srv := dshtest.New(t)
			tc.setup(srv)
			c := startClient(t, srv.Config(kitWhale()))
			s := open(t, c, "xiaolan")
			send(t, s, "在吗")
			var err error
			for err == nil {
				_, err = s.Next(testContext(t))
			}
			var wrong *dsh.ToolsError
			if !errors.As(err, &wrong) || !slices.Equal(wrong.Missing, tc.missing) || !slices.Equal(wrong.Unexpected, tc.unexpected) {
				t.Errorf("err = %v", err)
			}
		})
	}
}

// Uploading is a setting of the whole process, so no whale can go on.
func TestSessionLogUploadStopsEverything(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) { turn.UploadSessionLog() })
	c, s := start(t, srv)
	send(t, s, "在吗")
	var err error
	for err == nil {
		_, err = s.Next(testContext(t))
	}
	if !errors.Is(err, dsh.ErrSessionLogUploaded) {
		t.Errorf("Next: %v", err)
	}
	<-c.Done()
	if !errors.Is(c.Err(), dsh.ErrSessionLogUploaded) {
		t.Errorf("Err: %v", c.Err())
	}
}

func TestCloseEndsEverything(t *testing.T) {
	srv := dshtest.New(t)
	c, s := start(t, srv)
	if err := c.Close(testContext(t)); err != nil {
		t.Fatalf("Close: %v", err)
	}
	select {
	case <-c.Done():
	default:
		t.Error("Done is open after Close")
	}
	if _, err := s.Next(testContext(t)); !errors.Is(err, dsh.ErrClosed) {
		t.Errorf("Next: %v, want ErrClosed", err)
	}
	if err := c.Close(testContext(t)); err != nil {
		t.Errorf("second Close: %v", err)
	}
}

// Errors end up on screen and in logs.
func TestErrorsHideSecrets(t *testing.T) {
	srv := dshtest.New(t)
	w := plainWhale()
	w.Tools = append(w.Tools, dsh.ToolPrefix+"memory_search")
	w.ToolServer = &dsh.ToolServer{URL: "http://127.0.0.1:1/mcp", Token: "tool-token"}
	w.Kit = kitWhale().Kit
	cfg := srv.Config(w)
	srv.Warn("sent Bearer tool-token", "and kit-token", "open http://127.0.0.1:1234/?token=login-token")
	srv.BreakWhale("xiaolan", "refused tool-token")
	c := startClient(t, cfg)
	srv.Crash()
	<-c.Done()
	text := c.Err().Error() + c.WhaleErr("xiaolan").Error()
	for _, secret := range []string{"tool-token", "kit-token", "login-token"} {
		if strings.Contains(text, secret) {
			t.Errorf("%q holds %s", text, secret)
		}
	}
	if !strings.Contains(text, "sent Bearer [hidden]") {
		t.Errorf("%q lost what dsh said", text)
	}
}
