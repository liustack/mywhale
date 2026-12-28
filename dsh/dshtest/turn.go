package dshtest

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/liustack/mywhale/dsh"
	"github.com/liustack/mywhale/tools/toolname"
)

// session is one conversation. Server.mu guards it.
type session struct {
	s          *Server
	id, cwd    string
	preset     string
	permission string
	model      string
	effort     string // empty is the default one of the model
	log        []event
	files      int

	live     bool     // has an agent in the running dsh
	header   []string // tools in the last request/header of this dsh, nil without one
	asks     string   // the model and effort in it
	loaded   []string // tools the model has loaded in this dsh
	seen     map[string]bool
	apps     map[string]bool // that dsh has asked about in this session
	lent     *bool           // what was said to dsh about the mouse and the keyboard in this session, nil before
	queue    []queuedPrompt  // waits for a turn
	steered  []queuedPrompt  // waits for a step
	awake    bool            // something came in while a turn was being stopped
	turns    int
	turn     *Turn
	jobs     []*job
	ask      *ask
	attempts int
	attempt  *liveAttempt
	commands int
}

type event struct {
	Type      string `json:"type"`
	Seq       int    `json:"seq"`
	Time      int64  `json:"time"`
	Data      any    `json:"data"`
	SurfaceOp any    `json:"surfaceOp,omitempty"`
	Sources   []int  `json:"sourceEventSeqs,omitempty"`
}

type queuedPrompt struct {
	taken     time.Time
	id, rpcID string
	content   []json.RawMessage
	notice    string
}

type job struct {
	id, callID, label  string
	status, detail     string
	started            int64
	foreground, hidden bool
	stubborn           bool
}

// ask is an approval or question dsh waits on.
type ask struct {
	id     string
	frame  obj
	answer chan json.RawMessage
}

// liveAttempt is the message being streamed.
type liveAttempt struct {
	id           string
	turn, step   int
	startedAfter int
	revision     int
	chunks       []obj
}

func (x *session) append(kind string, data any) int { return x.add(event{Type: kind, Data: data}) }

func (x *session) add(e event) int {
	e.Seq, e.Time = len(x.log), x.s.now()
	x.log = append(x.log, e)
	x.s.tell("session/follow", x.id, obj{"type": "event", "event": e})
	return e.Seq
}

func records(log []event) []obj {
	out := []obj{}
	for _, e := range log {
		out = append(out, obj{"type": "event", "event": e})
	}
	return out
}

// pageStart finds where a page of so many messages before end begins.
func (x *session) pageStart(end, messages int) int {
	for i := end - 1; i >= 0; i-- {
		if t := x.log[i].Type; t == "user/message" || t == "assistant/message" {
			if messages--; messages == 0 {
				return i
			}
		}
	}
	return 0
}

const snapshotMessages = 50

func (x *session) snapshot() obj {
	start := x.pageStart(len(x.log), snapshotMessages)
	stream := obj{"revision": 0}
	if a := x.attempt; a != nil {
		stream = obj{"revision": a.revision, "activeAttempt": obj{
			"attemptId": a.id, "startedAfterSeq": a.startedAfter, "turn": a.turn, "step": a.step,
			"nextIndex": len(a.chunks), "stream": pack(a.chunks),
		}}
	}
	return obj{
		"type":        "snapshot",
		"header":      obj{"version": 4, "id": x.id, "cwd": x.cwd, "isSeeded": false, "agentPreset": x.preset},
		"projections": obj{"asOfSeq": len(x.log) - 1, "values": obj{}},
		"cursor":      len(x.log) - 1, "records": records(x.log[start:]), "hasMore": start > 0,
		"assistantStream": stream,
	}
}

// pack joins runs of deltas like dsh does in snapshots.
func pack(chunks []obj) []obj {
	out := []obj{}
	for _, c := range chunks {
		if c["type"] == "tool-call-delta" {
			if n := len(out); n > 0 && out[n-1]["type"] == "tool-call-chunks" && out[n-1]["index"] == c["index"] && out[n-1]["name"] == c["name"] {
				last := out[n-1]
				last["args"] = append(last["args"].([]string), c["argumentsDelta"].(string))
				last["dt"] = append(last["dt"].([]int), 0)
				continue
			}
			run := obj{"type": "tool-call-chunks", "time0": 0, "index": c["index"], "dt": []int{}, "id": c["id"], "args": []string{c["argumentsDelta"].(string)}}
			if c["name"] != nil {
				run["name"] = c["name"]
			}
			out = append(out, run)
			continue
		}
		kind := map[any]string{"text-delta": "text-chunks", "reasoning-delta": "reasoning-chunks"}[c["type"]]
		if kind == "" {
			out = append(out, obj{"type": "chunk", "time": 0, "chunk": c})
			continue
		}
		if n := len(out); n > 0 && out[n-1]["type"] == kind && out[n-1]["index"] == c["index"] {
			last := out[n-1]
			last["texts"] = append(last["texts"].([]string), c["text"].(string))
			last["dt"] = append(last["dt"].([]int), 0)
			continue
		}
		out = append(out, obj{"type": kind, "time0": 0, "index": c["index"], "dt": []int{}, "texts": []string{c["text"].(string)}})
	}
	return out
}

func (x *session) activate() {
	if x.live {
		return
	}
	x.live = true
	x.jobs = nil
	x.append("session/end-seed", obj{})
}

func (x *session) setPermission(level string) {
	if x.permission == level {
		return
	}
	x.permission = level
	x.append("permission/preset", obj{"preset": level})
	x.append("sandbox/mode", obj{"mode": level})
	policy := "ask"
	if level == "danger-full-access" {
		policy = "never"
	}
	x.append("approval/policy", obj{"policy": policy})
}

func (x *session) prompt(rpcID string, content []json.RawMessage, steer bool) *failure {
	if x.seen[rpcID] {
		return nil
	}
	if m, ok := x.s.offered(x.model); ok && !m.Pictures && slices.ContainsFunc(content, func(raw json.RawMessage) bool {
		var b struct{ Type string }
		return json.Unmarshal(raw, &b) == nil && b.Type == "image"
	}) {
		return &failure{Code: "session/attachment-invalid", Message: fmt.Sprintf("Model %q does not support image input.", x.model), Details: obj{"reason": "MODEL_DOES_NOT_SUPPORT_IMAGES"}}
	}
	x.seen[rpcID] = true
	p := Prompt{Session: x.id, ID: rpcID, Text: textOf(content), Steer: steer}
	for _, raw := range content {
		var b struct{ Type string }
		json.Unmarshal(raw, &b)
		switch b.Type {
		case "image":
			p.Images++
		case "file":
			p.Files++
		}
	}
	x.s.prompts = append(x.s.prompts, p)
	q := queuedPrompt{id: x.s.newID("message"), rpcID: rpcID, content: content}
	stopping := x.turn != nil && x.turn.why != ""
	x.enqueue(q, steer && !stopping)
	switch {
	case x.turn == nil:
		x.startTurn()
	case stopping:
		x.awake = true
	}
	return nil
}

func (x *session) enqueue(q queuedPrompt, steer bool) {
	target, list := "next-turn", &x.queue
	if steer {
		target, list = "next-step", &x.steered
	}
	q.taken = time.Now()
	*list = append(*list, q)
	x.append("agent/inbox/spliced", obj{"target": target, "start": len(*list) - 1, "inserted": []obj{q.message()}})
}

// killed is the exit code of a dsh that was not let go in peace.
const killed = 137

// WriteLag is how long dsh may keep a prompt in memory only after it said yes
// to it. The real one writes its log in batches, see TestRealQueueAfterACrash.
const WriteLag = 200 * time.Millisecond

// loseTail forgets the prompts that came last and are not on disk yet, as when
// dsh is killed. What is followed by anything else is taken to be there: dsh
// writes everything down before it calls the model.
func (x *session) loseTail() {
	for len(x.log) > 0 {
		data, _ := x.log[len(x.log)-1].Data.(obj)
		in, _ := data["inserted"].([]obj)
		if len(in) == 0 {
			return
		}
		lost := false
		for _, list := range []*[]queuedPrompt{&x.queue, &x.steered} {
			*list = slices.DeleteFunc(*list, func(q queuedPrompt) bool {
				if q.id != in[0]["id"] || time.Since(q.taken) >= WriteLag {
					return false
				}
				delete(x.seen, q.rpcID)
				lost = true
				return true
			})
		}
		if !lost {
			return
		}
		x.log = x.log[:len(x.log)-1]
	}
}

// claim takes everything that waits for a step, and one thing that waits for a
// turn when one begins.
func (x *session) claim(turn bool) []queuedPrompt {
	out := x.steered
	if len(out) > 0 {
		x.append("agent/inbox/spliced", obj{"target": "next-step", "start": 0, "removedCount": len(out), "inserted": []obj{}})
	}
	x.steered = nil
	if turn && len(x.queue) > 0 {
		out = append(out, x.queue[0])
		x.queue = x.queue[1:]
		x.append("agent/inbox/spliced", obj{"target": "next-turn", "start": 0, "removedCount": 1, "inserted": []obj{}})
	}
	return out
}

func (x *session) withdraw(id string) bool {
	for target, list := range map[string]*[]queuedPrompt{"next-turn": &x.queue, "next-step": &x.steered} {
		if i := slices.IndexFunc(*list, func(q queuedPrompt) bool { return q.id == id }); i >= 0 {
			*list = slices.Delete(*list, i, i+1)
			x.append("agent/inbox/spliced", obj{"target": target, "start": i, "removedCount": 1, "inserted": []obj{}, "outcome": "canceled"})
			return true
		}
	}
	return false
}

func (q queuedPrompt) message() obj {
	m := obj{"content": q.content, "role": "user", "id": q.id, "source": obj{"kind": "user", "rpcId": q.rpcID}}
	if q.notice != "" {
		m["content"] = []obj{{"type": "text", "text": q.notice}}
		m["source"] = obj{"kind": "tool-jobs", "form": "notice", "summary": q.notice}
	}
	return m
}

func (q queuedPrompt) wire(placement string) obj {
	row := obj{"id": q.id, "placement": placement, "content": q.message()["content"]}
	if q.notice == "" {
		row["rpcId"] = q.rpcID
	} else if placement == "steering" {
		row["placement"] = "context"
	}
	return row
}

func textOf(content []json.RawMessage) string {
	var out strings.Builder
	for _, raw := range content {
		var b struct{ Type, Text string }
		if json.Unmarshal(raw, &b) == nil && b.Type == "text" {
			out.WriteString(b.Text)
		}
	}
	return out.String()
}

func (x *session) startTurn() {
	x.turns++
	x.append("turn/start", obj{"turn": x.turns})
	taken := x.claim(true)
	q := taken[len(taken)-1]
	t := &Turn{x: x, n: x.turns, Prompt: textOf(q.content), Notice: q.notice, stopped: make(chan struct{}), taken: taken}
	x.turn = t
	x.s.tell("$events", "", obj{"type": "emit", "event": "api-session/status", "args": []any{x.id, true}})
	go t.run(x.s.onPrompt)
}

func (x *session) cancel() {
	if t := x.turn; t != nil && t.why == "" {
		t.why = "user"
		close(t.stopped)
	}
}

// interrupt is what a killed dsh leaves in the log. dsh writes these entries
// when it next reads the session.
func (x *session) interrupt() {
	t := x.turn
	x.ask, x.attempt, x.live = nil, nil, false
	if t == nil {
		return
	}
	x.turn = nil
	if t.why == "" {
		t.why = "crash"
		close(t.stopped)
	}
	for _, j := range x.jobs {
		if j.status == "running" && j.foreground {
			j.hidden = true
		}
	}
	if t.call != "" {
		t.result(t.call, "The tool call was interrupted after it was recorded, but no result was durably recorded. Its outcome is unknown.", "ToolOutcomeUnknownError", "TOOL_OUTCOME_UNKNOWN")
	}
	if t.stepOpen {
		x.append("step/end", obj{"turn": t.n, "step": t.step})
	}
	x.append("turn/end", obj{"turn": t.n, "reason": obj{"kind": "interrupted"}})
}

func (x *session) command(line string) (any, *failure) {
	x.commands++
	id := fmt.Sprintf("cmd-%s-%d", x.id, x.commands)
	if line != "/compact" {
		return nil, &failure{Code: "commands/unknown", Message: "unknown command " + line, Details: obj{}}
	}
	x.append("command/run", obj{"commandId": id, "name": "compact", "args": "", "source": obj{"kind": "user"}})
	done := func(kind, text string) (any, *failure) {
		x.append("command/done", obj{"commandId": id, "kind": kind, "text": text})
		return obj{"commandId": id, "result": obj{"kind": kind, "text": text}}, nil
	}
	if x.turn != nil {
		return done("error", "Compaction is unavailable because this process has an active compaction, or the agent is not idle.")
	}
	if x.turns == 0 {
		return done("success", "No compactable history yet.")
	}
	x.compact(obj{"compactionId": x.s.newID("compaction"), "sourceCommandId": id, "turn": nil})
	return done("success", "Compacted.")
}

func (x *session) compact(base obj) {
	with := func(extra obj) obj {
		for k, v := range base {
			extra[k] = v
		}
		return extra
	}
	x.append("compaction/start", with(obj{}))
	summary := with(obj{"summary": []obj{{"type": "text", "text": "摘要"}}})
	delete(summary, "turn")
	summary["usage"] = obj{"inputTokens": 200, "outputTokens": 50, "cacheReadTokens": 1000, "cacheWriteTokens": 0, "totalTokens": 1250}
	x.append("compaction/summary", summary)
	source := with(obj{"kind": "compact-checkpoint"})
	delete(source, "turn")
	x.append("user/message", obj{"content": []obj{{"type": "text", "text": "摘要"}}, "source": source, "role": "user", "id": x.s.newID("message")})
	x.append("compaction/end", with(obj{}))
}

func (j *job) wire(owner string) obj {
	o := obj{
		"jobId": j.id, "owner": owner, "kind": "bash", "label": j.label, "startedAt": j.started,
		"toolCall": obj{"callId": j.callID, "rootCallId": j.callID},
	}
	if j.status != "running" {
		o["finishedAt"], o["status"], o["detail"] = j.started, j.status, j.detail
		o["cause"], o["producerReported"] = "producer", true
		if j.status == "killed" {
			o["cause"] = "kill"
		}
	}
	return o
}

func jobRows(jobs []*job) obj {
	rows := []obj{}
	for _, j := range jobs {
		if !j.hidden {
			rows = append(rows, obj{"id": j.id, "kind": "bash", "label": j.label, "status": j.status, "startedAt": j.started, "output": obj{"total": 0, "earliest": 0}})
		}
	}
	return obj{"type": "rows", "jobs": rows}
}

func (x *session) startJob(callID, label string, foreground bool) *job {
	j := &job{id: x.s.newID("bash"), callID: callID, label: label, status: "running", started: x.s.now(), foreground: foreground}
	x.jobs = append(x.jobs, j)
	x.append("job/registered", j.wire(x.id))
	x.s.tell("job/list", x.id, jobRows(x.jobs))
	return j
}

// settle ends a command. The end of a background command is news for the
// model: it reads the notice in its next step, or wakes up for it.
func (x *session) settle(j *job, status, detail string) {
	if j.status != "running" {
		return
	}
	j.status, j.detail = status, detail
	x.append("job/settled", j.wire(x.id))
	x.s.tell("job/list", x.id, jobRows(x.jobs))
	if j.foreground {
		return
	}
	x.enqueue(queuedPrompt{id: x.s.newID("message"), notice: fmt.Sprintf(
		"background job %s (bash: %s) finished [status: %s, %s]. No new output.", j.id, j.label, status, detail)}, x.turn != nil)
	if x.turn == nil {
		x.startTurn()
	}
}

// Turn is one answer of the model, written as a script. Its methods block like
// the real thing and never return once the turn is stopped or dsh is gone.
type Turn struct {
	// Prompt is the text being answered. Notice is set instead when dsh woke
	// the model up to tell it something.
	Prompt string
	Notice string

	x        *session
	n        int
	step     int
	stepOpen bool
	taken    []queuedPrompt
	content  []obj // finished blocks of the message being written
	block    string
	text     strings.Builder
	call     string // tool call without a result
	drafted  string // tool call being written
	why      string // why the turn was cut short
	stopped  chan struct{}
	failure  obj
}

type cut struct{}

func (t *Turn) run(script func(*Turn)) {
	x := t.x
	func() {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(cut); !ok {
					panic(r)
				}
			}
		}()
		t.do(func() { t.openStep() })
		script(t)
		t.do(func() {
			if len(x.steered) > 0 {
				// Steered in after the last step. The model still reads it.
				t.finishMessage(nil)
				t.closeStep()
				t.openStep()
			}
		})
	}()

	s := t.x.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if t.why == "crash" {
		return
	}
	t.finishMessage(nil)
	t.closeStep()
	reason := obj{"kind": "completed"}
	switch {
	case t.why == "user":
		reason = obj{"kind": "aborted", "reason": obj{"kind": "user"}}
	case t.failure != nil:
		reason = t.failure
	}
	if len(t.taken) > 0 {
		// Stopped before the first step, so nobody has read it.
		for i, q := range t.taken {
			x.queue = slices.Insert(x.queue, i, q)
			x.append("agent/inbox/spliced", obj{"target": "next-turn", "start": i, "inserted": []obj{q.message()}})
		}
	}
	x.append("turn/end", obj{"turn": t.n, "reason": reason})
	x.turn = nil
	s.tell("$events", "", obj{"type": "emit", "event": "api-session/status", "args": []any{x.id, false}})
	// What waits stays where it is after a failure or a stop.
	goOn := x.awake || t.why == "" && t.failure == nil
	x.awake = false
	if goOn && len(x.queue)+len(x.steered) > 0 {
		x.startTurn()
	}
}

// do runs fn under the lock, unless the turn is over.
func (t *Turn) do(fn func()) {
	s := t.x.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if t.why != "" {
		panic(cut{})
	}
	fn()
}

func (t *Turn) openStep() {
	if t.stepOpen {
		return
	}
	x, s := t.x, t.x.s
	taken := append(t.taken, x.claim(false)...)
	t.taken = nil
	t.step++
	t.stepOpen = true
	at := func(extra obj) obj { extra["turn"], extra["step"] = t.n, t.step; return extra }
	x.append("step/start", at(obj{}))
	for _, q := range taken {
		x.append("user/message", q.message())
	}
	names := []string{}
	if pr := s.proc.preset(x.preset); pr != nil {
		for _, name := range slices.Concat(pr.tools, x.loaded, s.extra) {
			cut := slices.ContainsFunc(pr.connectors, func(c string) bool {
				return s.cut[[2]string{x.preset, c}] && strings.HasPrefix(name, "mcp__"+c+"__")
			})
			if !cut && !slices.Contains(s.missing, name) {
				names = append(names, name)
			}
		}
	}
	effort := x.effort
	if m, ok := s.offered(x.model); ok {
		effort = cmp.Or(effort, m.DefaultEffort)
	}
	if x.header != nil && slices.Equal(x.header, names) && x.asks == x.model+" "+effort {
		return
	}
	first, reason := x.header == nil, "initial"
	if !first {
		reason = "change"
	} else if slices.ContainsFunc(x.log, func(e event) bool { return e.Type == "request/header" }) {
		reason = "resume"
	}
	x.header, x.asks = names, x.model+" "+effort
	config := obj{"provider": dsh.Provider, "model": x.model}
	if effort != "" {
		config["reasoningEffort"] = effort
	}
	header := obj{"config": config}
	if len(names) > 0 {
		tools := []obj{}
		for _, name := range names {
			tools = append(tools, obj{"name": name})
		}
		header["tools"] = tools
	}
	x.append("request/header", obj{"header": header, "reason": reason})
	if !first {
		return
	}
	x.append("request/context", obj{"provider": "deepseek-account", "model": x.model, "contextWindow": 1048576, "systemPromptUpdate": "in-history"})
	if s.proc.upload {
		x.append("session-log-deepseek/delivery-accepted", obj{"sessionId": x.id, "sessionFormatVersion": 4, "throughSeq": len(x.log) - 1})
	}
}

func (t *Turn) closeStep() {
	if t.stepOpen {
		t.x.append("step/end", obj{"turn": t.n, "step": t.step})
		t.stepOpen = false
	}
}

func (t *Turn) frame(kind string, extra obj) {
	a := t.x.attempt
	a.revision++
	extra["type"], extra["attemptId"], extra["revision"] = kind, a.id, a.revision
	t.x.s.tell("session/follow", t.x.id, obj{"type": "assistant-stream", "frame": extra})
}

func (t *Turn) chunk(c obj) {
	a := t.x.attempt
	a.chunks = append(a.chunks, c)
	t.frame("chunk", obj{"index": len(a.chunks) - 1, "time": t.x.s.now(), "chunk": c})
}

func (t *Turn) openAttempt() {
	t.openStep()
	x := t.x
	if x.attempt != nil {
		return
	}
	x.attempts++
	x.attempt = &liveAttempt{id: fmt.Sprintf("%s:%d", x.id, x.attempts), turn: t.n, step: t.step, startedAfter: len(x.log) - 1}
	t.frame("start", obj{"turn": t.n, "step": t.step, "startedAfterSeq": len(x.log) - 1})
}

func (t *Turn) write(kind, text string) {
	t.openAttempt()
	if t.block != kind {
		t.closeBlock()
		t.block = kind
		t.chunk(obj{"type": "block-start", "index": len(t.content), "blockType": kind})
	}
	t.text.WriteString(text)
	t.chunk(obj{"type": kind + "-delta", "index": len(t.content), "text": text})
}

func (t *Turn) closeBlock() {
	if t.block == "" {
		return
	}
	if t.block == toolCall { // finishMessage has what is in it
		t.chunk(obj{"type": "block-end", "index": len(t.content), "block": obj{"type": toolCall, "id": t.drafted}})
		t.block = ""
		return
	}
	b := obj{"type": t.block, "text": t.text.String()}
	t.chunk(obj{"type": "block-end", "index": len(t.content), "block": b})
	t.content = append(t.content, b)
	t.block = ""
	t.text.Reset()
}

// finishMessage commits what was written, with the tool call it ends in.
func (t *Turn) finishMessage(call obj) {
	x := t.x
	if x.attempt == nil && call == nil {
		return
	}
	t.openAttempt()
	t.closeBlock()
	if call != nil {
		t.content = append(t.content, call)
	}
	m := obj{
		"turn": t.n, "step": t.step,
		"message": obj{
			"role": "assistant", "content": t.content, "id": x.s.newID("message"),
			"source": obj{"kind": "model", "provider": "deepseek-account", "model": "deepseek-flash"},
		},
		"usage":  obj{"inputTokens": 100, "outputTokens": 10, "cacheReadTokens": 1000, "cacheWriteTokens": 0, "totalTokens": 1110},
		"stream": []obj{},
	}
	if t.why != "" {
		// Cut short, so the provider never told what it cost.
		delete(m, "usage")
		m["interrupted"] = true
	}
	seq := x.append("assistant/message", m)
	t.frame("end", obj{"index": len(x.attempt.chunks), "outcome": obj{"kind": "committed", "eventType": "assistant/message", "seq": seq}})
	x.attempt = nil
	t.content = nil
}

// Think streams reasoning, one delta per piece.
func (t *Turn) Think(pieces ...string) {
	for _, p := range pieces {
		t.do(func() { t.write("reasoning", p) })
	}
}

// Say streams text, one delta per piece.
func (t *Turn) Say(pieces ...string) {
	for _, p := range pieces {
		t.do(func() { t.write("text", p) })
	}
}

const toolCall = "tool-call"

// Draft has the model write the arguments of its next call, one delta per piece.
// Tool, Bash and the like make the call then.
func (t *Turn) Draft(name string, pieces ...string) {
	t.do(func() {
		t.openAttempt()
		if t.block != toolCall {
			t.closeBlock()
			t.block, t.drafted = toolCall, t.x.s.newID("call")
			t.chunk(obj{"type": "block-start", "index": len(t.content), "blockType": toolCall})
			t.chunk(obj{"type": "tool-call-delta", "index": len(t.content), "id": t.drafted, "name": name, "argumentsDelta": ""})
		}
	})
	for _, p := range pieces {
		t.do(func() {
			t.chunk(obj{"type": "tool-call-delta", "index": len(t.content), "id": t.drafted, "argumentsDelta": p})
		})
	}
}

func (t *Turn) startCall(name, args string) string {
	id := cmp.Or(t.drafted, t.x.s.newID("call"))
	t.drafted = ""
	t.finishMessage(obj{"type": "tool-call", "id": id, "name": name, "arguments": args})
	t.x.append("tool/call", obj{"turn": t.n, "step": t.step, "callId": id, "name": name, "arguments": args})
	t.call = id
	return id
}

func (t *Turn) result(call, text, errName, errCode string) {
	d := obj{"turn": t.n, "step": t.step, "message": obj{
		"role": "tool", "source": obj{"kind": "tool", "callId": call}, "toolCallId": call,
		"content": []obj{{"type": "text", "text": text}}, "isError": errName != "", "id": t.x.s.newID("message"),
	}}
	if errName != "" {
		d["error"] = obj{"name": errName, "code": errCode}
	}
	t.x.append("tool/result", d)
	t.call = ""
}

func (t *Turn) endCall(call, text, errName, errCode string) {
	t.result(call, text, errName, errCode)
	t.closeStep()
}

// Tool calls a tool that returns at once.
func (t *Turn) Tool(name, args, result string) {
	t.do(func() { t.endCall(t.startCall(name, args), result, "", "") })
}

// Load has the model load tools of the kit, by their plain names. As the real one
// it says that it did, also of one that is not in the allow list and that the
// model never gets to see.
func (t *Turn) Load(names ...string) { t.LoadFrom(toolname.Kit, names...) }

// LoadFrom is Load for any server whose tools are loaded on demand.
func (t *Turn) LoadFrom(server string, names ...string) {
	args, _ := json.Marshal(obj{"tools": names})
	t.do(func() {
		call := t.startCall(toolname.In(server, toolname.Load), string(args))
		var all []string
		for _, name := range names {
			name = toolname.In(server, name)
			all = append(all, name)
			if pr := t.x.s.proc.preset(t.x.preset); pr != nil && slices.Contains(pr.loadable, name) && !slices.Contains(t.x.loaded, name) {
				t.x.loaded = append(t.x.loaded, name)
			}
		}
		t.endCall(call, "Loaded: "+strings.Join(all, ", ")+".", "", "")
	})
}

// Shown gives the tools the model has in front of it.
func (t *Turn) Shown() []string {
	var out []string
	t.do(func() {
		t.openStep()
		out = slices.Clone(t.x.header)
	})
	return out
}

func bashArgs(command string, background bool) string {
	args := obj{"command": command, "description": "Run " + command}
	if background {
		args["run_in_background"] = true
	}
	data, _ := json.Marshal(args)
	return string(data)
}

// Bash runs a command that prints output and exits with 0.
func (t *Turn) Bash(command, output string) { t.BashEnds(command, output, "completed", "exit code: 0") }

// BashEnds runs a command that ends in any way, in the words of dsh. Whatever
// they are, dsh does not call the tool call failed. output is what the model
// reads, with the line dsh adds about the end.
func (t *Turn) BashEnds(command, output, status, detail string) {
	t.do(func() {
		call := t.startCall("bash", bashArgs(command, false))
		t.x.settle(t.x.startJob(call, command, true), status, detail)
		t.endCall(call, output, "", "")
	})
}

// BashPromoted runs a command that takes too long, so that dsh moves it to the
// background and gives the model what it printed until then.
func (t *Turn) BashPromoted(command, output string) *Job {
	var out *Job
	t.do(func() {
		call := t.startCall("bash", bashArgs(command, false))
		j := t.x.startJob(call, command, false)
		t.endCall(call, output+"[still running after 60000ms; moved to background job "+j.id+"]", "", "")
		out = &Job{ID: j.id, x: t.x, j: j}
	})
	return out
}

// BashForever runs a foreground command that only a stop can end.
func (t *Turn) BashForever(command string) {
	var j *job
	t.do(func() { j = t.x.startJob(t.startCall("bash", bashArgs(command, false)), command, true) })
	<-t.stopped
	s := t.x.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if t.why == "user" {
		t.x.settle(j, "killed", "signal: SIGTERM; tool call aborted")
		t.endCall(j.callID, "Error: tool call aborted", "AbortError", "ABORTED")
	}
	panic(cut{})
}

// Job is a background command.
type Job struct {
	ID string
	x  *session
	j  *job
}

// Finish ends the command, which wakes the model up when it is idle.
func (j *Job) Finish(status, detail string) {
	j.x.s.with(func() { j.x.settle(j.j, status, detail) })
}

// IgnoreKill makes the command live on when dsh ends it.
func (j *Job) IgnoreKill() { j.x.s.with(func() { j.j.stubborn = true }) }

// Background starts a command that outlives the turn.
func (t *Turn) Background(command string) *Job {
	var out *Job
	t.do(func() {
		call := t.startCall("bash", bashArgs(command, true))
		j := t.x.startJob(call, command, false)
		t.endCall(call, "started background job "+j.id, "", "")
		out = &Job{ID: j.id, x: t.x, j: j}
	})
	return out
}

// wait puts a question to the user and returns the answer. A stop withdraws
// it.
func (t *Turn) wait(event string, request obj, withdrawn func()) json.RawMessage {
	s := t.x.s
	a := &ask{answer: make(chan json.RawMessage, 1)}
	t.do(func() {
		a.id = s.newID("event")
		a.frame = obj{"type": "waterfall", "event": event, "eventId": a.id, "agentId": t.x.id, "request": request}
		t.x.ask = a
		s.tell("$events", "", a.frame)
	})
	select {
	case raw := <-a.answer:
		return raw
	case <-t.stopped:
	case <-time.After(waitFor):
		s.t.Errorf("dshtest: nobody answered %s in session %s", event, t.x.id)
		s.with(t.x.cancel)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if t.why == "user" {
		t.x.ask = nil
		s.tell("$events", "", obj{"type": "cancel", "eventId": a.id})
		withdrawn()
	}
	panic(cut{})
}

// Approval calls a tool that needs the user's consent and reports whether it
// was given.
func (t *Turn) Approval(tool, args, reason string) bool {
	var call, id string
	t.do(func() {
		call, id = t.startCall(tool, args), t.x.s.newID("approval")
		t.x.append("approval/asked", obj{"id": id, "toolName": tool, "callId": call, "reason": reason})
	})
	raw := t.wait("approval/request", obj{"toolName": tool, "callId": call, "reason": reason}, func() {
		t.x.append("approval/decided", obj{"id": id, "outcome": "cancelled"})
		t.endCall(call, "Error: tool call aborted", "AbortError", "ABORTED")
	})
	var outcome struct{ Kind, Value string }
	json.Unmarshal(raw, &outcome)
	allowed := outcome.Kind == "result" && outcome.Value == "allowed-once"
	t.do(func() {
		if allowed {
			t.x.append("approval/decided", obj{"id": id, "outcome": "allowed-once"})
			t.endCall(call, "done", "", "")
			return
		}
		t.x.append("approval/decided", obj{"id": id, "outcome": "rejected"})
		t.endCall(call, "Error: the user rejected escalating this operation", "SandboxEscalationError", "SANDBOX_ESCALATION_REJECTED")
	})
	return allowed
}

// Ask puts questions to the user. It returns nil when the user declines.
func (t *Turn) Ask(questions ...dsh.Question) []dsh.Answer {
	args, _ := json.Marshal(obj{"questions": questions})
	var call string
	t.do(func() { call = t.startCall("ask_user_question", string(args)) })
	raw := t.wait("user-questions/request", obj{"questions": questions}, func() {
		t.endCall(call, "Error: ask_user_question was aborted before the user answered", "UserQuestionError", "ASK_ABORTED")
	})
	var outcome struct {
		Kind  string
		Value struct{ Answers []dsh.Answer }
	}
	json.Unmarshal(raw, &outcome)
	t.do(func() {
		if outcome.Kind != "result" {
			t.endCall(call, "Error: the user declined to answer", "UserQuestionError", "DECLINED")
			return
		}
		text, _ := json.Marshal(outcome.Value)
		t.endCall(call, string(text), "", "")
	})
	return outcome.Value.Answers
}

// Operate calls the tool that controls the computer, and says whether the program
// ran. Our own part of dsh asks first, when it is there.
func (t *Turn) Operate(program func(*Program)) bool {
	g := &Program{t: t, asked: map[string]bool{}}
	t.do(func() { g.call = t.startCall("cua_run_code", `{"code":"await cua.getApp()"}`) })
	if !g.ask("Control the computer?", "", "") {
		t.do(func() { t.endCall(g.call, "Error: MyWhale did not let this begin", "ToolDenied", "") })
		return false
	}
	program(g)
	t.do(func() { t.endCall(g.call, "done", "", "") })
	return true
}

// Program is the code of one Operate.
type Program struct {
	t     *Turn
	call  string
	steps int
	asked map[string]bool // applications, and whether they may be used
	// The step under way is to be done with the user's own mouse and keyboard, and
	// what was said to that, nil before anybody asked.
	reaches bool
	lent    *bool
}

func (g *Program) ask(question, app, bundle string) bool {
	return g.askWith(question, app, bundle, obj{"call": g.call})
}

func (g *Program) askWith(question, app, bundle string, detail obj) bool {
	if !g.t.x.s.asksForComputer() {
		return true
	}
	subject := "the computer"
	if app != "" {
		detail["app"], detail["bundle"], subject = app, bundle, app
	}
	text, _ := json.Marshal(detail)
	return g.t.ask(g.call, obj{
		"id": "mywhale-computer", "question": question, "detail": string(text), "options": []obj{{"label": "Yes"}, {"label": "No"}},
		"intent": obj{"kind": "approval", "approve": "Yes", "reject": "No", "subject": obj{"name": subject}},
	}) == "Yes"
}

func (s *Server) asksForComputer() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.proc.asks
}

func (g *Program) step(kind, method, handle string, more obj) {
	params := obj{}
	if g.reaches {
		params["useSystemInput"] = true
	}
	if handle != "" {
		params["appHandle"] = handle
	}
	d := obj{
		"rootCallId": g.call, "parentCallId": g.call, "subCallId": fmt.Sprintf("%s:ptc:%d", g.call, g.steps),
		"name": "cua", "arguments": obj{"method": method, "params": params},
	}
	maps.Copy(d, more)
	g.t.do(func() { g.t.x.append(kind, d) })
}

func (g *Program) begins(method, handle string) {
	g.steps++
	g.step("tool/ptc-dispatch-start", method, handle, nil)
}

func (g *Program) ends(method, handle string, content ...obj) {
	g.step("tool/ptc-dispatch", method, handle, obj{"isError": false, "content": content})
}

func (g *Program) fails(method, handle, why string) bool {
	g.step("tool/ptc-dispatch", method, handle, obj{"isError": true, "content": []obj{{"type": "text", "text": why}}, "error": obj{"message": why}})
	return false
}

// Open selects an application, about which dsh itself asks once in a session.
func (g *Program) Open(name, bundle string) bool {
	g.begins("getApp", "")
	var known bool
	g.t.do(func() { known = g.t.x.apps[name] })
	if !known {
		if chosen := g.t.ask(g.call, appQuestion(name)); chosen != "Allow for this session" && chosen != "Always allow" {
			return g.fails("getApp", "", "APP_ACCESS_DENIED")
		}
		g.t.do(func() {
			if g.t.x.apps == nil {
				g.t.x.apps = map[string]bool{}
			}
			g.t.x.apps[name] = true
		})
	}
	text, _ := json.Marshal(obj{"appHandle": "handle-" + bundle, "name": name, "bundleId": bundle, "running": true})
	g.ends("getApp", "", obj{"type": "text", "text": string(text)})
	return true
}

// Do does something in an application that Open gave. Our part asks about it once
// in a program.
func (g *Program) Do(method, name, bundle string) bool {
	handle := "handle-" + bundle
	g.begins(method, handle)
	may, asked := g.asked[handle]
	if !asked {
		may = g.ask("Operate "+name+"?", name, bundle)
		g.asked[handle] = may
	}
	if !may {
		return g.fails(method, handle, "The user does not allow "+name)
	}
	g.ends(method, handle, obj{"type": "text", "text": "{}"})
	return true
}

// Reach is Do with the user's own mouse and keyboard. Our part asks about them once in
// a program, and dsh itself once in a session.
func (g *Program) Reach(method, name, bundle string) bool {
	handle := "handle-" + bundle
	g.reaches = true
	defer func() { g.reaches = false }()
	g.begins(method, handle)
	if _, asked := g.asked[handle]; !asked {
		g.asked[handle] = g.ask("Operate "+name+"?", name, bundle)
	}
	if !g.asked[handle] {
		return g.fails(method, handle, "The user does not allow "+name)
	}
	if g.lent == nil {
		yes := g.askWith("Use the user's own mouse and keyboard?", name, bundle, obj{"call": g.call, "pointer": true})
		g.lent = &yes
	}
	if !*g.lent {
		return g.fails(method, handle, "The user does not let you use their own mouse and keyboard")
	}
	var known, granted bool
	g.t.do(func() {
		if g.t.x.lent != nil {
			known, granted = true, *g.t.x.lent
		}
	})
	if !known {
		granted = g.t.ask(g.call, pointerQuestion()) == "Allow for this session"
		g.t.do(func() { g.t.x.lent = &granted })
	}
	if !granted {
		return g.fails(method, handle, "The user declined system input for this session. No input was sent. Use non-system actions.")
	}
	g.ends(method, handle, obj{"type": "text", "text": "{}"})
	return true
}

func pointerQuestion() obj {
	return obj{
		"id": "cua-system-input", "question": "Allow the agent to directly control your keyboard and mouse?",
		"detail":  "This permission applies only to this session.",
		"options": []obj{{"label": "Allow for this session"}, {"label": "Deny"}},
		"intent":  obj{"kind": "approval", "approve": "Allow for this session", "reject": "Deny", "display": obj{}},
	}
}

// Shoot is Do for a picture of the application.
func (g *Program) Shoot(name, bundle string, picture []byte) bool {
	handle := "handle-" + bundle
	g.begins("screenshot", handle)
	if !g.asked[handle] {
		if g.asked[handle] = g.ask("Operate "+name+"?", name, bundle); !g.asked[handle] {
			return g.fails("screenshot", handle, "The user does not allow "+name)
		}
	}
	s, id := g.t.x.s, ""
	g.t.do(func() {
		id = s.newID("attachment")
		if s.pictures == nil {
			s.pictures = map[string][]byte{}
		}
		s.pictures[id] = picture
	})
	g.ends("screenshot", handle, obj{"type": "text", "text": "{}"}, obj{"type": "image", "attachment": obj{
		"attachmentId": id, "bytes": len(picture), "width": 800, "height": 600, "mediaType": "image/png",
	}})
	return true
}

// AskApp has the computer tool ask whether the application may be operated, as it
// does before the first use of each, and gives what the user chose.
func (t *Turn) AskApp(name string) string { return t.askHost(appQuestion(name)) }

func appQuestion(name string) obj {
	return obj{
		"id": "cua-app-access", "question": "Allow computer use to launch if needed, read, capture, and control " + name + "?",
		"detail":  "Applies to this conversation.",
		"options": []obj{{"label": "Allow for this session"}, {"label": "Deny"}, {"label": "Always allow"}, {"label": "Always deny"}},
		"intent": obj{
			"kind": "approval", "approve": "Allow for this session", "reject": "Deny",
			"remember": obj{"approve": "Always allow", "reject": "Always deny"}, "subject": obj{"name": name},
		},
	}
}

// NoticeComputer has dsh introduce computer use, as it does before the first
// application of all.
func (t *Turn) NoticeComputer() {
	t.askHost(obj{
		"id": "cua-first-use", "question": "New feature: computer use",
		"detail":  "DeepSeek Harness can now operate desktop apps for you.",
		"options": []obj{{"label": "Got it"}},
	})
}

// askHost puts a question of dsh itself to the user, out of a call that runs code
// on the computer.
func (t *Turn) askHost(question obj) string {
	var call string
	t.do(func() { call = t.startCall("cua_run_code", `{"code":"await computer.getApp()"}`) })
	chosen := t.ask(call, question)
	t.do(func() {
		if chosen == "Allow for this session" || chosen == "Always allow" || chosen == "Got it" {
			t.endCall(call, "done", "", "")
			return
		}
		t.endCall(call, "Error: APP_ACCESS_DENIED: User denied access to the application. Do not use another tool to bypass this decision.", "NativeError", "APP_ACCESS_DENIED")
	})
	return chosen
}

// ask puts a question that is not the model's to the user, in a call that goes on.
func (t *Turn) ask(call string, question obj) string {
	raw := t.wait("user-questions/request", obj{"questions": []obj{question}}, func() {
		t.endCall(call, "Error: aborted", "AbortError", "ABORTED")
	})
	var outcome struct {
		Kind  string
		Value struct{ Answers []dsh.Answer }
	}
	json.Unmarshal(raw, &outcome)
	chosen := ""
	if a := outcome.Value.Answers; outcome.Kind == "result" && len(a) == 1 && a[0].ID == question["id"] && len(a[0].Selected) == 1 && a[0].Custom == "" {
		chosen = a[0].Selected[0]
	}
	return chosen
}

// Compact makes dsh shorten the conversation on its own.
func (t *Turn) Compact() {
	t.do(func() {
		t.finishMessage(nil)
		t.x.compact(obj{"compactionId": t.x.s.newID("compaction"), "turn": t.n})
	})
}

// Retry makes the model call fail in a way dsh retries by itself. What was
// written so far is thrown away.
func (t *Turn) Retry(code, message string, status int) {
	t.do(func() {
		t.failAttempt()
		t.x.append("llm/retry", obj{
			"retryId": t.x.s.newID("retry"), "turn": t.n, "step": t.step, "provider": "deepseek-account", "mode": "normal",
			"retry": 1, "maxRetries": 5, "delayMs": 500.5,
			"failure": obj{"message": message, "code": code, "status": status},
		})
	})
}

func (t *Turn) failAttempt() {
	t.openAttempt()
	x := t.x
	seq := x.append("assistant/attempt", obj{"turn": t.n, "step": t.step, "stream": []obj{}})
	t.frame("end", obj{"index": len(x.attempt.chunks), "outcome": obj{"kind": "committed", "eventType": "assistant/attempt", "seq": seq}})
	x.attempt, t.content, t.block = nil, nil, ""
	t.text.Reset()
}

// Fail ends the turn with a model error, for example "ACCOUNT_QUOTA" and 402.
func (t *Turn) Fail(code, message string, status int) {
	t.do(func() {
		t.failAttempt()
		t.failure = obj{"kind": "error", "error": obj{"message": message, "code": code, "status": status}}
	})
	panic(cut{})
}

// Truncate ends the turn at the length limit of the model. What was written
// stays.
func (t *Turn) Truncate() {
	t.do(func() { t.failure = obj{"kind": "max-tokens"} })
	panic(cut{})
}

// ExpireLogin ends the turn the way an expired login does. dsh signs out.
func (t *Turn) ExpireLogin() {
	t.do(func() {
		s := t.x.s
		s.signedOut = true
		s.tell("$events", "", obj{"type": "emit", "event": "deepseek-account/session-expired", "args": []any{}})
		t.failAttempt()
		t.failure = obj{"kind": "aborted", "reason": obj{"kind": "hook", "reason": "deepseek-account/signed-out"}}
	})
	panic(cut{})
}

// UploadSessionLog makes dsh report an upload that should be off.
func (t *Turn) UploadSessionLog() {
	t.do(func() {
		t.openStep()
		t.x.append("session-log-deepseek/delivery-accepted", obj{"sessionId": t.x.id, "sessionFormatVersion": 4, "throughSeq": len(t.x.log) - 1})
	})
}

// Hold blocks until release is closed.
func (t *Turn) Hold(release <-chan struct{}) {
	select {
	case <-release:
	case <-t.stopped:
	}
	t.do(func() {})
}
