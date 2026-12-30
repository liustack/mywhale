package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/liustack/mywhale/whale"
)

// DigestCard is what one goal has for the user, on a card under the chat of the
// main whale: what waits for them, what they asked for that got done, and where
// it is stuck. Nothing about how it goes. A goal with none of it has no card.
//
// The cards are for the user to see. The main whale is told only which there
// are, see DigestText, so that it knows which one the user means.
type DigestCard struct {
	WhaleID int64 // also the number of the card
	Name    string
	// Waits are the requests and questions the user is to decide, and the long
	// tasks that were cut off and wait to be told whether they go on.
	Waits []DigestItem
	// Done are the long tasks that came to a result the user has not seen, and
	// a goal that says it has come true. What did not get done is not here: it
	// is told in the chat of its whale, see Away.
	Done []DigestItem
	// Stuck are the cards where the whale says it is stuck on its goal or missed
	// it.
	Stuck []DigestItem
}

// DigestItem is one thing on a card, the oldest first in each part.
type DigestItem struct {
	Ask     int64 // the request or question, 0 for a long task
	Task    int64 // the long task it is of or in, 0 for the chat
	Message int64 // where it is in the chat, 0 when not known
	// Title is the whale's own words for it: the reason or question, the title of
	// the long task. Not the app's.
	Title string
	At    time.Time
}

// Empty says that a card has nothing on it.
func (c DigestCard) Empty() bool { return len(c.Waits)+len(c.Done)+len(c.Stuck) == 0 }

// Digest gives the cards, in the order of the goals. What the user put off is
// not on them, as it is not in Need You. What is seen leaves once they go to the
// chat of its whale, or say so on its card, see Seen.
func (e *Engine) Digest(ctx context.Context) ([]DigestCard, error) {
	all, err := e.whales.Whales(ctx, false)
	if err != nil {
		return nil, err
	}
	asks, err := e.Waiting(ctx)
	if err != nil {
		return nil, err
	}
	halted, err := e.halted(ctx)
	if err != nil {
		return nil, err
	}
	var out []DigestCard
	for _, w := range all {
		if w.Primary {
			continue // its own are in its chat
		}
		c := DigestCard{WhaleID: w.ID, Name: w.Name}
		for _, a := range asks {
			if a.WhaleID != w.ID || !a.Later.IsZero() {
				continue
			}
			it := DigestItem{Ask: a.ID, Task: a.TaskID, Message: a.MessageID, Title: cmp.Or(a.Text, a.App, a.Tool), At: a.At}
			switch {
			case a.Stuck != nil:
				it.Title = a.Stuck.What
				c.Stuck = append(c.Stuck, it)
			case a.Reached != nil:
				it.Title = a.Reached.Summary
				c.Done = append(c.Done, it)
			default:
				c.Waits = append(c.Waits, it)
			}
		}
		for _, k := range halted {
			if k.WhaleID == w.ID && k.Later.IsZero() {
				c.Waits = append(c.Waits, DigestItem{Task: k.ID, Message: k.CardID, Title: k.Title, At: k.UpdatedAt})
			}
		}
		// A whale deleted since the list was read has no card.
		if err := e.ended(ctx, &c); errors.Is(err, whale.ErrWhaleNotFound) {
			continue
		} else if err != nil {
			return nil, err
		}
		for _, part := range [][]DigestItem{c.Waits, c.Done, c.Stuck} {
			slices.SortStableFunc(part, func(a, b DigestItem) int { return a.At.Compare(b.At) })
		}
		if !c.Empty() {
			out = append(out, c)
		}
	}
	return out, nil
}

// ended puts on a card the long tasks of its whale that came to a result the
// user has not seen.
func (e *Engine) ended(ctx context.Context, c *DigestCard) error {
	u, err := e.whales.Unseen(ctx, c.WhaleID, whale.KindTask)
	if err != nil {
		return err
	}
	last := lastEnds(u.Messages)
	for _, m := range u.Messages {
		if last[m.Ref] != m.ID {
			continue
		}
		k, notice, err := e.ending(ctx, m)
		if err != nil {
			return err
		}
		it := DigestItem{Task: k.ID, Message: m.ID, Title: k.Title, At: m.CreatedAt}
		if kind, tells := parting(k, notice); tells && (kind == NotifyTaskDone || kind == NotifyRoutineDone) {
			c.Done = append(c.Done, it)
		}
	}
	return nil
}

// digestTitle is how many characters of the title of a card the main whale is
// told.
const digestTitle = 80

// DigestText is what the main whale is told of the cards under its chat: a line
// for each, with no content, so that it knows which one the user means. With no
// cards it says that they are gone.
func DigestText(cards []DigestCard) string {
	if len(cards) == 0 {
		return "There are no cards under the chat now. What was on them is decided, seen or put off."
	}
	var b strings.Builder
	b.WriteString("Under this chat the user sees a card for each goal that has something for them: what waits for them, what got done, where it is stuck. " +
		"The cards are not yours, and what is on them is not in front of you. What the user writes on a card goes to that goal's whale. " +
		"When they mean one of them here, such as \"change this one\" or \"the visa one\", forward it to that whale with whale_ask and forward, by the number of its card, and say which card it is about. " +
		"If you cannot tell which card they mean, ask. The cards now:")
	for _, c := range cards {
		var kinds []string
		first := ""
		for _, part := range []struct {
			kind  string
			items []DigestItem
		}{{"waiting", c.Waits}, {"done", c.Done}, {"stuck", c.Stuck}} {
			if len(part.items) > 0 {
				kinds = append(kinds, part.kind)
				first = cmp.Or(first, part.items[0].Title)
			}
		}
		fmt.Fprintf(&b, "\n- #%d %s (%s): %s", c.WhaleID, c.Name, strings.Join(kinds, ", "), cut(oneLine(first), digestTitle))
		if more := len(c.Waits) + len(c.Done) + len(c.Stuck) - 1; more > 0 {
			fmt.Fprintf(&b, " (and %d more)", more)
		}
	}
	return b.String()
}
