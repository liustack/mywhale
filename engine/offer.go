package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/liustack/mywhale/routine"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/whale"
)

// RoutineOffer is a routine a whale suggests, on a card in its chat. It waits for
// nobody and holds nothing up, so it is not among what waits for the user, and
// it is not told of outside the window. Nothing comes up for it until the user
// takes it, see Engine.TakeOffer.
type (
	RoutineOffer       = routine.Offer
	RoutineOfferStatus = routine.OfferStatus
)

const (
	OfferOpen     = routine.OfferOpen
	OfferTaken    = routine.OfferTaken
	OfferDeclined = routine.OfferDeclined
)

// maxTurnedDown is how many of the offers that were turned down a whale has to
// know of before it makes another, the newest.
const maxTurnedDown = 20

// TakeOffer makes the routine a whale suggested, with what the user left of it.
// A paused one is off until PauseRoutine lets it run, as with DraftRoutine.
func (e *Engine) TakeOffer(ctx context.Context, id int64, spec RoutineSpec, paused bool) (Routine, error) {
	var out Routine
	err := e.onOffer(ctx, id, func(c *conversation) error {
		if err := e.checkRoutine(&spec); err != nil {
			return err
		}
		r, err := e.routines.TakeOffer(e.ctx, id, spec, filesNow(spec.Trigger.Watch), paused)
		if err != nil {
			return err
		}
		e.routinesChanged(c.whale)
		news := fmt.Sprintf("The user took up the automation you suggested. It is routine #%d, %q, see routine_list for how they set it.", r.ID, oneLine(r.Title))
		if paused {
			news += " It is off until they turn it on."
		}
		c.offerSettled(id, news)
		out, err = e.routine(e.ctx, r.ID)
		return err
	})
	if err != nil || paused {
		return out, err
	}
	return out, e.back(ctx, out.WhaleID)
}

// DeclineOffer turns down a routine a whale suggested. It does not come again.
func (e *Engine) DeclineOffer(ctx context.Context, id int64) error {
	return e.onOffer(ctx, id, func(c *conversation) error {
		o, err := e.routines.DeclineOffer(e.ctx, id)
		if err != nil {
			return err
		}
		c.offerSettled(id, fmt.Sprintf("The user does not want the automation you suggested, %q. Do not suggest it again, in other words either, unless they bring it up.", oneLine(o.Title)))
		return nil
	})
}

func (e *Engine) onOffer(ctx context.Context, id int64, f func(c *conversation) error) error {
	o, err := e.routines.GetOffer(ctx, id)
	if err != nil {
		return err
	}
	c, err := e.conversation(o.WhaleID)
	if err != nil {
		return err
	}
	return c.call(ctx, func() error { return f(c) })
}

// offerSettled shows how an offer ended, and tells the whale with the next
// message.
func (c *conversation) offerSettled(id int64, news string) {
	m, err := c.e.whales.Card(c.e.ctx, c.whale, 0, whale.KindOffer, id)
	if err != nil {
		c.check(err)
	} else {
		c.changed(m.ID)
	}
	c.check(c.e.store.addNews(c.e.ctx, c.whale, "- "+news, false))
}

// showOffer puts the card of an offer into the chat, or finds the one there is.
func (c *conversation) showOffer(o RoutineOffer) {
	c.add(whale.NewMessage{Kind: whale.KindOffer, Ref: o.ID, ClientKey: fmt.Sprintf("offer-%d", o.ID)})
}

// reconcileOffers sees to it that every open offer has its card.
func (e *Engine) reconcileOffers(ctx context.Context) error {
	for _, c := range e.pod() {
		open, err := e.routines.Offers(ctx, c.whale, OfferOpen)
		if err != nil {
			return err
		}
		for _, o := range open {
			c.showOffer(o)
		}
	}
	return nil
}

func (b backend) ProposeRoutine(ctx context.Context, c tools.Caller, p tools.RoutineProposal) error {
	e := b.e
	at, err := b.asksForRoutine(ctx, c, "routine_propose")
	if err != nil {
		return err
	}
	spec := RoutineSpec{Title: p.Title, Prompt: p.Prompt, Remind: p.Remind, Trigger: triggerOf(p.Trigger)}
	if err := e.checkRoutine(&spec); err != nil {
		return routineRefusal(err)
	}
	have, err := e.routines.List(ctx, c.WhaleID, e.now())
	if err != nil {
		return err
	}
	for _, r := range have {
		if (RoutineOffer{Spec: r.Spec}).Same(spec) {
			return refuse("There is a routine like that already, #%d %q. Do not suggest it.", r.ID, oneLine(r.Title))
		}
	}
	turnedDown, err := e.routines.Offers(ctx, c.WhaleID, OfferDeclined)
	if err != nil {
		return err
	}
	var unread []string
	for _, o := range turnedDown[max(len(turnedDown)-maxTurnedDown, 0):] {
		if !slices.Contains(p.NotLike, o.ID) {
			unread = append(unread, fmt.Sprintf("#%d %s: %s", o.ID, oneLine(o.Title), oneLine(o.Prompt+o.Remind)))
		}
	}
	main, err := e.conversation(at.whale)
	if err != nil {
		return err
	}
	return main.call(ctx, func() error {
		if main.round != nil {
			return refuse("This turn is for tidying up. Suggest nothing in it.")
		}
		if len(unread) > 0 && !slices.ContainsFunc(turnedDown, func(o RoutineOffer) bool { return o.Same(spec) }) {
			return refuse("The user turned these down before:\n%s\nIf what you have in mind is one of them in other words, leave it. "+
				"If it is something else, call this again and give their numbers in not_like.", strings.Join(unread, "\n"))
		}
		ways, err := e.memories.Offers(e.ctx, at.whale, WayOpen)
		if err != nil {
			return err
		}
		if len(ways) > 0 {
			return routineRefusal(routine.ErrOfferOpen)
		}
		o, err := e.routines.Offer(e.ctx, at.whale, spec, at.outside)
		if err != nil {
			return routineRefusal(err)
		}
		main.showOffer(o)
		return nil
	})
}

// offerRefusal turns a rule of offers into what the whale should do.
func offerRefusal(err error) error {
	switch {
	case errors.Is(err, routine.ErrOfferOpen):
		return refuse("The user has a suggestion of yours to look at already. Do not make another before they have said something to it.")
	case errors.Is(err, routine.ErrOfferDeclined):
		return refuse("The user turned that down before. Do not suggest it again.")
	case errors.Is(err, routine.ErrOfferOnce):
		return refuse("Suggest only what comes again and again. For something that happens once, ask the user.")
	}
	return nil
}
