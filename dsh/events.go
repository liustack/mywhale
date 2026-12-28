package dsh

import (
	"cmp"
	"encoding/json"
	"slices"
	"time"
)

// Event is something that happened in a session. The concrete types are the
// structs in this file.
type Event interface{ size() int }

// At places a durable event in the session's log. Seq grows by one per log
// entry and survives restarts. Store the highest Seq you have handled and pass
// it to Client.OpenSession to get everything after it.
type At struct {
	Seq  int64
	Time time.Time
}

type (
	// TurnStarted opens a turn. One turn answers one or more prompts, or a
	// notice from dsh itself, such as a finished background command.
	TurnStarted struct {
		At
		Turn int
		// RequestIDs are the prompts it begins with. More may join, see
		// PromptTaken. None means that dsh began it by itself.
		RequestIDs []string
	}

	// PromptTaken says the model is now reading a prompt sent with Send.
	PromptTaken struct {
		At
		Turn      int
		RequestID string
		Text      string
	}

	// TextDelta is a piece of the answer being written. Pieces with the same
	// Attempt and Block follow each other. A slow reader gets fewer, longer
	// pieces.
	TextDelta struct {
		Attempt    string
		Turn, Step int
		Block      int
		Text       string
	}

	// ReasoningDelta is TextDelta for the model's reasoning.
	ReasoningDelta struct {
		Attempt    string
		Turn, Step int
		Block      int
		Text       string
	}

	// ToolDrafted tells of a call the model is still writing, which takes minutes
	// when a long file is in it. It comes each time one more argument is complete,
	// and Arguments is a JSON object of those that are, in the order they were
	// written. ToolStarted comes once all are, or DraftDiscarded.
	ToolDrafted struct {
		Attempt    string
		Turn, Step int
		CallID     string
		Name       string
		Arguments  string
	}

	// DraftDiscarded takes back every delta of an attempt that failed or was
	// cut off, and the calls in it.
	DraftDiscarded struct{ Attempt string }

	// AssistantMessage is a finished step of the answer. It replaces the
	// deltas of Attempt, which is empty when none were seen.
	AssistantMessage struct {
		At
		Attempt    string
		Turn, Step int
		Reasoning  string
		Text       string
		// Interrupted means that a stop cut it short.
		Interrupted bool
	}

	// UsageReported counts the tokens of one model call. Calls that were stopped
	// or failed cost something too, but dsh does not say how much.
	UsageReported struct {
		At
		Turn, Step int
		// Compaction marks the call that shortened the conversation. A failed one
		// is not reported.
		Compaction            bool
		Input, Output         int
		CacheRead, CacheWrite int
		Total                 int
		// Window is the model's context size, 0 when dsh has not told yet.
		Window int
		// Model is who did it, empty when dsh has not told yet.
		Model string
	}

	// ToolStarted carries the complete arguments, as the JSON text the model
	// wrote.
	ToolStarted struct {
		At
		Turn, Step int
		CallID     string
		Name       string
		Arguments  string
	}

	// ToolFinished carries what the model gets to read. Failed is what dsh calls
	// a failure, and a command that exits with an error is none to it.
	ToolFinished struct {
		At
		CallID string
		Text   string
		Failed bool
		// Succeeded says that the call was a command, and that it ran to its end
		// and exited with 0. It is false whenever dsh did not say so.
		Succeeded bool
		// Background means the call returned while its command runs on.
		Background bool
	}

	// BackgroundStarted and BackgroundEnded follow a command that outlives its
	// tool call. Status is dsh's word: "completed", "failed", "killed", or
	// "lost" when dsh went away under it.
	BackgroundStarted struct {
		At
		Job Job
	}
	BackgroundEnded struct {
		At
		Job    Job
		Status string
		Detail string
	}

	// ApprovalRequested waits for Session.Approve. The turn stands still until
	// then, there is no time limit.
	ApprovalRequested struct {
		ID        string
		CallID    string
		Tool      string
		Arguments string
		Reason    string
	}

	// ApprovalDecided is dsh's own record of how an approval ended. Only this
	// proves that an answer counted.
	ApprovalDecided struct {
		At
		CallID  string
		Allowed bool
	}

	// QuestionAsked waits for Session.Answer or Session.Decline.
	QuestionAsked struct {
		ID        string
		CallID    string
		Questions []Question
	}

	// ComputerAsked waits for Session.Let. Every call that controls the computer
	// asks before it begins, without an App. Then it asks about each application
	// it does something in. dsh asks about one as well, before a session uses it
	// for the first time, and then Bundle is empty: it tells the name only.
	//
	// With Pointer it is about the user's own mouse and keyboard, which a call may
	// use only then. That is asked in the call that wants to, about where it is, and
	// once in a session by dsh, which does not say where.
	ComputerAsked struct {
		ID      string
		CallID  string
		App     string
		Bundle  string
		Pointer bool
	}

	// ComputerStepped is one thing a call does with the computer, told as it
	// begins and before a ComputerAsked about it. Method is dsh's name for it. App
	// is empty when it is about none, or about one it did not select before.
	//
	// Pointer says that it takes the user's own mouse and keyboard.
	//
	// It is told once more, with Done, when it is done and either has Pointer or
	// there is a Picture of the application, for Session.Picture.
	ComputerStepped struct {
		At
		CallID  string
		App     string
		Method  string
		Pointer bool
		Done    bool
		Picture string
	}

	// RequestWithdrawn means an approval or question no longer needs an answer.
	RequestWithdrawn struct{ ID string }

	// ConnectorsChecked says which connectors the model does without. It comes
	// with the first model call of a session, and again when the tools change.
	// An empty Missing means that all are there. Before the first one nobody
	// knows: dsh does not say when a connector fails to start.
	ConnectorsChecked struct {
		At
		Missing []MissingConnector
	}

	// ToolsChecked says which of Whale.Optional the model does without. It comes
	// like ConnectorsChecked.
	ToolsChecked struct {
		At
		Missing []string
	}

	// CompactionStarted and CompactionEnded surround the shortening of the
	// conversation. Err is empty on success. dsh may try twice in a row when it
	// acts on its own, the second try then reports that nothing got smaller.
	CompactionStarted struct {
		At
		ID     string
		Manual bool
	}
	CompactionEnded struct {
		At
		ID     string
		Manual bool
		Err    string
	}

	// Retrying means a model call failed and dsh tries again by itself.
	Retrying struct {
		At
		Retry, Max int
		Wait       time.Duration
		Cause      TurnError
	}

	// TurnEnded closes a turn. RequestIDs are the prompts it answered. A prompt
	// left over from a crash gets a turn of its own first, so match by
	// RequestIDs and not by order.
	TurnEnded struct {
		At
		Turn       int
		RequestIDs []string
		Outcome    Outcome
		// Err is set when Outcome is Failed.
		Err *TurnError
	}
)

// MissingConnector is a connector the model cannot use, or not all of. dsh does
// not say why. connector.Store.Check finds out.
type MissingConnector struct {
	Name  string
	Tools []string // the ones that are not there
	// Gone means that none are: the server did not start, was not reached, did
	// not take the key, or was lost later. Otherwise it runs and no longer
	// offers Tools.
	Gone bool
}

// Outcome says how a turn ended.
type Outcome string

// Outcomes of a turn.
const (
	Completed Outcome = "completed"
	// Stopped by the user.
	Stopped Outcome = "stopped"
	Failed  Outcome = "failed"
	// Truncated means the answer hit the model's length limit.
	Truncated Outcome = "truncated"
	// Interrupted means dsh died during the turn. It is never resumed.
	Interrupted Outcome = "interrupted"
)

// Question is one question of the model. No options means free text.
type Question struct {
	ID          string   `json:"id"`
	Header      string   `json:"header"`
	Text        string   `json:"question"`
	Options     []Option `json:"options"`
	MultiSelect bool     `json:"multiSelect"`
}

// Option is one choice of a Question.
type Option struct {
	Label       string `json:"label"`
	Description string `json:"description"`
}

// Answer answers the Question with the same ID.
type Answer struct {
	ID       string   `json:"id"`
	Selected []string `json:"selected"`
	Custom   string   `json:"custom,omitempty"`
}

// Job is a command dsh runs.
type Job struct {
	ID     string
	CallID string
	Label  string
}

// The sizes are rough. They only bound the queue of a session.
const baseSize = 200

func (e TurnStarted) size() int       { return baseSize }
func (e PromptTaken) size() int       { return baseSize + len(e.Text) }
func (e TextDelta) size() int         { return baseSize + len(e.Text) }
func (e ReasoningDelta) size() int    { return baseSize + len(e.Text) }
func (e ToolDrafted) size() int       { return baseSize + len(e.Arguments) }
func (e DraftDiscarded) size() int    { return baseSize }
func (e AssistantMessage) size() int  { return baseSize + len(e.Text) + len(e.Reasoning) }
func (e UsageReported) size() int     { return baseSize }
func (e ToolStarted) size() int       { return baseSize + len(e.Arguments) }
func (e ToolFinished) size() int      { return baseSize + len(e.Text) }
func (e BackgroundStarted) size() int { return baseSize + len(e.Job.Label) }
func (e BackgroundEnded) size() int   { return baseSize + len(e.Job.Label) }
func (e ApprovalRequested) size() int { return baseSize + len(e.Arguments) }
func (e ApprovalDecided) size() int   { return baseSize }
func (e QuestionAsked) size() int     { return baseSize }
func (e ComputerAsked) size() int     { return baseSize }
func (e ComputerStepped) size() int   { return baseSize + len(e.Picture) }
func (e RequestWithdrawn) size() int  { return baseSize }
func (e ConnectorsChecked) size() int { return baseSize }
func (e ToolsChecked) size() int      { return baseSize }
func (e CompactionStarted) size() int { return baseSize }
func (e CompactionEnded) size() int   { return baseSize }
func (e Retrying) size() int          { return baseSize }
func (e TurnEnded) size() int         { return baseSize }

// logEvent is one entry of dsh's session log.
type logEvent struct {
	Type string          `json:"type"`
	Seq  int64           `json:"seq"`
	Time int64           `json:"time"`
	Data json.RawMessage `json:"data"`
}

type wireJob struct {
	ID       string `json:"jobId"`
	Label    string `json:"label"`
	ToolCall struct {
		CallID string `json:"callId"`
	} `json:"toolCall"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

type wireUsage struct {
	Input      int `json:"inputTokens"`
	Output     int `json:"outputTokens"`
	CacheRead  int `json:"cacheReadTokens"`
	CacheWrite int `json:"cacheWriteTokens"`
	Total      int `json:"totalTokens"` // may be missing
}

func (u wireUsage) event(at At, window int, model string) UsageReported {
	return UsageReported{
		At: at, Input: u.Input, Output: u.Output, CacheRead: u.CacheRead, CacheWrite: u.CacheWrite, Window: window, Model: model,
		Total: cmp.Or(u.Total, u.Input+u.Output+u.CacheRead+u.CacheWrite),
	}
}

type wireBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

func joinText(blocks []wireBlock, kind string) string {
	var out string
	for _, b := range blocks {
		if b.Type == kind {
			out += b.Text
		}
	}
	return out
}

type wireFailure struct {
	Message string `json:"message"`
	Code    string `json:"code"`
	Status  int    `json:"status"`
}

func (f wireFailure) turnError() TurnError {
	return TurnError{Kind: kindOf(f.Code), Code: f.Code, Status: f.Status, Message: f.Message}
}

// reader turns log entries into events. It keeps just the state needed to
// explain a later entry with an earlier one.
type reader struct {
	seq      int64 // last entry read
	turn     int
	running  bool
	prompts  []string // request ids taken by the open turn
	window   int
	model    string
	calls    map[string]ToolStarted // tool calls without a result
	jobs     map[string]*runningJob
	exited0  map[string]bool   // by call id, a command that ended well and whose result is to come
	asked    map[string]string // approval id to call id
	compacts map[string]error  // by command id, manual ones only
	commands map[string]bool   // finished commands
	apps     map[string]string // names of applications, by the handle dsh gave out

	// inbox mirrors what waits in dsh, by queue, as request ids. An entry that
	// is not a prompt is empty, one from before we looked is unknownPrompt.
	inbox    map[string][]string
	canceled map[string]bool // request ids thrown away unread
	opening  *TurnStarted    // not told yet: what it answers follows in the log
	unsure   bool            // it took something we do not know
}

const unknownPrompt = "?"

type runningJob struct {
	Job
	background bool
}

func newReader(seq int64) reader {
	return reader{
		seq:      seq,
		calls:    map[string]ToolStarted{},
		jobs:     map[string]*runningJob{},
		exited0:  map[string]bool{},
		asked:    map[string]string{},
		compacts: map[string]error{},
		commands: map[string]bool{},
		apps:     map[string]string{},
		inbox:    map[string][]string{},
		canceled: map[string]bool{},
	}
}

func (r *reader) read(e logEvent) ([]Event, error) {
	r.seq = e.Seq
	if e.Type == "agent/inbox/spliced" {
		return nil, r.splice(e)
	}
	events, err := r.readEntry(e)
	if o := r.opening; o != nil && e.Type != "turn/start" {
		switch {
		case e.Type == "step/start" && r.unsure, e.Type == "system/message", e.Type == "user/message" && r.unsure && len(events) == 0:
			return events, err // the prompts themselves come next
		}
		if len(events) > 0 && r.unsure {
			if p, ok := events[0].(PromptTaken); ok {
				o.RequestIDs = append(o.RequestIDs, p.RequestID)
			}
		}
		r.opening, r.unsure = nil, false
		events = append([]Event{*o}, events...)
	}
	return events, err
}

// splice follows the queues of dsh. What leaves them while a turn opens is what
// the turn begins with.
func (r *reader) splice(e logEvent) error {
	var d struct {
		Target   string `json:"target"`
		Start    int    `json:"start"`
		Removed  int    `json:"removedCount"`
		Outcome  string `json:"outcome"`
		Inserted []struct {
			Source struct {
				RPCID string `json:"rpcId"`
			} `json:"source"`
		} `json:"inserted"`
	}
	if err := json.Unmarshal(e.Data, &d); err != nil {
		return malformed(e, err)
	}
	q := r.inbox[d.Target]
	for len(q) < d.Start+d.Removed {
		q = append(q, unknownPrompt)
	}
	for _, id := range q[d.Start : d.Start+d.Removed] {
		switch {
		case d.Outcome == "canceled":
			r.canceled[id] = true
		case r.opening == nil || id == "":
		case id == unknownPrompt:
			r.unsure = true
		default:
			r.opening.RequestIDs = append(r.opening.RequestIDs, id)
		}
	}
	var in []string
	for _, m := range d.Inserted {
		in = append(in, m.Source.RPCID)
	}
	r.inbox[d.Target] = slices.Replace(q, d.Start, d.Start+d.Removed, in...)
	return nil
}

func (r *reader) readEntry(e logEvent) ([]Event, error) {
	at := At{Seq: e.Seq, Time: time.UnixMilli(e.Time)}
	var d struct {
		Turn    int             `json:"turn"`
		Step    int             `json:"step"`
		CallID  string          `json:"callId"`
		Name    string          `json:"name"`
		Args    json.RawMessage `json:"arguments"`
		Content []wireBlock     `json:"content"`
		Source  struct {
			Kind  string `json:"kind"`
			RPCID string `json:"rpcId"`
		} `json:"source"`
		Message struct {
			ToolCallID string      `json:"toolCallId"`
			Content    []wireBlock `json:"content"`
			IsError    bool        `json:"isError"`
		} `json:"message"`
		Interrupted   bool       `json:"interrupted"`
		Usage         *wireUsage `json:"usage"`
		ContextWindow int        `json:"contextWindow"`
		Header        struct {
			Config struct {
				Model string `json:"model"`
			} `json:"config"`
		} `json:"header"`
		Reason        json.RawMessage `json:"reason"`
		ID            string          `json:"id"`
		Outcome       string          `json:"outcome"`
		CompactionID  string          `json:"compactionId"`
		CommandID     string          `json:"commandId"`
		SourceCommand string          `json:"sourceCommandId"`
		Error         json.RawMessage `json:"error"`
		Retry         int             `json:"retry"`
		MaxRetries    int             `json:"maxRetries"`
		DelayMs       float64         `json:"delayMs"`
		Failure       wireFailure     `json:"failure"`
	}
	switch e.Type {
	case "job/registered", "job/settled":
		var j wireJob
		if err := json.Unmarshal(e.Data, &j); err != nil {
			return nil, malformed(e, err)
		}
		return r.readJob(e.Type, at, j), nil
	case "session/end-seed":
		// dsh restarted. Nothing it ran before is running now.
		var out []Event
		for id, j := range r.jobs {
			if j.background {
				out = append(out, BackgroundEnded{At: at, Job: j.Job, Status: "lost"})
			}
			delete(r.jobs, id)
		}
		clear(r.exited0)
		clear(r.apps)
		return out, nil
	case "tool/ptc-dispatch-start", "tool/ptc-dispatch":
		return r.readStep(e, at)
	case "turn/start", "turn/end", "user/message", "request/header", "request/context", "assistant/message",
		"tool/call", "tool/result", "approval/asked", "approval/decided",
		"compaction/start", "compaction/summary", "compaction/end", "command/done", "llm/retry":
		if err := json.Unmarshal(e.Data, &d); err != nil {
			return nil, malformed(e, err)
		}
	default:
		return nil, nil
	}

	switch e.Type {
	case "turn/start":
		r.turn, r.running, r.prompts = d.Turn, true, nil
		r.opening, r.unsure = &TurnStarted{At: at, Turn: d.Turn}, false
	case "user/message":
		// Other kinds are notes dsh writes to the model.
		if d.Source.Kind != "user" {
			return nil, nil
		}
		r.prompts = append(r.prompts, d.Source.RPCID)
		return []Event{PromptTaken{At: at, Turn: r.turn, RequestID: d.Source.RPCID, Text: joinText(d.Content, "text")}}, nil
	case "request/header":
		r.model = d.Header.Config.Model
	case "request/context":
		r.window = d.ContextWindow
	case "assistant/message":
		out := []Event{AssistantMessage{
			At: at, Turn: d.Turn, Step: d.Step,
			Reasoning: joinText(d.Message.Content, "reasoning"), Text: joinText(d.Message.Content, "text"),
			Interrupted: d.Interrupted,
		}}
		if d.Usage != nil {
			u := d.Usage.event(at, r.window, r.model)
			u.Turn, u.Step = d.Turn, d.Step
			out = append(out, u)
		}
		return out, nil
	case "tool/call":
		var args string
		if err := json.Unmarshal(d.Args, &args); err != nil {
			return nil, malformed(e, err)
		}
		call := ToolStarted{At: at, Turn: d.Turn, Step: d.Step, CallID: d.CallID, Name: d.Name, Arguments: args}
		r.calls[d.CallID] = call
		return []Event{call}, nil
	case "tool/result":
		id := d.Message.ToolCallID
		delete(r.calls, id)
		done := ToolFinished{At: at, CallID: id, Text: joinText(d.Message.Content, "text"), Failed: d.Message.IsError}
		// dsh logs the end of a command before the result of its call. When the
		// result comes first the command runs on, and how it ends is not known.
		done.Succeeded = r.exited0[id] && !done.Failed
		delete(r.exited0, id)
		out := []Event{done}
		for _, j := range r.jobs {
			// dsh has no event for a command that moves to the background. It
			// shows only in a good result that arrives before the command ends.
			// A failed one is dsh cleaning up its log after a crash.
			if j.CallID == id && !done.Failed {
				j.background, done.Background = true, true
				out = append(out, BackgroundStarted{At: at, Job: j.Job})
			}
		}
		out[0] = done
		return out, nil
	case "approval/asked":
		r.asked[d.ID] = d.CallID
	case "approval/decided":
		call := r.asked[d.ID]
		delete(r.asked, d.ID)
		return []Event{ApprovalDecided{At: at, CallID: call, Allowed: d.Outcome == "allowed-once"}}, nil
	case "compaction/start":
		return []Event{CompactionStarted{At: at, ID: d.CompactionID, Manual: d.SourceCommand != ""}}, nil
	case "compaction/summary":
		if d.Usage != nil {
			u := d.Usage.event(at, r.window, r.model)
			u.Turn, u.Compaction = r.turn, true
			return []Event{u}, nil
		}
	case "compaction/end":
		var problem string
		if len(d.Error) > 0 && json.Unmarshal(d.Error, &problem) != nil {
			problem = string(d.Error)
		}
		if d.SourceCommand != "" {
			r.compacts[d.SourceCommand] = nil
			if problem != "" {
				r.compacts[d.SourceCommand] = &CompactError{Message: problem}
			}
		}
		return []Event{CompactionEnded{At: at, ID: d.CompactionID, Manual: d.SourceCommand != "", Err: problem}}, nil
	case "command/done":
		r.commands[d.CommandID] = true
	case "llm/retry":
		return []Event{Retrying{
			At: at, Retry: d.Retry, Max: d.MaxRetries,
			Wait: time.Duration(d.DelayMs * float64(time.Millisecond)), Cause: d.Failure.turnError(),
		}}, nil
	case "turn/end":
		end, err := readTurnEnd(d.Reason)
		if err != nil {
			return nil, malformed(e, err)
		}
		end.At, end.Turn, end.RequestIDs = at, d.Turn, r.prompts
		r.running, r.prompts = false, nil
		return []Event{end}, nil
	}
	return nil, nil
}

// readStep reads what a program does, before and after. What it types may be a
// secret and stays here.
func (r *reader) readStep(e logEvent, at At) ([]Event, error) {
	var d struct {
		Call string `json:"rootCallId"`
		Name string `json:"name"`
		Args struct {
			Method string `json:"method"`
			Params struct {
				App     string `json:"appHandle"`
				Pointer bool   `json:"useSystemInput"`
			} `json:"params"`
		} `json:"arguments"`
		Failed  bool `json:"isError"`
		Content []struct {
			wireBlock
			Attachment json.RawMessage `json:"attachment"`
		} `json:"content"`
	}
	var which struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(e.Data, &which); err != nil {
		return nil, malformed(e, err)
	}
	if which.Name != computerStep {
		return nil, nil
	}
	if err := json.Unmarshal(e.Data, &d); err != nil {
		return nil, malformed(e, err)
	}
	step := ComputerStepped{At: at, CallID: d.Call, App: r.apps[d.Args.Params.App], Method: d.Args.Method, Pointer: d.Args.Params.Pointer}
	switch {
	case e.Type == "tool/ptc-dispatch-start":
		return []Event{step}, nil
	case d.Failed:
		return nil, nil
	}
	step.Done = true
	if step.Pointer {
		return []Event{step}, nil
	}
	for _, b := range d.Content {
		switch {
		case step.Method == "getApp" && b.Type == "text":
			var app struct {
				Handle string `json:"appHandle"`
				Name   string `json:"name"`
			}
			if err := json.Unmarshal([]byte(b.Text), &app); err != nil {
				return nil, malformed(e, err)
			}
			r.apps[app.Handle] = app.Name
		case step.Method == "screenshot" && b.Type == "image" && len(b.Attachment) > 0:
			step.Picture = string(b.Attachment)
			return []Event{step}, nil
		}
	}
	return nil, nil
}

func (r *reader) readJob(kind string, at At, w wireJob) []Event {
	if kind == "job/registered" {
		r.jobs[w.ID] = &runningJob{Job: Job{ID: w.ID, CallID: w.ToolCall.CallID, Label: w.Label}}
		return nil
	}
	j := r.jobs[w.ID]
	delete(r.jobs, w.ID)
	if j == nil || !j.background {
		// dsh adds to detail what else there is to say, such as that the sandbox
		// kept the command from running.
		if w.Status == "completed" && w.Detail == "exit code: 0" {
			r.exited0[w.ToolCall.CallID] = true
		}
		return nil
	}
	return []Event{BackgroundEnded{At: at, Job: j.Job, Status: w.Status, Detail: w.Detail}}
}

func readTurnEnd(raw json.RawMessage) (TurnEnded, error) {
	var reason struct {
		Kind  string      `json:"kind"`
		Error wireFailure `json:"error"`
	}
	if err := json.Unmarshal(raw, &reason); err != nil {
		return TurnEnded{}, err
	}
	switch reason.Kind {
	case "completed", "forked":
		return TurnEnded{Outcome: Completed}, nil
	case "max-tokens":
		return TurnEnded{Outcome: Truncated}, nil
	case "interrupted":
		return TurnEnded{Outcome: Interrupted}, nil
	case "error":
		cause := reason.Error.turnError()
		return TurnEnded{Outcome: Failed, Err: &cause}, nil
	case "aborted":
		var by struct {
			Reason struct {
				Kind   string `json:"kind"`
				Reason string `json:"reason"`
			} `json:"reason"`
		}
		if err := json.Unmarshal(raw, &by); err != nil {
			return TurnEnded{}, err
		}
		switch {
		case by.Reason.Kind == "user":
			return TurnEnded{Outcome: Stopped}, nil
		case by.Reason.Reason == "deepseek-account/signed-out":
			// An expired login is not reported as an error.
			return TurnEnded{Outcome: Failed, Err: &TurnError{
				Kind: LoginExpired, Code: by.Reason.Reason, Message: "the DeepSeek login expired",
			}}, nil
		}
		return TurnEnded{Outcome: Failed, Err: &TurnError{
			Kind: Unknown, Code: by.Reason.Kind, Message: "dsh aborted the turn: " + string(raw),
		}}, nil
	}
	// A reason we do not know must not pass for success.
	return TurnEnded{Outcome: Failed, Err: &TurnError{
		Kind: Unknown, Code: reason.Kind, Message: "dsh ended the turn: " + string(raw),
	}}, nil
}
