package connector_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/connector/browsertest"
)

const shop = "https://www.shop.test/buy"

// surfing is a whale with the browser, and a user who answers what it asks.
type surfing struct {
	*relayed
	b      *browsertest.Browser
	s      *mcp.ClientSession
	c      connector.Connector
	asked  []connector.Page
	shots  [][]byte
	agreed []string // the sites the user has said yes to
	held   []string // what a look would have done
	answer func(ctx context.Context, p connector.Page) error
}

func surf(t *testing.T) *surfing {
	t.Helper()
	f := newFixture(t)
	x := &surfing{b: f.web}
	x.b.Put(shop, browsertest.Site{Title: "Shop", Controls: []browsertest.Control{
		{Ref: "e2", Is: "link", Tag: "a", Attrs: map[string]string{"href": "/cart"}, Words: "Cart"},
		{Ref: "e3", Is: "textbox", Tag: "input", Attrs: map[string]string{"type": "email", "name": "mail"}, Words: "Mail"},
		{Ref: "e4", Is: "textbox", Tag: "input", Attrs: map[string]string{"type": "password"}, Words: "Secret"},
		{Ref: "e5", Is: "textbox", Tag: "input", Attrs: map[string]string{"autocomplete": "billing cc-number"}, Words: "Number"},
		{Ref: "e6", Is: "textbox", Tag: "input", Attrs: map[string]string{"name": "sms_verification_code"}, Words: "Code"},
		{Ref: "e7", Is: "button", Tag: "button", Words: "Pay now"},
		{Ref: "e8", Is: "generic", Words: "Something"},
	}})
	c, err := f.s.AddBuiltin(ctx, "browser", true)
	must(t, err)
	x.c = f.check(c.ID)
	if !x.c.Ready() {
		t.Fatalf("the browser is not there: %s", x.c.Problem)
	}
	x.answer = func(context.Context, connector.Page) error { return nil }
	x.relayed = newRelay(t, f, func(cfg *connector.RelayConfig) {
		cfg.Ask = func(ctx context.Context, k connector.Call) error {
			if k.Page == nil {
				t.Errorf("asked about %s without its page", k.Tool)
				return errors.New("no")
			}
			x.asked = append(x.asked, *k.Page)
			x.shots = append(x.shots, k.Shot)
			return x.answer(ctx, *k.Page)
		}
		cfg.Hold = func(_ context.Context, k connector.Call, asks bool) error {
			x.held = append(x.held, fmt.Sprint(k.Tool, " ", asks))
			return nil
		}
		cfg.Agreed = func(_ context.Context, k connector.Call) bool {
			if k.Page.Act != connector.ActSite || k.Shot != nil {
				t.Errorf("may it %+v with a picture %q", k.Page, k.Shot)
			}
			return slices.Contains(x.agreed, k.Page.Site)
		}
	})
	x.s = x.join(blue)
	return x
}

// open has the whale at the shop, with nothing on record yet.
func (x *surfing) open() {
	x.Helper()
	x.does("browser_navigate", map[string]any{"url": shop})
	x.asked = nil
	x.b.Calls()
}

func (x *surfing) does(tool string, args any) string {
	x.Helper()
	text, failed := call(x.T, x.s, tool, args)
	if failed {
		x.Errorf("%s: %s", tool, text)
	}
	return text
}

func (x *surfing) reached(what string, want ...string) {
	x.Helper()
	if got := x.b.Calls(); !slices.Equal(got, want) {
		x.Errorf("%s: the browser got %q, want %q", what, got, want)
	}
}

// It must never happen that a whale types into a field for a password, a code or a
// card, not even with every tool set to be used directly.
func TestAWhaleNeverFillsInASecret(t *testing.T) {
	x := surf(t)
	x.open()
	must(t, x.fixture.s.SetTiers(ctx, x.c.ID, false, connector.Direct))
	for name, c := range map[string]struct {
		tool string
		args map[string]any
		step connector.Step
	}{
		"password":        {"browser_type", map[string]any{"target": "e4", "text": "hunter2"}, connector.StepSignIn},
		"card":            {"browser_type", map[string]any{"target": "e5", "text": "4242"}, connector.StepPayment},
		"code":            {"browser_type", map[string]any{"target": "e6", "text": "123456"}, connector.StepSignIn},
		"one of a form":   {"browser_fill_form", map[string]any{"fields": []any{map[string]any{"target": "e3", "value": "a@b.c"}, map[string]any{"target": "e4", "value": "hunter2"}}}, connector.StepSignIn},
		"key by key, too": {"browser_type", map[string]any{"target": "e4", "text": "h", "slowly": true}, connector.StepSignIn},
	} {
		x.asked = nil
		answer := x.does(c.tool, c.args)
		if len(x.asked) != 1 || x.asked[0] != (connector.Page{Site: "shop.test", Step: c.step}) {
			t.Errorf("%s: asked %+v, want the user to do a %s", name, x.asked, c.step)
		}
		x.reached(name, "1 browser_snapshot {}") // what it reads once the user is done
		if !strings.Contains(answer, "was not done") || !strings.Contains(answer, "Pay now") {
			t.Errorf("%s: the whale reads %q", name, answer)
		}
	}
	x.b.Put(shop, browsertest.Site{Focus: "e4", Controls: []browsertest.Control{{Ref: "e4", Is: "textbox", Tag: "input", Attrs: map[string]string{"type": "password"}}}})
	x.asked = nil
	x.does("browser_press_key", map[string]any{"key": "h"})
	if len(x.asked) != 1 || x.asked[0].Step != connector.StepSignIn {
		t.Errorf("a key into a password: asked %+v", x.asked)
	}
	x.reached("a key into a password", "1 browser_snapshot {}")

	x.answer = func(context.Context, connector.Page) error { return errors.New("The user said no.") }
	if text, failed := call(t, x.s, "browser_type", map[string]any{"target": "e4", "text": "hunter2"}); !failed || !strings.Contains(text, "not do this now") {
		t.Errorf("after a no the whale reads %q", text)
	}
	x.reached("after a no")
	x.b.Unread(true)
	if _, failed := call(t, x.s, "browser_type", map[string]any{"target": "e3", "text": "a@b.c"}); !failed {
		t.Error("typed into a field nothing is known of")
	}
	if _, failed := call(t, x.s, "browser_type", map[string]any{"target": "#password", "text": "x"}); !failed {
		t.Error("typed into whatever a selector stands for")
	}
	x.reached("what cannot be read")
}

// It must never happen that what the user types into such a field gets to the
// whale, as text or in a picture or a file.
func TestAWhaleNeverReadsASecret(t *testing.T) {
	x := surf(t)
	x.open()
	x.b.Fill(shop, "e3", "me@shop.test")
	x.b.Fill(shop, "e4", "hunter2")
	text := x.does("browser_snapshot", nil)
	if strings.Contains(text, "hunter2") || !strings.Contains(text, "me@shop.test") {
		t.Errorf("the whale reads %q", text)
	}
	if !strings.Contains(text, connector.HandOver) {
		t.Errorf("it is not told what to do about a password: %q", text)
	}
	if res, err := x.s.CallTool(ctx, &mcp.CallToolParams{Name: "browser_take_screenshot"}); err != nil || res.IsError {
		t.Errorf("no picture of dots: %+v, %v", res, err)
	}
	x.b.Fill(shop, "e6", "07")
	if text = x.does("browser_snapshot", nil); strings.Contains(text, ": 07") {
		t.Errorf("a short code shows: %q", text)
	}
	x.b.Calls()
	for tool, args := range map[string]map[string]any{
		"browser_take_screenshot": nil,
		"browser_snapshot":        {"filename": "page.yml"},
		"browser_find":            {"text": "Secret", "filename": "found.txt"},
		"browser_network_request": {"index": 1},
	} {
		if text, failed := call(t, x.s, tool, args); !failed {
			t.Errorf("%s %v gives %q", tool, args, text)
		}
	}
	if _, failed := call(t, x.s, "browser_network_request", map[string]any{"index": 1, "part": "request-body"}); !failed {
		t.Error("the body of a request can hold a password")
	}
	x.reached("what could give it away")
	x.b.Unread(true)
	if text, failed := call(t, x.s, "browser_snapshot", nil); !failed || strings.Contains(text, "hunter2") {
		t.Errorf("a page that could not be looked through: %q", text)
	}
}

func TestAWhaleHandsThePageOver(t *testing.T) {
	x := surf(t)
	if got := names(t, x.s); !slices.Contains(got, connector.HandOver) {
		t.Fatalf("tools = %v", got)
	}
	if !slices.Contains(x.forWhale(blue).Tools, "mcp__browser__"+connector.HandOver) {
		t.Error("dsh is not told of the tool")
	}
	if text, failed := call(t, x.s, connector.HandOver, map[string]any{"for": "sign_in"}); !failed || len(x.asked) != 0 {
		t.Errorf("with no page open: %q", text)
	}
	x.open()
	if text, failed := call(t, x.s, connector.HandOver, map[string]any{"for": "fun"}); !failed || len(x.asked) != 0 {
		t.Errorf("for no reason: %q", text)
	}
	x.answer = func(ctx context.Context, p connector.Page) error {
		if got := x.Browser(blue); !got.Held || got.Site != "shop.test" {
			t.Errorf("while the user has it: %+v", got)
		}
		x.reached("while the user has it")
		x.b.Put("https://shop.test/hello", browsertest.Site{Title: "Hello again"})
		x.b.Go(blue, "https://shop.test/hello")
		return nil
	}
	answer := x.does(connector.HandOver, map[string]any{"for": "captcha"})
	if len(x.asked) != 1 || x.asked[0] != (connector.Page{Site: "shop.test", Step: connector.StepCaptcha}) {
		t.Errorf("asked %+v", x.asked)
	}
	if !strings.Contains(answer, "Hello again") {
		t.Errorf("the whale does not see the page as it is now: %q", answer)
	}
	if x.Browser(blue).Held {
		t.Error("still with the user")
	}
}

// It must never happen that a whale that only looks gets to the browser, where the
// user is signed in, or asks them to do something there.
func TestALookGetsToNoPage(t *testing.T) {
	x := surf(t)
	x.open()
	s, err := x.dialAs(blue, strconv.FormatInt(blue, 10)+looking)
	must(t, err)
	defer s.Close()
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"browser_navigate", map[string]any{"url": shop}},
		{"browser_snapshot", nil},
		{"browser_click", map[string]any{"element": "Pay now", "ref": "e7"}},
		{connector.HandOver, map[string]any{"for": "sign_in"}},
	} {
		if text, failed := call(t, s, c.tool, c.args); failed || !strings.HasPrefix(text, "Not done") {
			t.Errorf("%s: %q", c.tool, text)
		}
	}
	x.reached("in a look")
	if len(x.asked) != 0 || x.Browser(blue).Held {
		t.Errorf("the user is asked %+v", x.asked)
	}
	if want := []string{"browser_navigate false", "browser_snapshot false", "browser_click true", connector.HandOver + " true"}; !slices.Equal(x.held, want) {
		t.Errorf("held %q, want %q", x.held, want)
	}
	if text, failed := call(t, s, "browser_evaluate", map[string]any{"function": "x"}); !failed {
		t.Errorf("one that is off: %q", text)
	}
}

// It must never happen that a call gets to the browser while the user has it, or
// that the whale goes on without another look.
func TestNothingGetsToABrowserTheUserHas(t *testing.T) {
	x := surf(t)
	x.open()
	x.Take(blue)
	asked := make(chan connector.Page, 1)
	x.answer = func(ctx context.Context, p connector.Page) error {
		asked <- p
		<-ctx.Done()
		return ctx.Err()
	}
	type said struct {
		text   string
		failed bool
	}
	answers := make(chan said, 2)
	for _, tool := range []string{"browser_take_screenshot", "browser_snapshot"} {
		go func() {
			res, err := x.s.CallTool(ctx, &mcp.CallToolParams{Name: tool})
			if err != nil {
				answers <- said{err.Error(), true}
				return
			}
			answers <- said{res.Content[0].(*mcp.TextContent).Text, res.IsError}
		}()
	}
	if p := <-asked; p != (connector.Page{Site: "shop.test", Step: connector.StepTaken}) {
		t.Errorf("asked %+v", p)
	}
	time.Sleep(50 * time.Millisecond)
	x.reached("while the user has it")
	if !x.b.Held(blue) {
		t.Error("Playwright is still connected to the page")
	}
	select {
	case p := <-asked:
		t.Errorf("a second card %+v", p)
	default:
	}
	x.GiveBack(blue)
	for range 2 {
		if got := <-answers; got.failed {
			t.Errorf("after it came back: %q", got.text)
		}
	}
	x.b.Calls()
	if x.b.Held(blue) {
		t.Error("it stays cut off")
	}

	x.answer = func(context.Context, connector.Page) error { return nil }
	x.Take(blue)
	x.GiveBack(blue)
	if text, failed := call(t, x.s, "browser_click", map[string]any{"target": "e7"}); !failed || !strings.Contains(text, "browser_snapshot") {
		t.Errorf("a click without another look: %q", text)
	}
	x.reached("without another look")
	x.does("browser_snapshot", nil)
	x.does("browser_click", map[string]any{"target": "e7"})
	x.reached("after a look", "1 browser_snapshot {}", `1 browser_click {"target":"e7"}`)
}

// The whale is stopped while the user is signing in. The page stays theirs.
func TestABrowserInUseStaysWithTheUser(t *testing.T) {
	x := surf(t)
	x.open()
	for _, went := range []bool{false, true} {
		off, cancel := context.WithCancel(ctx)
		x.answer = func(ctx context.Context, _ connector.Page) error {
			if went {
				x.Take(blue) // the button on the card
			}
			cancel()
			<-ctx.Done()
			return ctx.Err()
		}
		if _, err := x.s.CallTool(off, &mcp.CallToolParams{Name: connector.HandOver, Arguments: map[string]any{"for": "sign_in"}}); err == nil {
			t.Error("a call that was called off came back")
		}
		for deadline := time.Now().Add(2 * time.Second); x.Browser(blue).Held != went; time.Sleep(5 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("went there: %v, held: %v", went, x.Browser(blue).Held)
			}
		}
	}
}

// Closing the window ends it: there is nothing left to give back.
func TestTheUserClosesTheWindow(t *testing.T) {
	x := surf(t)
	x.open()
	x.Take(blue)
	x.b.Leave(blue)
	if got := x.Browser(blue); got != (connector.BrowserState{}) || x.b.Held(blue) {
		t.Errorf("the browser is %+v", got)
	}
}

func TestAWhaleClosesItsPages(t *testing.T) {
	x := surf(t)
	x.open()
	x.does("browser_close", nil)
	if got := x.Browser(blue); got.Site != "" {
		t.Errorf("the browser is %+v", got)
	}
}

// dsh comes and goes, the window stays with whoever has it.
func TestTheUserKeepsTheBrowserWhenDshRestarts(t *testing.T) {
	x := surf(t)
	x.open()
	x.Take(blue)
	x.HangUp()
	if got := x.Browser(blue); got.Site != "shop.test" || !got.Held {
		t.Errorf("the browser is %+v", got)
	}
}

func TestAWhaleHearsOfAFileAPageGave(t *testing.T) {
	x := surf(t)
	x.open()
	x.b.Load(blue, "/Users/me/Downloads/invoice.pdf")
	if text := x.does("browser_snapshot", nil); !strings.Contains(text, "/Users/me/Downloads/invoice.pdf") {
		t.Errorf("it reads %q", text)
	}
	if text := x.does("browser_snapshot", nil); strings.Contains(text, "invoice.pdf") {
		t.Error("it is told twice")
	}
}

func TestShowingTheWindow(t *testing.T) {
	x := surf(t)
	x.open()
	must(t, x.Show(ctx, blue))
	if got := x.b.Shown(); !slices.Equal(got, []int64{blue}) {
		t.Errorf("shown %v", got)
	}
}

// see has the user look at the whale's page from the app, and says what it took.
func (x *surfing) see(what, want string) {
	x.Helper()
	got, err := x.See(ctx, blue)
	if err != nil || string(got) != want {
		x.Errorf("%s: the picture is %q, %v, want %q", what, got, err, want)
	}
	if took := x.b.Seen(); (len(took) == 0) != (want == "") {
		x.Errorf("%s: took %q", what, took)
	}
}

const garden = "https://garden.test/beds"

// It must never happen that a picture is taken while the user has the page, or that
// one gets out that was on its way when they took it.
func TestNobodyLooksWhileTheUserHasThePage(t *testing.T) {
	x := surf(t)
	x.b.Put(garden, browsertest.Site{Title: "Beds"})
	x.see("before there is a page", "")
	x.does("browser_navigate", map[string]any{"url": garden})
	x.see("while the whale works", "glimpse of "+garden)
	x.Take(blue)
	x.see("while the user has it", "")
	x.GiveBack(blue)
	x.see("before the whale has looked again", "")
	x.does("browser_snapshot", nil)
	x.see("after that", "glimpse of "+garden)

	// Taking it waits for whoever looks, and looking must not wait for that.
	for what, then := range map[string]func(){"taken over meanwhile": func() {}, "and given back": func() { x.GiveBack(blue) }} {
		taken := make(chan struct{})
		x.b.Blink(func() {
			go func() { x.Take(blue); then(); close(taken) }()
			for !x.b.Held(blue) {
				time.Sleep(time.Millisecond)
			}
		})
		came := make(chan string, 1)
		go func() {
			got, err := x.See(ctx, blue)
			came <- fmt.Sprintf("%q %v", got, err)
		}()
		select {
		case got := <-came:
			if got != `"" <nil>` {
				t.Errorf("%s: %s", what, got)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: they wait for each other", what)
		}
		<-taken
		x.GiveBack(blue)
		x.does("browser_snapshot", nil)
	}
}

// It must never happen that a picture is taken of a page to sign in or to pay.
func TestNobodyLooksAtAPageToSignInOrToPay(t *testing.T) {
	x := surf(t)
	field := func(attrs map[string]string, hidden bool) browsertest.Site {
		return browsertest.Site{Controls: []browsertest.Control{{Ref: "e2", Is: "textbox", Tag: "input", Attrs: attrs, Hidden: hidden}}}
	}
	open := func(s browsertest.Site) {
		x.b.Put(garden, s)
		x.does("browser_navigate", map[string]any{"url": garden})
	}
	for name, s := range map[string]browsertest.Site{
		"a password": field(map[string]string{"type": "password"}, false),
		"a card":     field(map[string]string{"autocomplete": "cc-number"}, false),
		"a code":     field(map[string]string{"name": "otp"}, false),
	} {
		open(s)
		x.see(name, "")
	}
	open(field(map[string]string{"type": "password"}, true))
	x.see("a password nobody sees", "glimpse of "+garden)
	open(field(map[string]string{"name": "q"}, false))
	x.see("a search", "glimpse of "+garden)

	// The page turns into one while the picture is taken.
	x.b.Blink(func() { x.b.Put(garden, field(map[string]string{"type": "password"}, false)) })
	if got, err := x.See(ctx, blue); err != nil || got != nil {
		t.Errorf("it turned meanwhile: %q, %v", got, err)
	}
	x.b.Blink(nil)
	x.b.Seen()
	open(browsertest.Site{})
	x.b.Unread(true)
	if got, err := x.See(ctx, blue); err == nil || got != nil || len(x.b.Seen()) != 0 {
		t.Errorf("a page nobody can read: %q, %v", got, err)
	}
	x.b.Unread(false)

	// What the whale handed over for that stays out of sight, though nothing on the
	// page tells.
	for _, step := range []string{"sign_in", "passkey", "payment"} {
		here, next := "https://garden.test/"+step, "https://garden.test/after-"+step
		for _, address := range []string{here, here + "#two", next} {
			x.b.Put(address, browsertest.Site{})
		}
		x.does("browser_navigate", map[string]any{"url": here})
		x.see("before it was handed over", "glimpse of "+here)
		x.does("browser_hand_over", map[string]any{"for": step})
		x.see("after a "+step, "")
		x.does("browser_navigate", map[string]any{"url": here + "#two"})
		x.see("the same page after a "+step, "")
		x.does("browser_navigate", map[string]any{"url": next})
		x.see("the next page after a "+step, "glimpse of "+next)
	}
}

// What the whale does is told as it does it, in what the page says and never in what
// is typed.
func TestTheStepOfAWhaleIsTold(t *testing.T) {
	x := surf(t)
	at := func(what string, want connector.BrowserState) {
		t.Helper()
		got := x.Browser(blue)
		if got.Changes = 0; got != want {
			t.Errorf("%s: %+v, want %+v", what, got, want)
		}
	}
	x.does("browser_navigate", map[string]any{"url": shop})
	at("opened", connector.BrowserState{Site: "shop.test", Doing: connector.DoingOpen, Done: true})
	x.does("browser_snapshot", nil)
	at("read", connector.BrowserState{Site: "shop.test", Doing: connector.DoingRead, Done: true})
	x.answer = func(_ context.Context, p connector.Page) error {
		if p.Act == connector.ActClick {
			at("asked", connector.BrowserState{Site: "shop.test", Doing: connector.DoingClick, Words: "Pay now"})
		}
		return nil
	}
	was := x.Browser(blue).Changes
	x.does("browser_click", map[string]any{"element": "a harmless box", "target": "e7"})
	at("clicked", connector.BrowserState{Site: "shop.test", Doing: connector.DoingClick, Words: "Pay now", Done: true})
	if now := x.Browser(blue).Changes; now != was+1 {
		t.Errorf("%d changes, want one more than %d", now, was)
	}
	x.does("browser_type", map[string]any{"target": "e3", "text": "me@home.test"})
	at("typed", connector.BrowserState{Site: "shop.test", Doing: connector.DoingType, Done: true})
	x.answer = func(context.Context, connector.Page) error { return errors.New("The user said no.") }
	call(t, x.s, "browser_click", map[string]any{"target": "e8"})
	at("not allowed", connector.BrowserState{Site: "shop.test"})
}

// The browser is loaded when it is needed. Until then the model sees no more of a
// tool than the first line of what it says, so that line tells when to reach for
// it, and what Playwright says comes after.
func TestTheBrowserIsLoadedWhenItIsNeeded(t *testing.T) {
	x := surf(t)
	set := x.forWhale(blue)
	if len(set.Rows) != 1 || set.Rows[0].Config.ToolLoading != "on-demand" {
		t.Fatalf("rows = %+v", set.Rows)
	}
	for _, name := range []string{"browser_evaluate", "browser_run_code_unsafe", "browser_file_upload", "browser_drop"} {
		must(t, x.fixture.s.SetTier(ctx, x.c.ID, name, connector.Ask))
	}
	n := 0
	for tool, err := range x.s.Tools(ctx, nil) {
		must(t, err)
		n++
		first, rest, _ := strings.Cut(tool.Description, "\n")
		if first == "" || len([]rune(first)) > 160 || strings.HasPrefix(first, "Does ") {
			t.Errorf("%s begins with %q", tool.Name, first)
		}
		if tool.Name != connector.HandOver && rest != "Does "+tool.Name {
			t.Errorf("%s then says %q", tool.Name, rest)
		}
	}
	if n != 26 {
		t.Errorf("%d tools", n)
	}
}
