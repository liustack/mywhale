// Package chrome is the browser of the whales: the Google Chrome or Microsoft Edge
// on this computer, in a window the user sees, with a profile kept for whales. It
// is not the user's own profile, so a whale does not act with every login the user
// has. Playwright moves it, in a version that comes with the app.
package chrome

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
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
	// Programs are the browsers to look for, by default Installed.
	Programs []string
	// Desktops is where to look for a Node.js besides the PATH, by default Desktop.
	Desktops []string
	// Getenv is os.Getenv by default. It is asked each time, since the PATH may be
	// known only later.
	Getenv func(string) string
	// Hidden has no window, for tests.
	Hidden bool
}

// Browser is a connector.Browser.
type Browser struct {
	cfg Config

	mu     sync.Mutex
	script string // of Playwright, once it is unpacked
}

var _ connector.Browser = (*Browser)(nil)

// New gives a Browser. It starts nothing and writes nothing yet.
func New(cfg Config) *Browser {
	if cfg.Programs == nil {
		cfg.Programs = Installed
	}
	if cfg.Desktops == nil {
		cfg.Desktops = []string{Desktop}
	}
	if cfg.Getenv == nil {
		cfg.Getenv = getenv
	}
	return &Browser{cfg: cfg}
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
// without a browser, and fails with the first page.
func (b *Browser) Connect(ctx context.Context, _ int64, dir string) (connector.Line, error) {
	program, err := b.browser()
	if err != nil {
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
	args := []string{script, "--executable-path=" + program, "--user-data-dir=" + filepath.Join(dir, "profile"), "--output-dir=" + filepath.Join(dir, "files"), "--snapshot-mode=none"}
	if b.cfg.Hidden {
		args = append(args, "--headless")
	}
	cmd := exec.Command(n.program, args...)
	cmd.Env, cmd.Dir = append(b.env(), n.env...), dir
	return connector.Program(cmd), nil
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

func (*Browser) Show(ctx context.Context, s *mcp.ClientSession, _ int64) error {
	text, err := runCode(ctx, s, "async page => { await page.bringToFront(); return true }")
	if err == nil && !strings.HasPrefix(text, "### Result\n") {
		err = fmt.Errorf("chrome: the window did not come: %s", strings.TrimSpace(text))
	}
	return err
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
