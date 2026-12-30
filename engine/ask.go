package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/task"
	"github.com/liustack/mywhale/whale"
)

const (
	askApproval = approval.KindApproval
	askQuestion = approval.KindQuestion
	// questionTool is the one dsh asks the user with.
	questionTool = "ask_user_question"
)

// ask is one pending card and the call of dsh that waits for it. It waits for
// as long as the user takes: no timer decides anything.
type ask struct {
	message int64
	askID   string // of an approval, dsh's or one of gates
	callID  string // and of the call it is about
	group   *questions
	index   int
	over    bool // the call is, as dsh says
}

// questions are those dsh asked in one call and wants answered in one.
type questions struct {
	askID   string
	answers []Answer
	ids     []int64 // the cards
	left    int
	about   subject
}

// subject is what dsh asks about when it is not the model that asks: an application, or
// the user's own mouse and keyboard.
type subject struct {
	app     *app   // nil for none
	pointer bool   // then app is nil
	why     string // what the whale says it is doing with them
}

// shown is what a card is to show.
type shown struct {
	detail json.RawMessage
	shot   []byte          // a picture, or nil
	change *CalendarChange // nil for anything but the calendar and the reminders
}

// approvalAsked opens a card. args are those of the action, nil when they cannot
// be known.
func (c *conversation) approvalAsked(t *turn, w ApprovalAsked, args json.RawMessage, show shown) {
	if t.hidden {
		// Nobody watches this round, so there is nobody to ask, and it has no
		// business doing anything that needs asking.
		c.decide(w.AskID, false)
		return
	}
	if c.looks() {
		c.askedInALook(w, args)
		return
	}
	n := approval.New{WhaleID: c.whale, TaskID: c.who().task, Kind: askApproval, Tool: w.Tool, Summary: w.Reason, CallID: w.CallID, Args: args, Detail: show.detail}
	if err := about(&n, show.change); err != nil {
		panic(err) // only strings and numbers
	}
	r, err := c.e.approvals.Open(c.e.ctx, n)
	if errors.Is(err, approval.ErrBadJSON) {
		// Arguments that can be read in two ways are not shown as if they
		// could be read in one.
		n.Args, n.Detail = nil, nil
		r, err = c.e.approvals.Open(c.e.ctx, n)
	}
	if err != nil {
		// Not on record means not allowed.
		c.check(err)
		c.decide(w.AskID, false)
		return
	}
	if r.PreApproved {
		if k := t.calls[w.CallID]; k != nil {
			k.agreed = true
		}
		c.agree(r)
		c.notice(Notice{Kind: NoticePreApproved, Asks: []int64{r.ID}, Detail: (&call{tool: w.Tool, args: n.Args}).String()}, "")
		c.decide(w.AskID, true)
		return
	}
	if show.shot != nil {
		c.e.shots.Store(r.ID, show.shot)
	}
	id, _ := c.add(whale.NewMessage{Kind: whale.KindApproval, Body: w.Reason, Ref: r.ID})
	c.asks[r.ID] = &ask{message: id, askID: w.AskID, callID: w.CallID}
	c.needsUser(r, id)
}

func (c *conversation) questionAsked(t *turn, w QuestionAsked) {
	if t.hidden || c.looks() {
		c.reply(func(ctx context.Context) error { return c.e.cfg.Harness.Answer(ctx, w.AskID, nil) })
		return
	}
	if len(w.Questions) == 1 && w.Questions[0].Pointer {
		c.pointerAsked(t, w)
		return
	}
	if len(w.Questions) == 1 && w.Questions[0].App != "" {
		c.appAsked(t, w)
		return
	}
	if why := packed(w.Questions); why != "" {
		c.reply(func(ctx context.Context) error { return c.e.cfg.Harness.Refuse(ctx, w.AskID, why) })
		return
	}
	if c.work != nil && c.askWhale(w) {
		return
	}
	c.openQuestions(w, subject{}, nil)
}

// openQuestions opens a card for each. unsure is what the whale of a task said
// of them, nil for nothing.
func (c *conversation) openQuestions(w QuestionAsked, about subject, unsure *Unsure) {
	g := &questions{askID: w.AskID, left: len(w.Questions), about: about}
	for i, q := range w.Questions {
		detail, err := json.Marshal(askDetail{Unsure: unsure, Header: q.Header, Choices: q.Choices, Multi: q.Multi, App: q.App, Pointer: q.Pointer, Why: about.why})
		if err != nil {
			panic(err) // only strings
		}
		n := approval.New{WhaleID: c.whale, TaskID: c.who().task, Kind: askQuestion, Tool: questionTool, Summary: q.Text, Detail: detail, CallID: w.CallID}
		if q.App != "" || q.Pointer {
			n.Tool, n.Summary = computerTool, cmp.Or(about.why, q.App, computerTool)
		}
		for _, choice := range q.Choices {
			n.Choices = append(n.Choices, choice.Label)
		}
		r, err := c.e.approvals.Open(c.e.ctx, n)
		if err != nil {
			c.check(err)
			c.dropQuestions(g, approval.Cancelled)
			c.reply(func(ctx context.Context) error { return c.e.cfg.Harness.Answer(ctx, w.AskID, nil) })
			return
		}
		id, _ := c.add(whale.NewMessage{Kind: whale.KindQuestion, Body: n.Summary, Ref: r.ID})
		g.ids = append(g.ids, r.ID)
		g.answers = append(g.answers, Answer{QuestionID: q.ID})
		c.asks[r.ID] = &ask{message: id, group: g, index: i}
		c.needsUser(r, id)
	}
}

// decide passes a decision on to whoever asked. A no here is not the user's,
// see saidNo.
func (c *conversation) decide(askID string, yes bool) {
	v := gateUnasked
	if yes {
		v = gateAllowed
	}
	c.answerGate(askID, v)
}

// saidNo passes on that the user said no.
func (c *conversation) saidNo(askID string) { c.answerGate(askID, gateRefused) }

func (c *conversation) answerGate(askID string, v gateVerdict) {
	if c.e.gates.answer(askID, v) {
		return
	}
	c.reply(func(ctx context.Context) error { return c.e.cfg.Harness.Decide(ctx, askID, v == gateAllowed) })
}

// reply gives dsh a decision. It has been recorded before, so a failure is
// told and not tried again: dsh must not get two.
func (c *conversation) reply(call func(context.Context) error) {
	ctx, cancel := c.e.timeout(c.e.cfg.SendTimeout)
	c.e.spawn(func() {
		err := call(ctx)
		cancel()
		if err == nil || errors.Is(err, ErrGone) {
			return // when it is gone, wentDown says so
		}
		c.post(func() {
			c.e.log(fmt.Errorf("engine: whale %d: decision: %w", c.whale, err))
			n := Notice{Kind: NoticeUndelivered, Detail: err.Error()}
			c.notice(n, "")
			if c.work != nil {
				c.inChat(func(main *conversation) { main.notice(n, "") })
			}
		})
	})
}

// askWithdrawn takes back the cards of a request nobody waits for any more.
func (c *conversation) askWithdrawn(askID string) {
	c.letAsidesGo(askID)
	if t := c.turn; t != nil {
		t.lookups = slices.DeleteFunc(t.lookups, func(id string) bool { return id == askID })
		t.hands.waits = slices.DeleteFunc(t.hands.waits, func(w ComputerAsked) bool { return w.AskID == askID })
	}
	for _, id := range c.pendingAsks() {
		a := c.asks[id]
		if a == nil || a.askID != askID && (a.group == nil || a.group.askID != askID) {
			continue
		}
		_, err := c.e.approvals.Cancel(c.e.ctx, id)
		c.check(err)
		c.settle(id)
	}
}

// approvalSettled compares what dsh made of an approval with what the user
// said to it.
func (c *conversation) approvalSettled(t *turn, w ApprovalSettled) {
	k := t.calls[w.CallID]
	if k == nil || c.stopping != nil || w.Allowed == k.agreed {
		return
	}
	if !w.Allowed {
		c.notice(Notice{Kind: NoticeOverruled, Detail: k.String()}, "")
		return
	}
	why := Notice{Kind: NoticeUnapproved, Detail: k.String()}
	if c.work != nil {
		c.breakOff(task.Interrupted, why, false)
		return
	}
	c.notice(why, "")
	c.quiet = true
	c.halt(&stopping{silent: true})
}

// settle takes a card off the pending ones and shows how it ended.
func (c *conversation) settle(id int64) {
	a := c.asks[id]
	delete(c.asks, id)
	c.e.cards.Delete(id)
	c.e.shots.Delete(id)
	if a.message != 0 {
		c.changed(a.message)
	}
}

// cancelAsks withdraws everything pending. dsh is not told: the call it was
// about is over.
func (c *conversation) cancelAsks() {
	c.letAsidesGo("")
	for _, id := range c.pendingAsks() {
		_, err := c.e.approvals.Cancel(c.e.ctx, id)
		c.check(err)
		c.settle(id)
	}
}

func (c *conversation) pendingAsks() []int64 {
	ids := make([]int64, 0, len(c.asks))
	for id := range c.asks {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// expireAsks is for when dsh is gone and with it whoever waited for an answer.
func (c *conversation) expireAsks() {
	c.letAsidesGo("")
	expired, err := c.e.approvals.ExpireTask(c.e.ctx, c.whale, c.who().task)
	c.check(err)
	ids := c.pendingAsks()
	for _, id := range ids {
		c.settle(id)
	}
	if err == nil && len(expired) > 0 && len(ids) > 0 {
		c.notice(Notice{Kind: NoticeLapsed, Asks: ids}, "")
	}
}

// dropQuestions ends the cards of one call that are still pending.
func (c *conversation) dropQuestions(g *questions, as AskStatus) {
	for _, id := range g.ids {
		if c.asks[id] == nil {
			continue
		}
		var err error
		if as == approval.Denied {
			_, err = c.e.approvals.Deny(c.e.ctx, id)
		} else {
			_, err = c.e.approvals.Cancel(c.e.ctx, id)
		}
		c.check(err)
		c.settle(id)
	}
}

// objection says why a request, as it is now, is not to be decided. Nil lets it
// be decided.
type objection func(approval.Request) error

// onCard has none, for a decision on the card itself, where the user sees it all.
func onCard(approval.Request) error { return nil }

// onAsk runs f on the goroutine of the chat or the long task a
// request belongs to, unless there is an objection.
func (e *Engine) onAsk(ctx context.Context, id int64, object objection, f func(c *conversation, r approval.Request) error) error {
	r, err := e.approvals.Get(ctx, id)
	if err != nil {
		return err
	}
	decide := func(c *conversation) error {
		defer c.publish()
		// Read again: it may have been decided while this waited its turn.
		r, err := e.approvals.Get(e.ctx, id)
		if err != nil {
			return err
		}
		if err := object(r); err != nil {
			return err
		}
		return f(c, r)
	}
	if r.TaskID != 0 && !r.Standing {
		return e.onTask(ctx, r.TaskID, decide)
	}
	c, err := e.conversation(r.WhaleID)
	if err != nil {
		return err
	}
	return c.call(ctx, func() error { return decide(c) })
}

// Approve lets the whale do what it asked for, this once. A request that
// lapsed because dsh went away can be approved too: the whale is told to ask
// again, and passes if it asks for the very same thing.
func (e *Engine) Approve(ctx context.Context, id int64) error { return e.approve(ctx, id, onCard) }

func (e *Engine) approve(ctx context.Context, id int64, object objection) error {
	var reached int64
	err := e.onAsk(ctx, id, object, func(c *conversation, r approval.Request) error {
		if r.Standing {
			if r.Tool == AskReached {
				reached = r.WhaleID
			}
			return c.grant(r)
		}
		if r.Status == approval.Expired {
			if c.work != nil && c.work.phase != task.Interrupted {
				return ErrTaskGoesOn
			}
			if err := e.approvals.Reapprove(e.ctx, id); err != nil {
				return err
			}
			c.cardChanged(r)
			if c.work != nil {
				return c.goAgain("approved", ApprovedLateText(r.Tool, string(argsOf(r))), 0)
			}
			c.outbox = append(c.outbox, outgoing{request: fmt.Sprintf("approved-%d", id), text: ApprovedLateText(r.Tool, string(argsOf(r)))})
			c.post(c.next)
			return nil
		}
		if _, err := e.approvals.Allow(e.ctx, id); err != nil {
			return err
		}
		a := c.asks[id]
		c.settle(id)
		if k := c.turn.calls[a.callID]; k != nil {
			k.agreed, k.begun = true, e.now()
		}
		c.agree(r)
		c.decide(a.askID, true)
		return nil
	})
	if err != nil || reached == 0 {
		return err
	}
	// Out of the whale's turn: archiving waits for the schedule, which may wait
	// for the whale.
	return e.archiveReached(ctx, reached)
}

// cardChanged tells of the card of a request that is settled already.
func (c *conversation) cardChanged(r approval.Request) {
	log := int64(0)
	if c.work != nil {
		log = c.work.card
	}
	m, err := c.e.whales.Card(c.e.ctx, c.whale, log, whale.KindApproval, r.ID)
	if err != nil {
		c.check(err)
		return
	}
	c.changed(m.ID)
}

// Deny refuses an approval, or leaves a question unanswered. Questions the
// whale asked in one go are dismissed together.
func (e *Engine) Deny(ctx context.Context, id int64) error { return e.deny(ctx, id, onCard) }

func (e *Engine) deny(ctx context.Context, id int64, object objection) error {
	return e.onAsk(ctx, id, object, func(c *conversation, r approval.Request) error {
		if r.Standing {
			return c.turnDown(r)
		}
		if _, err := e.approvals.Deny(e.ctx, id); err != nil {
			return err
		}
		a := c.asks[id]
		c.settle(id)
		if a.group == nil {
			c.saidNo(a.askID)
			return nil
		}
		c.dropQuestions(a.group, approval.Denied)
		if a.group.about.pointer {
			c.pointerAnswered(false)
		}
		c.reply(func(ctx context.Context) error { return e.cfg.Harness.Answer(ctx, a.group.askID, nil) })
		return nil
	})
}

// ErrOneAnswer refuses several answers to a question that takes one.
var ErrOneAnswer = errors.New("engine: this question takes one answer")

// Answer answers a question with one of its choices, or with anything else.
// One with Ask.Multi takes several. The whale goes on once all it asked in one
// go is answered.
func (e *Engine) Answer(ctx context.Context, id int64, answers ...string) error {
	return e.answer(ctx, id, onCard, answers...)
}

func (e *Engine) answer(ctx context.Context, id int64, object objection, answers ...string) error {
	answers = slices.DeleteFunc(slices.Clone(answers), func(s string) bool { return s == "" })
	return e.onAsk(ctx, id, object, func(c *conversation, r approval.Request) error {
		if len(answers) > 1 {
			if view, err := viewAsk(r); err != nil {
				return err
			} else if !view.Multi {
				return ErrOneAnswer
			}
		}
		if _, err := e.approvals.Answer(e.ctx, id, answersData(answers)); err != nil {
			return err
		}
		a := c.asks[id]
		c.settle(id)
		g := a.group
		var own []string
		for _, s := range answers {
			if label, ok := labelOf(r.Choices, s); ok {
				g.answers[a.index].Choices = append(g.answers[a.index].Choices, label)
			} else {
				own = append(own, s)
			}
		}
		g.answers[a.index].Text = strings.Join(own, "\n")
		if g.about.pointer {
			c.pointerAnswered(slices.Equal(g.answers[a.index].Choices, []string{AppOnce}))
		}
		if g.about.app != nil && len(g.answers[a.index].Choices) == 1 {
			said, err := c.appAnswered(*g.about.app, g.answers[a.index].Choices[0])
			if err != nil {
				// Not on record means not allowed, and the user is told why.
				c.check(err)
				said = AppDeny
			}
			g.answers[a.index].Choices[0] = said
		}
		if g.left--; g.left == 0 {
			c.reply(func(ctx context.Context) error { return e.cfg.Harness.Answer(ctx, g.askID, g.answers) })
		}
		return nil
	})
}

// answersData is how approval keeps the answers to a question: a JSON list, or
// nothing for none, which it refuses.
func answersData(answers []string) string {
	if len(answers) == 0 {
		return ""
	}
	data, err := json.Marshal(answers)
	if err != nil {
		panic(err) // only strings
	}
	return string(data)
}

// Waiting lists everything that waits for the user, of all whales, the oldest
// first. What they put off is among it, with Ask.Later.
func (e *Engine) Waiting(ctx context.Context) ([]Ask, error) {
	all, err := e.approvals.Pending(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Ask, 0, len(all))
	for _, r := range all {
		a, err := viewAsk(r)
		if err == nil {
			err = e.trusts(ctx, &a, r)
		}
		if err != nil {
			return nil, err
		}
		if id, ok := e.cards.Load(r.ID); ok {
			a.MessageID = id.(int64)
		}
		out = append(out, a)
	}
	return out, nil
}

// packed says why questions are turned down when one of them asks more than
// one thing: each card has one box to answer in. It is empty when none does.
func packed(qs []Question) string {
	for _, q := range qs {
		if questionMarks(q.Text) > 1 {
			return fmt.Sprintf("Nothing was asked: the question %q asks more than one thing, and the user would have one box to answer them all in. "+
				"Ask again now, with each thing as a question of its own in questions, each with one question mark, so that each is answered on its own. That is how the app asks: do not ask the user about it.", q.ID)
		}
	}
	return ""
}

// questionMarks counts the question marks that end a question: not one in an address.
func questionMarks(text string) int {
	n := 0
	rs := []rune(text)
	for i, r := range rs {
		switch {
		case r == '\uff1f': // ？
			n++
		case r == '?' && (i == len(rs)-1 || unicode.IsSpace(rs[i+1]) || strings.ContainsRune(")\uff09\"'\u201d\u2019", rs[i+1])):
			n++
		}
	}
	return n
}
