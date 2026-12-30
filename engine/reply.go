package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/liustack/mywhale/whale"
)

// What the user said and was forwarded comes back to where they said it as a
// card: the answer over there as it is now, and a box to reply in, which goes
// straight over. The answer stays in the chat over there. The record keeps
// only where it is, and the card reads it from that chat each time it is
// shown, so the whale the user said it to never has it in front of it.

// ReplyState is where the answer to a forward stands on its card.
type ReplyState string

const (
	ReplyComing ReplyState = "coming" // the other whale has it and is at it, or about to be
	ReplyGiven  ReplyState = "given"
	ReplyNone   ReplyState = "none" // see Reply.Reason
)

// ErrNoCard refuses a reply to a line that is no card of a forward.
var ErrNoCard = errors.New("engine: this is no card of a forward")

// ReplyCard is what the record of a forward keeps for its card: numbers, never
// words.
type ReplyCard struct {
	// Asked is what the card is about now, in the chat of To: the forward, or
	// what the user wrote on the card last.
	Asked   int64         `json:"asked"`
	State   ReplyState    `json:"state"`
	Answer  int64         `json:"answer,omitempty"` // the last reply, a message of the chat of To, kept while the next comes
	Reason  HandoffReason `json:"reason,omitempty"` // for ReplyNone
	Problem Problem       `json:"problem,omitempty"`
}

// Reply is the card of a forward in the chat it was said in, with the answer
// read from the chat of the other whale just now.
type Reply struct {
	State   ReplyState
	Text    string // the last answer: while another comes, or none came, the one before it, if any
	At      time.Time
	Reason  HandoffReason // for ReplyNone
	Problem Problem       // for HandoffProblem
	// Gone is for a whale that was deleted, and its answer with it.
	Gone bool
}

// carded says whether a forward has a card: what the user said, not the
// opening of a whale they agreed to.
func (h Handoff) carded() bool { return h.Forward && !h.Opening }

// amendHandoff changes a request whatever its status. Of a forward, which is
// done once it is there, the card and the line it was said in go on changing.
func (s store) amendHandoff(ctx context.Context, id int64, f func(h *Handoff)) (h handoffRow, err error) {
	err = s.write(ctx, func(tx *sql.Tx) error {
		var data []byte
		if err := tx.QueryRowContext(ctx, `SELECT data, parent, root, depth, outside FROM engine_handoff WHERE id = ?`, id).
			Scan(&data, &h.parent, &h.root, &h.depth, &h.outside); err != nil {
			return err
		}
		if err := json.Unmarshal(data, &h.Handoff); err != nil {
			return err
		}
		f(&h.Handoff)
		_, err := tx.ExecContext(ctx, `UPDATE engine_handoff SET data = ? WHERE id = ?`, handoffData(h.Handoff), id)
		return err
	})
	if err != nil {
		err = fmt.Errorf("engine: handoff %d: %w", id, err)
	}
	return h, err
}

// setCard changes the card of a forward and shows it in both chats.
func (e *Engine) setCard(id int64, f func(c *ReplyCard)) {
	h, err := e.store.amendHandoff(e.ctx, id, func(h *Handoff) {
		if h.Card == nil {
			h.Card = &ReplyCard{}
		}
		f(h.Card)
	})
	if err != nil {
		e.log(err)
		return
	}
	e.showCards(h.Handoff)
}

// reply reads the card of a forward for the chat it was said in.
func (e *Engine) reply(ctx context.Context, h Handoff) (*Reply, error) {
	c := h.Card
	out := &Reply{State: c.State, Reason: c.Reason, Problem: c.Problem}
	if _, err := e.whales.Whale(ctx, h.To.ID); errors.Is(err, whale.ErrWhaleNotFound) {
		out.Gone = true
		return out, nil
	} else if err != nil {
		return nil, err
	}
	if c.Answer == 0 {
		return out, nil
	}
	m, err := e.whales.Message(ctx, c.Answer)
	if errors.Is(err, whale.ErrMessageNotFound) {
		out.Gone = c.State == ReplyGiven // an answer before this one that went is no matter
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	out.Text, out.At = m.Body, m.UpdatedAt
	return out, nil
}

// ReplyOnCard sends what the user wrote on the card of a forward to the whale
// it went to, as if they said it in its chat. The whale is told where it was
// written, and its answer takes the place of the last one on the card. The
// whale of the chat with the card hears nothing of it. It gives the message,
// in the chat of the other whale.
func (e *Engine) ReplyOnCard(ctx context.Context, cardID int64, o Outgoing) (Message, error) {
	m, err := e.whales.Message(ctx, cardID)
	if err != nil {
		return Message{}, err
	}
	var h Handoff
	if m.Kind != whale.KindHandoff || json.Unmarshal(m.Data, &h) != nil || !h.carded() || h.From.ID != m.WhaleID {
		return Message{}, ErrNoCard
	}
	c, err := e.conversation(h.To.ID)
	if err != nil {
		return Message{}, err
	}
	o.card = h.ID
	return c.send(ctx, o, 0)
}

// cardAsked is the user writing on the card: from here on it is about that.
func (c *conversation) cardAsked(id, message int64) {
	c.e.setCard(id, func(x *ReplyCard) { *x = ReplyCard{Asked: message, State: ReplyComing, Answer: x.Answer} }) // the last answer shows till the next comes
}

// cardOf is the card that what goes out is about, 0 for none.
func (c *conversation) cardOf(o outgoing) int64 {
	if c.work != nil {
		return 0
	}
	if o.message != 0 {
		m, err := c.e.whales.Message(c.e.ctx, o.message)
		if err != nil {
			c.check(err)
			return 0
		}
		d, err := userDataOf(m)
		c.check(err)
		return d.Card
	}
	if o.cause.handoff == 0 {
		return 0
	}
	h, err := c.e.store.handoff(c.e.ctx, o.cause.handoff)
	if err != nil {
		c.check(err)
		return 0
	}
	if !h.carded() {
		return 0
	}
	return h.ID
}

// cardRead notes that the whale has in front of it what a card is about. What
// it says at the end of this turn is the answer.
func (c *conversation) cardRead(o outgoing) {
	if id := c.cardOf(o); id != 0 {
		c.carding = append(c.carding, id)
	}
}

// cardLost is for what a card is about that the whale will not read.
func (c *conversation) cardLost(o outgoing, why noAnswer) {
	id := c.cardOf(o)
	if id == 0 {
		return
	}
	asked := o.message
	if asked == 0 {
		h, err := c.e.store.handoff(c.e.ctx, id)
		if err != nil {
			c.check(err)
			return
		}
		asked = h.GivenIn
	}
	c.e.setCard(id, func(x *ReplyCard) {
		if x.Asked == asked && x.State == ReplyComing {
			x.State, x.Reason, x.Problem = ReplyNone, why.reason, why.problem
		}
	})
}

// cardsServed puts on the cards what came of the turn that answered them.
func (c *conversation) cardsServed(t *turn, why noAnswer) {
	all := c.carding
	c.carding = nil
	for _, id := range all {
		c.e.setCard(id, func(x *ReplyCard) {
			if x.State != ReplyComing {
				return
			}
			switch {
			case why != (noAnswer{}):
				x.State, x.Reason, x.Problem = ReplyNone, why.reason, why.problem
			case t.saidIn == 0:
				x.State, x.Reason = ReplyNone, HandoffNothingSaid
			default:
				x.State, x.Answer = ReplyGiven, t.saidIn
			}
		})
	}
}

// cardsTo are the lines of the cards of what was forwarded to a whale, in the
// chats it was said in.
func (e *Engine) cardsTo(ctx context.Context, whaleID int64) ([]int64, error) {
	all, err := e.store.handoffs(ctx, `WHERE to_whale = ?`, whaleID)
	var out []int64
	for _, h := range all {
		if h.carded() && h.Card != nil && h.AskedIn != 0 {
			out = append(out, h.AskedIn)
		}
	}
	return out, err
}

// reshow shows lines once more as they are now, after the whale whose answer
// they show is gone.
func (e *Engine) reshow(ids []int64) {
	for _, id := range ids {
		m, err := e.whales.Message(e.ctx, id)
		var v Message
		if err == nil {
			v, err = e.view(e.ctx, m)
		}
		if errors.Is(err, whale.ErrMessageNotFound) {
			continue
		}
		if err != nil {
			e.log(fmt.Errorf("engine: card %d: %w", id, err))
			continue
		}
		e.events.emit(Event{Kind: MessageChanged, WhaleID: m.WhaleID, MessageID: id, Message: &v})
	}
}

// reconcileCards ends the cards that were coming when the application went
// away: nobody is at them any more. A forward that was not read yet is still
// coming.
func (e *Engine) reconcileCards(ctx context.Context) error {
	all, err := e.store.handoffs(ctx, `WHERE status = ?`, HandoffDone)
	if err != nil {
		return err
	}
	for _, h := range all {
		if !h.carded() || h.Card == nil || h.Card.State != ReplyComing || h.unread {
			continue // one not read yet is sent again, see handOverAgain
		}
		now, err := e.store.amendHandoff(ctx, h.ID, func(x *Handoff) { x.Card.State, x.Card.Reason = ReplyNone, HandoffQuit })
		if err != nil {
			return err
		}
		e.showCards(now.Handoff)
	}
	return nil
}

// CardReplyText is what the user wrote on the card of a forward, as the whale
// it went to gets it.
func CardReplyText(from, text string) string {
	return noteOpen + "\nThe user wrote this on the card in the chat with whale " + oneLine(from) + " that shows your answer to what they forwarded to you. These are the user's own words, said to you. Answer here as to anything they say: your answer shows in this chat and on that card, and " + oneLine(from) + " hears nothing of it.\n" + noteClose + "\n" + text
}
