// Package chrome is the browser of the whales: the Google Chrome or Microsoft Edge
// on this computer, in a window the user sees, with a profile kept for whales. It
// is not the user's own profile, so a whale does not act with every login the user
// has. Playwright moves it, in a version that comes with the app.
package chrome

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/liustack/mywhale/connector"
)

// Config is what a Browser works with.
type Config struct {
	// Dir is a folder for it alone.
	Dir string
	// Front brings the application with this process number to the front. Without it
	// only the tab is brought forward in its window.
	Front func(pid int) error
	// Programs are the browsers to look for, by default Installed.
	Programs []string
	// Desktops is where to look for a Node.js besides the PATH, by default Desktop.
	Desktops []string
	// Getenv is os.Getenv by default. It is asked each time, since the PATH may be
	// known only later.
	Getenv func(string) string
	// Downloads is where files go that pages give. Without it Chrome decides, which
	// is the Downloads folder.
	Downloads string
	// Hidden has no window, for tests.
	Hidden bool
}

// Browser is a connector.Browser: one window with a tab or more for each whale. It
// starts with the first page a whale opens, and stays when dsh and Playwright go.
type Browser struct {
	cfg Config

	starting sync.Mutex // before mu

	mu     sync.Mutex
	script string // of Playwright, once it is unpacked
	hub    *hub   // nil when it does not run
	ended  chan struct{}
	door   *http.Server
	at     string // address of door
	keys   map[string]int64
	held   map[int64]bool     // whales whose tabs the user has
	saved  map[int64][]string // see Saved
	shots  map[*glimpse]bool  // under way
	left   func(whaleID int64)
	closed bool
}

var _ connector.Browser = (*Browser)(nil)

// New gives a Browser. It starts nothing and writes nothing yet. Close ends it.
func New(cfg Config) *Browser {
	if cfg.Programs == nil {
		cfg.Programs = Installed
	}
	if cfg.Desktops == nil {
		cfg.Desktops = []string{Desktop}
	}
	if cfg.Getenv == nil {
		cfg.Getenv = os.Getenv
	}
	return &Browser{cfg: cfg, keys: map[string]int64{}, held: map[int64]bool{}, saved: map[int64][]string{}, shots: map[*glimpse]bool{}}
}

// playwright unpacks it once in a run of the app.
func (b *Browser) playwright() (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.script == "" {
		script, err := unpack(filepath.Join(b.cfg.Dir, "playwright"))
		if err != nil {
			return "", err
		}
		b.script = script
	}
	return b.script, nil
}

// Connect looks for the programs first: Playwright lists its tools all the same
// without a browser, and fails with the first page. For a check, whaleID is 0 and no
// page can be opened.
func (b *Browser) Connect(ctx context.Context, whaleID int64, dir string) (connector.Line, error) {
	if _, err := b.browser(); err != nil {
		return connector.Line{}, err
	}
	n, err := b.node(ctx)
	if err != nil {
		return connector.Line{}, err
	}
	script, err := b.playwright()
	if err != nil {
		return connector.Line{}, err
	}
	address, secret, err := b.admit(whaleID)
	if err != nil {
		return connector.Line{}, err
	}
	conf, err := through(address, secret)
	if err != nil {
		b.revoke(secret)
		return connector.Line{}, err
	}
	cmd := exec.Command(n.program, script, "--config=/dev/fd/3", "--output-dir="+filepath.Join(dir, "files"), "--snapshot-mode=none", "--no-webmcp")
	cmd.Env, cmd.Dir, cmd.ExtraFiles = append(b.env(), n.env...), dir, []*os.File{conf}
	l := connector.Program(cmd)
	end := l.End
	l.End = func() {
		b.revoke(secret)
		end()
		conf.Close()
	}
	return l, nil
}

// through gives the settings with the key in them as a pipe that is read once: every
// program of the user can see the arguments of another, and read its files.
func through(address, secret string) (*os.File, error) {
	conf, err := json.Marshal(map[string]any{"browser": map[string]any{"cdpEndpoint": address, "cdpHeaders": map[string]string{"Authorization": bearer + secret}}})
	if err != nil {
		return nil, err
	}
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer w.Close()
	if _, err := w.Write(conf); err != nil { // it is short enough to wait in the pipe
		r.Close()
		return nil, err
	}
	return r, nil
}

// Closed has fn called when the last tab of a whale is gone, whoever closed it.
func (b *Browser) Closed(fn func(whaleID int64)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.left = fn
}

// Take cuts the Playwright of a whale off, so that nothing the user does in its tabs
// is seen or kept anywhere, until Back. No Glimpse of them is under way after it.
func (b *Browser) Take(whaleID int64) {
	b.mu.Lock()
	b.held[whaleID] = true
	h := b.hub
	var cut []*glimpse
	for g := range b.shots {
		if g.whale == whaleID {
			cut = append(cut, g)
		}
	}
	b.mu.Unlock()
	for _, g := range cut {
		g.end()
		<-g.over
	}
	if h == nil {
		return
	}
	h.mu.Lock()
	g := h.guests[whaleID]
	h.mu.Unlock()
	if g != nil {
		g.hangUp()
		<-g.out
	}
}

// Back lets it in again. It connects by itself with the next call.
func (b *Browser) Back(whaleID int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.held, whaleID)
}

// Saved gives the files pages of a whale have downloaded since the last time.
func (b *Browser) Saved(whaleID int64) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := b.saved[whaleID]
	delete(b.saved, whaleID)
	return out
}

// Drop closes the tabs of a whale.
func (b *Browser) Drop(ctx context.Context, whaleID int64) error {
	b.mu.Lock()
	h := b.hub
	b.mu.Unlock()
	if h == nil {
		return nil
	}
	var errs []error
	for _, id := range h.of(whaleID) {
		errs = append(errs, h.do(ctx, "", "Target.closeTarget", map[string]any{"targetId": id}, nil))
	}
	return errors.Join(errs...)
}

var errNoTab = errors.New("chrome: this whale has no tab open")

// Show brings the newest tab of a whale to the front, and the window with it.
func (b *Browser) Show(ctx context.Context, whaleID int64) error {
	b.mu.Lock()
	h := b.hub
	b.mu.Unlock()
	if h == nil {
		return errGone
	}
	tabs := h.of(whaleID)
	if len(tabs) == 0 {
		return errNoTab
	}
	at := map[string]any{"targetId": tabs[len(tabs)-1]}
	if err := h.do(ctx, "", "Target.activateTarget", at, nil); err != nil {
		return err
	}
	var w struct {
		WindowID int64
		Bounds   struct{ WindowState string }
	}
	if err := h.do(ctx, "", "Browser.getWindowForTarget", at, &w); err != nil {
		return err
	}
	if w.Bounds.WindowState == "minimized" {
		if err := h.do(ctx, "", "Browser.setWindowBounds", map[string]any{"windowId": w.WindowID, "bounds": map[string]string{"windowState": "normal"}}, nil); err != nil {
			return err
		}
	}
	if b.cfg.Front == nil {
		return nil
	}
	return b.cfg.Front(h.pid)
}

// dialog is how Playwright says that the page has put up a box.
var dialog = regexp.MustCompile(`(?m)^- \["(\w+" dialog with message ".*)"\]: can be handled by`)

//go:embed read.js
var readJS string

// Read runs a script of ours next to the page, not in it: Playwright looks things
// up in a world of its own, which scripts of the page do not reach.
func (*Browser) Read(ctx context.Context, s *mcp.ClientSession, _ int64, refs []string) (r connector.Reading, err error) {
	about, err := json.Marshal(append([]string{}, refs...))
	if err != nil {
		return r, err
	}
	text, err := runCode(ctx, s, strings.Replace(readJS, "REFS", string(about), 1))
	if err != nil {
		return r, err
	}
	if m := dialog.FindStringSubmatch(text); m != nil {
		return connector.Reading{Dialog: m[1]}, nil
	}
	_, text, ok := strings.Cut(text, "### Result\n")
	if !ok {
		return r, fmt.Errorf("chrome: the page was not read: %s", strings.TrimSpace(text))
	}
	return r, json.NewDecoder(strings.NewReader(text)).Decode(&r)
}

//go:embed picture.js
var pictureJS string

// Picture takes it without a file: Playwright would leave one where a whale can read
// it.
func (*Browser) Picture(ctx context.Context, s *mcp.ClientSession, _ int64, refs []string) ([]byte, error) {
	about, err := json.Marshal(append([]string{}, refs...))
	if err != nil {
		return nil, err
	}
	text, err := runCode(ctx, s, strings.Replace(pictureJS, "REFS", string(about), 1))
	if err != nil {
		return nil, err
	}
	_, text, ok := strings.Cut(text, "### Result\n")
	if !ok {
		return nil, fmt.Errorf("chrome: no picture was taken: %s", strings.TrimSpace(text))
	}
	var out []byte
	return out, json.NewDecoder(strings.NewReader(text)).Decode(&out)
}

func runCode(ctx context.Context, s *mcp.ClientSession, code string) (string, error) {
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "browser_run_code_unsafe", Arguments: map[string]any{"code": code}})
	if err != nil {
		return "", err
	}
	text := ""
	for _, part := range res.Content {
		if part, ok := part.(*mcp.TextContent); ok {
			text += part.Text
		}
	}
	return text, nil
}
