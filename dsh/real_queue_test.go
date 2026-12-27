//go:build dsh

package dsh_test

import (
	"errors"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/liustack/mywhale/dsh"
	"github.com/liustack/mywhale/dsh/dshtest"
)

// These run the real dsh with a model we play, because they need to know to the
// moment what the model has read. Nothing is paid.

func sendReal(t *testing.T, s *dsh.Session, id string, steer bool) {
	t.Helper()
	if _, err := s.Send(realContext(t), dsh.Prompt{RequestID: id, Text: "message " + id, Steer: steer}); err != nil {
		t.Fatalf("Send %s: %v", id, err)
	}
}

// answer is a model call the test has to answer.
type answer struct {
	*dshtest.Reply
	request string
	done    chan struct{}
}

func playByHand(fake *dshtest.Model) <-chan answer {
	calls := make(chan answer)
	fake.Play = func(w *dshtest.Reply, request string) {
		a := answer{Reply: w, request: request, done: make(chan struct{})}
		calls <- a
		<-a.done
	}
	return calls
}

func (a answer) finish(text string) {
	a.Say(text)
	a.End("end_turn")
	close(a.done)
}

// A prompt that comes while the last words are being written gets one more step
// in the same turn. So one turn answers both.
func TestRealLateSteerIsReadInTheSameTurn(t *testing.T) {
	r, fake := fakeModel(t, "")
	calls := playByHand(fake)
	s := realSession(t, realStart(t, r.cfg))
	sendReal(t, s, "a", false)
	first := <-calls
	first.Say("one")
	sendReal(t, s, "b", true)
	first.End("end_turn")
	close(first.done)
	second := <-calls
	if !strings.Contains(second.request, "message b") {
		t.Error("the second call does not hold the late message")
	}
	second.finish("two")
	text, end, events := until(t, s, "b")
	if text != "onetwo" || !slices.Equal(end.RequestIDs, []string{"a", "b"}) || len(only[dsh.TurnStarted](events)) != 1 {
		t.Errorf("text = %q, end = %+v, events = %s", text, end, kinds(events))
	}
}

// After a failure what waits stays put, until somebody sends the next prompt.
func TestRealFailureLeavesTheQueue(t *testing.T) {
	r, fake := fakeModel(t, "")
	calls := playByHand(fake)
	s := realSession(t, realStart(t, r.cfg))
	sendReal(t, s, "a", false)
	first := <-calls
	sendReal(t, s, "steered", true)
	sendReal(t, s, "queued", false)
	first.Refuse(400, "invalid_request_error")
	close(first.done)
	if end := await(t, s, func(dsh.TurnEnded) bool { return true }); end.Outcome != dsh.Failed {
		t.Fatalf("end = %+v", end)
	}
	report, err := s.Stop(realContext(t), dsh.StopOptions{})
	slices.Sort(report.Queued)
	if err != nil || !slices.Equal(report.Queued, []string{"queued", "steered"}) {
		t.Fatalf("report = %+v, %v", report, err)
	}
	sendReal(t, s, "c", false)
	begun := await(t, s, func(dsh.TurnStarted) bool { return true })
	if !slices.Equal(begun.RequestIDs, []string{"steered", "queued"}) {
		t.Errorf("the next turn answers %q", begun.RequestIDs)
	}
	(<-calls).finish("three")
	(<-calls).finish("four")
	if _, end, _ := until(t, s, "c"); !slices.Equal(end.RequestIDs, []string{"c"}) {
		t.Errorf("end = %+v", end)
	}
}

// What becomes of a prompt when dsh is killed before the model has read it.
// dsh says yes to it at once and writes it down up to 200 ms later, together
// with all else since the first thing it had not written down. Until then it
// is lost without a word, and its request id is as good as new. After that
// it waits in the queue of the next process, which does nothing about it before
// the next prompt, and says yes to the same one again without doing anything.
func TestRealQueueAfterACrash(t *testing.T) {
	for name, c := range map[string]struct {
		steer bool
		after time.Duration
		kept  bool
	}{
		"queued, killed at once":  {},
		"queued, killed later":    {after: time.Second, kept: true},
		"steered, killed at once": {steer: true},
		"steered, killed later":   {steer: true, after: time.Second, kept: true},
	} {
		t.Run(name, func(t *testing.T) {
			r, fake := fakeModel(t, "")
			calls := playByHand(fake)
			client := realStart(t, r.cfg)
			s := realSession(t, client)
			sendReal(t, s, "a", false)
			first := <-calls
			// What came with a is written down first, or b goes along with it
			// at any moment. And nothing slow stands between b and the kill.
			time.Sleep(2 * dshtest.WriteLag)
			pid := findDSH(t, r.cfg.DataDir)
			if pid == 0 {
				t.Fatal("dsh is not running")
			}
			sent := time.Now()
			sendReal(t, s, "b", c.steer)
			if queued, err := s.Queued(realContext(t)); err != nil || !slices.Equal(queued, []string{"b"}) {
				t.Fatalf("queued = %q, %v, want b", queued, err)
			}
			time.Sleep(c.after)
			syscall.Kill(pid, syscall.SIGKILL)
			if took := time.Since(sent); !c.kept && took >= dshtest.WriteLag {
				t.Fatalf("dsh was killed %v after b was sent, late enough to have written it down: this computer is too busy to tell", took)
			}
			<-client.Done()
			close(first.done)

			s, err := realStart(t, r.cfg).OpenSession(realContext(t), s.ID(), dsh.FromNow)
			if err != nil {
				t.Fatal(err)
			}
			queued, err := s.Queued(realContext(t))
			if err != nil || slices.Equal(queued, []string{"b"}) != c.kept || !c.kept && len(queued) != 0 {
				t.Fatalf("queued = %q, %v, kept should be %v", queued, err, c.kept)
			}
			if c.kept {
				// This is why a message is not sent again by itself.
				sendReal(t, s, "b", c.steer)
				select {
				case call := <-calls:
					close(call.done)
					t.Fatal("the same id again set the model going")
				case <-time.After(time.Second):
				}
				if err := s.Withdraw(realContext(t), "b"); err != nil {
					t.Fatal(err)
				}
			}
			sendReal(t, s, "a", false) // was read, so nothing comes of it
			sendReal(t, s, "b~123", false)
			last := <-calls
			if n := strings.Count(last.request, "message b"); n != 1 {
				t.Errorf("the model got to read it %d times", n)
			}
			last.finish("done")
			if _, end, _ := until(t, s, "b~123"); end.Outcome != dsh.Completed || !slices.Equal(end.RequestIDs, []string{"b~123"}) {
				t.Errorf("end = %+v", end)
			}
		})
	}
}

// A prompt that begins a turn is on disk before the model hears of it. Whoever
// sends it again under a new name has the model read it twice.
func TestRealReadPromptAfterACrash(t *testing.T) {
	r, fake := fakeModel(t, "")
	calls := playByHand(fake)
	client := realStart(t, r.cfg)
	s := realSession(t, client)
	sendReal(t, s, "a", false)
	first := <-calls
	killDSH(t, r.cfg.DataDir)
	<-client.Done()
	close(first.done)

	s, err := realStart(t, r.cfg).OpenSession(realContext(t), s.ID(), dsh.FromNow)
	if err != nil {
		t.Fatal(err)
	}
	if queued, err := s.Queued(realContext(t)); err != nil || len(queued) != 0 {
		t.Fatalf("queued = %q, %v, want none", queued, err)
	}
	sendReal(t, s, "a", false)
	select {
	case call := <-calls:
		close(call.done)
		t.Fatal("the same id again set the model going")
	case <-time.After(time.Second):
	}
	sendReal(t, s, "a~123", false)
	last := <-calls
	if n := strings.Count(last.request, "message a"); n != 2 {
		t.Errorf("the model got to read it %d times, want 2", n)
	}
	last.finish("done")
	until(t, s, "a~123")
}

// Stopping kills the background commands, and dsh wants to tell the model about
// each one. None of that may be left over.
func TestRealStopLeavesNothing(t *testing.T) {
	r, fake := fakeModel(t, "")
	calls := playByHand(fake)
	s := realSession(t, realStart(t, r.cfg))
	sendReal(t, s, "a", false)
	first := <-calls
	first.Call("bash", `{"command":"sleep 77","description":"x","run_in_background":true}`)
	first.End("tool_use")
	close(first.done)
	await(t, s, func(dsh.BackgroundStarted) bool { return true })
	second := <-calls
	second.Say("half")
	await(t, s, func(dsh.TextDelta) bool { return true })
	sendReal(t, s, "b", true)
	sendReal(t, s, "c", false)
	report, err := s.Stop(realContext(t), dsh.StopOptions{Background: true, DropQueue: true})
	close(second.done)
	slices.Sort(report.Queued)
	if err != nil || len(report.Running) != 0 || !slices.Equal(report.Queued, []string{"b", "c"}) {
		t.Fatalf("report = %+v, %v", report, err)
	}
	if _, err := s.Send(realContext(t), dsh.Prompt{RequestID: "b", Text: "message b"}); !errors.Is(err, dsh.ErrPromptWithdrawn) {
		t.Errorf("Send b again: %v", err)
	}
	sendReal(t, s, "d", false)
	last := <-calls
	for _, gone := range []string{"message b", "message c", "finished [status"} {
		if strings.Contains(last.request, gone) {
			t.Errorf("the model still got to read %q", gone)
		}
	}
	last.finish("done")
	if _, end, _ := until(t, s, "d"); end.Outcome != dsh.Completed || !slices.Equal(end.RequestIDs, []string{"d"}) {
		t.Errorf("end = %+v", end)
	}
}

func TestRealBriefingCountsFromTheNextTurn(t *testing.T) {
	r, fake := fakeModel(t, "")
	calls := playByHand(fake)
	c := realStart(t, r.cfg)
	s := realSession(t, c)
	turn := func(id string) string {
		sendReal(t, s, id, false)
		a := <-calls
		a.finish("ok")
		until(t, s, id)
		return a.request
	}
	if req := turn("a"); !strings.Contains(req, "7421") {
		t.Error("the briefing is missing")
	}
	w := r.cfg.Whales[0]
	if err := dsh.WriteBriefing(w.Home, w.ID, "The new number is 9999."); err != nil {
		t.Fatal(err)
	}
	if req := turn("b"); !strings.Contains(req, "9999") {
		t.Error("the next turn did not get the new briefing")
	}

	id := s.ID()
	c.Close(realContext(t))
	c = realStart(t, r.cfg)
	s, err := c.OpenSession(realContext(t), id, dsh.FromNow)
	if err != nil {
		t.Fatal(err)
	}
	sendReal(t, s, "b", false) // answered by the dsh before, so nothing happens
	sendReal(t, s, "c", false)
	(<-calls).finish("ok")
	if _, _, events := until(t, s, "c"); len(only[dsh.TurnStarted](events)) != 1 {
		t.Errorf("events = %s, want no history", kinds(events))
	}
	_, err = c.OpenSession(realContext(t), "session-that-never-was", dsh.FromNow)
	t.Logf("a session that is not there: %#v", err)
	if err == nil {
		t.Error("opened a session that does not exist")
	}
}
