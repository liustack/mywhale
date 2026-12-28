package connector

import (
	"context"
	"slices"
	"strings"
	"time"
)

// Doing is what a whale does in the browser.
type Doing string

const (
	DoingOpen   Doing = "open" // a page, or goes back to one
	DoingRead   Doing = "read" // what is there
	DoingClick  Doing = "click"
	DoingType   Doing = "type"
	DoingPick   Doing = "pick" // something from a list
	DoingKey    Doing = "key"
	DoingAnswer Doing = "answer" // a box that the page has put up
	DoingWait   Doing = "wait"
)

// doings has the tools there is something to tell of.
var doings = map[string]Doing{
	"browser_navigate": DoingOpen, "browser_navigate_back": DoingOpen,
	"browser_snapshot": DoingRead, "browser_take_screenshot": DoingRead, "browser_find": DoingRead,
	"browser_console_messages": DoingRead, "browser_network_requests": DoingRead, "browser_network_request": DoingRead,
	"browser_click": DoingClick, "browser_type": DoingType, "browser_fill_form": DoingType, "browser_select_option": DoingPick,
	"browser_press_key": DoingKey, "browser_handle_dialog": DoingAnswer, "browser_wait_for": DoingWait,
}

func (b *lap) does(change func(*BrowserState)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	change(&b.is)
}

// lookLimit is how long a look at a page may take.
const lookLimit = 5 * time.Second

// See is what the page of a whale looks like now, a JPEG for the user alone. It is nil
// when there is none to show: while the user has the page and until the whale has
// looked at it again, and on a page to sign in or to pay. Nothing is taken then, nor
// when it cannot be told what kind of page it is, which is an error. The whale does
// not notice, and nothing is started or opened for it.
func (r *Relay) See(ctx context.Context, whaleID int64) ([]byte, error) {
	b := r.lap(whaleID)
	b.mu.Lock()
	at, secret, takes, shut := b.url, b.secret, b.takes.Load(), b.hold != nil || b.stale || b.url == ""
	b.mu.Unlock()
	if shut {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, lookLimit)
	defer cancel()
	shot, err := r.cfg.Store.cfg.Browser.Glimpse(ctx, whaleID, at, func(now Reading) bool {
		// Without mu: whoever takes the page has that, and waits until this is over.
		return b.takes.Load() == takes && now.URL != "" && page(now.URL) != secret && !now.private()
	})
	if b.takes.Load() != takes {
		return nil, nil // it is the user's, or was meanwhile
	}
	return shot, err
}

// private says whether this is a page to sign in or to pay.
func (now Reading) private() bool {
	return slices.ContainsFunc(now.Fields, func(f Field) bool {
		_, secret := secretStep(f.Attrs)
		return f.Shown && secret
	})
}

// page is an address without its fragment, which is only a place on the page.
func page(address string) string {
	address, _, _ = strings.Cut(address, "#")
	return address
}
