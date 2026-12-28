package engine

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/liustack/mywhale/memory"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/whale"
)

// A way is how a whale does a job for its user, kept as a memory with a full
// text. It is saved at once when the user has just said so, see memory.Write.
// Otherwise the whale may ask, on a card in its chat. Like RoutineOffer the card
// waits for nobody: it is not among what waits for the user, and nobody is told
// of it outside the window. No whale goes by it until the user takes it.
type (
	WayOffer       = memory.Offer
	WayOfferStatus = memory.OfferStatus
)

const (
	WayOpen     = memory.OfferOpen
	WayTaken    = memory.OfferTaken
	WayDeclined = memory.OfferDeclined
	WayUndone   = memory.OfferUndone
	WayDropped  = memory.OfferDropped
)

// ErrWayClosed: the user has said what becomes of it, or another came instead.
var ErrWayClosed = memory.ErrOfferClosed

// TakeWay is the user saying that it is to be done like this from now on.
func (e *Engine) TakeWay(ctx context.Context, id int64) (Memory, error) {
	var out Memory
	err := e.onWay(ctx, id, func(c *conversation, o WayOffer) (err error) {
		// The whale is told with the memories that changed, see compose.
		if out, err = e.memories.TakeOffer(e.ctx, id); err != nil {
			return err
		}
		c.wayChanged(id)
		e.memoriesChanged(o.Owner == Profile, c.whale)
		return nil
	})
	return out, err
}

// DeclineWay is the user saying that it was for this once. It does not come
// again.
func (e *Engine) DeclineWay(ctx context.Context, id int64) error {
	return e.onWay(ctx, id, func(c *conversation, o WayOffer) error {
		if err := e.memories.DeclineOffer(e.ctx, id); err != nil {
			return err
		}
		c.wayChanged(id)
		return e.store.addNews(e.ctx, c.whale, fmt.Sprintf("- The user does not want %q done like you suggested from now on, it was for this once. Do not suggest it again, in other words either, unless they bring it up.", oneLine(o.Job)), false)
	})
}

// UndoWay takes back what TakeWay saved.
func (e *Engine) UndoWay(ctx context.Context, id int64) error {
	return e.onWay(ctx, id, func(c *conversation, o WayOffer) error {
		if err := e.memories.UndoOffer(e.ctx, id); err != nil {
			return err
		}
		c.wayChanged(id)
		e.memoriesChanged(o.Owner == Profile, c.whale)
		return nil
	})
}

func (e *Engine) onWay(ctx context.Context, id int64, f func(*conversation, WayOffer) error) error {
	o, err := e.memories.GetOffer(ctx, id)
	if err != nil {
		return err
	}
	c, err := e.conversation(o.WhaleID)
	if err != nil {
		return err
	}
	return c.call(ctx, func() error { return f(c, o) })
}

// wayChanged shows the card of an offer as it stands now.
func (c *conversation) wayChanged(id int64) {
	m, err := c.e.whales.Card(c.e.ctx, c.whale, 0, whale.KindWay, id)
	if err != nil {
		c.check(err)
		return
	}
	c.changed(m.ID)
}

// showWay puts the card of an offer into the chat, or finds the one there is.
func (c *conversation) showWay(o WayOffer) {
	c.add(whale.NewMessage{Kind: whale.KindWay, Ref: o.ID, ClientKey: fmt.Sprintf("way-%d", o.ID)})
}

// reconcileWays sees to it that every open offer has its card.
func (e *Engine) reconcileWays(ctx context.Context) error {
	for _, c := range e.pod() {
		open, err := e.memories.Offers(ctx, c.whale, WayOpen)
		if err != nil {
			return err
		}
		for _, o := range open {
			c.showWay(o)
		}
	}
	return nil
}

// KeepWay is the user pressing "always do it like this". It goes out as words of
// theirs, which is what it is, and the whale writes down how it was done and
// saves it on them. upTo is the message with what they mean, a card of a long
// task or anything else in the chat, and key and text are as in Outgoing.
func (e *Engine) KeepWay(ctx context.Context, whaleID int64, key, text string, upTo int64) (Message, error) {
	m, err := e.whales.Message(ctx, upTo)
	if err != nil {
		return Message{}, err
	}
	if m.WhaleID != whaleID || m.CardID != 0 {
		return Message{}, whale.ErrMessageNotFound
	}
	return e.Send(ctx, whaleID, Outgoing{Key: key, Text: text, keeps: upTo})
}

// pressed gives the words of a message that came of KeepWay, empty for any
// other. The button is their word for it, whichever part the whale quotes.
func (e *Engine) pressed(ctx context.Context, messageID int64) (string, error) {
	if messageID == 0 {
		return "", nil
	}
	m, err := e.whales.Message(ctx, messageID)
	if err != nil {
		return "", err
	}
	d, err := userDataOf(m)
	if err != nil || d.Keeps == 0 {
		return "", err
	}
	return m.Body, nil
}

const (
	notInTask       = tools.Refusal("A long task saves no memories, and neither does it change any. Say in its result what is worth keeping, and what the user said about it word for word. You see to it in the chat.")
	notWhileTidying = tools.Refusal("How a job is done is changed only in the chat with the user. Leave it as it is.")
	noWayHere       = tools.Refusal("How a job is done is kept only in the chat with the user, while they are there. Nothing was saved. Bring it up when you talk to them the next time.")
)

// offerWay asks the user on a card. at is the turn, which may have to say what
// else the user turned down before.
func (b backend) offerWay(ctx context.Context, at live, d memory.Draft, ev memory.Evidence, notLike []int64) (tools.MemoryResult, error) {
	e := b.e
	if at.whale == 0 || at.task != 0 || at.handoff != 0 || !at.byUser {
		return tools.MemoryResult{}, noWayHere
	}
	asked, err := ev.Says(ctx, d.Quote)
	if err != nil {
		return tools.MemoryResult{}, err
	}
	main, err := e.conversation(at.whale)
	if err != nil {
		return tools.MemoryResult{}, err
	}
	err = main.call(ctx, func() error {
		if main.round != nil {
			return noWayHere
		}
		if !asked {
			// One suggestion at a time, of whichever kind.
			open, err := e.routines.Offers(e.ctx, at.whale, OfferOpen)
			if err != nil {
				return err
			}
			if len(open) > 0 {
				return memory.ErrOfferOpen
			}
			if err := b.wayUnread(at.whale, notLike); err != nil {
				return err
			}
		}
		had, err := e.memories.Offers(e.ctx, at.whale, WayOpen)
		if err != nil {
			return err
		}
		o, err := e.memories.Offer(e.ctx, d, ev)
		if err != nil {
			return err
		}
		main.showWay(o)
		for _, h := range had {
			main.wayChanged(h.ID) // it may have given way to this one
		}
		return nil
	})
	if err != nil {
		return tools.MemoryResult{}, b.refusal(ctx, err, d.Replaces)
	}
	return tools.MemoryResult{Offered: true}, nil
}

// wayUnread refuses until the whale has seen what the user turned down before.
func (b backend) wayUnread(whaleID int64, notLike []int64) error {
	var no []WayOffer
	for _, s := range []WayOfferStatus{WayDeclined, WayUndone} {
		all, err := b.e.memories.Offers(b.e.ctx, whaleID, s)
		if err != nil {
			return err
		}
		no = append(no, all...)
	}
	slices.SortFunc(no, func(x, y WayOffer) int { return cmp.Compare(x.ID, y.ID) })
	var unread []string
	for _, o := range no[max(len(no)-maxTurnedDown, 0):] {
		if !slices.Contains(notLike, o.ID) {
			unread = append(unread, fmt.Sprintf("#%d %s: %s", o.ID, oneLine(o.Job), oneLine(o.Content)))
		}
	}
	if len(unread) == 0 {
		return nil
	}
	return refuse("The user turned these down before:\n%s\nIf what you have in mind is one of them in other words, leave it. "+
		"If it is something else, or they have just brought it up, call this again and give their numbers in not_like.", strings.Join(unread, "\n"))
}

func (b backend) OpenMemory(ctx context.Context, c tools.Caller, id int64) (tools.Memory, error) {
	m, err := b.e.memories.FullText(ctx, c.WhaleID, id)
	if err != nil {
		return tools.Memory{}, b.refusal(ctx, err, id)
	}
	out := toolMemory(m)
	out.Full = m.Full
	return out, nil
}
