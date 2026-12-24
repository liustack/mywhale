package dshtest

import (
	"bytes"
	"embed"
	"encoding/json"
	"slices"
	"strings"

	"github.com/liustack/mywhale/dsh"
)

//go:embed testdata/*.jsonl
var recordings embed.FS

// tape is a recorded conversation between a client and the real dsh.
type tape struct {
	s       *Server
	entries []entry
	next    int
	streams map[string]string // recorded stream id to the client's
	conn    *conn
	prompts map[string]string // recorded request id to the client's
	running bool
}

type entry struct {
	Via    string          `json:"via"`
	Dir    string          `json:"dir"`
	Body   json.RawMessage `json:"body"`
	M      json.RawMessage `json:"m"`
	Closed json.RawMessage `json:"closed"`

	rpcID, method string // of a request, or of the answer to it
	args          json.RawMessage
	streamID      string
}

// Replay makes the server play a recording from testdata, named without its
// suffix. dsh's messages come out in the recorded order, each batch after the
// client has sent what the recorded client sent. The returned whale is the one
// from the recording.
//
// The files hold what a client and dsh sent each other, one message per line.
// Tokens, cookies and user names are masked, and bulky parts nobody reads are
// cut out: tool descriptions, projections, repeated copies of the stream, and in
// the compaction recordings the pieces of the long answers.
//
// queue.jsonl cannot be replayed. It only holds what dsh sent about prompts and
// notices that came during a turn, with a made-up model behind the real dsh.
func Replay(s *Server, name string) dsh.Whale {
	s.t.Helper()
	data, err := recordings.ReadFile("testdata/" + name + ".jsonl")
	if err != nil {
		s.t.Fatal(err)
	}
	tp := &tape{s: s, streams: map[string]string{}, prompts: map[string]string{}}
	whale := dsh.Whale{ID: "whale-a"}
	for line := range bytes.Lines(data) {
		var e entry
		if err := json.Unmarshal(line, &e); err != nil {
			s.t.Fatal(err)
		}
		e.index()
		tp.entries = append(tp.entries, e)
		var header struct {
			Value struct {
				Event struct {
					Type string
					Data struct {
						Header struct{ Tools []struct{ Name string } }
					}
				}
			}
		}
		if json.Unmarshal(e.M, &header) == nil && header.Value.Event.Type == "request/header" {
			whale.Tools = nil
			for _, t := range header.Value.Event.Data.Header.Tools {
				whale.Tools = append(whale.Tools, t.Name)
				if strings.HasPrefix(t.Name, dsh.ToolPrefix) {
					whale.ToolServer = &dsh.ToolServer{URL: "http://127.0.0.1:1/mcp", Token: "token"}
				}
			}
		}
	}
	s.with(func() { s.tape = tp })
	return whale
}

func (e *entry) index() {
	var m struct {
		RPCID    string `json:"rpcId"`
		Method   string
		Type     string
		Endpoint string
		StreamID string `json:"streamId"`
		Payload  struct{ Args json.RawMessage }
	}
	json.Unmarshal(e.Body, &m)
	json.Unmarshal(e.M, &m)
	e.rpcID, e.method, e.args, e.streamID = m.RPCID, m.Method, m.Payload.Args, m.StreamID
	if m.Type == "open" {
		e.method = m.Endpoint
	}
}

func (e *entry) sent() bool { return e.Dir == "send" && e.method != "" }

// seek finds the client's message on the tape and plays everything before it.
func (t *tape) seek(method string) *entry {
	i := slices.IndexFunc(t.entries[t.next:], func(e entry) bool { return e.sent() && e.method == method })
	if i < 0 {
		return nil
	}
	for end := t.next + i; t.next < end; t.next++ {
		t.play(&t.entries[t.next])
	}
	t.next++
	return &t.entries[t.next-1]
}

// run plays until the recorded client did something again.
func (t *tape) run() {
	for t.next < len(t.entries) && !t.entries[t.next].sent() {
		e := &t.entries[t.next]
		t.next++
		t.play(e)
	}
}

func (t *tape) play(e *entry) {
	if e.Closed != nil {
		// The end of the recording is not the end of dsh.
		if slices.ContainsFunc(t.entries[t.next:], func(e entry) bool { return e.sent() }) {
			t.s.proc.dropConns()
		}
		return
	}
	id := t.streams[e.streamID]
	if e.Via != "ws" || e.Dir != "recv" || id == "" {
		return
	}
	raw := string(e.M)
	for old, now := range t.prompts {
		raw = strings.ReplaceAll(raw, old, now)
	}
	var m obj
	json.Unmarshal([]byte(raw), &m)
	m["streamId"] = id
	t.conn.send(m)
	if strings.Contains(raw, `"type":"turn/start"`) {
		t.running = true
	}
	if strings.Contains(raw, `"type":"turn/end"`) {
		t.running = false
	}
}

func (t *tape) opened(c *conn, id, endpoint string) {
	e := t.seek(endpoint)
	if e == nil && endpoint == "job/list" {
		c.item(id, jobRows(nil))
		return
	}
	if e == nil {
		t.s.t.Errorf("dshtest: the recording has no further %s", endpoint)
		return
	}
	t.conn = c
	t.streams[e.streamID] = id
	t.run()
}

func (t *tape) called(method string, args json.RawMessage) (any, *failure) {
	switch method {
	case "session/state":
		return obj{"cursor": 0, "active": true, "running": t.running, "queue": []obj{}, "pendingInput": []string{}}, nil
	case "permissionPresets/set":
		var a struct{ Request struct{ Preset string } }
		json.Unmarshal(args, &a)
		return obj{"currentValue": a.Request.Preset}, nil
	}
	e := t.seek(method)
	if e == nil && method == "agentPresets/list" {
		return obj{"presets": []obj{{"id": "whale-a", "order": 10, "isDefault": true}}}, nil
	}
	if e == nil {
		t.s.t.Errorf("dshtest: the recording has no further %s", method)
		return nil, &failure{Code: "404"}
	}
	if method == "session/prompt" {
		var old, now struct {
			Request struct {
				RequestID string `json:"requestId"`
			}
		}
		json.Unmarshal(e.args, &old)
		json.Unmarshal(args, &now)
		t.prompts[old.Request.RequestID] = now.Request.RequestID
	}
	t.run()
	i := slices.IndexFunc(t.entries, func(r entry) bool { return r.Dir == "recv" && r.rpcID == e.rpcID && r.Via == "http" })
	if i < 0 {
		return nil, nil
	}
	var answer struct {
		Result struct {
			Value any
			Error *failure
		}
	}
	json.Unmarshal(t.entries[i].Body, &answer)
	return answer.Result.Value, answer.Result.Error
}
