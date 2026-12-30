package engine

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/liustack/mywhale/task"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/whale"
)

const (
	// maxDepth is how often a request may be passed on, and maxRound how many
	// requests may come of one thing the user said. The first keeps chains
	// short, the second ends a talk between two whales that find no end.
	maxDepth = 4
	maxRound = 10
	// maxOpenAsks is how many answers a whale can wait for at a time.
	maxOpenAsks = 5
)

// HandoffStatus is where a request to another whale stands.
type HandoffStatus string

const (
	HandoffOpen   HandoffStatus = "open"
	HandoffDone   HandoffStatus = "done"
	HandoffFailed HandoffStatus = "failed" // see Handoff.Reason
)

// HandoffReason says why there is no answer.
type HandoffReason string

const (
	HandoffNoWhale     HandoffReason = "no_whale"     // the one asked was not there
	HandoffTurnedAway  HandoffReason = "turned_away"  // the user stopped it, and it takes nothing on until they speak to it
	HandoffNothingSaid HandoffReason = "nothing_said" // it finished without a word
	HandoffDeleted     HandoffReason = "deleted"      // one of the two was deleted
	HandoffQuit        HandoffReason = "quit"         // the application was closed
	HandoffCutOff      HandoffReason = "cut_off"      // dsh went away
	HandoffUndelivered HandoffReason = "undelivered"  // it could not be reached
	HandoffHalted      HandoffReason = "halted"       // it was stopped in the middle
	HandoffOverLimit   HandoffReason = "over_limit"   // the limit of the day is used up
	HandoffProblem     HandoffReason = "problem"      // an error, see Handoff.Problem
)

// noAnswer is why a request fails. The zero value is for one that does not.
type noAnswer struct {
	reason  HandoffReason
	problem Problem // for HandoffProblem
}

// Handoff is a request of one whale to another. It shows in both chats, and
// once more with the answer in the chat of the one who asked.
type Handoff struct {
	ID       int64         `json:"id"`
	From     HandoffSide   `json:"from"`
	To       HandoffSide   `json:"to"`
	TaskID   int64         `json:"task_id,omitempty"` // of the long task that asked, 0 for the chat
	Origin   Origin        `json:"origin"`
	Status   HandoffStatus `json:"status"`
	Text     string        `json:"text"`
	Answer   string        `json:"answer,omitempty"`
	Results  []Outcome     `json:"results,omitempty"` // of the long tasks it was given to, part of the answer
	Reason   HandoffReason `json:"reason,omitempty"`  // for HandoffFailed
	Problem  Problem       `json:"problem,omitempty"` // for HandoffProblem
	AskedIn  int64         `json:"asked_in"`          // the message in the chat of From
	GivenIn  int64         `json:"given_in"`          // the message in the chat of To
	IsAnswer bool          `json:"is_answer,omitempty"`
	// Forward is words of the user passed on as they are. To answers the user
	// in its own chat, and only a failure comes back to From.
	Forward bool `json:"forward,omitempty"`
	// Opening is a forward of what From wrote for a whale it proposed, for that
	// one to begin with once the user agreed. They are From's words, not the
	// user's, though To answers the user just the same.
	Opening bool `json:"opening,omitempty"`
	// Files are what goes along: what the user gave From in the turn it asked,
	// forwarded or proposed in, given to To, see giveFiles. They are on the line
	// in the chat of To.
	Files []Attachment `json:"files,omitempty"`
	// Card is where the answer to a forward stands, for its card in the chat
	// of From. See ReplyCard.
	Card *ReplyCard `json:"card,omitempty"`
}

// HandoffSide is one of the two whales, by the name it had at the time.
type HandoffSide struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// handoffRow is a request on record, with what keeps requests from going round.
type handoffRow struct {
	Handoff
	parent  int64 // the request it was made for, 0 for none
	root    int64 // the first of all that came of one thing the user said
	depth   int
	outside bool
	// unread is for a forward until the whale it went to has read it. Till
	// then it is on record to be sent again, see handOverAgain.
	unread bool
}

func (s store) handoffs(ctx context.Context, where string, a ...any) ([]handoffRow, error) {
	rows, err := s.d.QueryContext(ctx, `SELECT data, parent, root, depth, outside, unread FROM engine_handoff `+where, a...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []handoffRow
	for rows.Next() {
		var h handoffRow
		var data []byte
		if err := rows.Scan(&data, &h.parent, &h.root, &h.depth, &h.outside, &h.unread); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, &h.Handoff); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (s store) handoff(ctx context.Context, id int64) (handoffRow, error) {
	all, err := s.handoffs(ctx, `WHERE id = ?`, id)
	if err == nil && len(all) == 0 {
		err = sql.ErrNoRows
	}
	if err != nil {
		return handoffRow{}, fmt.Errorf("engine: handoff %d: %w", id, err)
	}
	return all[0], nil
}

// addHandoff puts a request on record and gives it its number.
func (s store) addHandoff(ctx context.Context, h *handoffRow, now time.Time) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		h.unread = h.Forward
		res, err := tx.ExecContext(ctx, `INSERT INTO engine_handoff (from_whale, to_whale, parent, root, depth, outside, status, data, created_at, unread)
			VALUES (?, ?, ?, ?, ?, ?, ?, '{}', ?, ?)`, h.From.ID, h.To.ID, h.parent, h.root, h.depth, h.outside, h.Status, now.UnixMilli(), h.unread)
		if err != nil {
			return err
		}
		if h.ID, err = res.LastInsertId(); err != nil {
			return err
		}
		h.root = cmp.Or(h.root, h.ID)
		_, err = tx.ExecContext(ctx, `UPDATE engine_handoff SET root = ?, data = ? WHERE id = ?`, h.root, handoffData(h.Handoff), h.ID)
		return err
	})
}

// changeHandoff changes an open request. It reports false for one that has
// ended, which stays as it is.
func (s store) changeHandoff(ctx context.Context, id int64, f func(h *Handoff)) (h handoffRow, ok bool, err error) {
	err = s.write(ctx, func(tx *sql.Tx) error {
		var data []byte
		err := tx.QueryRowContext(ctx, `SELECT data, parent, root, depth, outside FROM engine_handoff WHERE id = ? AND status = ?`, id, HandoffOpen).
			Scan(&data, &h.parent, &h.root, &h.depth, &h.outside)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := json.Unmarshal(data, &h.Handoff); err != nil {
			return err
		}
		f(&h.Handoff)
		ok = true
		_, err = tx.ExecContext(ctx, `UPDATE engine_handoff SET status = ?, data = ? WHERE id = ?`, h.Status, handoffData(h.Handoff), id)
		return err
	})
	return h, ok && err == nil, err
}

// readHandoff notes that the whale a forward went to has read it, or will
// never: it is not sent again.
func (s store) readHandoff(ctx context.Context, id int64) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE engine_handoff SET unread = 0 WHERE id = ? AND unread = 1`, id)
		return err
	})
}

func handoffData(h Handoff) string {
	data, err := json.Marshal(h)
	if err != nil {
		panic(err) // only strings and numbers
	}
	return string(data)
}

func (b backend) ListWhales(ctx context.Context, _ tools.Caller) ([]tools.Whale, error) {
	all, err := b.e.whales.Whales(ctx, false)
	if err != nil {
		return nil, err
	}
	out := make([]tools.Whale, len(all))
	for i, w := range all {
		out[i] = tools.Whale{ID: w.ID, Name: w.Name, Duty: w.Duty}
	}
	return out, nil
}

func (b backend) AskWhale(ctx context.Context, c tools.Caller, a tools.Ask) error {
	e := b.e
	at, err := e.locate(ctx, c, "whale_ask")
	if err != nil {
		return err
	}
	from, err := e.whales.Whale(ctx, c.WhaleID)
	if err != nil {
		return err
	}
	to, err := e.whales.Whale(ctx, a.WhaleID)
	if errors.Is(err, whale.ErrWhaleNotFound) && a.Forward {
		return refuse("%s", NotForwardedText(fmt.Sprintf("#%d", a.WhaleID), "there is no such whale: it may have been deleted"))
	}
	if errors.Is(err, whale.ErrWhaleNotFound) {
		return refuse("There is no whale #%d. Take the number from whale_list.", a.WhaleID)
	}
	if err != nil {
		return err
	}
	// A forward is spent with the user there, as they just said it.
	if left, err := e.dayLeft(ctx); err != nil {
		return err
	} else if !left && !a.Forward {
		return refuse("The limit on what may be spent today with nobody watching is used up. Tell the user to ask whale #%d themselves.", to.ID)
	}
	if a.Forward {
		if err := e.forwardable(ctx, at, c.WhaleID, a.Message); err != nil {
			return err
		}
	}
	origin, err := e.origin(ctx, at, a.MemoryID)
	if err != nil {
		return err
	}
	heard, err := e.heardFiles(ctx, at)
	if err != nil {
		return err
	}
	h := handoffRow{
		Handoff: Handoff{
			From: HandoffSide{from.ID, from.Name}, To: HandoffSide{to.ID, to.Name}, TaskID: at.task, Status: HandoffOpen, Text: a.Message, Forward: a.Forward,
			Origin: Origin{MessageID: origin.MessageID, MemoryID: origin.MemoryID, HandoffID: origin.HandoffID},
		},
		parent: at.handoff, root: at.root, depth: 1, outside: at.outside,
	}
	asker := e.of(at.who)
	if asker == nil {
		return ErrClosed
	}
	// A forward waits until the other one has it or not, so that the whale can
	// tell the user which in the same reply. It does not wait for the answer.
	took := make(chan noAnswer, 1)
	err = asker.call(ctx, func() error {
		if w := asker.work; w != nil && (!w.atWork() || w.ending != nil) {
			return refuse("This task is being stopped. Do nothing more.")
		}
		// One at a time, so that two requests cannot both be the last one.
		e.handing.Lock()
		defer e.handing.Unlock()
		if err := e.checkHandoff(e.ctx, &h); err != nil {
			return err
		}
		var err error
		if h.Files, err = e.giveFiles(from.ID, to.ID, heard); err != nil {
			return err
		}
		if err := e.store.addHandoff(e.ctx, &h, e.now()); err != nil {
			return err
		}
		if asker.work != nil {
			asker.work.asked[h.ID] = true
		}
		hand := func() {
			if to := e.of(who{whale: h.To.ID}); to == nil || !to.post(func() { took <- to.takeRequest(h) }) {
				took <- e.turnAway(h, noAnswer{HandoffNoWhale, ""})
			}
		}
		if h.Forward {
			hand() // its line comes once it is there
			return nil
		}
		asker.inChat(func(main *conversation) {
			main.showHandoff(h, h.Text)
			hand()
		})
		return nil
	})
	if err != nil || !h.Forward {
		return err
	}
	select {
	case why := <-took:
		if why != (noAnswer{}) {
			h.fail(why)
			return refuse("%s", NotForwardedText(h.To.Name, noAnswerText(h.Handoff)))
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// turnAway ends a request that cannot be taken, and gives why. The whale
// that forwards hears of it from the tool, not once more after, and neither
// chat has a line of it.
func (e *Engine) turnAway(h handoffRow, why noAnswer) noAnswer {
	e.closeHandoff(h.ID, func(x *Handoff) { x.fail(why) }, !h.Forward)
	e.notHanded(h)
	return why
}

// notHanded is for a forward that will not get to the whale it went to. What a
// new whale was to begin with goes into its input box then, for the user to
// send, unless they have written something there themselves.
func (e *Engine) notHanded(h handoffRow) {
	if err := e.store.readHandoff(e.ctx, h.ID); err != nil {
		e.log(fmt.Errorf("engine: handoff %d: %w", h.ID, err))
	}
	if !h.Opening {
		return
	}
	had, err := e.whales.Draft(e.ctx, h.To.ID)
	if err != nil || !had.Empty() {
		if err != nil && !errors.Is(err, whale.ErrWhaleNotFound) {
			e.log(fmt.Errorf("engine: handoff %d: %w", h.ID, err))
		}
		return
	}
	box := Draft{Text: h.Text}
	for _, f := range h.Files {
		box.Files = append(box.Files, DraftFile{Attachment: f, InPlace: true})
	}
	if err := e.SaveDraft(e.ctx, h.To.ID, box); err != nil {
		e.log(fmt.Errorf("engine: handoff %d: %w", h.ID, err))
		return
	}
	e.events.emit(Event{Kind: DraftChanged, WhaleID: h.To.ID})
}

// forwarded is a forward that is there: it is done, and the chat it was said
// in gets its line, under the reply of the turn that forwarded it.
func (e *Engine) forwarded(h handoffRow) {
	done, ok := e.closeHandoff(h.ID, func(x *Handoff) {
		x.Status = HandoffDone
		if x.carded() {
			x.Card = &ReplyCard{Asked: x.GivenIn, State: ReplyComing}
		}
	}, false)
	if main := e.of(who{whale: h.From.ID}); ok && main != nil {
		main.post(func() {
			if t := main.turn; t != nil {
				t.forwards = append(t.forwards, done)
				return
			}
			main.showHandoff(done, done.Text)
		})
	}
}

// refuses says why this whale takes no forward now, zero when it takes one.
func (c *conversation) refuses() noAnswer {
	if c.quiet {
		return noAnswer{HandoffTurnedAway, ""}
	}
	for _, p := range []Problem{WhaleBroken, ModelGone, NoMemory, NoKit} {
		if c.e.health.has(p, c.whale) {
			return noAnswer{HandoffProblem, p}
		}
	}
	return noAnswer{}
}

// forwardable refuses to forward what is not words the user said of late in
// the chat, by the same rule as for a change of the goal.
func (e *Engine) forwardable(ctx context.Context, at live, whaleID int64, words string) error {
	switch {
	case at.task != 0:
		return refuse("This is a long task. Only in the chat can you forward what the user said.")
	case at.handoff != 0:
		return refuse("This comes from another whale and not from the user, so there is nothing of theirs to forward. Use whale_ask without forward.")
	}
	if ok, err := e.asked(ctx, whaleID, words); err != nil {
		return err
	} else if !ok {
		return refuse("None of the last messages of the user has these words in it, so nothing was forwarded. Copy their words exactly.")
	}
	return nil
}

// checkHandoff refuses what would go round, and fills in the depth.
func (e *Engine) checkHandoff(ctx context.Context, h *handoffRow) error {
	if to, err := e.whales.Whale(ctx, h.To.ID); err != nil {
		return err
	} else if to.Hidden && h.Forward {
		return refuse("%s", NotForwardedText(to.Name, "the user has archived that whale, and it takes nothing on until they speak to it"))
	} else if to.Hidden {
		return refuse("The user has wrapped up whale #%d, so it takes nothing on. It comes back when they speak to it. Do this yourself, or tell them.", to.ID)
	}
	for up := h.parent; up != 0; {
		p, err := e.store.handoff(ctx, up)
		if err != nil {
			return err
		}
		if up == h.parent {
			h.root, h.depth = p.root, p.depth+1
		}
		if h.To.ID == p.From.ID || h.To.ID == p.To.ID {
			return refuse("Whale #%d is waiting for the answer to this itself, so asking it would go round in a circle. Put what you need to know from it into your reply.", h.To.ID)
		}
		up = p.parent
	}
	if h.depth > maxDepth {
		return refuse("This has been passed on %d times already. Do it yourself as far as you can, and say in your reply what is missing.", maxDepth)
	}
	if h.root != 0 {
		round, err := e.store.handoffs(ctx, `WHERE root = ?`, h.root)
		if err != nil {
			return err
		}
		if len(round) >= maxRound {
			return refuse("%d requests between whales have come of what the user said, which is the most there can be. Work with what you have, and tell the user what is missing.", maxRound)
		}
	}
	open, err := e.store.handoffs(ctx, `WHERE from_whale = ? AND status = ?`, h.From.ID, HandoffOpen)
	if err != nil {
		return err
	}
	for _, o := range open {
		if o.To.ID == h.To.ID && o.Text == h.Text && o.Forward == h.Forward {
			if h.Forward {
				return refuse("Whale #%d has this already, do not send it again.", h.To.ID)
			}
			return refuse("Whale #%d is at this already. Its reply will come to you, do not send it again.", h.To.ID)
		}
	}
	if len(open) >= maxOpenAsks {
		return refuse("You are waiting for %d answers already. Wait for one of them first.", len(open))
	}
	return nil
}

// showHandoff puts a request or its answer into the chat of this whale. The
// number of the message with the request goes on record.
func (c *conversation) showHandoff(h handoffRow, text string) {
	key := fmt.Sprintf("handoff-%d", h.ID)
	if h.IsAnswer {
		key = fmt.Sprintf("handoff-%d-answer", h.ID)
	}
	n := whale.NewMessage{Kind: whale.KindHandoff, Ref: h.ID, Body: text, Data: json.RawMessage(handoffData(h.Handoff)), ClientKey: key}
	if c.whale == h.To.ID && !h.IsAnswer {
		n.Attachments = h.Files
	}
	id, ok := c.add(n)
	c.unseen = c.unseen || h.IsAnswer || c.whale == h.To.ID
	if h.IsAnswer || !ok {
		return
	}
	if h.Forward && h.Status != HandoffOpen && c.whale == h.From.ID {
		// It is done once it is there, and its card goes on changing.
		now, err := c.e.store.amendHandoff(c.e.ctx, h.ID, func(x *Handoff) { x.AskedIn = id })
		c.check(err)
		if err == nil {
			c.e.showCards(now.Handoff)
		}
		return
	}
	now, open, err := c.e.store.changeHandoff(c.e.ctx, h.ID, func(x *Handoff) {
		if c.whale == x.From.ID {
			x.AskedIn = id
		} else {
			x.GivenIn = id
		}
	})
	c.check(err)
	if open {
		c.e.showCards(now.Handoff)
	}
}

// showCards brings the cards of a request up to date in both chats.
func (e *Engine) showCards(h Handoff) {
	for _, id := range []int64{h.AskedIn, h.GivenIn} {
		if id == 0 {
			continue
		}
		err := e.whales.UpdateCard(e.ctx, id, h.Text, json.RawMessage(handoffData(h)))
		var m whale.Message
		if err == nil {
			m, err = e.whales.Message(e.ctx, id)
		}
		var v Message
		if err == nil {
			v, err = e.view(e.ctx, m)
		}
		if errors.Is(err, whale.ErrMessageNotFound) {
			continue // its whale was deleted
		}
		if err != nil {
			e.log(fmt.Errorf("engine: handoff %d: %w", h.ID, err))
			continue
		}
		e.events.emit(Event{Kind: MessageChanged, WhaleID: m.WhaleID, MessageID: id, Message: &v})
	}
}

// takeRequest is the chat of the one who is asked getting the request. It
// gives why it is not taken, zero when it is. A forward is done from here on,
// and how its turn goes is told in this chat alone.
func (c *conversation) takeRequest(h handoffRow) noAnswer {
	if why := c.refuses(); h.Forward && why != (noAnswer{}) {
		return c.e.turnAway(h, why)
	}
	c.showHandoff(h, h.Text)
	if c.quiet {
		return c.e.turnAway(h, noAnswer{HandoffTurnedAway, ""})
	}
	c.handOver(h)
	if h.Forward {
		c.e.forwarded(h)
	}
	return noAnswer{}
}

// handOver gives this whale a request it has taken, to read once it is at rest.
func (c *conversation) handOver(h handoffRow) {
	text := HandoffText(h.From.Name, h.Text)
	switch {
	case h.Opening:
		text = OpeningText(h.From.Name, h.Text)
	case h.Forward:
		text = ForwardText(h.From.Name, h.Text)
	}
	c.outbox = append(c.outbox, outgoing{
		request: handoffRequest(h.ID), text: text, files: h.Files, alone: true, unwatched: !h.Forward,
		cause: cause{message: h.Origin.MessageID, handoff: h.ID, root: h.root, outside: h.outside},
	})
	c.next()
}

func handoffRequest(id int64) string { return fmt.Sprintf("handoff-%d", id) }

// handoffOf is the request behind a message to dsh, or 0.
func handoffOf(request string) int64 {
	n, ok := strings.CutPrefix(request, "handoff-")
	id, err := strconv.ParseInt(n, 10, 64)
	if !ok || err != nil {
		return 0
	}
	return id
}

// handOverAgain sends what was forwarded and not read yet when the application
// went away: the whale it went to has it with its line already, or takes it
// now if it had not got as far.
func (e *Engine) handOverAgain(ctx context.Context) error {
	all, err := e.store.handoffs(ctx, `WHERE unread = 1 AND status != ? ORDER BY id`, HandoffFailed)
	if err != nil {
		return err
	}
	for _, h := range all {
		to := e.byWhale[h.To.ID]
		if to == nil {
			e.notHanded(h)
			continue
		}
		to.post(func() {
			if h.Status == HandoffOpen {
				to.takeRequest(h)
				return
			}
			to.handOver(h)
		})
	}
	return nil
}

// served is for the end of a turn that was about a request.
func (c *conversation) served(id int64, answer string, why noAnswer) {
	if why != (noAnswer{}) {
		c.e.failHandoff(id, why)
		return
	}
	_, open, err := c.e.store.changeHandoff(c.e.ctx, id, func(h *Handoff) { h.Answer, h.Results = answer, nil })
	c.check(err)
	if open {
		c.settleRequest(id)
	}
}

// settleRequest answers a request once nothing of what it took is under way:
// no turn, no long task, and no request to a third whale.
func (c *conversation) settleRequest(id int64) {
	ctx, e := c.e.ctx, c.e
	if c.turn != nil && c.turn.cause.handoff == id || c.sent.request != "" && c.sent.request == c.awaiting && c.sent.cause.handoff == id {
		return
	}
	for _, o := range c.outbox {
		if o.cause.handoff == id {
			return
		}
	}
	below, err := e.store.handoffs(ctx, `WHERE parent = ? AND status = ?`, id, HandoffOpen)
	if err != nil {
		c.check(err)
		return
	}
	tasks, err := e.tasks.ByWhale(ctx, c.whale, task.Running, task.AwaitingApproval, task.AwaitingAnswer)
	if err != nil {
		c.check(err)
		return
	}
	for _, k := range tasks {
		if k.Origin.HandoffID == id {
			return
		}
	}
	if len(below) > 0 {
		return
	}
	h, err := e.store.handoff(ctx, id)
	if err != nil {
		c.check(err)
		return
	}
	if strings.TrimSpace(h.Answer) == "" && len(h.Results) == 0 {
		e.failHandoff(id, noAnswer{HandoffNothingSaid, ""})
		return
	}
	e.endHandoff(id, func(h *Handoff) { h.Status = HandoffDone })
}

// taskServed adds what came of a long task to the answer it was started for.
func (c *conversation) taskServed(id int64, result Outcome) {
	_, open, err := c.e.store.changeHandoff(c.e.ctx, id, func(h *Handoff) { h.Results = append(h.Results, result) })
	c.check(err)
	if open {
		c.settleRequest(id)
	}
}

func (h *Handoff) fail(why noAnswer) {
	h.Status, h.Reason, h.Problem = HandoffFailed, why.reason, why.problem
	h.Answer, h.Results = "", nil
}

func (e *Engine) failHandoff(id int64, why noAnswer) {
	e.endHandoff(id, func(h *Handoff) { h.fail(why) })
}

// endHandoff ends a request that is open, shows that in both chats, and gives
// the one who asked its answer. Of a forward it gets only a failure.
func (e *Engine) endHandoff(id int64, end func(h *Handoff)) { e.closeHandoff(id, end, true) }

// closeHandoff is endHandoff, with the one who asked told of it or not. It
// gives the request as it ended, and false when it had ended before.
func (e *Engine) closeHandoff(id int64, end func(h *Handoff), tell bool) (handoffRow, bool) {
	h, ended, err := e.store.changeHandoff(e.ctx, id, end)
	if err != nil {
		e.log(fmt.Errorf("engine: handoff %d: %w", id, err))
		return h, false
	}
	if !ended {
		return h, false
	}
	e.showCards(h.Handoff)
	if !tell {
		return h, true
	}
	if main := e.of(who{whale: h.From.ID}); main != nil {
		main.post(func() { main.takeAnswer(h) })
	}
	return h, true
}

// takeAnswer is the chat of the one who asked getting the answer. A long task
// that asked goes on with it. A forward has its one line already, which shows
// that it failed.
func (c *conversation) takeAnswer(h handoffRow) {
	h.IsAnswer = true
	if !h.Forward {
		c.showHandoff(h, answerBody(h.Handoff))
	}
	text := AnswerText(h.Handoff)
	if h.TaskID != 0 {
		if w := c.e.worker(h.TaskID); w != nil && w.post(func() { w.answered(h, text) }) {
			c.publish()
			return
		}
	}
	c.hearAnswer(h, text)
	c.next()
}

// answerBody is what the search of the whale finds an answer by: what it says,
// word for word. How it reads is up to the interface, and for whales to
// replyText.
func answerBody(h Handoff) string {
	if h.Status == HandoffFailed {
		return string(h.Reason)
	}
	parts := []string{h.Answer}
	for _, o := range h.Results {
		parts = append(parts, o.Title, o.Summary)
	}
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), "\n")
}

// answered is takeAnswer for the long task that asked.
func (c *conversation) answered(h handoffRow, text string) {
	k := c.work
	delete(k.asked, h.ID)
	if !k.atWork() || k.ending != nil {
		c.inChat(func(main *conversation) { main.hearAnswer(h, text); main.next() })
		return
	}
	k.nudged = false
	c.tell("answer", text)
	c.outbox[len(c.outbox)-1].cause = cause{handoff: k.handoff, root: h.root, outside: h.outside}
	c.next()
}

// hearAnswer has the whale go on with an answer by itself, unless the user has
// stopped it or the day's limit is used up. Then it is told with the user's
// next message.
func (c *conversation) hearAnswer(h handoffRow, text string) {
	left, err := c.e.dayLeft(c.e.ctx)
	c.check(err)
	if c.quiet || !left || h.TaskID != 0 {
		c.check(c.e.store.addNews(c.e.ctx, c.whale, text, true))
		if h.parent != 0 {
			c.settleRequest(h.parent)
		}
		return
	}
	c.outbox = append(c.outbox, outgoing{
		request: fmt.Sprintf("answer-%d", h.ID), text: noteOpen + "\n" + text + "\nGo on with what you asked it for. If nothing is left to do, tell the user what came of it.\n" + noteClose,
		news: text, alone: true, unwatched: true,
		cause: cause{message: h.Origin.MessageID, handoff: h.parent, root: h.root, outside: true},
	})
}

// dropHandoffs ends the open requests from and to a whale that is deleted.
func (e *Engine) dropHandoffs(ctx context.Context, whaleID int64) error {
	open, err := e.store.handoffs(ctx, `WHERE (from_whale = ? OR to_whale = ?) AND status = ?`, whaleID, whaleID, HandoffOpen)
	for _, h := range open {
		e.failHandoff(h.ID, noAnswer{HandoffDeleted, ""})
	}
	return err
}

// reconcileHandoffs ends what was open when the application went away, but for
// forwards, which handOverAgain sends. Nobody is set to work for it: the one who
// asked hears of it with the next message.
func (e *Engine) reconcileHandoffs(ctx context.Context) error {
	open, err := e.store.handoffs(ctx, `WHERE status = ? AND unread = 0 ORDER BY id`, HandoffOpen)
	if err != nil {
		return err
	}
	for _, o := range open {
		h, _, err := e.store.changeHandoff(ctx, o.ID, func(h *Handoff) { h.fail(noAnswer{HandoffQuit, ""}) })
		if err != nil {
			return err
		}
		e.showCards(h.Handoff)
		main := e.byWhale[h.From.ID]
		h.IsAnswer = true
		if !h.Forward {
			main.showHandoff(h, answerBody(h.Handoff))
		}
		if err := e.store.addNews(ctx, h.From.ID, AnswerText(h.Handoff), h.outside); err != nil {
			return err
		}
	}
	return nil
}
