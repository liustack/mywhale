package engine

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/tools/toolname"
)

type (
	// BrowserStep is why the user has to do something in the browser themselves.
	BrowserStep = connector.Step
	// BrowserAct is what the user is asked to agree to there.
	BrowserAct = connector.Act
	// BrowserDoing is what a whale does there.
	BrowserDoing = connector.Doing
)

// BrowserState is how the browser of a whale stands.
type BrowserState struct {
	connector.BrowserState
	// Working says that the whale is at work there, in its chat or in a long task.
	// What it is Doing is empty else.
	Working bool
}

const (
	StepSignIn  = connector.StepSignIn
	StepCaptcha = connector.StepCaptcha
	StepPasskey = connector.StepPasskey
	StepPayment = connector.StepPayment
	StepOther   = connector.StepOther
	// StepTaken: the user took the browser unasked, and the whale waits to go on.
	StepTaken = connector.StepTaken

	ActSite    = connector.ActSite
	ActClick   = connector.ActClick
	ActSend    = connector.ActSend
	ActKey     = connector.ActKey
	ActDialog  = connector.ActDialog
	ActUnknown = connector.ActUnknown
	ActTool    = connector.ActTool

	DoingOpen   = connector.DoingOpen
	DoingRead   = connector.DoingRead
	DoingClick  = connector.DoingClick
	DoingType   = connector.DoingType
	DoingPick   = connector.DoingPick
	DoingKey    = connector.DoingKey
	DoingAnswer = connector.DoingAnswer
	DoingWait   = connector.DoingWait
)

// ConnectBrowser is the Detail of a NoticeConnect that is about the browser.
const ConnectBrowser = browser

func (b backend) offerBrowser(ctx context.Context, whaleID int64) (tools.Connection, error) {
	all, err := b.e.connectors.List(ctx)
	if err != nil {
		return "", err
	}
	is := tools.ConnectionOff
	if i := slices.IndexFunc(all, func(c connector.Connector) bool { return c.Builtin == browser }); i >= 0 && !all[i].Off {
		has, err := b.e.given(ctx, all[i].ID, all[i].Everyone, whaleID)
		switch {
		case err != nil:
			return "", err
		case !has:
			is = tools.ConnectionLeftOut
		case all[i].Problem == NoChrome:
			is = tools.ConnectionNoChrome
		case all[i].Problem != "":
			is = tools.ConnectionDown
		default:
			is = tools.ConnectionOn
		}
	}
	if is != tools.ConnectionOn {
		b.e.pointTo(whaleID, ConnectBrowser)
	}
	return is, nil
}

// BrowserAsk is what a card about the browser is about. All of it was read from
// the page but What.
type BrowserAsk struct {
	Site string // such as example.com
	// Step is set when the user is to do this themselves. Approve then means that
	// they have, and Deny that they will not.
	Step BrowserStep `json:",omitempty"`
	What string      `json:",omitempty"` // of a StepOther, in the words of the whale
	// Act is what Approve lets it do, when there is no Step, and Words what the
	// button says, or what is to be written.
	Act   BrowserAct `json:",omitempty"`
	Words string     `json:",omitempty"`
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

// BrowserPicture is what the page of a pending card about the browser looked like
// when it was asked about, a JPEG. It is nil when there is none, as while the page
// has put up a box, and it is nowhere but in memory.
func (e *Engine) BrowserPicture(askID int64) []byte {
	shot, _ := e.shots.Load(askID)
	b, _ := shot.([]byte)
	return b
}

// agreedTo says whether the user has let the whale do things on a site already. In
// the chat that is good for one turn, in a task until it is over.
func (c *conversation) agreedTo(site string) bool {
	if c.work != nil {
		return c.sites[site]
	}
	return c.turn != nil && c.turn.sites[site]
}

func (c *conversation) agree(r approval.Request) {
	d, ok := browserAsk(r)
	if !ok || d.Browser.Act != ActSite {
		return
	}
	in := &c.sites
	if c.work == nil {
		if c.turn == nil {
			return // over, and the yes with it
		}
		in = &c.turn.sites
	}
	if *in == nil {
		*in = map[string]bool{}
	}
	(*in)[d.Browser.Site] = true
}

// ErrNoBrowser is for a whale that has no page open.
var ErrNoBrowser = errors.New("engine: this whale has no page open in the browser")

// Browser says how the browser of a whale stands. BrowserChanged tells when to
// read it again.
func (e *Engine) Browser(whaleID int64) BrowserState {
	b := BrowserState{BrowserState: e.relay.Browser(whaleID), Working: e.surfers.has(whaleID)}
	if !b.Working {
		b.Doing, b.Words, b.Done = "", "", false
	}
	return b
}

// BrowserView is what the page of a whale looks like now, a JPEG, however little of its
// window can be seen. It is taken when this is called and kept nowhere. It is nil
// unless the whale is at work there, while the user has the page, and on a page to
// sign in or to pay.
func (e *Engine) BrowserView(ctx context.Context, whaleID int64) ([]byte, error) {
	if !e.surfers.has(whaleID) {
		return nil, nil
	}
	return e.relay.See(ctx, whaleID)
}

// surfers are the chats and long tasks at work in the browser.
type surfers struct {
	mu sync.Mutex
	at map[who]bool
}

func (s *surfers) has(whaleID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for w := range s.at {
		if w.whale == whaleID {
			return true
		}
	}
	return false
}

// set says whether that is news.
func (s *surfers) set(w who, on bool) (news bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.at[w] == on {
		return false
	}
	if on {
		s.at[w] = true
	} else {
		delete(s.at, w)
	}
	return true
}

// surfing is what a turn has to do with the browser.
type surfing struct {
	calls map[string]bool // under way
	rest  func()          // stops the time after the last one
}

// surfs is for a call that begins. One that only looks gets to no page.
func (c *conversation) surfs(t *turn, tool, callID string) {
	if c.looks() || !strings.HasPrefix(tool, connector.ToolName(browser, "")) || toolname.Loads(tool) {
		return
	}
	s := &t.surfing
	if s.rest != nil {
		s.rest()
		s.rest = nil
	}
	if s.calls == nil {
		s.calls = map[string]bool{}
	}
	s.calls[callID] = true
	if c.e.surfers.set(c.who(), true) {
		c.e.browserMoved(c.whale)
	}
}

// surfed is for a call that is over. As with the computer, a while without another one
// means that the whale is at something else.
func (c *conversation) surfed(t *turn, callID string) {
	s := &t.surfing
	if !s.calls[callID] {
		return
	}
	delete(s.calls, callID)
	if len(s.calls) > 0 {
		return
	}
	s.rest = c.e.cfg.Clock.AfterFunc(restsAfter, func() {
		c.post(func() {
			if c.turn == t && len(s.calls) == 0 {
				c.leaveBrowser()
			}
		})
	})
}

func (c *conversation) leaveBrowser() {
	if t := c.turn; t != nil && t.surfing.rest != nil {
		t.surfing.rest()
	}
	if c.e.surfers.set(c.who(), false) {
		c.e.browserMoved(c.whale)
	}
}

// ShowBrowser brings the window to the front, on the page of this whale, which
// goes on meanwhile.
func (e *Engine) ShowBrowser(ctx context.Context, whaleID int64) error {
	if e.relay.Browser(whaleID).Site == "" {
		return ErrNoBrowser
	}
	return e.relay.Show(ctx, whaleID)
}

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
