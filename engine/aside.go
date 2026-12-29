package engine

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/liustack/mywhale/tools"
)

// What a long task asks goes to its whale first, as a thread never comes to
// the user by itself. The whale answers in a turn of its chat that the user
// does not see, a round like that of tidying up, and the task goes on with
// its answer. What only the user can say, the whale hands on with task_answer,
// and the user gets the card with what it knows. Without task_answer, or when
// the whale cannot be had soon, the user gets the card as it is.

const (
	// AsidePrefix begins the request of a turn in which a whale answers what one
	// of its long tasks asks.
	AsidePrefix = "aside-"
	// asideWait is how long a question waits for its whale to be free, at rest
	// and with the user not typing to it, before the user is asked instead.
	asideWait = 2 * time.Minute
)

// aside is a question of a long task to its whale. Its task and the chat both
// hold it, and only the task changes ask, so either may read it.
type aside struct {
	task, run int64
	title     string
	whale     string // its name, as the task asked
	ask       QuestionAsked
	request   string
	wait      func() // stops the wait for the whale, see takeAside
	// Of the chat:
	given *tools.TaskAnswer // what it answered, nil for nothing
	left  bool              // it went back to the task
}

// askWhale hands a question of the task to its whale. It reports false when the
// user is to be asked at once.
func (c *conversation) askWhale(w QuestionAsked) bool {
	main := c.e.of(who{whale: c.whale})
	if main == nil || c.looks() {
		return false
	}
	me, err := c.e.whales.Whale(c.e.ctx, c.whale)
	if err != nil {
		c.check(err)
		return false
	}
	k := c.work
	a := &aside{task: k.id, run: k.run, title: k.title, whale: me.Name, ask: w, request: fmt.Sprintf("%s%d-%s", AsidePrefix, k.id, w.AskID)}
	if !main.post(func() { main.takeAside(a) }) {
		return false
	}
	c.asking[w.AskID] = a
	return true
}

// takeAside is the chat of the whale getting a question of one of its long
// tasks. It waits for the chat to be at rest and the user not to type, but
// not for long.
func (c *conversation) takeAside(a *aside) {
	if !c.mayAside() {
		c.leaveAside(a)
		return
	}
	c.asides = append(c.asides, a)
	a.wait = c.e.cfg.Clock.AfterFunc(asideWait, func() {
		c.post(func() {
			if i := slices.Index(c.asides, a); i >= 0 {
				c.asides = slices.Delete(c.asides, i, i+1)
				c.leaveAside(a)
			}
		})
	})
	c.next()
}

// mayAside says whether the whale may be asked at all: not when the user
// stopped it, it is stuck or broken, or nothing is left to spend today.
func (c *conversation) mayAside() bool {
	if c.refuses() != (noAnswer{}) || c.cutShort {
		return false
	}
	left, err := c.e.dayLeft(c.e.ctx)
	c.check(err)
	return left && err == nil
}

// asideDue gives the question that is to be answered now, if one may be.
func (c *conversation) asideDue() *aside {
	if len(c.asides) == 0 {
		return nil
	}
	if !c.mayAside() {
		c.leaveAsides()
		return nil
	}
	if d := c.e.drafts.of(c.whale); c.e.notices.focus.Load() == c.whale && !d.empty && !d.at.IsZero() {
		if idle := d.at.Add(typingIdle); idle.After(c.e.now()) {
			c.asideAt(idle)
			return nil
		}
	}
	return c.asides[0]
}

// asideAt has the chat look at its questions again at a time.
func (c *conversation) asideAt(at time.Time) {
	if c.asideTimer != nil {
		c.asideTimer()
	}
	c.asideTimer = c.e.cfg.Clock.AfterFunc(at.Sub(c.e.now()), func() {
		c.post(func() {
			c.asideTimer = nil
			c.next()
		})
	})
}

// startAside begins the turn that answers a question.
func (c *conversation) startAside(a *aside) {
	c.dropAside(a)
	r := &round{ask: a, request: a.request, noTimer: func() {}}
	c.round = r
	c.awaiting, c.sent = r.request, outgoing{request: r.request}
	// What the task asks may come of anything it read.
	c.e.sessions.send(c.session.SessionID, r.request, coming{outside: true, unwatched: true})
	if w := c.e.worker(a.task); w != nil {
		w.post(func() { w.asideBegun(a) })
	}
	prompt := Prompt{Session: c.session.SessionID, RequestID: r.request, Mode: Queue, Text: AsideText(a.task, a.title, a.ask.Questions)}
	c.harness(c.e.cfg.SendTimeout, func(ctx context.Context) error {
		return c.e.cfg.Harness.Send(ctx, prompt)
	}, func(err error) {
		if err == nil || c.round != r || c.turn != nil {
			return
		}
		c.e.log(fmt.Errorf("engine: whale %d: aside: %w", c.whale, err))
		c.awaiting = ""
		if c.stopping == nil {
			c.endRound(false)
		}
	})
}

// answerAside is task_answer, on the goroutine of the chat. The task has it at
// once: what the whale goes on to do in the turn is not for it.
func (c *conversation) answerAside(given tools.TaskAnswer) error {
	r := c.round
	if r == nil || r.ask == nil || c.turn == nil || !c.turn.hidden {
		return refuse("None of your long tasks asked you anything in this turn. Answer the user as always.")
	}
	if r.ask.left {
		return refuse("You answered already. End this turn now, without a word.")
	}
	r.ask.given = &given
	c.leaveAside(r.ask)
	return nil
}

// closeAside ends the turn of a question. What it did not answer goes to the
// user.
func (c *conversation) closeAside(r *round) {
	c.round = nil
	if !r.ask.left {
		c.leaveAside(r.ask)
	}
}

// leaveAsides gives every question that waits back to its task, for the user.
func (c *conversation) leaveAsides() {
	for _, a := range c.asides {
		a.wait()
		c.leaveAside(a)
	}
	c.asides = nil
}

// dropAside forgets a question its task does not wait for any more.
func (c *conversation) dropAside(a *aside) {
	if i := slices.Index(c.asides, a); i >= 0 {
		a.wait()
		c.asides = slices.Delete(c.asides, i, i+1)
	}
}

// leaveAside gives a question back to its task: answered, or for the user.
func (c *conversation) leaveAside(a *aside) {
	a.left = true
	given := a.given
	if w := c.e.worker(a.task); w != nil {
		w.post(func() { w.asideOver(a, given) })
	}
}

// asideBegun is the task hearing that its whale is at the question.
func (c *conversation) asideBegun(a *aside) {
	if c.asking[a.ask.AskID] == a {
		c.askedOf(a.ask.CallID, a.whale)
	}
}

// asideOver is the task getting its question back. The user is asked when the
// whale did not answer it, with what it knows when it said so.
func (c *conversation) asideOver(a *aside, given *tools.TaskAnswer) {
	defer c.publish()
	if c.asking[a.ask.AskID] != a {
		return // nobody waits for it any more
	}
	delete(c.asking, a.ask.AskID)
	if given != nil && !given.ForUser {
		c.askedOf(a.ask.CallID, a.whale)
		answers := make([]Answer, len(a.ask.Questions))
		for i, q := range a.ask.Questions {
			answers[i] = Answer{QuestionID: q.ID, Text: WhaleAnswerText(a.whale, given.Answer)}
		}
		c.reply(func(ctx context.Context) error { return c.e.cfg.Harness.Answer(ctx, a.ask.AskID, answers) })
		return
	}
	c.askedOf(a.ask.CallID, "")
	var unsure *Unsure
	if given != nil {
		unsure = &Unsure{Whale: a.whale, Known: given.Known}
	}
	c.openQuestions(a.ask, subject{}, unsure)
}

// letAsidesGo is for a task that waits for none of its questions any more.
func (c *conversation) letAsidesGo(askID string) {
	for id, a := range c.asking {
		if askID != "" && id != askID {
			continue
		}
		delete(c.asking, id)
		c.inChat(func(main *conversation) { main.dropAside(a) })
	}
}

// askedOf says on the line of a question of the task whom it went to, the
// whale by its name or "" for the user.
func (c *conversation) askedOf(callID, whale string) {
	t := c.turn
	if t == nil {
		return
	}
	k := t.calls[callID]
	if k == nil || k.message == 0 || k.whale == whale {
		return
	}
	k.whale = whale
	c.check(c.e.whales.SaveTool(c.e.ctx, k.message, toolLine(toolData{Tool: k.tool, Args: k.raw, Whale: whale})))
	c.changed(k.message)
}

// AnswerTask is task_answer.
func (b backend) AnswerTask(ctx context.Context, c tools.Caller, a tools.TaskAnswer) error {
	at, err := b.e.locate(ctx, c, "task_answer")
	if err != nil {
		return err
	}
	if at.task != 0 {
		return refuse("Only the chat answers what a long task asks.")
	}
	main, err := b.e.conversation(c.WhaleID)
	if err != nil {
		return err
	}
	return main.call(ctx, func() error { return main.answerAside(a) })
}
