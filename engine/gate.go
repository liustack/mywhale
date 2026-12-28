package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/tools/toolname"
)

// gates are the calls that wait for the user and that dsh does not ask about,
// so the application does: those to connectors, see connector.Relay, and what is
// to go to the Trash, see mayTrash. The call stands still while a card like any
// other is in the conversation it comes from.
type gates struct {
	mu   sync.Mutex
	last int
	open map[string]chan gateVerdict // by the AskID of the card
}

// gateVerdict is how a call at a gate came out.
type gateVerdict int

const (
	// gateUnasked: nobody said yes or no. The card could not be put to the user, was
	// taken back, or the turn ended first.
	gateUnasked gateVerdict = iota
	gateAllowed
	gateRefused // the user said no
)

const gatePrefix = "gate-"

func (g *gates) add() (askID string, answer <-chan gateVerdict) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.open == nil {
		g.open = map[string]chan gateVerdict{}
	}
	g.last++
	askID = fmt.Sprint(gatePrefix, g.last)
	c := make(chan gateVerdict, 1)
	g.open[askID] = c
	return askID, c
}

// answer says whether askID is of a gate at all. The first answer counts.
func (g *gates) answer(askID string, v gateVerdict) bool {
	if !strings.HasPrefix(askID, gatePrefix) {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if c := g.open[askID]; c != nil {
		c <- v
		delete(g.open, askID)
	}
	return true
}

// waits says whether the caller is still there.
func (g *gates) waits(askID string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.open[askID] != nil
}

// The model reads these.
var (
	errSaidNo = errors.New("The user said no to this call, and nothing was done. Stop there. Do not try to get to it another way. Go on without it, or say what you wanted to do.")
	// errUnasked is for a call that nobody said yes or no to.
	errUnasked  = errors.New("The user could not be asked about this call, so nothing was done. Do not try to get to it another way. Go on without it, or say what you wanted to do.")
	errUnplaced = errors.New("The app cannot tell which conversation this call comes from, so it could not ask the user. Nothing was done. Try it once more, by itself.")
)

// viaConnector says whether a tool, by its name in dsh, is one of a connector.
func viaConnector(tool string) bool {
	_, ours := toolname.Ours(tool)
	return strings.HasPrefix(tool, "mcp__") && !ours
}

// askFirst asks the user about a call to a connector and waits for as long as
// the answer takes. Only nil lets the call through.
func (e *Engine) askFirst(ctx context.Context, k connector.Call) error {
	what, err := e.change(ctx, k)
	if err != nil {
		return err
	}
	return e.gate(ctx, toConnector(k, what), false)
}

// agreedTo says whether the user has let the whale do things on the site already,
// see conversation.agreedTo.
func (e *Engine) agreedTo(ctx context.Context, k connector.Call) bool {
	return e.gate(ctx, toConnector(k, nil), true) == nil
}

// asked is a call the user is asked about. Of one that is not to a connector
// only the WhaleID and the Args of Call are set.
type asked struct {
	connector.Call
	tool   string          // its name in dsh
	reason string          // see Ask.Text
	change *CalendarChange // what it does to the calendar, nil for any other
	// shows is what the card shows and what a late yes is for, nil when that is
	// what Args say.
	shows json.RawMessage
}

func toConnector(k connector.Call, what *CalendarChange) asked {
	return asked{Call: k, tool: connector.ToolName(k.Connector.Name, k.Tool), reason: k.Connector.Title, change: what} // see Ask.Connector
}

// gate is askFirst. Quietly, it only goes by what the user has said before.
func (e *Engine) gate(ctx context.Context, k asked, quietly bool) error {
	askID, answer := e.gates.add()
	defer e.gates.answer(askID, gateUnasked)
	w := ApprovalAsked{AskID: askID, Tool: k.tool, Reason: k.reason}
	c, err := e.toGate(ctx, k, w, quietly)
	if err != nil {
		return err
	}
	select {
	case v := <-answer:
		switch v {
		case gateRefused:
			return errSaidNo
		case gateUnasked:
			return errUnasked
		}
		return nil
	case <-ctx.Done():
		e.gates.answer(askID, gateUnasked)
		c.post(func() {
			defer c.publish()
			c.dropGates()
		})
		return ctx.Err()
	case <-e.ctx.Done():
		return ErrClosed
	}
}

// toGate finds the conversation a call comes from and has it answer.
func (e *Engine) toGate(ctx context.Context, k asked, w ApprovalAsked, quietly bool) (*conversation, error) {
	late, cancel := e.timeout(signalLag)
	defer cancel()
	for loose := false; ; {
		c, again := e.knock(k, w, loose, quietly)
		switch {
		case c != nil:
			return c, nil
		case again == nil, loose:
			return nil, errUnplaced
		}
		select {
		case <-again:
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-late.Done():
			loose = true
		}
	}
}

func (e *Engine) knock(k asked, w ApprovalAsked, loose, quietly bool) (c *conversation, again <-chan struct{}) {
	e.sessions.passing.Lock()
	defer e.sessions.passing.Unlock()
	at, ok := placed{}, false
	if k.Seat != nil {
		at, ok = k.Seat.Value.(placed)
	}
	if !ok {
		if at, ok, again = e.sessions.take(k.WhaleID, w.Tool, plain(k.Args), loose); !ok {
			return nil, again
		}
		if k.Seat != nil {
			k.Seat.Value = at
		}
	}
	w.CallID = at.call
	if c = e.of(at.who); c == nil || !c.post(func() { c.gateAsked(at.session, w, k, quietly) }) {
		return nil, nil // it has just been deleted, or the engine closes
	}
	return c, nil
}

// gateAsked opens the card for a call that waits at a gate, unless quietly.
func (c *conversation) gateAsked(session string, w ApprovalAsked, k asked, quietly bool) {
	defer c.publish()
	t := c.turn
	if c.session == nil || c.session.SessionID != session || t == nil || c.stopping != nil {
		c.decide(w.AskID, false)
		return
	}
	if at := t.calls[w.CallID]; at == nil || at.done {
		c.decide(w.AskID, false)
		return
	}
	if quietly {
		c.decide(w.AskID, k.Page != nil && k.Page.Act == ActSite && c.agreedTo(k.Page.Site))
		return
	}
	args := k.Args
	if k.shows != nil {
		args = k.shows
	}
	detail := args
	if p := k.Page; p != nil {
		d := browserDetail{Browser: &BrowserAsk{Site: p.Site, Step: p.Step, What: p.What, Act: p.Act, Words: p.Words}, Args: args}
		if p.Step != "" {
			d.Args = nil
		}
		var err error
		if detail, err = json.Marshal(d); err != nil {
			c.check(err)
			c.decide(w.AskID, false)
			return
		}
		// A late yes is to this button on this site, not to a number on some page.
		if args = detail; p.Step != "" {
			args = nil
		}
	}
	t.gates = append(t.gates, w.AskID)
	c.approvalAsked(t, w, args, shown{detail, k.Shot, k.change})
}

// closeGates gives a no to every call the user has not answered. A stop does not
// do so by itself, although it withdraws the cards: dsh drops the calls, and a
// whale that read a no first would go on for a moment.
func (c *conversation) closeGates(t *turn) {
	for _, askID := range t.gates {
		c.e.gates.answer(askID, gateUnasked)
	}
	t.gates = nil
}

// gateLeft notes that a call is over, and withdraws its card.
func (c *conversation) gateLeft(callID string) {
	for _, a := range c.asks {
		a.over = a.over || a.callID == callID
	}
	c.dropGates()
}

// dropGates withdraws the cards nobody waits for any more. It takes both to
// tell: that the caller is gone may be the first sign of a crash, after which
// the card has to stay for the user to approve it all the same. And of two calls
// that are the same nobody knows which one is over.
func (c *conversation) dropGates() {
	for _, id := range c.pendingAsks() {
		if a := c.asks[id]; a.over && strings.HasPrefix(a.askID, gatePrefix) && !c.e.gates.waits(a.askID) {
			_, err := c.e.approvals.Cancel(c.e.ctx, id)
			c.check(err)
			c.settle(id)
		}
	}
}
