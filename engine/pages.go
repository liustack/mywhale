package engine

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/liustack/mywhale/page"
	"github.com/liustack/mywhale/task"
	"github.com/liustack/mywhale/tools"
)

type (
	// PageLook is what came of opening a web page a whale made.
	PageLook = page.Look
	// PageState says whether a page works. See PageUnseen.
	PageState = page.State
)

const (
	PageGood   = page.Good
	PageFaulty = page.Faulty
	PageUnseen = page.Unseen // not known, see PageLook.Why
)

// pagesTime is how long all the web pages of one call have together. dsh waits 60
// seconds for a tool. What does not get its turn is not seen.
const pagesTime = 30 * time.Second

// PageLook gives the last look at a web page of a whale, for as long as the file
// is what was looked at. Thumb is the picture for its card. ok is false when there
// was no look at the file as it is now.
func (e *Engine) PageLook(ctx context.Context, whaleID int64, path string) (l PageLook, ok bool, err error) {
	real, info, err := pageAt(path)
	if err != nil {
		return PageLook{}, false, nil // it is gone, and what was seen of it with it
	}
	return e.pages.Find(ctx, whaleID, real, info.Size(), info.ModTime())
}

// LookAgain looks at a web page of a whale once more, as when the last look did
// not come off. What comes of it counts from now on, also for the long tasks that
// were left at TaskClaimed for nothing but that. It takes seconds.
func (e *Engine) LookAgain(ctx context.Context, whaleID int64, path string) (PageLook, error) {
	ctx, cancel := context.WithTimeout(ctx, pagesTime)
	defer cancel()
	l, err := e.see(ctx, whaleID, path)
	if err != nil || l.State == page.Unseen {
		return l, err
	}
	real, _, err := pageAt(path)
	if err != nil {
		return l, nil
	}
	claimed, err := e.tasks.ByWhale(ctx, whaleID, task.Claimed)
	if err != nil {
		return l, err
	}
	for _, k := range claimed {
		for _, ev := range k.Evidence {
			if ev.Reason != task.ReasonPageNotSeen {
				continue
			}
			if at, _, err := pageAt(inFolder(ev.Path, k.WorkDir)); err != nil || at != real {
				continue
			}
			_, changed, err := e.tasks.SeeAgain(e.ctx, k.ID, ev.Path, *seenOf(l))
			if err != nil {
				return l, err
			}
			if changed {
				if err := e.tellTask(k.ID); err != nil {
					return l, err
				}
			}
		}
	}
	return l, nil
}

// missed is a page that did not get its turn. While the user has a page open none
// does, and he may leave one open for as long as he likes.
type missed struct {
	whale int64
	path  string
}

type misses struct {
	mu  sync.Mutex
	all map[missed]bool
}

func (m *misses) note(p missed, late bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !late {
		delete(m.all, p)
		return
	}
	if m.all == nil {
		m.all = map[missed]bool{}
	}
	m.all[p] = true
}

func (m *misses) take() []missed {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := slices.Collect(maps.Keys(m.all))
	m.all = nil
	return out
}

// LookAtMissed looks again at the pages that did not get their turn, now that
// there is time for them.
func (e *Engine) LookAtMissed(ctx context.Context) error {
	for _, p := range e.missed.take() {
		if _, err := e.LookAgain(ctx, p.whale, p.path); err != nil {
			return err
		}
	}
	return nil
}

// see opens a web page for a whale and keeps what came of it. That the page was
// not seen is no error. It is back as soon as the engine closes.
func (e *Engine) see(ctx context.Context, whaleID int64, path string) (page.Look, error) {
	real, _, err := pageAt(path)
	if err != nil {
		return page.Not(page.WhyUnread), nil
	}
	if ok, err := e.mayRead(e.ctx, whaleID, real); err != nil {
		return page.Look{}, err
	} else if !ok {
		return page.Not(page.WhyOutside), nil
	}
	if e.cfg.Look == nil {
		return page.Not(page.WhyNoViewer), nil
	}
	if ctx.Err() != nil {
		e.missed.note(missed{whaleID, real}, true)
		return page.Not(page.WhyLate), nil
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(e.closing, cancel)()
	l := e.cfg.Look(ctx, real)
	if e.closing.Err() != nil {
		return page.Not(page.WhyClosing), nil // our records are about to close
	}
	e.missed.note(missed{whaleID, real}, l.Why == page.WhyLate)
	l.Picture = page.Fit(l.Picture)
	if l.Modified.IsZero() {
		return l, nil // of no version of the file
	}
	if err := e.pages.Keep(e.ctx, whaleID, real, l); err != nil {
		return l, err
	}
	if l.State != page.Unseen { // the card of it has another picture now
		e.events.emit(Event{Kind: ArtifactsChanged, WhaleID: whaleID})
	}
	return l, nil
}

// pageAt gives a file without links on the way to it.
func pageAt(path string) (real string, info os.FileInfo, err error) {
	if real, err = filepath.EvalSymlinks(filepath.Clean(path)); err != nil {
		return "", nil, err
	}
	info, err = os.Stat(real)
	return real, info, err
}

func inFolder(path, folder string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(folder, path)
}

func seenOf(l page.Look) *task.Seen {
	return &task.Seen{Sound: l.State == page.Good, Size: l.Size, Modified: l.Modified}
}

// seeEvidence looks at the web pages among the evidence of a task, and gives what
// came of it in the same order, nil for those that are none or were not seen. A
// good look from before is enough when nothing it rests on can have changed.
func (e *Engine) seeEvidence(ctx context.Context, whaleID int64, folder string, all []tools.Evidence) ([]*task.Seen, error) {
	ctx, cancel := context.WithTimeout(ctx, pagesTime)
	defer cancel()
	out := make([]*task.Seen, len(all))
	done := map[string]*task.Seen{}
	for i, ev := range all {
		if ev.Kind != string(task.EvidenceFile) || !page.Is(ev.Path) {
			continue
		}
		path := inFolder(ev.Path, folder)
		if seen, ok := done[path]; ok {
			out[i] = seen
			continue
		}
		l, ok, err := e.PageLook(e.ctx, whaleID, path)
		if err != nil {
			return nil, err
		}
		if !ok || l.State != page.Good || l.Beside {
			if l, err = e.see(ctx, whaleID, path); err != nil {
				return nil, err
			}
		}
		if l.State != page.Unseen {
			out[i] = seenOf(l)
		}
		done[path] = out[i]
	}
	return out, e.stillOpen()
}

// stillOpen refuses to go on with a call once the engine closes.
func (e *Engine) stillOpen() error {
	if e.closing.Err() != nil {
		return refuse("The app is quitting, so this was not done. Do it again when you are asked to go on.")
	}
	return nil
}

// CheckPage is page_check.
func (b backend) CheckPage(ctx context.Context, c tools.Caller, path string) (tools.PageLook, error) {
	at, err := b.e.locate(ctx, c, "page_check")
	if err != nil {
		return tools.PageLook{}, err
	}
	switch _, info, err := pageAt(path); {
	case err != nil:
		return tools.PageLook{}, refuse("There is no file %s that can be read. Check the path and call it again.", path)
	case !info.Mode().IsRegular() || !page.Is(path):
		return tools.PageLook{}, refuse("%s is not an .html file. This is for web pages only.", path)
	case info.Size() == 0:
		return tools.PageLook{}, refuse("%s is empty. Write the page first.", path)
	}
	if ready := b.e.sessions.waiting(at.who); ready != "" {
		// Whales went on making a good page look better, check after check and
		// copy after copy, while the user waited for it. present looks at it all
		// the same.
		return tools.PageLook{}, refuse("Not looked at: %s was ready at the check before, and the user has been waiting for it since. "+
			"Hand over what they are to get with present now: the app opens it then and tells you what is wrong in it, as this would. No page is looked at here before that, a copy neither. "+
			"What you would still make better, change afterwards and hand it over again. If it is not for the user, it needs no more checks.", ready)
	}
	ctx, cancel := context.WithTimeout(ctx, pagesTime)
	defer cancel()
	l, err := b.e.see(ctx, c.WhaleID, path)
	if err != nil {
		return tools.PageLook{}, err
	}
	if l.Why == page.WhyOutside {
		return tools.PageLook{}, refuse("You may not open files in %s. Work in your own folder, or ask for that one with folder_request first.", filepath.Dir(path))
	}
	out := pageForWhale(path, l)
	if out.Good() && at.who.task == 0 { // a task may change page after page where they are, see faultyPages
		b.e.sessions.isReady(at.who, path)
	}
	return out, nil
}

// whyUnseen says it to a whale. What it may be is said only where the whale can do
// something about it.
var whyUnseen = map[page.Why]string{
	page.WhyStill:    "the computer drew nothing, as while its display is asleep.",
	page.WhyStuck:    "it did not answer in time. An endless loop would do that, or work that takes many seconds. Look for either, then check it again.",
	page.WhyGone:     "it broke off while it was open. Using too much memory would do that.",
	page.WhyLate:     "there was no time left for it.",
	page.WhyClosing:  "the app is quitting.",
	page.WhyChanged:  "the file was changed while it was open. Check it again.",
	page.WhyUnread:   "the file could not be read.",
	page.WhyOutside:  "you may not open files in that folder.",
	page.WhyNoViewer: "the app could not open pages.",
}

func pageForWhale(path string, l page.Look) tools.PageLook {
	out := tools.PageLook{Path: path, Network: l.Network, Missing: l.Missing, Blank: l.Blank, Beside: l.Beside, Picture: l.Picture}
	if l.State == page.Unseen {
		out.Unseen = whyUnseen[l.Why]
	}
	for _, e := range l.Errors {
		out.Errors = append(out.Errors, tools.PageError(e))
	}
	return out
}

// faultyPage is a web page a long task changed that has problems, as it is now.
type faultyPage struct {
	look    tools.PageLook
	version pageVersion
}

type pageVersion struct {
	size     int64
	modified time.Time
}

// faultyPages looks at the web pages the round of a long task changed in the
// folder of the user it works in, and gives those with problems: the task changes
// them in place and hands nothing over, so present does not look at them. A task
// without such a folder hands what it makes over. What cannot be told is left
// out.
func (e *Engine) faultyPages(ctx context.Context, whaleID int64, k task.Task) ([]faultyPage, error) {
	if k.WorkDir == e.taskDir(k) {
		return nil, nil
	}
	before, ok, err := e.tasks.Snapshot(e.ctx, k.ID)
	if err != nil || !ok {
		return nil, err
	}
	dir := k.RunDir()
	at, cancel := context.WithTimeout(e.ctx, lookTime)
	now, err := task.Take(at, dir)
	cancel()
	if err != nil {
		return nil, nil // it is gone, which the round says once it ends
	}
	changed, _ := before.Changes(now)
	var out []faultyPage
	for _, rel := range changed {
		path := filepath.Join(dir, rel)
		_, info, err := pageAt(path)
		if !page.Is(path) || err != nil {
			continue
		}
		l, ok, err := e.PageLook(e.ctx, whaleID, path)
		if err == nil && !ok {
			l, err = e.see(ctx, whaleID, path)
		}
		if err != nil {
			return nil, err
		}
		if l.State == page.Faulty {
			out = append(out, faultyPage{pageForWhale(path, l), pageVersion{info.Size(), info.ModTime()}})
		}
	}
	return out, nil
}

// toFix gives the faulty pages a long task has not been told of as they are now,
// and notes that it is told. It runs on the goroutine of the task.
func (c *conversation) toFix(all []faultyPage) tools.PagesFirst {
	k := c.work
	var fix tools.PagesFirst
	for _, p := range all {
		if k.toldPages[p.look.Path] == p.version {
			continue
		}
		k.toldPages[p.look.Path] = p.version
		fix = append(fix, p.look)
	}
	return fix
}
