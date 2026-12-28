package connector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Browser is what the connector "browser" runs on: Playwright, and the program
// it moves.
type Browser interface {
	// Connect gives a server for one whale, or for a check when that is 0. An
	// error says what is missing on this computer, NoChrome above all.
	Connect(ctx context.Context, whaleID int64, dir string) (Line, error)
	// Read finds out about the page a server has open, and about the controls of
	// it that a snapshot gave these numbers. It must not go by what scripts of the
	// page say.
	Read(ctx context.Context, s *mcp.ClientSession, whaleID int64, refs []string) (Reading, error)
	// Picture is what the user would see of the page a server has open, as a JPEG,
	// once the first of these controls has been scrolled to.
	Picture(ctx context.Context, s *mcp.ClientSession, whaleID int64, refs []string) ([]byte, error)
	// Glimpse is what the page of a whale at this address looks like now, as a JPEG, or
	// its newest page when none is there. The window may be out of sight, and nothing
	// on the page changes. It is taken only when may says yes to the page, and given
	// only when may still does afterwards. Otherwise it is nil. The Reading has the
	// address and the fields, without what is in them. Between Take and Back nothing is
	// read or taken, and what was under way ends with an error.
	Glimpse(ctx context.Context, whaleID int64, address string, may func(Reading) bool) ([]byte, error)
	// Show brings the window with the page of a whale to the front.
	Show(ctx context.Context, whaleID int64) error
	// Take gives the pages of a whale to the user: nothing is connected to them
	// until Back.
	Take(whaleID int64)
	Back(whaleID int64)
	// Drop closes the pages of a whale.
	Drop(ctx context.Context, whaleID int64) error
	// Closed has fn called when the last page of a whale is gone, whoever closed it.
	Closed(fn func(whaleID int64))
	// Saved gives the files pages of a whale have downloaded since the last time.
	Saved(whaleID int64) []string
}

// Reading is a page as it is at one moment.
type Reading struct {
	URL string
	// Dialog is what a box says that the page has put up. Nothing else can be read
	// for as long as it is there.
	Dialog string
	// Controls has one for each number asked for.
	Controls []Control
	// Focus is what takes the keys, nil when that is none of the page.
	Focus *Control
	// Fields are those that may hold a secret.
	Fields []Field
}

// Control is an element of a page, or the one around it that takes the click.
type Control struct {
	// Tag is empty when there is no such element any more, or nothing around it
	// that is known to do something.
	Tag   string
	Attrs map[string]string
	Words string // what it says
	Frame string // address of the document it is in
}

// Field is something to fill in, and what is in it now.
type Field struct {
	Attrs map[string]string
	Value string
	Shown bool // the user sees it
}

// Step is why the user has to do something in the browser themselves.
type Step string

const (
	StepSignIn  Step = "sign_in"
	StepCaptcha Step = "captcha"
	StepPasskey Step = "passkey"
	StepPayment Step = "payment"
	StepOther   Step = "other"
	// StepTaken: the user took the browser without being asked to.
	StepTaken Step = "taken"
)

// Page is what is known of the page a Call is about. It was read from the page,
// not told by the whale.
type Page struct {
	Site string // such as example.com
	// Step is set when the call is not to be made at all: the user is to do this
	// themselves, and says when it is done.
	Step Step
	// What is what the whale says about a StepOther.
	What string
	// Act is what the user is to agree to, when there is no Step.
	Act Act
	// Words are what the control says, or what is to be written or answered.
	Words string
}

// HandOver is the tool a whale stops with when only the user can go on. The Relay
// adds it to those of the browser.
const HandOver = "browser_hand_over"

var handOver = &mcp.Tool{
	Name: HandOver,
	Description: "When a page asks to sign in, for a captcha, a passkey, a payment, a password, a code or a card number: the user does that step, you cannot.\n" +
		"Stop and let the user do a step in the browser themselves. Use it as soon as you meet such a page or field. " +
		"The user gets a card with a button that brings the browser window to the front, does it there, and hands the page back. It returns the page as it is then. Never ask for a password or a code in the chat.",
	InputSchema: json.RawMessage(`{"type":"object","properties":{` +
		`"for":{"type":"string","enum":["sign_in","captcha","passkey","payment","other"],"description":"What the user has to do"},` +
		`"what":{"type":"string","description":"With other: what it is, in a few words, in the user's language"}},"required":["for"]}`),
}

// whenToUse opens what each tool of Playwright says. The browser is loaded when it
// is needed, and until then the model sees only this line of a tool, at most 160
// characters: it has to say when to reach for the tool.
var whenToUse = map[string]string{
	"browser_navigate":         "To open a website or a web page, for the user to see or for you to read or use: it opens in the app's browser, a window the user can watch.",
	"browser_navigate_back":    "To go back to the page before in the browser.",
	"browser_tabs":             "To list, open, close or switch tabs in the browser, such as to keep a second page open beside the first.",
	"browser_close":            "To close your pages in the browser once you are done with the website.",
	"browser_resize":           "To see how a page in the browser looks at another window size.",
	"browser_snapshot":         "To read the page open in the browser: its text, links, buttons and fields, with the refs the other browser tools take.",
	"browser_find":             "To find some text on the page in the browser, which takes less than reading all of it.",
	"browser_take_screenshot":  "To see how the page in the browser looks, as a picture. To read the page or act on it, browser_snapshot is better.",
	"browser_click":            "To click a link, a button or anything else on a web page.",
	"browser_hover":            "To point at something on a web page, such as to open a menu or show a tip.",
	"browser_type":             "To type into a field on a web page, such as a search box.",
	"browser_fill_form":        "To fill in several fields of a form on a web page at once.",
	"browser_select_option":    "To pick an option from a dropdown on a web page.",
	"browser_press_key":        "To press a key on a web page, such as Enter to send a search.",
	"browser_drag":             "To drag something on a web page onto something else.",
	"browser_handle_dialog":    "To answer a dialog that a web page opened, such as an alert or a question to confirm.",
	"browser_wait_for":         "To wait until some text shows up on a web page or goes away, or for a few seconds.",
	"browser_console_messages": "To find out why a web page does not work: what it wrote to its console.",
	"browser_network_requests": "To find out why a web page does not work: what it loaded over the network.",
	"browser_network_request":  "To read what came back for one request of browser_network_requests.",
	"browser_emulate_media":    "To see a web page in dark or light mode, or as it would print.",
	"browser_evaluate":         "To run JavaScript on a web page, for what the other browser tools cannot reach.",
	"browser_run_code_unsafe":  "To run a Playwright script, for what the other browser tools cannot do.",
	"browser_file_upload":      "To upload files from this computer to a web page.",
	"browser_drop":             "To drop files or data onto a web page, as if dragged in from outside.",
}

// BrowserState is how the browser of a whale stands.
type BrowserState struct {
	Site string // where it is, empty when it has no page open
	// Held says that the user has it: nothing the whale does gets there.
	Held bool
	// Doing is what the whale does there, or did last when Done. It is empty when
	// there is nothing to tell, as after a call that was not made.
	Doing Doing
	Words string // what the button or link says, of a DoingClick
	Done  bool
	// Changes counts the calls that may have changed the page.
	Changes int64
}

// lap is what the Relay knows about the browser of one whale.
type lap struct {
	// one has room for whoever reads a page and acts on it: what else the whale
	// does at the same time must not change it in between.
	one chan struct{}

	mu   sync.Mutex
	is   BrowserState // but Held
	url  string       // of the page the last call was about
	hold *hold
	// takes is how often the user has had it. It is only added to with mu, and read
	// without it by those a Take waits for.
	takes atomic.Int64
	// stale: the user had the page, and the whale has not looked at it since.
	stale bool
	// secret is the page the whale last left to the user to sign in or to pay, without
	// its fragment. See does not show it.
	secret string
}

// hold is a time the user has the browser.
type hold struct {
	back  chan struct{} // closed when they give it back
	asked bool          // there is a card for that
	taken bool          // they really went there, so only they can end it
}

var (
	errLookAgain = errors.New("The user had this page meanwhile, and it may be another one now. Nothing was done. Call browser_snapshot first, then go on from what you see.")
	errNotNow    = errors.New("The user will not do this now. Nothing was done. Go on without it, or say what you needed it for.")
	errUnread    = errors.New("The app could not read this page, so it could not tell what this would do. Nothing was done. Call browser_snapshot and try it once more.")
	errNoRef     = errors.New("Give the number of the element from browser_snapshot, such as e12, not a selector. Nothing was done.")
	errHeaders   = errors.New("Only response-body can be read of a request: the rest holds what the user is signed in with.")
	errToFile    = errors.New("There is a password, a code or a card number on this page. Leave out filename. Nothing was written.")
	errShows     = errors.New("There is a code or a card number to be seen on this page, so no picture was taken. Use browser_snapshot.")
)

func (r *Relay) lap(whaleID int64) *lap {
	r.mu.Lock()
	defer r.mu.Unlock()
	b := r.laps[whaleID]
	if b == nil {
		b = &lap{one: make(chan struct{}, 1)}
		r.laps[whaleID] = b
	}
	return b
}

// Browser says how the browser of a whale stands.
func (r *Relay) Browser(whaleID int64) BrowserState {
	b := r.lap(whaleID)
	b.mu.Lock()
	defer b.mu.Unlock()
	is := b.is
	is.Held = b.hold != nil
	return is
}

// Take gives the browser of a whale to the user. From here on no call gets
// there, not even one that looks, until GiveBack.
func (r *Relay) Take(whaleID int64) {
	b := r.lap(whaleID)
	b.mu.Lock()
	if b.hold == nil {
		b.lent()
	}
	b.hold.taken = true
	r.cfg.Store.cfg.Browser.Take(whaleID)
	b.mu.Unlock()
	r.moved(whaleID)
}

// lent begins a hold. mu is held.
func (b *lap) lent() {
	b.hold = &hold{back: make(chan struct{})}
	b.takes.Add(1)
}

// GiveBack lets the whale go on. It has to look at the page before it does
// anything there.
func (r *Relay) GiveBack(whaleID int64) {
	b := r.lap(whaleID)
	b.mu.Lock()
	h := b.hold
	b.hold = nil
	if h != nil {
		r.cfg.Store.cfg.Browser.Back(whaleID)
		b.stale = true
		close(h.back)
	}
	b.mu.Unlock()
	r.moved(whaleID)
}

// shut is for when the last page of a whale is gone, and with it whatever the user
// was doing there.
func (r *Relay) shut(whaleID int64) {
	b := r.lap(whaleID)
	b.mu.Lock()
	b.is, b.url = BrowserState{}, ""
	b.mu.Unlock()
	r.GiveBack(whaleID)
}

func (r *Relay) moved(whaleID int64) {
	if r.cfg.Moved != nil {
		r.cfg.Moved(whaleID)
	}
}

// Show brings the browser window of a whale to the front.
func (r *Relay) Show(ctx context.Context, whaleID int64) error {
	return r.cfg.Store.cfg.Browser.Show(ctx, whaleID)
}

// lend has the user do a step, and waits until they say it is done. Meanwhile
// nothing gets to the browser.
func (r *Relay) lend(ctx context.Context, k Call) error {
	b := r.lap(k.WhaleID)
	b.mu.Lock()
	if b.hold == nil {
		b.lent()
	}
	h := b.hold
	if slices.Contains([]Step{StepSignIn, StepPasskey, StepPayment}, k.Page.Step) {
		b.secret = page(b.url)
	}
	first := !h.asked
	h.asked = true
	r.cfg.Store.cfg.Browser.Take(k.WhaleID)
	b.mu.Unlock()
	r.moved(k.WhaleID)
	if !first { // something else this whale does has put up the card
		select {
		case <-h.back:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	answer := make(chan error, 1)
	asking, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() { answer <- r.cfg.Ask(asking, k) }()
	var err error
	select {
	case err = <-answer:
	case <-h.back: // by a button elsewhere
		return nil
	}
	if ctx.Err() == nil {
		// Whatever the user said, they are done with it.
		if b.held(h) {
			r.GiveBack(k.WhaleID)
		}
		return err
	}
	// Nobody waits for it any more. If the user is in the middle of it, it stays
	// theirs.
	b.mu.Lock()
	h.asked = false
	left := b.hold == h && !h.taken
	b.mu.Unlock()
	if left {
		r.GiveBack(k.WhaleID)
	}
	return ctx.Err()
}

func (b *lap) held(h *hold) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.hold == h
}

// ref is how a snapshot numbers an element, in a frame too.
var ref = regexp.MustCompile(`^(f\d+)?e\d+$`)

// refs gives the elements a call is about. Only the numbers of a snapshot count:
// a selector could stand for one thing here and for another one there.
func refs(args json.RawMessage) ([]string, error) {
	var a struct {
		Target, StartTarget, EndTarget *string
		Fields                         []struct{ Target *string }
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, errNoRef
	}
	all := []*string{a.Target, a.StartTarget, a.EndTarget}
	for _, f := range a.Fields {
		all = append(all, f.Target)
	}
	var out []string
	for _, t := range all {
		if t == nil {
			continue
		}
		if !ref.MatchString(*t) {
			return nil, errNoRef
		}
		out = append(out, *t)
	}
	return out, nil
}

// fills are the tools that put something into a field.
var fills = []string{"browser_type", "browser_fill_form", "browser_press_key"}

// site is what an address is shown as.
func site(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Host), "www.")
}

var (
	// i18n: how pages name these fields themselves, in either language
	paying = regexp.MustCompile(`(?i)card.?(no\b|num)|cc.?num|\bcv[cv]2?\b|\bcsc\b|security.?code|卡号|安全码`)
	// i18n: how pages name these fields themselves, in either language
	secret = regexp.MustCompile(`(?i)passw|passcode|\bpwd\b|\botp\b|one.?time|verification.?code|密码|口令|验证码`)
)

// secretStep says whether only the user fills in a field with these attributes,
// and what for.
func secretStep(attrs map[string]string) (Step, bool) {
	if strings.EqualFold(attrs["type"], "password") {
		return StepSignIn, true
	}
	for word := range strings.FieldsSeq(strings.ToLower(attrs["autocomplete"])) {
		switch {
		case word == "cc-name" || word == "cc-type":
		case strings.HasPrefix(word, "cc-"):
			return StepPayment, true
		case word == "current-password", word == "new-password", word == "one-time-code":
			return StepSignIn, true
		}
	}
	for _, name := range []string{"name", "id", "placeholder", "aria-label"} {
		switch text := strings.ReplaceAll(attrs[name], "_", " "); {
		case paying.MatchString(text):
			return StepPayment, true
		case secret.MatchString(text):
			return StepSignIn, true
		}
	}
	return "", false
}

// browse is call for the browser.
func (r *Relay) browse(ctx context.Context, to route, c Connector, p *mcp.CallToolParamsRaw) (res *mcp.CallToolResult, err error) {
	k := Call{WhaleID: to.whale, Connector: c, Tool: p.Name, Args: arguments(p), Seat: new(Seat)}
	b := r.lap(to.whale)
	if p.Name == HandOver {
		return r.stepAside(ctx, to, b, k)
	}
	if err := refuses(p.Name, k.Args); err != nil {
		return nil, err
	}
	if t := c.tool(p.Name); t == nil || t.Tier == Off {
		return nil, errOff
	}
	defer func() {
		if err != nil || res == nil || res.IsError {
			b.does(func(is *BrowserState) { is.Doing, is.Words, is.Done = "", "", false })
			r.moved(to.whale)
		}
	}()
	var said *Page // what the user has agreed to
	for {
		if had, err := r.waitForUser(ctx, b, k); err != nil {
			return nil, err
		} else if had {
			said = nil
		}
		res, need, err := r.attempt(ctx, to, b, k, said)
		if need == nil || err != nil {
			return res, err
		}
		k.Page = need
		if need.Step != "" {
			if err := r.lend(ctx, k); err != nil {
				return nil, orNotNow(ctx, err)
			}
			return r.lookAgain(ctx, to, b)
		}
		if need.Act != ActSite || r.cfg.Agreed == nil || !r.cfg.Agreed(ctx, k) {
			k.Shot = r.picture(ctx, to, b, k)
			if err := r.cfg.Ask(ctx, k); err != nil {
				return nil, err
			}
		}
		said = need
	}
}

// picture is of the page for the card, nil when there can be none, as while the
// page has put up a box. What the box says is on the card.
func (r *Relay) picture(ctx context.Context, to route, b *lap, k Call) []byte {
	about, err := refs(k.Args)
	if err != nil {
		return nil
	}
	select {
	case b.one <- struct{}{}:
		defer func() { <-b.one }()
	case <-ctx.Done():
		return nil
	}
	b.mu.Lock()
	held := b.hold != nil
	b.mu.Unlock()
	if held {
		return nil
	}
	_, l, err := r.reach(ctx, to)
	if err != nil {
		return nil
	}
	shot, _ := r.cfg.Store.cfg.Browser.Picture(ctx, l.session, k.WhaleID, about)
	return shot
}

func orNotNow(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return errNotNow
}

// waitForUser waits until the browser is not with the user. had says that it was.
func (r *Relay) waitForUser(ctx context.Context, b *lap, k Call) (had bool, err error) {
	for {
		b.mu.Lock()
		h, at := b.hold, b.is.Site
		b.mu.Unlock()
		if h == nil {
			return had, nil
		}
		had = true
		k.Page = &Page{Site: at, Step: StepTaken}
		if err := r.lend(ctx, k); err != nil {
			return had, orNotNow(ctx, err)
		}
	}
}

// refuses are the calls that are never made, whatever the user has set.
func refuses(tool string, args json.RawMessage) error {
	switch tool {
	case "browser_navigate", "browser_tabs":
		return leads(Call{Tool: tool, Args: args})
	case "browser_network_request":
	default:
		return nil
	}
	var a struct{ Part string }
	if json.Unmarshal(args, &a) != nil || a.Part != "response-body" {
		return errHeaders
	}
	return nil
}

// stepAside is the tool HandOver.
func (r *Relay) stepAside(ctx context.Context, to route, b *lap, k Call) (*mcp.CallToolResult, error) {
	var a struct {
		For  Step
		What string
	}
	if json.Unmarshal(k.Args, &a) != nil || !slices.Contains([]Step{StepSignIn, StepCaptcha, StepPasskey, StepPayment, StepOther}, a.For) {
		return nil, errors.New(`Say what it is for: "sign_in", "captcha", "passkey", "payment" or "other".`)
	}
	at := r.Browser(to.whale).Site
	if at == "" {
		return nil, errors.New("There is no page open. Open it first with browser_navigate.")
	}
	k.Page = &Page{Site: at, Step: a.For, What: strings.TrimSpace(a.What)}
	if err := r.lend(ctx, k); err != nil {
		return nil, orNotNow(ctx, err)
	}
	return r.lookAgain(ctx, to, b)
}

// lookAgain gives the page the way the user has left it.
func (r *Relay) lookAgain(ctx context.Context, to route, b *lap) (*mcp.CallToolResult, error) {
	res, _, err := r.attempt(ctx, to, b, Call{WhaleID: to.whale, Tool: "browser_snapshot", Args: json.RawMessage("{}")}, nil)
	if err != nil {
		return nil, err
	}
	res.Content = append([]mcp.Content{&mcp.TextContent{Text: "The user has done their part and handed the page back. What you had asked for was not done. This is the page now:"}}, res.Content...)
	return res, nil
}

// attempt makes a call, or says what the user has to agree to first.
func (r *Relay) attempt(ctx context.Context, to route, b *lap, k Call, said *Page) (res *mcp.CallToolResult, need *Page, err error) {
	select {
	case b.one <- struct{}{}:
		defer func() { <-b.one }()
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}
	c, l, err := r.reach(ctx, to)
	if err != nil {
		return nil, nil, fmt.Errorf("The tool was not called: %w", err)
	}
	t := c.tool(k.Tool)
	if t == nil || t.Tier == Off {
		return nil, nil, errOff
	}
	b.mu.Lock()
	held, stale := b.hold != nil, b.stale
	b.mu.Unlock()
	if held {
		return nil, nil, errLookAgain // the user has taken it this very moment
	}
	if said == nil {
		b.does(func(is *BrowserState) { is.Doing, is.Words, is.Done = doings[k.Tool], "", false })
		r.moved(to.whale)
	}
	if need, err = r.weigh(ctx, l, *t, k, said, stale); err != nil {
		return nil, nil, err
	} else if need != nil {
		return nil, need, nil
	}
	if res, err = r.make(ctx, l, k); err != nil {
		return nil, nil, err
	}
	if res, err = r.veil(ctx, l, b, to.whale, k, res); err != nil {
		return nil, nil, err
	}
	for _, path := range r.cfg.Store.cfg.Browser.Saved(to.whale) {
		res.Content = append(res.Content, &mcp.TextContent{Text: "A file this page gave was saved to " + path})
	}
	if k.Tool == "browser_close" { // Playwright only lets go of them
		if err := r.cfg.Store.cfg.Browser.Drop(ctx, to.whale); err != nil {
			return nil, nil, err
		}
	}
	if k.Tool == "browser_snapshot" && !res.IsError {
		b.mu.Lock()
		b.stale = false
		b.mu.Unlock()
	}
	b.does(func(is *BrowserState) {
		is.Done = true
		if is.Doing != DoingRead {
			is.Changes++
		}
	})
	r.moved(to.whale)
	return res, nil, nil
}

// weigh decides about a call by the page it is for.
func (r *Relay) weigh(ctx context.Context, l *line, t Tool, k Call, said *Page, stale bool) (*Page, error) {
	if stale && !t.ReadOnly {
		return nil, errLookAgain
	}
	var need *Page
	writes := toFile(k)
	if t.ReadOnly && !writes {
		need = &Page{Site: r.Browser(k.WhaleID).Site, Act: ActTool}
	} else {
		about, err := refs(k.Args)
		if err != nil {
			return nil, err
		}
		now, err := r.cfg.Store.cfg.Browser.Read(ctx, l.session, k.WhaleID, about)
		if err != nil {
			return nil, errUnread
		}
		if k.Tool == "browser_click" && len(now.Controls) == 1 && slices.Contains([]kind{kindButton, kindLink}, kindOf(now.Controls[0])) {
			r.lap(k.WhaleID).does(func(is *BrowserState) { is.Words = now.Controls[0].Words })
			r.moved(k.WhaleID)
		}
		if now.URL == "" { // a box is in the way
			now.URL = "https://" + r.Browser(k.WhaleID).Site
		}
		if writes {
			if err := now.mayWrite(k); err != nil {
				return nil, err
			}
			need = &Page{Site: site(now.URL), Act: ActUnknown}
		} else {
			if slices.Contains(fills, k.Tool) {
				into := now.Controls
				if now.Focus != nil && len(about) == 0 {
					into = append(into, *now.Focus)
				}
				for _, x := range into {
					if step, yes := secretStep(x.Attrs); yes {
						return &Page{Site: now.where(x), Step: step}, nil
					}
				}
			}
			need = now.asks(k, len(about))
		}
	}
	if need == nil || t.Tier == Direct || said != nil && *said == *need {
		return nil, nil
	}
	return need, nil
}

// toFile says whether a call that only looks leaves a file with what it saw.
func toFile(k Call) bool {
	var a struct{ Filename *string }
	return k.Tool == "browser_take_screenshot" || slices.Contains(lookers, k.Tool) && json.Unmarshal(k.Args, &a) == nil && a.Filename != nil
}

// lookers are the tools that can write down what a page says.
var lookers = []string{"browser_snapshot", "browser_find", "browser_console_messages", "browser_network_requests", "browser_network_request"}

// mayWrite refuses to have a secret put into a file, which nobody could take out
// again.
func (now Reading) mayWrite(k Call) error {
	for _, f := range now.Fields {
		if _, yes := secretStep(f.Attrs); !yes || f.Value == "" {
			continue
		}
		if k.Tool != "browser_take_screenshot" {
			return errToFile
		}
		if f.Shown && !strings.EqualFold(f.Attrs["type"], "password") {
			return errShows
		}
	}
	return nil
}

var (
	pageURL = regexp.MustCompile(`(?m)^- Page URL: (\S+)`)
	filled  = regexp.MustCompile(`(?m)^(\s*- textbox\b.*\]): .*$`)
)

// veil takes out of an answer what the user has typed into fields for passwords,
// codes and cards, and says when there is something to sign in to.
func (r *Relay) veil(ctx context.Context, l *line, b *lap, whaleID int64, k Call, res *mcp.CallToolResult) (*mcp.CallToolResult, error) {
	var texts []*mcp.TextContent
	fields := false
	for _, part := range res.Content {
		part, ok := part.(*mcp.TextContent)
		if !ok {
			continue
		}
		texts = append(texts, part)
		if m := pageURL.FindStringSubmatch(part.Text); m != nil {
			b.mu.Lock()
			was := b.is.Site
			b.is.Site, b.url = site(m[1]), m[1]
			changed := was != b.is.Site
			b.mu.Unlock()
			if changed {
				r.moved(whaleID)
			}
		}
		fields = fields || strings.Contains(part.Text, "textbox")
	}
	if !fields {
		return res, nil
	}
	now, err := r.cfg.Store.cfg.Browser.Read(ctx, l.session, whaleID, nil)
	if err != nil {
		return nil, errUnread // what it says may be a password
	}
	signIn := false
	for _, f := range now.Fields {
		if _, yes := secretStep(f.Attrs); !yes {
			continue
		}
		signIn = signIn || f.Shown && strings.EqualFold(f.Attrs["type"], "password")
		if f.Value == "" {
			continue
		}
		for _, t := range texts {
			t.Text = conceal(t.Text, f.Value)
		}
	}
	if signIn && k.Tool == "browser_snapshot" {
		res.Content = append(res.Content, &mcp.TextContent{Text: "There is a field for a password here. You cannot fill it in. If you have to be signed in to go on, call " + HandOver + " now."})
	}
	return res, nil
}

const concealed = "[only the user sees this]"

// conceal takes a secret out of a text. One that is only a few characters long is
// looked for where it can stand, in a field.
func conceal(text, secret string) string {
	if len([]rune(secret)) >= 4 {
		return strings.ReplaceAll(text, secret, concealed)
	}
	return filled.ReplaceAllStringFunc(text, func(row string) string {
		head := filled.FindStringSubmatch(row)[1]
		if value := strings.Trim(strings.TrimPrefix(row, head+": "), `"'`); value != secret {
			return row
		}
		return head + ": " + concealed
	})
}
