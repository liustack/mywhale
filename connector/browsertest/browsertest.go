// Package browsertest stands in for the browser whales use: a few pages with
// controls on them, and the tools of Playwright by their real names. What the
// tools answer is written the way Playwright 0.0.88 writes it.
package browsertest

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/liustack/mywhale/connector"
)

// Control is something on a page. Its number is that of a snapshot, such as e3.
type Control struct {
	Ref   string
	Is    string // as a snapshot calls it, such as textbox or button
	Tag   string // empty for one nothing is known of
	Attrs map[string]string
	Words string
	Value string
	Frame string // address of the document it is in, when that is another one
	// Hidden is for one that is there and that the user does not see.
	Hidden bool
}

// Site is a page.
type Site struct {
	Title    string
	Controls []Control
	Dialog   string // a box it has put up, such as `confirm" dialog with message "Sure?`
	Focus    string // the Ref of what takes the keys
	Shot     []byte // its picture, some words when nil
}

// Browser is a connector.Browser. The zero value has no pages.
type Browser struct {
	mu      sync.Mutex
	pages   map[string]*Site
	at      map[int64]string // the address each whale has open
	calls   []string
	shown   []int64
	missing error
	hung    bool
	unread  bool
	held    map[int64]bool
	left    func(int64)
	saved   map[int64][]string
	seen    []string
	blink   func()
	looks   map[chan struct{}]int64 // each Glimpse under way, and whose page it is of
}

// Put sets up a page, or changes one.
func (b *Browser) Put(address string, s Site) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.pages == nil {
		b.pages = map[string]*Site{}
	}
	b.pages[address] = &s
}

// Go has the user turn to another page in the window of a whale.
func (b *Browser) Go(whaleID int64, address string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.open(whaleID, address)
}

func (b *Browser) open(whaleID int64, address string) {
	if b.at == nil {
		b.at = map[int64]string{}
	}
	b.at[whaleID] = address
}

// Fill has the user type into a field.
func (b *Browser) Fill(address, ref, value string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i, c := range b.pages[address].Controls {
		if c.Ref == ref {
			b.pages[address].Controls[i].Value = value
		}
	}
}

// Focus has a control take the keys, or none.
func (b *Browser) Focus(address, ref string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pages[address].Focus = ref
}

// Rename has a page change what a control says.
func (b *Browser) Rename(address, ref, words string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i, c := range b.pages[address].Controls {
		if c.Ref == ref {
			b.pages[address].Controls[i].Words = words
		}
	}
}

// Miss has nothing connect, for this reason. Nil ends it.
func (b *Browser) Miss(why error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.missing = why
}

// Hang has whatever connects wait without an end.
func (b *Browser) Hang(on bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.hung = on
}

// Unread has no page be read, as one that hangs.
func (b *Browser) Unread(on bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.unread = on
}

// Calls gives what reached the browser since the last time, such as
// `1 browser_click {"target":"e1"}`.
func (b *Browser) Calls() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := b.calls
	b.calls = nil
	return out
}

// Shown gives the whales whose window was brought to the front, in order.
func (b *Browser) Shown() []int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.shown)
}

func (b *Browser) page(whaleID int64) (string, *Site) {
	at := b.at[whaleID]
	return at, b.pages[at]
}

// tools are those of Playwright, and whether they only look.
var tools = map[string]bool{
	"browser_navigate": false, "browser_navigate_back": false, "browser_tabs": false, "browser_close": false, "browser_resize": false, "browser_hover": false,
	"browser_click": false, "browser_type": false, "browser_fill_form": false, "browser_select_option": false, "browser_press_key": false, "browser_drag": false,
	"browser_handle_dialog": false, "browser_drop": false, "browser_file_upload": false, "browser_evaluate": false, "browser_run_code_unsafe": false, "browser_emulate_media": false,
	"browser_snapshot": true, "browser_take_screenshot": true, "browser_find": true, "browser_console_messages": true, "browser_network_requests": true,
	"browser_network_request": true, "browser_wait_for": true,
}

// Connect implements connector.Browser.
func (b *Browser) Connect(ctx context.Context, whaleID int64, _ string) (connector.Line, error) {
	b.mu.Lock()
	if b.hung {
		b.mu.Unlock()
		<-ctx.Done()
		return connector.Line{}, ctx.Err()
	}
	defer b.mu.Unlock()
	if b.missing != nil {
		return connector.Line{}, b.missing
	}
	srv := mcp.NewServer(&mcp.Implementation{Name: "Playwright", Version: "test"}, nil)
	for name, looks := range tools {
		srv.AddTool(&mcp.Tool{Name: name, Description: "Does " + name, InputSchema: map[string]any{"type": "object"}, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: looks}},
			func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return b.call(whaleID, name, req.Params.Arguments), nil
			})
	}
	here, there := mcp.NewInMemoryTransports()
	living, cancel := context.WithCancel(context.Background())
	s, err := srv.Connect(living, there, nil)
	if err != nil {
		cancel()
		return connector.Line{}, err
	}
	return connector.Line{Transport: here, End: func() { s.Close(); cancel() }}, nil
}

func (b *Browser) call(whaleID int64, tool string, args json.RawMessage) *mcp.CallToolResult {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls = append(b.calls, fmt.Sprintf("%d %s %s", whaleID, tool, args))
	if b.held[whaleID] {
		return failed("### Error\nError: Target page, context or browser has been closed")
	}
	var a struct{ URL, Target, Text string }
	json.Unmarshal(args, &a)
	if tool == "browser_navigate" {
		b.open(whaleID, a.URL)
	}
	at, s := b.page(whaleID)
	if s == nil {
		return failed("### Error\nError: No open tabs. Navigate to a URL to create one.")
	}
	if s.Dialog != "" && tool != "browser_handle_dialog" {
		return failed("### Error\nError: Tool \"" + tool + "\" does not handle the modal state.\n### Modal state\n- [\"" + s.Dialog + "\"]: can be handled by browser_handle_dialog")
	}
	var text strings.Builder
	fmt.Fprintf(&text, "### Page\n- Page URL: %s\n- Page Title: %s\n", at, s.Title)
	switch tool {
	case "browser_handle_dialog":
		s.Dialog = ""
	case "browser_type":
		for i := range s.Controls {
			if s.Controls[i].Ref == a.Target {
				s.Controls[i].Value = a.Text
			}
		}
	case "browser_take_screenshot":
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text.String()}, &mcp.ImageContent{MIMEType: "image/jpeg", Data: []byte("picture of " + at)}}}
	case "browser_snapshot":
		text.WriteString("### Snapshot r1\n```yaml\n- generic [active] [ref=e1]:\n")
		for _, c := range s.Controls {
			fmt.Fprintf(&text, "  - %s %q [ref=%s]", c.Is, c.Words, c.Ref)
			if c.Value != "" {
				fmt.Fprintf(&text, ": %s", c.Value)
			}
			text.WriteString("\n")
		}
		text.WriteString("```")
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text.String()}}}
}

func failed(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

// Read implements connector.Browser.
func (b *Browser) Read(_ context.Context, _ *mcp.ClientSession, whaleID int64, refs []string) (connector.Reading, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	at, s := b.page(whaleID)
	if s == nil || b.unread {
		return connector.Reading{}, errors.New("no answer from the page")
	}
	if s.Dialog != "" {
		return connector.Reading{Dialog: s.Dialog}, nil
	}
	r := connector.Reading{URL: at}
	about := func(ref string) connector.Control {
		i := slices.IndexFunc(s.Controls, func(c Control) bool { return c.Ref == ref })
		if i < 0 {
			return connector.Control{}
		}
		c := s.Controls[i]
		return connector.Control{Tag: c.Tag, Attrs: c.Attrs, Words: c.Words, Frame: cmp.Or(c.Frame, at)}
	}
	for _, ref := range refs {
		r.Controls = append(r.Controls, about(ref))
	}
	if s.Focus != "" {
		c := about(s.Focus)
		r.Focus = &c
	}
	r.Fields = s.fields(true)
	return r, nil
}

// Picture implements connector.Browser.
func (b *Browser) Picture(_ context.Context, _ *mcp.ClientSession, whaleID int64, refs []string) ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	at, s := b.page(whaleID)
	if s == nil || s.Dialog != "" {
		return nil, errors.New("no picture")
	}
	if s.Shot != nil {
		return s.Shot, nil
	}
	return []byte(strings.TrimSpace("picture of " + at + " " + strings.Join(refs, " "))), nil
}

// Glimpse implements connector.Browser.
func (b *Browser) Glimpse(_ context.Context, whaleID int64, address string, may func(connector.Reading) bool) ([]byte, error) {
	b.mu.Lock()
	if b.held[whaleID] {
		b.mu.Unlock()
		return nil, errors.New("the user has it")
	}
	over := make(chan struct{})
	if b.looks == nil {
		b.looks = map[chan struct{}]int64{}
	}
	b.looks[over] = whaleID
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		delete(b.looks, over)
		b.mu.Unlock()
		close(over)
	}()
	read := func() (now connector.Reading, shot []byte, err error) {
		b.mu.Lock()
		defer b.mu.Unlock()
		at, s := b.page(whaleID)
		if s == nil || b.unread || s.Dialog != "" {
			return now, nil, errors.New("no answer from the page")
		}
		if shot = s.Shot; shot == nil {
			shot = []byte("glimpse of " + at)
		}
		return connector.Reading{URL: at, Fields: s.fields(false)}, shot, nil
	}
	now, shot, err := read()
	if err != nil || !may(now) {
		return nil, err
	}
	b.mu.Lock()
	b.seen = append(b.seen, fmt.Sprintf("%d %s", whaleID, now.URL))
	blink := b.blink
	b.mu.Unlock()
	if blink != nil {
		blink()
	}
	// It may be asked while the user is taking the page, as it is when it was read a
	// moment before.
	if now, _, err = read(); err != nil || !may(now) {
		return nil, err
	}
	return shot, nil
}

func (s *Site) fields(values bool) (out []connector.Field) {
	for _, c := range s.Controls {
		if c.Tag != "input" {
			continue
		}
		f := connector.Field{Attrs: c.Attrs, Shown: !c.Hidden}
		if values {
			f.Value = c.Value
		}
		out = append(out, f)
	}
	return out
}

// Seen gives what Glimpse took since the last time, such as "1 https://shop.test/".
func (b *Browser) Seen() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := b.seen
	b.seen = nil
	return out
}

// Blink has fn called while a Glimpse is taken. Nil ends it. A Take in it has to run
// beside it, since that waits for the Glimpse.
func (b *Browser) Blink(fn func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.blink = fn
}

// Show implements connector.Browser.
func (b *Browser) Show(_ context.Context, whaleID int64) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.shown = append(b.shown, whaleID)
	return nil
}

// Take implements connector.Browser. A call that gets here meanwhile fails loudly.
func (b *Browser) Take(whaleID int64) {
	b.mu.Lock()
	if b.held == nil {
		b.held = map[int64]bool{}
	}
	b.held[whaleID] = true
	var wait []chan struct{}
	for over, of := range b.looks {
		if of == whaleID {
			wait = append(wait, over)
		}
	}
	b.mu.Unlock()
	for _, over := range wait {
		<-over
	}
}

// Back implements connector.Browser.
func (b *Browser) Back(whaleID int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.held, whaleID)
}

// Held says whether the pages of a whale are cut off from it.
func (b *Browser) Held(whaleID int64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.held[whaleID]
}

// Closed implements connector.Browser.
func (b *Browser) Closed(fn func(whaleID int64)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.left = fn
}

// Leave has the user close the window of a whale.
func (b *Browser) Leave(whaleID int64) {
	b.mu.Lock()
	delete(b.at, whaleID)
	fn := b.left
	b.mu.Unlock()
	fn(whaleID)
}

// Drop implements connector.Browser.
func (b *Browser) Drop(_ context.Context, whaleID int64) error { b.Leave(whaleID); return nil }

// Load has a page of a whale give a file.
func (b *Browser) Load(whaleID int64, path string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.saved == nil {
		b.saved = map[int64][]string{}
	}
	b.saved[whaleID] = append(b.saved[whaleID], path)
}

// Saved implements connector.Browser.
func (b *Browser) Saved(whaleID int64) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := b.saved[whaleID]
	delete(b.saved, whaleID)
	return out
}
