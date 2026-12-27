package connector

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// chrome is the Browser there is on this computer.
type chrome struct {
	s    *Store
	more []string // arguments
}

// Connect looks for the program first: the server lists its tools all the same
// without it, and fails with the first page.
func (c chrome) Connect(_ context.Context, _ int64, dir string) (Line, error) {
	if _, err := os.Stat(c.s.cfg.Chrome); errors.Is(err, fs.ErrNotExist) {
		return Line{}, errors.New(NoChrome)
	} else if err != nil {
		return Line{}, err
	}
	d := browser().Definition
	d.Args = append(d.Args, c.more...)
	cmd, err := c.s.command(d, dir)
	if err != nil {
		return Line{}, err
	}
	return Program(cmd), nil
}

// dialog is how Playwright says that the page has put up a box.
var dialog = regexp.MustCompile(`(?m)^- \["(\w+" dialog with message ".*)"\]: can be handled by`)

//go:embed read.js
var readJS string

// Read runs a script of ours next to the page, not in it: Playwright looks things
// up in a world of its own, which scripts of the page do not reach.
func (chrome) Read(ctx context.Context, s *mcp.ClientSession, _ int64, refs []string) (r Reading, err error) {
	about, err := json.Marshal(append([]string{}, refs...))
	if err != nil {
		return r, err
	}
	text, err := runCode(ctx, s, strings.Replace(readJS, "REFS", string(about), 1))
	if err != nil {
		return r, err
	}
	if m := dialog.FindStringSubmatch(text); m != nil {
		return Reading{Dialog: m[1]}, nil
	}
	_, text, ok := strings.Cut(text, "### Result\n")
	if !ok {
		return r, fmt.Errorf("connector: the page was not read: %s", tidy(text))
	}
	return r, json.NewDecoder(strings.NewReader(text)).Decode(&r)
}

func (chrome) Show(ctx context.Context, s *mcp.ClientSession, _ int64) error {
	text, err := runCode(ctx, s, "async page => { await page.bringToFront(); return true }")
	if err == nil && !strings.HasPrefix(text, "### Result\n") {
		err = fmt.Errorf("connector: the window did not come: %s", tidy(text))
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
