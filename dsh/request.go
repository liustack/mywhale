package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"
)

// redeliverLimit is how long after a reconnect dsh may take to repeat a
// request it still waits on. It repeats them right away.
const redeliverLimit = 3 * time.Second

const (
	approvalRequest = "approval/request"
	questionRequest = "user-questions/request"
	questionTool    = "ask_user_question"
)

// request is an approval or question dsh waits on. Client.mu guards it.
//
// dsh answers "ok" to a second answer and to one that comes too late, and then
// ignores it. So the bookkeeping has to happen here.
type request struct {
	id      string
	session string
	kind    string
	callID  string
	event   Event
	notice  []Answer // settles it without the user
	yes, no []Answer // to a ComputerAsked

	link  int // the connection it was last delivered on
	state requestState
	sent  string // the answer that may have reached dsh
}

type requestState int

const (
	pending requestState = iota
	answering
	answered
	withdrawn
)

func (c *Client) requested(l *link, id, session, kind string, raw json.RawMessage) {
	c.mu.Lock()
	if r := c.requests[id]; r != nil {
		// Repeated after a reconnect.
		r.link = l.n
		c.broadcast()
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()

	r := &request{id: id, session: session, kind: kind, link: l.n}
	var err error
	switch kind {
	case approvalRequest:
		var d struct {
			ToolName string `json:"toolName"`
			CallID   string `json:"callId"`
			Reason   string `json:"reason"`
		}
		err = json.Unmarshal(raw, &d)
		r.callID = d.CallID
		r.event = ApprovalRequested{ID: id, CallID: d.CallID, Tool: d.ToolName, Reason: d.Reason}
	case questionRequest:
		err = r.readQuestions(raw)
	default:
		// The turn would hang forever without anyone knowing.
		err = errors.New("unknown kind")
	}
	if err != nil {
		c.fail(&ProtocolError{Problem: "request " + kind + ": " + err.Error()})
		return
	}
	c.mu.Lock()
	c.requests[id] = r
	s := c.sessions[session]
	c.mu.Unlock()
	switch {
	case r.notice != nil:
		go c.dismiss(r)
	case s != nil:
		s.ask(r)
	}
}

// Questions that are not the model's come out of a call of computerTool. The one of
// our own part has computerPartID.
const (
	appQuestion     = "cua-app-access"
	pointerQuestion = "cua-system-input"
	noticeQuestion  = "cua-first-use"
)

type wireQuestion struct {
	Question
	Detail string `json:"detail"`
	Intent struct {
		Kind    string `json:"kind"`
		Approve string `json:"approve"`
		Reject  string `json:"reject"`
		Subject struct {
			Name string `json:"name"`
		} `json:"subject"`
	} `json:"intent"`
}

// readQuestions reads a request. The model can use any id, but it can fill in
// neither intent nor detail, so those tell the other questions from its own. A
// notice only introduces a feature of dsh.
func (r *request) readQuestions(raw json.RawMessage) error {
	var d struct {
		Questions []wireQuestion `json:"questions"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return err
	}
	if len(d.Questions) == 1 {
		switch q := d.Questions[0]; {
		case q.ID == noticeQuestion && q.Detail != "" && len(q.Options) == 1:
			r.notice = []Answer{{ID: q.ID, Selected: []string{q.Options[0].Label}}}
		case (q.ID == appQuestion || q.ID == pointerQuestion || q.ID == computerPartID) && q.Intent.Kind == "approval":
			return r.readComputer(q)
		}
	}
	asked := QuestionAsked{ID: r.id}
	for _, q := range d.Questions {
		asked.Questions = append(asked.Questions, q.Question)
	}
	r.event = asked
	return nil
}

func (r *request) readComputer(q wireQuestion) error {
	asked := ComputerAsked{ID: r.id, App: q.Intent.Subject.Name}
	switch {
	case q.ID == computerPartID:
		var d struct {
			Call, App, Bundle string
			Pointer           bool
		}
		if err := json.Unmarshal([]byte(q.Detail), &d); err != nil {
			return err
		}
		if d.Call == "" {
			return errors.New("it does not say for which call")
		}
		r.callID, asked.App, asked.Bundle, asked.Pointer = d.Call, d.App, d.Bundle, d.Pointer
	case q.ID == pointerQuestion:
		asked.App, asked.Pointer = "", true
	case asked.App == "":
		return errors.New("it does not say which application")
	}
	r.yes = []Answer{{ID: q.ID, Selected: []string{q.Intent.Approve}}}
	r.no = []Answer{{ID: q.ID, Selected: []string{q.Intent.Reject}}}
	r.event = asked
	return nil
}

// dismiss settles a notice, which the turn waits on like on any question.
func (c *Client) dismiss(r *request) {
	ctx, cancel := context.WithTimeout(context.Background(), reconnectLimit)
	defer cancel()
	err := c.answer(ctx, r.session, r.id, questionRequest, result(r.notice))
	if err != nil && !errors.Is(err, ErrWithdrawn) && c.Err() == nil {
		c.fail(&ProtocolError{Problem: "a notice of dsh could not be settled: " + err.Error()})
	}
}

func (c *Client) withdrawn(id string) {
	c.mu.Lock()
	r := c.requests[id]
	if r == nil || r.state == answered || r.state == withdrawn {
		c.mu.Unlock()
		return
	}
	r.state = withdrawn
	s := c.sessions[r.session]
	c.broadcast()
	c.mu.Unlock()
	if s != nil && r.notice == nil {
		s.unask(r)
	}
}

func (s *Session) ask(r *request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if call, known := s.callOf(r); known {
		s.deliver(r, call)
		return
	}
	s.early = append(s.early, r)
	time.AfterFunc(argumentsLimit, func() {
		// Only when the log is read up to now it is certain that the call is not
		// in it. An error means that this process is lost, or as good as.
		ctx, cancel := context.WithTimeout(context.Background(), reconnectLimit)
		defer cancel()
		if st, err := s.state(ctx); err == nil {
			s.await(ctx, func() bool { return s.live.seq >= st.Cursor || !slices.Contains(s.early, r) })
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if slices.Contains(s.early, r) {
			s.deliver(r, ToolStarted{CallID: r.callID})
		}
	})
}

// callOf finds the tool call a request is about. dsh does not name the call of
// a question, so that is the oldest one that has none yet. A call that controls
// the computer may lead to several, and only ours name it.
func (s *Session) callOf(r *request) (ToolStarted, bool) {
	_, computer := r.event.(ComputerAsked)
	if r.kind == approvalRequest || computer && r.callID != "" {
		call, ok := s.live.calls[r.callID]
		return call, ok || r.callID == ""
	}
	tool := questionTool
	if computer {
		tool = computerTool
	}
	var found ToolStarted
	for id, call := range s.live.calls {
		if call.Name == tool && (tool == computerTool || !s.questioned[id]) && (found.CallID == "" || call.Seq < found.Seq) {
			found = call
		}
	}
	return found, found.CallID != ""
}

func (s *Session) unask(r *request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := slices.Index(s.early, r); i >= 0 {
		s.early = slices.Delete(s.early, i, i+1)
		return
	}
	s.push(RequestWithdrawn{ID: r.id})
}

// deliver queues the request no matter how long the queue is.
func (s *Session) deliver(r *request, call ToolStarted) {
	s.early = slices.DeleteFunc(s.early, func(o *request) bool { return o == r })
	switch e := r.event.(type) {
	case ApprovalRequested:
		e.Arguments = call.Arguments
		s.push(e)
	case QuestionAsked:
		s.questioned[call.CallID] = true
		e.CallID = call.CallID
		s.push(e)
	case ComputerAsked:
		e.CallID = call.CallID
		s.push(e)
	}
}

// Approve answers an ApprovalRequested. Allowing covers this one call only.
//
// A nil error means dsh has the answer. ApprovalDecided confirms that it
// counted. A request takes one answer, a second one gets ErrAlreadyAnswered.
func (s *Session) Approve(ctx context.Context, id string, allow bool) error {
	value := "rejected"
	if allow {
		value = "allowed-once"
	}
	return s.c.answer(ctx, s.id, id, approvalRequest, obj{"kind": "result", "value": value})
}

// Answer answers a QuestionAsked, with one Answer per question.
func (s *Session) Answer(ctx context.Context, id string, answers []Answer) error {
	for i := range answers {
		if answers[i].Selected == nil {
			answers[i].Selected = []string{}
		}
	}
	return s.c.answer(ctx, s.id, id, questionRequest, result(answers))
}

// Let answers a ComputerAsked. dsh keeps a yes about an application, or about the
// user's mouse and keyboard, until the session is gone, but our own part asks again
// with the next call.
func (s *Session) Let(ctx context.Context, id string, yes bool) error {
	s.c.mu.Lock()
	r := s.c.requests[id]
	s.c.mu.Unlock()
	if r == nil || r.yes == nil {
		return ErrUnknownRequest
	}
	answers := r.no
	if yes {
		answers = r.yes
	}
	return s.c.answer(ctx, s.id, id, questionRequest, result(answers))
}

func result(answers []Answer) obj { return obj{"kind": "result", "value": obj{"answers": answers}} }

// Refuse turns a QuestionAsked down before the user sees it, and tells the
// model why.
func (s *Session) Refuse(ctx context.Context, id, why string) error {
	return s.c.answer(ctx, s.id, id, questionRequest, obj{"kind": "rejected", "error": obj{
		"name": "Error", "message": why, "code": "REFUSED",
	}})
}

// Decline tells the model that the user does not want to answer.
func (s *Session) Decline(ctx context.Context, id string) error {
	return s.c.answer(ctx, s.id, id, questionRequest, obj{"kind": "rejected", "error": obj{
		"name": "Error", "message": "the user declined to answer", "code": "DECLINED",
	}})
}

func (c *Client) answer(ctx context.Context, session, id, kind string, outcome obj) error {
	text, err := json.Marshal(outcome)
	if err != nil {
		return err
	}
	c.mu.Lock()
	r := c.requests[id]
	switch {
	case r == nil || r.session != session || r.kind != kind:
		err = ErrUnknownRequest
	case r.state == withdrawn:
		err = ErrWithdrawn
	case r.state != pending, r.sent != "" && r.sent != string(text):
		err = ErrAlreadyAnswered
	default:
		r.state = answering
	}
	c.mu.Unlock()
	if err != nil {
		return err
	}
	err = c.sendAnswer(ctx, r, string(text))
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case r.state == withdrawn:
		return ErrWithdrawn
	case err == nil, errors.Is(err, ErrUnconfirmed):
		r.state = answered
	case errors.Is(err, ErrWithdrawn):
		r.state = withdrawn
	default:
		r.state = pending
		var refused *RemoteError
		if errors.As(err, &refused) {
			r.sent = "" // dsh did not take it, so another answer is fine
		}
	}
	return err
}

func (c *Client) sendAnswer(ctx context.Context, r *request, text string) error {
	for {
		var l *link
		err := c.await(ctx, func() bool { l = c.link; return l != nil || r.state == withdrawn })
		if err != nil {
			return err
		}
		if l == nil {
			return ErrWithdrawn
		}
		// A new connection may answer only what was repeated on it. dsh would
		// take anything else with an "ok" and drop it.
		wait, cancel := context.WithTimeout(ctx, redeliverLimit)
		err = c.await(wait, func() bool { return r.link == l.n || c.link != l || r.state == withdrawn })
		cancel()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		c.mu.Lock()
		sent, here, gone := r.sent != "", r.link == l.n, r.state == withdrawn
		if here && !gone {
			r.sent = text
		}
		c.mu.Unlock()
		switch {
		case gone:
			return ErrWithdrawn
		case errors.Is(err, context.DeadlineExceeded) && sent:
			return ErrUnconfirmed
		case errors.Is(err, context.DeadlineExceeded):
			return ErrWithdrawn
		case err != nil:
			return err
		case !here:
			continue
		}
		err = l.call(ctx, "$events/result", obj{
			"clientId": l.clientID, "eventId": r.id, "outcome": json.RawMessage(text),
		}, nil)
		if !errors.Is(err, errLinkLost) {
			return err
		}
		if err := c.lostLink(ctx); err != nil {
			return err
		}
	}
}
