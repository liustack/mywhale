package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/liustack/mywhale/tools"
)

// ErrNotConnected is for Connected when the whale still cannot use it.
var ErrNotConnected = errors.New("engine: the whale still cannot use it")

// Connected tells a whale that what it needed is on now, when the user switched it
// on from the card that led there, and the whale goes on. Nothing is switched on
// here: the user did that, and the whale is told only once it can use it.
func (e *Engine) Connected(ctx context.Context, whaleID int64, which string) error {
	if !slices.Contains(tools.Connectable, which) {
		return fmt.Errorf("engine: nothing to connect called %q", which)
	}
	c, err := e.conversation(whaleID)
	if err != nil {
		return err
	}
	is, err := backend{e: e}.OfferConnection(ctx, tools.Caller{WhaleID: whaleID}, which)
	switch {
	case err != nil:
		return err
	case is != tools.ConnectionOn:
		return ErrNotConnected
	}
	text := ConnectedText(which)
	return c.call(ctx, func() error {
		defer c.publish()
		// Should it lapse again, the next card is not held back by this one.
		c.pointed = slices.DeleteFunc(c.pointed, func(p string) bool { return p == which })
		c.outbox = append(c.outbox, outgoing{
			request: fmt.Sprintf("connected-%s-%d", which, c.e.now().UnixNano()), text: noteOpen + "\n" + text + "\n" + noteClose,
			news: "- " + text, alone: true,
		})
		c.next()
		return nil
	})
}

// ConnectedText is what a whale is told by Connected. which is one of
// tools.Connectable.
func ConnectedText(which string) string {
	what := map[string]string{
		ConnectBrowser:            "the browser",
		string(CalendarEvents):    "the Calendar",
		string(CalendarReminders): "the Reminders",
		ConnectComputer:           "controlling this computer",
	}[which]
	return "The user has just switched on " + what + " for you, from the card in your chat. Go on with what you needed it for."
}
