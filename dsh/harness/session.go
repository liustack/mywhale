package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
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
	seen   map[string]bool    // request ids of messages this dsh had the whale read
	redo   context.CancelFunc // calls off redo, never nil
	dead   error

	// saying is held while signals of this session go out. It guards the rest.
	saying sync.Mutex
	open   bool            // in a turn
	calls  map[string]bool // told of in this turn
	jobs   map[string]bool // told of and still running
	early  []dsh.Event     // came before the call they are about
}

// message is one the whale has not read, as far as is known.
type message struct {
	prompt engine.Prompt
	wire   string // the request id dsh knows it by
	redone bool
}

func newSession(r *run, d *dsh.Session) *session {
	return &session{
		r: r, id: d.ID(), dsh: d, lock: make(chan struct{}, 1), redo: func() {}, seen: map[string]bool{},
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
	if err := s.gone(); err != nil {
		return err
	}
	m := &message{prompt: p, wire: p.RequestID}
	seen, underway := s.known(m)
	if p.Again && !seen && !underway {
		var err error
		if seen, err = s.recall(ctx, m); err != nil {
			return err
		}
	}
	if seen {
		return nil
	}
	return s.hand(ctx, m)
}

// known says what became of a message in this dsh: it was read, or it is on its
// way, as far as anybody can tell. Then m takes over the name dsh has for it.
func (s *session) known(m *message) (seen, underway bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, u := range s.unread {
		if u.prompt.RequestID == m.prompt.RequestID {
			m.wire, underway = u.wire, true
		}
	}
	return s.seen[m.prompt.RequestID], underway
}

// recall sees to it that a message the user sends once more gets its turn, when
// this dsh knows nothing of it. dsh says yes to a request id it has ever had
// and does nothing, so the message goes out under a new one.
//
// Can the whale get it twice then? dsh cannot be asked for one id, but it tells
// what waits in its queue, and what this process has had the whale read is in
// our signals. That leaves:
//
//   - It never arrived, or the process before this one said yes and was killed
//     before it had written it down: the new one is the only one.
//   - It waits in the queue, left by a process that is gone: it is taken back
//     first. If a turn picks it up at that very moment it is not in the queue
//     any more, and once we are in step with dsh it shows as read. Then there is
//     nothing left to do.
//   - It was read in a turn that went down with an earlier process: the whale
//     does see it twice, once without an answer. That is what the user asked
//     for, and the same as if they had typed it again.
func (s *session) recall(ctx context.Context, m *message) (seen bool, err error) {
	id := m.prompt.RequestID
	queued, err := s.dsh.Queued(ctx)
	if err != nil {
		return false, err
	}
	for _, wire := range queued {
		if ours(wire) != id {
			continue
		}
		if err := s.dsh.Withdraw(ctx, wire); err != nil && !errors.Is(err, dsh.ErrNotQueued) {
			return false, err
		}
	}
	if err := s.dsh.Sync(ctx); err != nil {
		return false, err
	}
	m.wire = renamed(id)
	seen, _ = s.known(m)
	return seen, nil
}

// gone says why nothing can be done in the session any more, if so.
func (s *session) gone() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dead == nil {
		return nil
	}
	return &engine.WhaleError{Detail: s.dead.Error()}
}

// hand gives dsh a message, under a new name if dsh does not take the one it has.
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
	p.RequestID = m.wire
	_, err := s.dsh.Send(ctx, p)
	if errors.Is(err, dsh.ErrPromptWithdrawn) {
		p.RequestID = renamed(m.prompt.RequestID)
		s.mu.Lock()
		m.wire = p.RequestID
		s.mu.Unlock()
		_, err = s.dsh.Send(ctx, p)
	}
	return err
}

// renamed is a request id that dsh has never seen, for a message it has had.
func renamed(id string) string { return fmt.Sprintf("%s~%d", id, rand.Uint64()) }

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
	for _, j := range report.Running {
		left = append(left, j.Label)
	}
	if s.gone() != nil {
		return left, nil // its last signals are out
	}
	if err := s.dsh.Sync(ctx); err != nil {
		return left, err
	}
	s.mu.Lock()
	var dropped []string
	for _, m := range s.unread {
		dropped = append(dropped, m.prompt.RequestID)
	}
	s.unread = nil
	s.mu.Unlock()
	for _, wire := range report.Queued {
		// Those of a process before this one are only known to dsh.
		if id := ours(wire); !slices.Contains(dropped, id) {
			dropped = append(dropped, id)
		}
	}
	for _, id := range dropped {
		s.drop(id, "it was stopped before the whale got to read it")
	}
	return left, nil
}

// handAgain gives dsh the messages once more that a failed turn left unread.
// dsh would only look at them with the next message of the user.
func (s *session) handAgain() {
	ctx, cancel := context.WithTimeout(context.Background(), redoLimit)
	defer cancel()
	s.mu.Lock()
	s.redo = cancel
	s.mu.Unlock()
	err := s.acquire(ctx)
	if err == nil {
		defer s.release()
	}
	s.mu.Lock()
	left := slices.Clone(s.unread)
	s.mu.Unlock()
	// All of them are taken back first. Any new message sets dsh going, and
	// those still in its queue would overtake the ones before them.
	why := make([]error, len(left))
	for i, m := range left {
		if why[i] = err; err == nil {
			why[i] = s.dsh.Withdraw(ctx, m.wire)
		}
	}
	for i, m := range left {
		err := why[i]
		switch {
		case errors.Is(err, dsh.ErrNotQueued):
			s.hasRead(m.wire) // it was, or dsh never got it
			continue
		case err != nil: // it stays in the queue of dsh
		case m.redone:
			err = errors.New("dsh did not let the whale read the message")
		default:
			m.redone = true
			err = s.hand(ctx, m)
		}
		if errors.Is(ctx.Err(), context.Canceled) || s.r.client.Err() != nil {
			return // Stop sees to the rest, or nobody can
		}
		if err != nil {
			s.hasRead(m.wire)
			s.drop(m.prompt.RequestID, err.Error())
		}
	}
}

// drop says that a message came to nothing: nobody else would tell the user.
func (s *session) drop(requestID, why string) {
	s.saying.Lock()
	defer s.saying.Unlock()
	s.tell(engine.MessageDropped{RequestID: requestID, Detail: why})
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
	if s.r.client.Err() != nil || errors.Is(err, dsh.ErrClosed) {
		return // Gone says it all, or CloseSession was called
	}
	s.mu.Lock()
	s.dead = err
	waiting := s.unread
	s.unread = nil
	s.mu.Unlock()
	if s.open {
		s.tell(engine.TurnEnded{End: engine.EndFailed, Failure: &engine.Failure{Problem: engine.WhaleBroken, Detail: err.Error()}})
	}
	for id := range s.jobs {
		s.tell(engine.JobEnded{JobID: id})
	}
	for _, m := range waiting {
		s.tell(engine.MessageDropped{RequestID: m.prompt.RequestID, Detail: err.Error()})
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
			out := engine.Question{ID: one.ID, Header: one.Header, Text: one.Text, Multi: one.MultiSelect}
			for _, o := range one.Options {
				out.Choices = append(out.Choices, engine.Choice{Label: o.Label, Detail: o.Description})
			}
			q.Questions = append(q.Questions, out)
		}
		s.tell(q)
		return
	case dsh.ComputerAsked:
		if !s.place(e, e.CallID, e.CallID != "") {
			return
		}
		s.asks(e.ID)
		s.r.mu.Lock()
		s.r.computer[e.ID] = true
		s.r.mu.Unlock()
		if e.App == "" && !e.Pointer {
			s.tell(engine.ComputerAsked{AskID: e.ID, CallID: e.CallID})
			return
		}
		s.tell(engine.QuestionAsked{AskID: e.ID, CallID: e.CallID, Questions: []engine.Question{{ID: "app", App: e.App, AppID: e.Bundle, Pointer: e.Pointer}}})
		return
	case dsh.PromptTaken:
		s.hasRead(e.RequestID)
		s.mu.Lock()
		s.seen[ours(e.RequestID)] = true
		s.mu.Unlock()
		s.tell(engine.MessageRead{RequestID: ours(e.RequestID)})
		return
	case dsh.RequestWithdrawn:
		s.early = slices.DeleteFunc(s.early, func(o dsh.Event) bool {
			a, _ := o.(dsh.ApprovalRequested)
			q, _ := o.(dsh.QuestionAsked)
			c, _ := o.(dsh.ComputerAsked)
			return a.ID+q.ID+c.ID == e.ID
		})
		if s.open {
			s.tell(engine.AskWithdrawn{AskID: e.ID})
		}
		return
	case dsh.ToolsChecked:
		s.tell(engine.ToolsChecked{Missing: e.Missing})
		return
	case dsh.ConnectorsChecked:
		out := engine.ConnectorsChecked{}
		for _, m := range e.Missing {
			out.Missing = append(out.Missing, engine.MissingConnector{Name: m.Name, Tools: m.Tools, Gone: m.Gone})
		}
		s.tell(out)
		return
	case dsh.UsageReported:
		s.tell(engine.Used{
			Input: int64(e.Input + e.CacheRead + e.CacheWrite), Cached: int64(e.CacheRead), Output: int64(e.Output),
			Context: int64(e.Total), Window: int64(e.Window), Compaction: e.Compaction, Model: e.Model,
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
	case dsh.ToolDrafted:
		s.tell(engine.ToolDrafted{Tool: e.Name, Args: json.RawMessage(e.Arguments)})
	case dsh.DraftDiscarded:
		s.tell(engine.TextDropped{})
	case dsh.Retrying:
		s.tell(engine.Retrying{Problem: problemOf(e.Cause.Kind), Detail: e.Cause.Error(), Attempt: e.Retry, Max: e.Max})
	case dsh.ApprovalDecided:
		s.tell(engine.ApprovalSettled{CallID: e.CallID, Allowed: e.Allowed})
	case dsh.AssistantMessage:
		// Cut short it is not settled. The end of the turn closes it.
		if e.Text != "" && !e.Interrupted {
			s.tell(engine.TextSettled{Text: e.Text})
		}
	case dsh.ToolStarted:
		s.called(e.CallID, e.Name, e.Arguments)
		s.catchUp()
	case dsh.ComputerStepped:
		if e.App != "" || e.Pointer {
			s.tell(engine.ComputerStepped{CallID: e.CallID, App: e.App, Doing: deeds[e.Method], Pointer: e.Pointer, Done: e.Done, Picture: e.Picture})
		}
	case dsh.ToolFinished:
		s.tell(engine.ToolEnded{CallID: e.CallID, Output: e.Text, Failed: e.Failed, Succeeded: e.Succeeded})
	case dsh.TurnEnded:
		s.open = false
		end := outcome(e)
		s.tell(end)
		if end.End == engine.EndFailed {
			s.r.readers.Go(s.handAgain)
		}
	}
}

// deeds are the methods of dsh in the terms of the engine.
var deeds = map[string]engine.Deed{
	"getApp": engine.DeedOpen, "launchApp": engine.DeedOpen, "activate": engine.DeedOpen, "show": engine.DeedOpen,
	"listWindows": engine.DeedLook, "getState": engine.DeedLook, "screenshot": engine.DeedLook,
	"click": engine.DeedClick, "toggleMouse": engine.DeedClick, "performAction": engine.DeedClick, "invoke": engine.DeedClick,
	"setValue": engine.DeedType, "typeText": engine.DeedType, "paste": engine.DeedType, "pressKey": engine.DeedType, "sendKeyEvent": engine.DeedType,
	"selectText": engine.DeedSelect, "scroll": engine.DeedScroll, "drag": engine.DeedDrag, "mouseMove": engine.DeedPoint,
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
		return fail(engine.TooLong, "the answer was cut off at the length limit of the model")
	case dsh.Failed:
		return fail(problemOf(e.Err.Kind), e.Err.Error())
	}
	return fail(engine.ModelError, "the turn ended as "+string(e.Outcome))
}

func problemOf(k dsh.ErrorKind) engine.Problem {
	switch k {
	case dsh.NotSignedIn, dsh.LoginExpired:
		return engine.SignedOut
	case dsh.QuotaExceeded:
		return engine.OutOfCredit
	case dsh.Offline:
		return engine.Offline
	case dsh.RateLimited:
		return engine.RateLimited
	case dsh.ServerFailed:
		return engine.ServerError
	case dsh.ModelUnavailable:
		return engine.ModelGone
	}
	return engine.ModelError
}
