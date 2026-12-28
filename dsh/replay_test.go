package dsh_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/liustack/mywhale/dsh"
	"github.com/liustack/mywhale/dsh/dshtest"
)

// These tests play messages recorded from the real dsh. A change in what they
// expect means dsh changed, or we read it wrong before.

func replay(t *testing.T, name string) *dsh.Session {
	t.Helper()
	srv := dshtest.New(t)
	c := startClient(t, srv.Config(dshtest.Replay(srv, name)))
	s, err := c.NewSession(testContext(t), dsh.SessionOptions{Whale: "whale-a"})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	return s
}

func TestRecordedTurn(t *testing.T) {
	s := replay(t, "turn")
	id := send(t, s, "介绍灯塔")
	end, events := next[dsh.TurnEnded](t, s)
	if end.Outcome != dsh.Completed || !slices.Equal(end.RequestIDs, []string{id}) {
		t.Errorf("end = %+v", end)
	}
	written := deltas(events)
	messages := only[dsh.AssistantMessage](events)
	if len(messages) < 2 {
		t.Fatalf("messages = %+v", messages)
	}
	for _, m := range messages {
		if m.Attempt == "" || written[m.Attempt] != m.Text {
			t.Errorf("deltas = %q, message = %q", written[m.Attempt], m.Text)
		}
	}
	call, result := only[dsh.ToolStarted](events)[0], only[dsh.ToolFinished](events)[0]
	if call.Name != "bash" || !strings.Contains(call.Arguments, "ls /nope") {
		t.Errorf("call = %+v", call)
	}
	if !strings.Contains(result.Text, "[exit code: 1]") || result.Background || result.Failed || result.Succeeded {
		t.Errorf("result = %+v, want neither failed nor succeeded", result)
	}
	if u := only[dsh.UsageReported](events); len(u) != len(messages) || u[0].Total == 0 || u[0].Window != 1048576 {
		t.Errorf("usage = %+v", u)
	}
}

// What a call is about shows while the model still writes the rest of it.
func TestRecordedCallsShowBeforeTheyAreWhole(t *testing.T) {
	s := replay(t, "turn")
	send(t, s, "介绍灯塔")
	call, events := next[dsh.ToolStarted](t, s)
	drafts := only[dsh.ToolDrafted](events)
	if len(drafts) != 1 || drafts[0].Name != "bash" || drafts[0].CallID != call.CallID || drafts[0].Attempt == "" {
		t.Fatalf("drafts = %+v, want one of the call %s", drafts, call.CallID)
	}
	if got := drafts[0].Arguments; got != `{"description": "Echo hi and list nonexistent dir"}` {
		t.Errorf("arguments written by then = %s", got)
	}

	s = replay(t, "approval")
	send(t, s, "写")
	ask, events := next[dsh.ApprovalRequested](t, s)
	var file struct {
		Path string `json:"file_path"`
	}
	drafts = only[dsh.ToolDrafted](events)
	if len(drafts) == 0 || json.Unmarshal([]byte(drafts[0].Arguments), &file) != nil || !strings.HasSuffix(file.Path, "/out.txt") || strings.Contains(drafts[0].Arguments, "content") {
		t.Errorf("drafts = %+v of %s, want the path alone at first", drafts, ask.Arguments)
	}
}

func TestRecordedApproval(t *testing.T) {
	s := replay(t, "approval")
	for _, allow := range []bool{true, false} {
		send(t, s, "写")
		ask, _ := next[dsh.ApprovalRequested](t, s)
		if ask.Tool != "write" || !strings.Contains(ask.Arguments, "danger-full-access") || ask.Reason == "" {
			t.Errorf("request = %+v", ask)
		}
		if err := s.Approve(testContext(t), ask.ID, allow); err != nil {
			t.Fatalf("Approve: %v", err)
		}
		if d, _ := next[dsh.ApprovalDecided](t, s); d.Allowed != allow || d.CallID != ask.CallID {
			t.Errorf("decided = %+v, want allowed %v", d, allow)
		}
		if r, _ := next[dsh.ToolFinished](t, s); r.Failed == allow {
			t.Errorf("allowed %v, but the tool returned %+v", allow, r)
		}
		next[dsh.TurnEnded](t, s)
	}
}

func TestRecordedQuestion(t *testing.T) {
	s := replay(t, "question")
	send(t, s, "问我颜色")
	ask, _ := next[dsh.QuestionAsked](t, s)
	q := ask.Questions[0]
	if q.ID == "" || q.Text == "" || len(q.Options) != 2 || q.Options[0].Label != "红色" || q.Options[0].Description == "" || !q.MultiSelect {
		t.Errorf("question = %+v", q)
	}
	if err := s.Answer(testContext(t), ask.ID, []dsh.Answer{{ID: q.ID, Selected: []string{"红色"}}}); err != nil {
		t.Fatalf("Answer: %v", err)
	}
	if r, _ := next[dsh.ToolFinished](t, s); !strings.Contains(r.Text, "红色") {
		t.Errorf("result = %+v", r)
	}
	next[dsh.TurnEnded](t, s)
	send(t, s, "问我猫狗")
	ask, _ = next[dsh.QuestionAsked](t, s)
	if _, err := s.Stop(testContext(t), dsh.StopOptions{}); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if w, _ := next[dsh.RequestWithdrawn](t, s); w.ID != ask.ID {
		t.Errorf("withdrawn %s, want %s", w.ID, ask.ID)
	}
	if end, _ := next[dsh.TurnEnded](t, s); end.Outcome != dsh.Stopped {
		t.Errorf("end = %+v", end)
	}
}

func TestRecordedStop(t *testing.T) {
	s := replay(t, "stop")
	send(t, s, "跑两条")
	bg, _ := next[dsh.BackgroundStarted](t, s)
	next[dsh.ToolStarted](t, s)
	report, err := s.Stop(testContext(t), dsh.StopOptions{})
	if err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if len(report.Running) != 1 || report.Running[0].ID != bg.Job.ID || report.Running[0].Label != "sleep 200" {
		t.Errorf("Running = %+v, want %+v", report.Running, bg.Job)
	}
	end, events := next[dsh.TurnEnded](t, s)
	if end.Outcome != dsh.Stopped {
		t.Errorf("end = %+v", end)
	}
	if r := only[dsh.ToolFinished](events); len(r) != 1 || !r[0].Failed {
		t.Errorf("the stopped command returned %+v", r)
	}
	if err := s.KillJob(testContext(t), bg.Job.ID); err != nil {
		t.Fatalf("KillJob: %v", err)
	}
	if e, _ := next[dsh.BackgroundEnded](t, s); e.Job != bg.Job || e.Status != "killed" {
		t.Errorf("ended = %+v", e)
	}
}

func TestRecordedStopInMidSentence(t *testing.T) {
	s := replay(t, "stop-talking")
	send(t, s, "写长文")
	next[dsh.TextDelta](t, s)
	if _, err := s.Stop(testContext(t), dsh.StopOptions{}); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	end, events := next[dsh.TurnEnded](t, s)
	if end.Outcome != dsh.Stopped {
		t.Errorf("end = %+v", end)
	}
	// dsh keeps the half answer, and the model remembers it.
	if m := only[dsh.AssistantMessage](events); len(m) != 1 || m[0].Text == "" {
		t.Errorf("messages = %+v, want the half answer", m)
	}
}

func TestRecordedCompaction(t *testing.T) {
	s := replay(t, "compact")
	send(t, s, "记住暗号")
	next[dsh.TurnEnded](t, s)
	if err := s.Compact(testContext(t)); err != nil {
		t.Fatalf("Compact: %v", err)
	}
	start, _ := next[dsh.CompactionStarted](t, s)
	end, _ := next[dsh.CompactionEnded](t, s)
	if !start.Manual || end.ID != start.ID || end.Err != "" {
		t.Errorf("start = %+v, end = %+v", start, end)
	}
	send(t, s, "暗号是什么")
	if m, _ := next[dsh.AssistantMessage](t, s); !strings.Contains(m.Text, "MANGO-77") {
		t.Errorf("message = %+v", m)
	}
}

func TestRecordedCompactionWithoutEffect(t *testing.T) {
	s := replay(t, "compact-failed")
	send(t, s, "记住暗号")
	next[dsh.TurnEnded](t, s)
	var failed *dsh.CompactError
	if err := s.Compact(testContext(t)); !errors.As(err, &failed) {
		t.Fatalf("Compact: %v, want a *CompactError", err)
	}
	if end, _ := next[dsh.CompactionEnded](t, s); end.Err == "" {
		t.Errorf("end = %+v, want the reason", end)
	}
}

func TestRecordedAutomaticCompaction(t *testing.T) {
	s := replay(t, "auto-compact")
	for _, text := range []string{"鲸歌", "灯塔", "海流", "暗号"} {
		send(t, s, text)
		end, events := next[dsh.TurnEnded](t, s)
		if end.Outcome != dsh.Completed {
			t.Fatalf("end = %+v", end)
		}
		if done := only[dsh.CompactionEnded](events); (len(done) > 0) != (text == "暗号") {
			t.Errorf("%s: compactions = %+v", text, done)
		} else if len(done) > 0 && done[0].Manual {
			t.Errorf("compaction = %+v, want automatic", done[0])
		}
	}
}

func TestRecordedReconnect(t *testing.T) {
	s := replay(t, "reconnect")
	send(t, s, "写历史")
	_, events := next[dsh.TurnEnded](t, s)
	m := only[dsh.AssistantMessage](events)
	if len(m) != 1 {
		t.Fatalf("messages = %+v", m)
	}
	if got := deltas(events)[m[0].Attempt]; got != m[0].Text {
		t.Errorf("deltas across the reconnect:\n got %q\nwant %q", got, m[0].Text)
	}
}

func TestRecordedRestart(t *testing.T) {
	srv := dshtest.New(t)
	c := startClient(t, srv.Config(dshtest.Replay(srv, "restart")))
	s, err := c.OpenSession(testContext(t), "session-9023b35d-92c6-4c99-a3ac-eb254d1a2f6c", -1)
	if err != nil {
		t.Fatalf("OpenSession: %v", err)
	}
	if end, _ := next[dsh.TurnEnded](t, s); end.Outcome != dsh.Completed {
		t.Errorf("first turn = %+v", end)
	}
	end, events := next[dsh.TurnEnded](t, s)
	if end.Outcome != dsh.Interrupted {
		t.Errorf("second turn = %+v, want interrupted", end)
	}
	if bg := only[dsh.BackgroundStarted](events); len(bg) != 0 {
		t.Errorf("the command that died is reported as running: %+v", bg)
	}
	id := send(t, s, "暗号是什么")
	end, events = next[dsh.TurnEnded](t, s)
	if end.Outcome != dsh.Completed || !slices.Equal(end.RequestIDs, []string{id}) {
		t.Errorf("third turn = %+v", end)
	}
	if m := only[dsh.AssistantMessage](events); m[len(m)-1].Text != "MANGO-77" {
		t.Errorf("messages = %+v", m)
	}
}

func TestRecordedFailures(t *testing.T) {
	for name, want := range map[string]dsh.ErrorKind{
		"quota": dsh.QuotaExceeded, "login-expired": dsh.LoginExpired, "retry": dsh.RateLimited,
	} {
		t.Run(name, func(t *testing.T) {
			s := replay(t, name)
			send(t, s, "你好")
			end, events := next[dsh.TurnEnded](t, s)
			if end.Outcome != dsh.Failed || end.Err == nil || end.Err.Kind != want {
				t.Errorf("end = %+v, %+v, want %s", end, end.Err, want)
			}
			if r := only[dsh.Retrying](events); (len(r) > 0) != (name == "retry") {
				t.Errorf("retries = %+v", r)
			}
		})
	}
}
