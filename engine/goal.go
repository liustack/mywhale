package engine

import (
	"context"
	"database/sql"
	"errors"
	"os"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/task"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/whale"
)

// AskReached is a whale saying that its goal has come true. Only the user's
// yes makes it so. Ask.Args holds a Reaching.
const AskReached = "goal_reached"

// AskStuck is a whale saying where it is stuck on its goal, and AskMissed one
// saying what did not hold of a goal it keeps. Ask.Args holds a Stuck. Neither
// has an answer: the card closes once the user speaks to the whale.
const (
	AskStuck  = "goal_stuck"
	AskMissed = "goal_missed"
)

// ErrTellsOnly is for a card that is not approved or turned down: it closes
// once the user speaks to the whale.
var ErrTellsOnly = errors.New("engine: this card closes once the user answers in the chat")

// Stuck is where a whale is stuck on its goal and what it needs, or with Missed
// what did not hold of a goal it keeps.
type Stuck struct {
	Goal    string `json:"goal"` // as it was then
	Missed  bool   `json:"missed,omitempty"`
	What    string `json:"what"`
	Need    string `json:"need,omitempty"`
	Outside bool   `json:"outside,omitempty"`
}

// tellsOnly reports the tools of the cards that close once the user speaks.
func tellsOnly(tool string) bool { return tool == AskStuck || tool == AskMissed }

// Reaching is what a whale says when its goal has come true, with what the app
// found of the proof.
type Reaching struct {
	Goal    string  `json:"goal"` // as it was then
	Summary string  `json:"summary"`
	Proofs  []Proof `json:"proofs,omitempty"`
	// Proven says that a piece of proof passed and none that counts failed.
	Proven bool `json:"proven"`
	// Outside says that the turn it came from had read web pages or files.
	Outside bool `json:"outside,omitempty"`
}

// Proof is one piece of what a whale gives to show that its goal is reached.
type Proof struct {
	Kind string `json:"kind"` // file, command, link or task
	// What is the path, the command, the address, or the title of the task.
	What     string      `json:"what"`
	Task     int64       `json:"task,omitempty"`
	Verified bool        `json:"verified"`
	Reason   task.Reason `json:"reason,omitempty"`
}

// ReachedText tells a whale what the user said to its goal being reached.
func ReachedText(yes bool) string {
	if yes {
		return "The user agreed that what you look after is done."
	}
	return "The user says what you look after is not done yet. Go on with it, and ask what is missing if you do not know."
}

// onlyInChat refuses what a goal is told of anywhere but in the chat.
func onlyInChat(at live) error {
	switch {
	case at.task != 0:
		return refuse("This is a long task. What becomes of your goal is settled in the chat with the user.")
	case at.handoff != 0:
		return refuse("This comes from another whale and not from the user. What becomes of your goal is settled with the user.")
	}
	return nil
}

// goalOf gives the whale whose goal something is said of, or why there is none.
func (e *Engine) goalOf(ctx context.Context, id int64) (whale.Whale, error) {
	w, err := e.whales.Whale(ctx, id)
	switch {
	case err != nil:
		return w, err
	case !w.HasGoal():
		return w, refuse("Nothing is written down as your goal. Only the user can give you one: once they tell you, write it with whale_take_on and their words in quote.")
	}
	return w, nil
}

// neverSettled is why the main whale raises no card of its goal being reached or
// missed: it looks after the user, and there is nothing one could check that by.
const neverSettled = "You are the main whale. Looking after the user has no end, so it is neither done nor missed. Say in the chat what came of this."

// pendingOf keeps the requests of one whale.
func pendingOf(whaleID int64, all []approval.Request) []approval.Request {
	var out []approval.Request
	for _, r := range all {
		if r.WhaleID == whaleID {
			out = append(out, r)
		}
	}
	return out
}

func (b backend) ProposeReached(ctx context.Context, c tools.Caller, r tools.Reached) error {
	e := b.e
	at, err := e.locate(ctx, c, AskReached)
	if err != nil {
		return err
	}
	if err := onlyInChat(at); err != nil {
		return err
	}
	w, err := e.goalOf(ctx, c.WhaleID)
	if err != nil {
		return err
	}
	switch {
	case w.Primary:
		return refuse(neverSettled)
	case w.Kept():
		return refuse("Your goal is to be kept, so it has no end. If it did not hold, say so with goal_missed.")
	case w.Reached():
		return refuse("The user agreed that it is done already.")
	}
	main, err := e.conversation(at.whale)
	if err != nil {
		return err
	}
	// What the last tool gave back is on record once its goroutine has seen to it.
	if err := main.call(ctx, func() error { return nil }); err != nil {
		return err
	}
	g, err := e.prove(ctx, w, r.Evidence)
	if err != nil {
		return err
	}
	g.Goal, g.Summary, g.Outside = w.Duty, r.Summary, at.outside
	return e.request(ctx, at, AskReached, r.Summary, g, func(all []approval.Request) error {
		if main.round != nil {
			return refuse("This turn is for tidying up. Say it with the next message.")
		}
		if len(pendingOf(at.whale, all)) > 0 {
			return refuse("The user is looking at that already. Wait for what they say.")
		}
		return nil
	})
}

func (b backend) SayStuck(ctx context.Context, c tools.Caller, s tools.Stuck) error {
	e := b.e
	tool := AskStuck
	if s.Missed {
		tool = AskMissed
	}
	at, err := e.locate(ctx, c, tool)
	if err != nil {
		return err
	}
	if err := onlyInChat(at); err != nil {
		return err
	}
	w, err := e.goalOf(ctx, c.WhaleID)
	if err != nil {
		return err
	}
	if s.Missed && w.Primary {
		return refuse(neverSettled)
	}
	if s.Missed && !w.Kept() {
		return refuse("goal_missed is only for a goal that is kept. If you cannot go on, say where you are stuck with goal_stuck.")
	}
	main, err := e.conversation(at.whale)
	if err != nil {
		return err
	}
	g := Stuck{Goal: w.Duty, Missed: s.Missed, What: s.What, Need: s.Need, Outside: at.outside}
	return e.request(ctx, at, tool, s.What, g, func(all []approval.Request) error {
		if main.round != nil {
			return refuse("This turn is for tidying up. Say it with the next message.")
		}
		if len(pendingOf(at.whale, all)) > 0 {
			return refuse("The user has that card in front of them already. Wait for what they say.")
		}
		return nil
	})
}

// userSpoke closes the cards of where the whale is stuck or what slipped: the user
// spoke to it.
func (c *conversation) userSpoke() error {
	e := c.e
	all, err := e.approvals.Pending(e.ctx)
	if err != nil {
		return err
	}
	for _, r := range all {
		if r.WhaleID != c.whale || !r.Standing || !tellsOnly(r.Tool) {
			continue
		}
		if _, err := e.approvals.Cancel(e.ctx, r.ID); err != nil {
			return err
		}
		c.closeRequest(r.ID)
	}
	return nil
}

// prove checks what a whale gives to show that its goal is reached: a file of
// its folder made since the whale was, a command it ran in the chat, a long task
// of its own that the app checked. A link is shown and proves nothing.
func (e *Engine) prove(ctx context.Context, w whale.Whale, given []tools.Evidence) (Reaching, error) {
	dir := e.whaleDir(w.ID)
	seen, err := e.seeEvidence(ctx, w.ID, dir, given)
	if err != nil {
		return Reaching{}, err
	}
	var g Reaching
	checked := make([]task.Evidence, len(given))
	for i, ev := range given {
		p := Proof{Kind: ev.Kind}
		if ev.Kind == "task" {
			p.Task, p.Reason = ev.Task, task.ReasonTaskUnverified
			k, err := e.tasks.Get(ctx, ev.Task)
			switch {
			case errors.Is(err, task.ErrNotFound):
			case err != nil:
				return Reaching{}, err
			case k.WhaleID == w.ID:
				p.What = k.Title
				if k.Phase == task.Verified {
					p.Verified, p.Reason = true, ""
				}
			}
		} else {
			t := task.Evidence{Kind: task.EvidenceKind(ev.Kind), Path: ev.Path, URL: ev.URL, Seen: seen[i]}
			p.What = ev.Path + ev.URL
			if t.Kind == task.EvidenceCommand {
				p.What = ev.Command
				t.Own = ownCommand.MatchString(ev.Command)
				if t.ResultID, err = e.ranCommand(w.ID, 0, ev.Command, ev.Output); err != nil {
					return Reaching{}, err
				}
			}
			if p.Reason, err = task.Check(t, w.CreatedAt, dir, os.Stat); err != nil {
				return Reaching{}, err
			}
			p.Verified = p.Reason == ""
		}
		checked[i] = task.Evidence{Verified: p.Verified, Reason: p.Reason}
		g.Proofs = append(g.Proofs, p)
	}
	g.Proven = task.Outcome(checked) == task.Verified
	return g, nil
}

// reach writes that the user agreed to a whale's goal being reached, and that
// the request is allowed, as one.
func (c *conversation) reach(r approval.Request) error {
	e := c.e
	if _, err := e.whales.Reach(e.ctx, c.whale, r.ID, func(tx *sql.Tx) error {
		_, err := e.approvals.DecideIn(e.ctx, tx, r.ID, approval.Allowed)
		return err
	}); err != nil {
		return err
	}
	c.tellAsker(r, ReachedText(true), false)
	return e.whalesChanged(e.ctx)
}

// archiveReached puts a whale away whose goal the user just agreed is reached.
// When it still has something in hand it stays, and the chat says why.
func (e *Engine) archiveReached(ctx context.Context, whaleID int64) error {
	err := e.WrapUp(ctx, whaleID, true)
	var busy *heldBack
	if !errors.As(err, &busy) {
		return err
	}
	c, err := e.conversation(whaleID)
	if err != nil {
		return err
	}
	return c.call(ctx, func() error {
		c.notice(Notice{Kind: NoticeReachedKept, Detail: string(busy.why)}, "")
		return nil
	})
}
