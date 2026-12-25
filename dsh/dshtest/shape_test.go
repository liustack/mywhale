package dshtest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/liustack/mywhale/dsh"
)

// The script methods must not invent anything: every field they send has to
// occur in a recording of the real dsh, in the same place with the same type.
func TestScriptsOnlySendWhatDSHSends(t *testing.T) {
	recorded := map[string]bool{}
	files, err := recordings.ReadDir("testdata")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		data, err := recordings.ReadFile("testdata/" + f.Name())
		if err != nil {
			t.Fatal(err)
		}
		for line := range bytes.Lines(data) {
			var e struct {
				Dir string
				M   struct{ Value any }
			}
			if err := json.Unmarshal(line, &e); err != nil {
				t.Fatal(err)
			}
			if e.Dir == "recv" {
				paths(e.M.Value, recorded)
			}
		}
	}

	srv := New(t)
	sent := map[string]bool{}
	release := make(chan struct{})
	srv.OnPrompt(func(turn *Turn) {
		if turn.Notice != "" {
			return
		}
		turn.Think("a")
		turn.Say("b")
		turn.Hold(release)
		turn.Bash("ls", "x")
		turn.BashEnds("false", "[exit code: 1]", "completed", "exit code: 1")
		turn.BashPromoted("sleep 2", "").Finish("completed", "exit code: 0")
		turn.Approval("write", "{}", "why")
		turn.Ask(dsh.Question{ID: "q", Header: "h", Text: "t", Options: []dsh.Option{{Label: "a", Description: "b"}}})
		turn.Background("sleep 1").Finish("completed", "exit code: 0")
		turn.Retry("RATE_LIMIT", "slow down", 429)
		turn.Compact()
		turn.Fail("ACCOUNT_QUOTA", "empty", 402)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c, err := dsh.Start(ctx, srv.Config(dsh.Whale{ID: "w", Tools: []string{"bash", "write", "ask_user_question"}}))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(ctx)
	s, err := c.NewSession(ctx, dsh.SessionOptions{Whale: "w"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Send(ctx, dsh.Prompt{Text: "go"}); err != nil {
		t.Fatal(err)
	}
	for done := false; !done; {
		e, err := s.Next(ctx)
		if err != nil {
			t.Fatal(err)
		}
		switch e := e.(type) {
		case dsh.TextDelta:
			srv.with(func() { srv.sample(s.ID(), sent) })
			close(release)
		case dsh.ApprovalRequested:
			srv.with(func() { srv.sample(s.ID(), sent) })
			err = s.Approve(ctx, e.ID, true)
		case dsh.QuestionAsked:
			srv.with(func() { srv.sample(s.ID(), sent) })
			err = s.Answer(ctx, e.ID, nil)
		case dsh.TurnEnded:
			done = true
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	srv.with(func() { srv.sample(s.ID(), sent) })
	for path := range sent {
		if !recorded[path] {
			t.Errorf("no recording has %s", path)
		}
	}
}

// sample notes the shape of everything a client could be told right now.
func (s *Server) sample(id string, into map[string]bool) {
	x := s.sessions[id]
	values := []any{x.snapshot(), jobRows(x.jobs)}
	for _, e := range x.log {
		values = append(values, obj{"type": "event", "event": e})
	}
	if x.ask != nil {
		values = append(values, x.ask.frame)
	}
	for _, v := range values {
		data, _ := json.Marshal(v)
		var plain any
		json.Unmarshal(data, &plain)
		paths(plain, into)
	}
}

// paths lists the fields of a message as "kind field.field:type". The kind
// keeps fields of different events apart.
func paths(v any, into map[string]bool) {
	m, _ := v.(map[string]any)
	if m == nil {
		return
	}
	if m["type"] == "snapshot" {
		if records, ok := m["records"].([]any); ok {
			for _, r := range records {
				paths(r, into)
			}
		}
		m = map[string]any{"type": "snapshot", "header": m["header"], "cursor": m["cursor"], "hasMore": m["hasMore"], "assistantStream": m["assistantStream"]}
	}
	kind := fmt.Sprint(m["type"])
	if e, ok := m["event"].(map[string]any); ok {
		kind += " " + fmt.Sprint(e["type"])
	} else if e, ok := m["event"].(string); ok {
		kind += " " + e
	}
	walk(kind+" ", m, into)
}

// variable parts depend on what was said and not on the protocol.
var variable = []string{"input", "meta"}

func walk(at string, v any, into map[string]bool) {
	switch v := v.(type) {
	case map[string]any:
		for k, x := range v {
			if !slices.Contains(variable, k) {
				walk(at+"."+k, x, into)
			}
		}
	case []any:
		for _, x := range v {
			walk(at+"[]", x, into)
		}
	default:
		into[fmt.Sprintf("%s:%T", at, v)] = true
	}
}
