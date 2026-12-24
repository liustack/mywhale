package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/liustack/mywhale/dsh"
	"github.com/liustack/mywhale/engine"
)

// redoLimit is how long handing over messages again may take.
const redoLimit = 30 * time.Second

// session is one open session of a run.
type session struct {
	r   *run
	id  string
	dsh *dsh.Session

	// lock is held by whoever sends or stops, so that nothing is handed over
	// again behind a stop.
	lock chan struct{}

	mu     sync.Mutex
	unread []*message
	redo   context.CancelFunc // calls off redo, never nil
	dead   error

	// saying is held while signals of this session go out. It guards the rest.
	saying sync.Mutex
	open   bool            // in a turn
	calls  map[string]bool // told of in this turn
	jobs   map[string]bool // told of and still running
	early  []dsh.Event     // came before the call they are about
	lost   []engine.What   // to tell when the turn is over
}

// message is one the whale has not read, as far as is known.
type message struct {
	prompt engine.Prompt
	wire   string // the request id dsh knows it by
	redone bool
}

func newSession(r *run, d *dsh.Session) *session {
	return &session{
		r: r, id: d.ID(), dsh: d, lock: make(chan struct{}, 1), redo: func() {},
		calls: map[string]bool{}, jobs: map[string]bool{},
	}
}

func (s *session) acquire(ctx context.Context) error {
	select {
	case s.lock <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *session) release() { <-s.lock }

func (s *session) send(ctx context.Context, p engine.Prompt) error {
	if err := s.acquire(ctx); err != nil {
		return err
	}
	defer s.release()
	s.mu.Lock()
	dead := s.dead
	s.mu.Unlock()
	if dead != nil {
		return dead
	}
	return s.hand(ctx, &message{prompt: p})
}

// hand gives dsh a message, under the first name for it that dsh still takes.
func (s *session) hand(ctx context.Context, m *message) error {
	p := dsh.Prompt{Text: m.prompt.Text, Steer: m.prompt.Mode == engine.Steer}
	for _, a := range m.prompt.Attachments {
		if err := load(&p, a); err != nil {
			return err
		}
	}
	s.mu.Lock()
	s.forget(m.prompt.RequestID)
	s.unread = append(s.unread, m)
	s.mu.Unlock()
	for n := 1; ; n++ {
		p.RequestID = m.prompt.RequestID
		if n > 1 {
			p.RequestID = fmt.Sprintf("%s~%d", p.RequestID, n)
		}
		s.mu.Lock()
		m.wire = p.RequestID
		s.mu.Unlock()
		if _, err := s.dsh.Send(ctx, p); !errors.Is(err, dsh.ErrPromptWithdrawn) {
			return err
		}
	}
}

var suffix = regexp.MustCompile(`~\d+$`)

// ours is the request id the engine knows.
func ours(wire string) string { return suffix.ReplaceAllString(wire, "") }

// forget drops a message from the unread ones. The caller holds mu.
func (s *session) forget(requestID string) {
	s.unread = slices.DeleteFunc(s.unread, func(m *message) bool { return m.prompt.RequestID == requestID })
}

func (s *session) hasRead(wire string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.forget(ours(wire))
}

func (s *session) stop(ctx context.Context) (left []string, err error) {
	s.mu.Lock()
	s.redo()
	s.mu.Unlock()
	if err := s.acquire(ctx); err != nil {
		return nil, err
	}
	defer s.release()
	report, err := s.dsh.Stop(ctx, dsh.StopOptions{Background: true, DropQueue: true})
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.unread = nil
	dead := s.dead
	s.mu.Unlock()
	for _, j := range report.Running {
		left = append(left, j.Label)
	}
	if dead != nil {
		return left, nil // its last signals are out
	}
	return left, s.dsh.Sync(ctx)
}

// handAgain gives dsh the messages once more that a failed turn left unread.
// dsh would only look at them with the next message of the user.
func (s *session) handAgain() {
	ctx, cancel := context.WithTimeout(context.Background(), redoLimit)
	defer cancel()
	s.mu.Lock()
	s.redo = cancel
	s.mu.Unlock()
	if s.acquire(ctx) != nil {
		return
	}
	defer s.release()
	s.mu.Lock()
	left := slices.Clone(s.unread)
	s.mu.Unlock()
	for _, m := range left {
		err := s.dsh.Withdraw(ctx, m.wire)
		if errors.Is(err, dsh.ErrNotQueued) {
			s.hasRead(m.wire) // it was, or dsh never got it
			continue
		}
		if err != nil {
			return // still in the queue of dsh
		}
		if m.redone {
			err = errors.New("dsh did not let the whale read the message")
		} else {
			m.redone = true
			err = s.hand(ctx, m)
		}
		if err != nil && !errors.Is(err, context.Canceled) && s.r.client.Err() == nil {
			s.hasRead(m.wire)
			s.report(m.prompt.RequestID, err)
		}
	}
}

// report says that a message came to nothing, as a turn that failed: nobody
// else would tell the user.
func (s *session) report(requestID string, err error) {
	s.saying.Lock()
	defer s.saying.Unlock()
	s.lost = append(s.lost,
		engine.TurnStarted{RequestID: requestID},
		engine.TurnEnded{End: engine.EndFailed, Failure: &engine.Failure{Problem: engine.ModelError, Detail: err.Error()}})
	if !s.open {
		s.tellLost()
	}
}

func (s *session) tellLost() {
	for _, w := range s.lost {
		s.tell(w)
	}
	s.lost = nil
}

func (s *session) tell(w engine.What) { s.r.tell(s.id, w) }

// read turns what dsh tells into signals until the session ends.
func (s *session) read() {
	for {
		e, err := s.dsh.Next(context.Background())
		s.saying.Lock()
		if err != nil {
			s.ended(err)
			s.saying.Unlock()
			return
		}
		s.handle(e)
		s.saying.Unlock()
	}
}

// ended is for a session that dsh or our own check cut off while the process
// goes on. The commands are being killed by package dsh.
func (s *session) ended(err error) {
	if s.r.client.Err() != nil {
		return // Gone says it all
	}
	s.mu.Lock()
	s.dead = err
	waiting := s.unread
	s.unread = nil
	s.mu.Unlock()
	if !s.open && len(waiting) > 0 {
		s.start(waiting[len(waiting)-1].prompt.RequestID)
	}
	if s.open {
		s.tell(engine.TurnEnded{End: engine.EndFailed, Failure: &engine.Failure{Problem: engine.Broken, Detail: err.Error()}})
	}
	for id := range s.jobs {
		s.tell(engine.JobEnded{JobID: id})
	}
}

func (s *session) start(requestID string) {
	s.open = true
	clear(s.calls)
	s.tell(engine.TurnStarted{RequestID: requestID})
}

func (s *session) handle(e dsh.Event) {
	switch e := e.(type) {
	case dsh.TurnStarted:
		id := ""
		for _, wire := range e.RequestIDs {
			// Messages left over from before come first. The last one is what
			// the engine waits for.
			id = ours(wire)
		}
		s.start(id)
		s.catchUp()
		return
	case dsh.ApprovalRequested:
		if !s.place(e, e.CallID, e.Arguments != "") {
			return
		}
		s.called(e.CallID, e.Tool, e.Arguments)
		s.asks(e.ID)
		s.tell(engine.ApprovalAsked{AskID: e.ID, Tool: e.Tool, CallID: e.CallID, Reason: e.Reason})
		return
	case dsh.QuestionAsked:
		if !s.place(e, e.CallID, e.CallID != "") {
			return
		}
		s.asks(e.ID)
		q := engine.QuestionAsked{AskID: e.ID, CallID: e.CallID}
		for _, one := range e.Questions {
			out := engine.Question{ID: one.ID, Header: one.Header, Text: one.Text}
			for _, o := range one.Options {
				out.Choices = append(out.Choices, engine.Choice{Label: o.Label, Detail: o.Description})
			}
			q.Questions = append(q.Questions, out)
		}
		s.tell(q)
		return
	case dsh.PromptTaken:
		s.hasRead(e.RequestID)
		return
	case dsh.RequestWithdrawn:
		s.early = slices.DeleteFunc(s.early, func(o dsh.Event) bool {
			a, _ := o.(dsh.ApprovalRequested)
			q, _ := o.(dsh.QuestionAsked)
			return a.ID+q.ID == e.ID
		})
		return
	case dsh.UsageReported:
		s.tell(engine.Used{
			Input: int64(e.Input + e.CacheRead + e.CacheWrite), Output: int64(e.Output),
			Context: int64(e.Total), Window: int64(e.Window), Compaction: e.Compaction,
		})
		return
	case dsh.CompactionStarted:
		s.tell(engine.CompactionStarted{Ours: e.Manual})
		return
	case dsh.CompactionEnded:
		s.tell(engine.CompactionEnded{Ours: e.Manual, Failed: e.Err != ""})
		return
	case dsh.BackgroundStarted:
		s.jobs[e.Job.ID] = true
		s.tell(engine.JobStarted{JobID: e.Job.ID, Label: e.Job.Label})
		return
	case dsh.BackgroundEnded:
		if s.jobs[e.Job.ID] {
			delete(s.jobs, e.Job.ID)
			s.tell(engine.JobEnded{JobID: e.Job.ID})
		}
		return
	}
	if !s.open {
		return // how a turn of an earlier process ended
	}
	switch e := e.(type) {
	case dsh.TextDelta:
		s.tell(engine.TextGrew{Text: e.Text})
	case dsh.ReasoningDelta:
		s.tell(engine.ThinkingGrew{Text: e.Text})
	case dsh.DraftDiscarded:
		s.tell(engine.TextDropped{})
	case dsh.AssistantMessage:
		// Cut short it is not settled. The end of the turn closes it.
		if e.Text != "" && !e.Interrupted {
			s.tell(engine.TextSettled{Text: e.Text})
		}
	case dsh.ToolStarted:
		s.called(e.CallID, e.Name, e.Arguments)
		s.catchUp()
	case dsh.ToolFinished:
		s.tell(engine.ToolEnded{CallID: e.CallID, Output: e.Text, Failed: e.Failed})
	case dsh.TurnEnded:
		s.open = false
		end := outcome(e)
		s.tell(end)
		s.tellLost()
		if end.End == engine.EndFailed {
			s.r.readers.Go(s.handAgain)
		}
	}
}

// place says whether a request can be told now. Requests overtake the log when
// it is long, and wait here for their call. inLog says that it will come.
func (s *session) place(e dsh.Event, callID string, inLog bool) bool {
	if !s.open || inLog && !s.calls[callID] {
		s.early = append(s.early, e)
		return false
	}
	return true
}

// catchUp looks again at what came too early.
func (s *session) catchUp() {
	early := s.early
	s.early = nil
	for _, e := range early {
		s.handle(e)
	}
}

// called tells of a tool call, unless a request about it came first and did.
func (s *session) called(id, tool, args string) {
	if id == "" || s.calls[id] {
		return
	}
	s.calls[id] = true
	s.tell(engine.ToolStarted{CallID: id, Tool: tool, Args: json.RawMessage(args)})
}

func (s *session) asks(id string) {
	s.r.mu.Lock()
	defer s.r.mu.Unlock()
	s.r.asks[id] = s
}

func outcome(e dsh.TurnEnded) engine.TurnEnded {
	fail := func(p engine.Problem, detail string) engine.TurnEnded {
		return engine.TurnEnded{End: engine.EndFailed, Failure: &engine.Failure{Problem: p, Detail: detail}}
	}
	switch e.Outcome {
	case dsh.Completed:
		return engine.TurnEnded{End: engine.EndCompleted}
	case dsh.Stopped:
		return engine.TurnEnded{End: engine.EndStopped}
	case dsh.Truncated:
		return fail(engine.ModelError, "the answer was cut off at the length limit of the model")
	case dsh.Failed:
		switch e.Err.Kind {
		case dsh.NotSignedIn, dsh.LoginExpired:
			return fail(engine.SignedOut, e.Err.Error())
		case dsh.QuotaExceeded:
			return fail(engine.OutOfCredit, e.Err.Error())
		case dsh.Offline:
			return fail(engine.Offline, e.Err.Error())
		}
		return fail(engine.ModelError, e.Err.Error())
	}
	return fail(engine.ModelError, "the turn ended as "+string(e.Outcome))
}
