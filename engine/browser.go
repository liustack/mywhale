package engine

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/connector"
)

type (
	// BrowserStep is why the user has to do something in the browser themselves.
	BrowserStep = connector.Step
	// BrowserState is how the browser of a whale stands.
	BrowserState = connector.BrowserState
)

const (
	StepSignIn  = connector.StepSignIn
	StepCaptcha = connector.StepCaptcha
	StepPasskey = connector.StepPasskey
	StepPayment = connector.StepPayment
	StepOther   = connector.StepOther
	// StepTaken: the user took the browser unasked, and the whale waits to go on.
	StepTaken = connector.StepTaken
)

// BrowserAsk is what a card about the browser is about. All of it was read from
// the page but What.
type BrowserAsk struct {
	Site string // such as example.com
	// Step is set when the user is to do this themselves. Approve then means that
	// they have, and Deny that they will not.
	Step BrowserStep `json:",omitempty"`
	What string      `json:",omitempty"` // of a StepOther, in the words of the whale
}

// browserDetail is what is kept with a card about the browser. Args are missing
// when the call is not to be made: they may hold what nobody should read.
type browserDetail struct {
	Browser *BrowserAsk
	Args    json.RawMessage `json:",omitempty"`
}

// browserAsk reads it back. A card from before there were any has none.
func browserAsk(r approval.Request) (d browserDetail, ok bool) {
	if r.Kind != approval.KindApproval || !viaConnector(r.Tool) || json.Unmarshal(r.Detail, &d) != nil {
		return d, false
	}
	return d, d.Browser != nil
}

// argsOf gives the arguments a request was about, as the whale gave them.
func argsOf(r approval.Request) json.RawMessage {
	if d, ok := browserAsk(r); ok {
		return d.Args
	}
	return r.Detail
}

// ErrNoBrowser is for a whale that has no page open.
var ErrNoBrowser = errors.New("engine: this whale has no page open in the browser")

// Browser says how the browser of a whale stands. BrowserChanged tells when to
// read it again.
func (e *Engine) Browser(whaleID int64) BrowserState { return e.relay.Browser(whaleID) }

// TakeBrowser gives the browser to the user and brings its window to the front.
// Until GiveBrowserBack nothing the whale does gets there, not even a look.
func (e *Engine) TakeBrowser(ctx context.Context, whaleID int64) error {
	was := e.relay.Browser(whaleID)
	if was.Site == "" {
		return ErrNoBrowser
	}
	e.relay.Take(whaleID)
	err := e.relay.Show(ctx, whaleID)
	if err != nil && !was.Held {
		e.relay.GiveBack(whaleID)
	}
	return err
}

// GiveBrowserBack lets the whale go on, after another look at the page. A card
// that waits for this is settled with it.
func (e *Engine) GiveBrowserBack(ctx context.Context, whaleID int64) error {
	all, err := e.approvals.Pending(ctx)
	if err != nil {
		return err
	}
	for _, r := range all {
		if d, ok := browserAsk(r); ok && r.WhaleID == whaleID && d.Browser.Step != "" {
			return e.Approve(ctx, r.ID)
		}
	}
	e.relay.GiveBack(whaleID)
	return nil
}

// oldLogins are the profiles whales had each for themselves before they shared one.
// Playwright locked what is in them with a key of its own, so Chrome cannot read who
// was signed in.
func (e *Engine) oldLogins(ctx context.Context) ([]string, error) {
	all, err := e.whales.Whales(ctx, true)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, w := range all {
		at := filepath.Join(e.connectorDir(w.ID), browser, "profile")
		if _, err := os.Stat(at); err == nil {
			out = append(out, at)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	return out, nil
}

// OldLogins says whether sign-ins are left that no browser uses any more. They stay
// until the user has them moved.
func (e *Engine) OldLogins(ctx context.Context) (bool, error) {
	all, err := e.oldLogins(ctx)
	return len(all) > 0, err
}

// TrashOldLogins moves them to the Trash.
func (e *Engine) TrashOldLogins(ctx context.Context) error {
	all, err := e.oldLogins(ctx)
	if err != nil {
		return err
	}
	if e.cfg.Trash == nil {
		return errors.New("engine: there is no Trash")
	}
	defer e.events.emit(Event{Kind: ConnectorsChanged})
	for _, at := range all {
		if _, err := e.cfg.Trash(at); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) browserMoved(whaleID int64) {
	e.events.emit(Event{Kind: BrowserChanged, WhaleID: whaleID})
}
