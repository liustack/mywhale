//go:build dsh

package harness_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/dsh/harness"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/whale"
)

// What the tests of installed skills and of ways of working share, see
// real_skills_test.go and real_ways_test.go.

// skillsIn is the folder of installed skills of a pod. It lies in a home folder of
// its own, so that nobody reads or writes ~/.agents of the user.
func skillsIn(root string) string { return filepath.Join(root, "home", ".agents", "skills") }

// putSkill writes a skill into a folder of skills. more are further lines of its head.
func putSkill(t *testing.T, dir, name, description, body string, more ...string) {
	t.Helper()
	head := append([]string{"---", "name: " + name, "description: " + description}, more...)
	putFile(t, filepath.Join(dir, name, "SKILL.md"), strings.Join(head, "\n")+"\n---\n\n"+body, 0o644)
}

func putFile(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	err := os.MkdirAll(filepath.Dir(path), 0o755)
	if err == nil {
		err = os.WriteFile(path, []byte(text), mode)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// deeds is what came of a message, in the chat and in the long tasks it led to.
type deeds struct {
	chat, tasks []engine.Message
}

func (d deeds) all() []engine.Message { return slices.Concat(d.chat, d.tasks) }

// through waits until a whale and its long tasks are done with a message, or wait
// for the user, and gives what they did. Nothing is stopped: a card stays open.
func (p *pod) through(to engine.Message) (d deeds) {
	p.t.Helper()
	for quiet := 0; quiet < 10; time.Sleep(200 * time.Millisecond) {
		p.until("the whale is through with "+to.Text, func() bool {
			all, err := p.Whales(p.ctx, false)
			p.must(err)
			switch all[slices.IndexFunc(all, func(w engine.Whale) bool { return w.ID == to.WhaleID })].Status.State {
			case engine.Idle, engine.Done, engine.Waiting, engine.Blocked:
				return true
			}
			quiet = 0
			return false
		})
		quiet++
	}
	var err error
	d.chat, err = p.MessagesAfter(p.ctx, to.WhaleID, to.ID, 200)
	p.must(err)
	for _, m := range d.chat {
		if m.Kind == whale.KindTask && m.Task != nil {
			ms, err := p.TaskMessages(p.ctx, m.Task.ID, 0, 200)
			p.must(err)
			d.tasks = append(d.tasks, ms...)
		}
	}
	p.t.Logf("%q:\n%s", to.Text, d)
	return d
}

// String is for the log: what a whale did step by step, for whoever has to find out
// why it did not do as it should.
func (d deeds) String() string {
	var b strings.Builder
	short := func(s string, n int) string {
		if r := []rune(s); len(r) > n {
			s = string(r[:n]) + "…"
		}
		return strings.ReplaceAll(s, "\n", "\n      ")
	}
	for i, m := range d.all() {
		where := "chat"
		if i >= len(d.chat) {
			where = "task"
		}
		switch {
		case m.Tool != nil:
			fmt.Fprintf(&b, "  %s used %s %s, failed %v, got: %s\n", where, m.Tool.Tool, short(string(m.Tool.Args), 1500), m.Tool.Failed, short(m.Tool.Output, 300))
		case m.Ask != nil:
			fmt.Fprintf(&b, "  %s asks, %s: %s %s %s\n", where, m.Ask.Status, m.Ask.Tool, m.Ask.Text, short(string(m.Ask.Args), 300))
		case m.Way != nil:
			fmt.Fprintf(&b, "  %s suggests, %s: %s: %s\n      %s\n", where, m.Way.Status, m.Way.Job, m.Way.Content, short(m.Way.Full, 600))
		case m.Text != "":
			fmt.Fprintf(&b, "  %s %s: %s\n", where, m.Kind, short(m.Text, 1500))
		default:
			fmt.Fprintf(&b, "  %s %s\n", where, m.Kind)
		}
	}
	return b.String()
}

// said is what the whale said in the chat.
func (d deeds) said() string { return stepsIn(d.chat).said }

// asks are the cards, of the chat and of the tasks.
func (d deeds) asks() (out []engine.Ask) {
	for _, m := range d.all() {
		if m.Ask != nil {
			out = append(out, *m.Ask)
		}
	}
	return out
}

// suggested are the small cards that ask whether to do a job like this from now on.
func (d deeds) suggested() (out []engine.WayOffer) {
	for _, m := range d.all() {
		if m.Way != nil {
			out = append(out, *m.Way)
		}
	}
	return out
}

// uses are the calls of a tool that did something, by what they were given.
func (d deeds) uses(tool string) (out []string) {
	for _, m := range d.all() {
		if m.Tool != nil && m.Tool.Tool == tool && !m.Tool.Failed {
			out = append(out, string(m.Tool.Args))
		}
	}
	return out
}

// skills are those it loaded with the tool of dsh, by name.
func (d deeds) skills() (out []string) {
	for _, args := range d.uses("skill") {
		var a struct{ Name string }
		if json.Unmarshal([]byte(args), &a) != nil || a.Name == "" {
			a.Name = args
		}
		out = append(out, a.Name)
	}
	return out
}

// opened says at which of the calls it opened the full text of a memory, -1 for never.
func (d deeds) opened(id int64) int {
	return slices.IndexFunc(d.all(), func(m engine.Message) bool {
		var a struct{ Open int64 }
		return m.Tool != nil && !m.Tool.Failed && m.Tool.Tool == "mcp__mywhale__memory_search" && json.Unmarshal(m.Tool.Args, &a) == nil && a.Open == id
	})
}

// kept are the memories that count now, of a whale and about the user.
func (p *pod) kept(id int64) (out []engine.Memory) {
	p.t.Helper()
	for _, owner := range []int64{id, engine.Profile} {
		all, err := p.Memories(p.ctx, owner, engine.MemoryFilter{})
		p.must(err)
		for _, m := range all {
			if m.SupersededBy == 0 && m.DeletedAt.IsZero() {
				out = append(out, m)
			}
		}
	}
	return out
}

// remembered puts memories into the log.
func remembered(ms []engine.Memory) string {
	var b strings.Builder
	for _, m := range ms {
		fmt.Fprintf(&b, "\n  #%d of %d, %s, %s, resident %v, message %d, quote %q: %s", m.ID, m.WhaleID, m.Kind, m.Origin, m.Resident, m.MessageID, m.Quote, m.Content)
		if m.Full != "" {
			fmt.Fprintf(&b, "\n    %s:\n    %s", m.Job, strings.ReplaceAll(m.Full, "\n", "\n    "))
		}
	}
	return b.String()
}

// known is a way that a whale was taught before the test begins.
type known struct {
	words, job, line, full string // words is what the user said
}

// taught gives a pod whose whales have each been taught a way, in a session that is
// over. All of that is played, so that it is the same every time and costs nothing.
// Then the app is opened with the real model.
func taught(t *testing.T, limit time.Duration, way known, whales ...engine.NewWhale) (*pod, []int64) {
	t.Helper()
	cfg, root := login(t)
	args, err := json.Marshal(map[string]any{"kind": "agreement", "content": way.line, "job": way.job, "full": way.full, "quote": way.words})
	if err != nil {
		t.Fatal(err)
	}
	acted, _ := played(t, cfg,
		line{hears: way.words, tool: "mcp__mywhale__memory_write", args: string(args), says: "记住了。"},
		line{hears: "This turn is housekeeping by the app", says: "- 没有没做完的事。"},
	)
	p := newPod(t, limit, harness.New(acted), root)
	ids := make([]int64, len(whales))
	for i, n := range whales {
		w, err := p.CreateWhale(p.ctx, n)
		p.must(err)
		ids[i] = w.ID
	}
	for _, id := range ids {
		p.answer(p.say(id, way.words))
		if ms := p.kept(id); len(ms) != 1 || ms[0].Full != way.full || !ms[0].Resident {
			t.Fatalf("it was not taught: %s", remembered(ms))
		}
		p.renew(id)
	}
	p.reopen(cfg)
	return p, ids
}

// score counts how often something went well.
type score struct {
	t       *testing.T
	of, bad int
}

// judge says of one time what went wrong with it, nothing when it went well.
func (s *score) judge(what string, wrong ...string) {
	s.t.Helper()
	s.of++
	if len(wrong) > 0 {
		s.bad++
		s.t.Logf("WRONG %q: %s", what, strings.Join(wrong, "; "))
		return
	}
	s.t.Logf("ok %q", what)
}

// need fails the test when fewer than enough went well.
func (s *score) need(what string, enough int) {
	s.t.Helper()
	s.t.Logf("%s: %d of %d went well, %d are enough", what, s.of-s.bad, s.of, enough)
	if s.of-s.bad < enough {
		s.t.Errorf("%s: %d of %d went well, want %d", what, s.of-s.bad, s.of, enough)
	}
}
