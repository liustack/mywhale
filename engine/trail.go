package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/liustack/mywhale/task"
	"github.com/liustack/mywhale/tools/toolname"
	"github.com/liustack/mywhale/whale"
)

// Step is one thing a long task said of where it is, see Task.Trail.
type Step struct {
	MessageID int64 // in its log, where what it did after that follows
	At        time.Time
	Text      string // its own words
}

// maxTrail is how many of its last steps a task keeps at hand. All of them are
// in its log.
const maxTrail = 20

// noted adds a step to the trail of a task. What it says twice in a row is one.
func (k *work) noted(s Step) {
	if n := len(k.trail); n > 0 && k.trail[n-1].Text == s.Text {
		return
	}
	k.trail = append(k.trail[:len(k.trail):len(k.trail)], s) // the others hold the old one
	k.trail = k.trail[max(0, len(k.trail)-maxTrail):]
}

// follow adds to the trail what a call told of where the task is.
func (c *conversation) follow(k *call) {
	said := reported(k.tool, k.args)
	if said == "" || k.message == 0 {
		return
	}
	m, err := c.e.whales.Message(c.e.ctx, k.message)
	if err != nil {
		c.check(err)
		return
	}
	c.work.noted(Step{MessageID: m.ID, At: m.CreatedAt, Text: said})
	c.publish()
}

// reported is what a call of a tool says of where the task is, empty when that is
// not what it is for.
func reported(tool string, args json.RawMessage) string {
	if name, ours := toolname.Ours(tool); !ours || name != "task_progress" {
		return ""
	}
	var a struct{ Note string }
	if json.Unmarshal(args, &a) != nil {
		return "" // the model wrote no JSON, and the tool refused it
	}
	return strings.TrimSpace(a.Note)
}

// readTrail takes the steps of the latest round up from the log, for a task that
// goes on after a restart.
func (c *conversation) readTrail(k task.Task) error {
	var trail []Step
	err := c.e.eachTool(k.WhaleID, k.CardID, func(m whale.Message, d toolData) bool {
		if m.CreatedAt.Before(k.Since()) {
			return false
		}
		if said := reported(d.Tool, json.RawMessage(d.Args)); said != "" && !d.Failed {
			trail = append(trail, Step{MessageID: m.ID, At: m.CreatedAt, Text: said})
		}
		return true
	})
	for _, s := range slices.Backward(trail) {
		c.work.noted(s)
	}
	return err
}

// SourceKind is the sort of thing a long task came of.
type SourceKind string

const (
	SourceMessage SourceKind = "message" // what the user said in the chat
	SourceRun     SourceKind = "run"     // of a routine
	SourceForward SourceKind = "forward" // what the user said to Source.Whale
	SourceHandoff SourceKind = "handoff" // what Source.Whale asked for
)

// Source is what a long task came of, and the place to go back to: MessageID in
// the chat of WhaleID. Its Kind is empty when nothing of that is left.
type Source struct {
	Kind      SourceKind
	WhaleID   int64
	MessageID int64
	At        time.Time
	Text      string      // the words, on one line, or the title of the routine
	Files     []string    // the names of what came with the words
	Whale     HandoffSide // see SourceForward and SourceHandoff
}

// source finds what a task came of. What was deleted since is no place to go to.
func (e *Engine) source(ctx context.Context, k task.Task) (Source, error) {
	switch {
	case k.Origin.RoutineRunID != 0:
		m, err := e.whales.Message(ctx, k.CardID)
		if errors.Is(err, whale.ErrMessageNotFound) || err == nil && m.Kind != whale.KindRoutine {
			return Source{}, nil
		}
		if err != nil {
			return Source{}, err
		}
		var run Run
		if err := json.Unmarshal(m.Data, &run); err != nil {
			return Source{}, err
		}
		return Source{Kind: SourceRun, WhaleID: m.WhaleID, MessageID: m.ID, At: run.DueAt, Text: run.Title}, nil
	case k.Origin.HandoffID != 0:
		return e.handedBy(ctx, k)
	}
	return e.saidIn(ctx, k.Origin.MessageID)
}

// saidIn is a message as a source. One the user put another way since stands for
// what they said last, as the first is not in the chat any more.
func (e *Engine) saidIn(ctx context.Context, id int64) (Source, error) {
	for id != 0 {
		m, err := e.whales.Message(ctx, id)
		if errors.Is(err, whale.ErrMessageNotFound) {
			break
		}
		if err != nil {
			return Source{}, err
		}
		if m.ReplacedBy != 0 {
			id = m.ReplacedBy
			continue
		}
		s := Source{Kind: SourceMessage, WhaleID: m.WhaleID, MessageID: m.ID, At: m.CreatedAt, Text: cut(oneLine(m.Body), 200)}
		for _, a := range m.Attachments {
			s.Files = append(s.Files, a.Name)
		}
		return s, nil
	}
	return Source{}, nil
}

// handedBy is a request of another whale as a source. It leads to where that came
// from in the other chat, or to its line in this one when the other is gone.
func (e *Engine) handedBy(ctx context.Context, k task.Task) (Source, error) {
	line, err := e.whales.Card(ctx, k.WhaleID, 0, whale.KindHandoff, k.Origin.HandoffID)
	if errors.Is(err, whale.ErrMessageNotFound) {
		return Source{}, nil
	}
	if err != nil {
		return Source{}, err
	}
	var h Handoff
	if err := json.Unmarshal(line.Data, &h); err != nil {
		return Source{}, err
	}
	at, kind := h.AskedIn, SourceHandoff
	if h.Forward {
		at, kind = h.Origin.MessageID, SourceForward
	}
	s, err := e.saidIn(ctx, at)
	if err != nil {
		return Source{}, err
	}
	return Source{Kind: kind, WhaleID: cmp.Or(s.WhaleID, line.WhaleID), MessageID: cmp.Or(s.MessageID, line.ID), At: line.CreatedAt,
		Text: cut(oneLine(h.Text), 200), Files: s.Files, Whale: h.From}, nil
}
