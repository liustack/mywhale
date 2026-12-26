package enginetest

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/liustack/mywhale/page"
)

// Pages opens web pages in name only. What is in the file says what comes of it:
// "broken" has an error, "online" wants the network, "blank" shows nothing,
// "beside" uses a file next to it, "asleep" is not drawn, and "loop" never answers
// and takes all the time there is. A look takes a second.
type Pages struct {
	// Picture is what a page looks like, a small JPEG when it is nil.
	Picture []byte

	mu     sync.Mutex
	opened []string
}

// Opened gives the names of the files that were opened since the last call.
func (p *Pages) Opened() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := p.opened
	p.opened = nil
	return out
}

func (p *Pages) look(ctx context.Context, path string) page.Look {
	p.mu.Lock()
	p.opened = append(p.opened, filepath.Base(path))
	p.mu.Unlock()
	body, err := os.ReadFile(path)
	if err != nil {
		return page.Not(page.WhyUnread)
	}
	info, err := os.Stat(path)
	if err != nil {
		return page.Not(page.WhyUnread)
	}
	has := func(word string) bool { return strings.Contains(string(body), word) }
	took := time.After(time.Second)
	if has("loop") {
		took = nil
	}
	select {
	case <-took:
	case <-ctx.Done():
		return page.Not(page.WhyLate)
	}
	var f page.Findings
	var why page.Why
	if has("broken") {
		f.Error(page.Error{File: filepath.Base(path), Line: 3, Text: "ReferenceError: nope"})
	}
	if has("online") {
		f.Network("https://cdn.test/a.js")
	}
	if has("beside") {
		f.Beside()
	}
	if has("asleep") {
		why = page.WhyStill
	}
	l := page.Look{Verdict: f.Verdict(why, has("blank")), Size: info.Size(), Modified: info.ModTime()}
	if why == "" {
		l.Picture, l.Thumb = p.Picture, []byte("\xff\xd8\xffsmall "+string(body))
		if l.Picture == nil {
			l.Picture = slices.Clone(l.Thumb)
		}
	}
	return l
}
