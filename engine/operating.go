package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/liustack/mywhale/computer"
	"github.com/liustack/mywhale/task"
)

// restsAfter is how long a whale may go without a call that controls the computer
// before others get it, though its turn goes on. It is longer than a model thinks
// between two calls as a rule.
const restsAfter = time.Minute

// Deed is what a whale does with the computer at a moment.
type Deed string

const (
	DeedOpen   Deed = "open"   // brings an application up
	DeedLook   Deed = "look"   // reads what is there, or takes a picture of it
	DeedClick  Deed = "click"  // or presses a button in another way
	DeedType   Deed = "type"   // or pastes, or presses keys
	DeedSelect Deed = "select" // text
	DeedScroll Deed = "scroll"
	DeedDrag   Deed = "drag"
	DeedPoint  Deed = "point" // moves the mouse
)

// leaves says whether the deed can leave something behind. One that is not known may.
func (d Deed) leaves() bool {
	return !slices.Contains([]Deed{DeedOpen, DeedLook, DeedSelect, DeedScroll, DeedPoint}, d)
}

// AtComputer is the whale that has the computer, and what it does with it.
type AtComputer struct {
	WhaleID int64
	TaskID  int64  // the long task it is, 0 for the chat
	App     string // where, empty before the first one
	Doing   Deed   // empty while there is nothing to tell
	Pointer bool   // it uses the user's own mouse and keyboard for that
	// Picture is the number of the last picture the whale took of App, 0 for none.
	// See Engine.ComputerPicture.
	Picture int64
}

// console is the mouse, the keyboard and the screen. There is one of each, so one
// whale has them at a time and the others wait in the order they came. The chat of a
// whale and each of its long tasks count for themselves.
type console struct {
	mu      sync.Mutex
	taken   bool
	holder  who
	waiting []who
	at      AtComputer

	session, shot string // of Picture
	shots         int64  // how many there have been
	seen          []byte // Picture, once it was asked for
}

// take gives w the computer, or a place in the queue.
func (d *console) take(w who) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	switch {
	case d.taken && d.holder == w:
		return true
	case !d.taken:
		d.give(w)
		return true
	case !slices.Contains(d.waiting, w):
		d.waiting = append(d.waiting, w)
	}
	return false
}

// give is take for one who is next. mu is held.
func (d *console) give(w who) {
	d.taken, d.holder = true, w
	d.at = AtComputer{WhaleID: w.whale, TaskID: w.task}
	d.shot, d.seen = "", nil
}

// leave takes w out, whether it has the computer or waits for it. The next one has it
// when this is back, so there is no moment at which it is anybody's. had says that it
// was w's, and then those in moved have to look again: the first of them has it now.
func (d *console) leave(w who) (had bool, moved []who) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.waiting = slices.DeleteFunc(d.waiting, func(x who) bool { return x == w })
	if !d.taken || d.holder != w {
		return false, nil
	}
	d.taken, d.at, d.shot, d.seen = false, AtComputer{}, "", nil
	moved = slices.Clone(d.waiting)
	if len(moved) > 0 {
		d.waiting = d.waiting[1:]
		d.give(moved[0])
	}
	return true, moved
}

func (d *console) has(w who) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.taken && d.holder == w
}

// waitsFor is what keeps one that is in the queue.
func (d *console) waitsFor(w who) Wait {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !slices.Contains(d.waiting, w) {
		return Wait{}
	}
	return Wait{For: WaitComputer, Whales: []int64{d.holder.whale}, Task: d.holder.task}
}

// move notes what w is at, and says whether that is news. It is none of w's business
// when somebody else has the computer.
func (d *console) move(w who, session string, s ComputerStepped) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.taken || d.holder != w {
		return false
	}
	was := d.at
	if s.App != "" && s.App != d.at.App {
		d.at.App, d.at.Picture, d.at.Pointer = s.App, 0, false
		d.shot, d.seen = "", nil
	}
	d.at.Doing = s.Doing
	d.at.Pointer = d.at.Pointer || s.Pointer
	if s.Picture != "" {
		d.shots++
		d.at.Picture = d.shots
		d.session, d.shot, d.seen = session, s.Picture, nil
	}
	return d.at != was
}

// handBack is for the end of a call of w: the mouse and the keyboard are the user's
// alone again. It says whether that is news.
func (d *console) handBack(w who) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.taken || d.holder != w || !d.at.Pointer {
		return false
	}
	d.at.Pointer = false
	return true
}

// AtComputer tells who has the computer. ComputerMoved tells when to ask again.
func (e *Engine) AtComputer() (at AtComputer, ok bool) {
	e.console.mu.Lock()
	defer e.console.mu.Unlock()
	return e.console.at, e.console.taken
}

// ComputerPicture gives a Picture of AtComputer, or nil once it is not the last one
// any more. It is kept in memory and nowhere else, and that only while a whale is at
// the computer: nobody knows what else is on the screen.
func (e *Engine) ComputerPicture(ctx context.Context, n int64) ([]byte, error) {
	d := &e.console
	d.mu.Lock()
	session, shot, seen, now := d.session, d.shot, d.seen, d.at.Picture == n && n != 0
	d.mu.Unlock()
	if !now || seen != nil {
		return seen, nil
	}
	data, err := e.cfg.Harness.Picture(ctx, session, shot)
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.at.Picture != n {
		return nil, nil // it went on, or is done
	}
	if err != nil {
		return nil, err
	}
	d.seen = data
	return data, nil
}

// hands are what a turn has to do with the computer.
type hands struct {
	waits []ComputerAsked // calls that wait for it
	calls map[string]bool // those under way that may use it
	rest  func()          // stops the time after the last one, never nil once it had the computer
	done  []string        // applications it did something in

	// dsh tells what comes next before it asks whether the application may be used,
	// so that is kept until there was a yes. Both are of the calls under way.
	in    []string
	early []ComputerStepped
	// reach is the same for the user's own mouse and keyboard.
	reach []ComputerStepped
}

// lease is a yes to the user's own mouse and keyboard. It goes as far as one to dsh
// does: for one session, until dsh ends.
type lease struct {
	session string
	process int
}

// mayPoint says whether the user has lent the whale their mouse and keyboard.
func (c *conversation) mayPoint() bool {
	return c.lent != lease{} && c.lent == lease{c.session.SessionID, c.attached}
}

// computerAsked is a call that wants to control the computer. It is let go on when the
// user has given the whale the computer and no other one is at it.
func (c *conversation) computerAsked(t *turn, w ComputerAsked) {
	k := t.calls[w.CallID]
	if t.hidden || c.looks() || c.stopping != nil || k == nil || k.done {
		c.decide(w.AskID, false)
		return
	}
	may, err := c.e.operates(c.e.ctx)
	if err != nil {
		c.check(err)
		c.decide(w.AskID, false)
		return
	}
	if !may(c.whale) {
		// Switched off a moment ago. dsh is told once the whales are at rest.
		c.decide(w.AskID, false)
		c.e.pointTo(c.whale, ConnectComputer)
		return
	}
	t.hands.waits = append(t.hands.waits, w)
	if c.e.console.take(c.who()) {
		c.goAhead(t)
	}
}

// goAhead lets the calls of the turn go on that waited for the computer, which it has.
func (c *conversation) goAhead(t *turn) {
	h := &t.hands
	if h.rest != nil {
		h.rest()
	}
	h.rest = func() {}
	if len(h.calls) == 0 {
		h.calls, h.in, h.early, h.reach = map[string]bool{}, nil, nil, nil
	}
	for _, w := range h.waits {
		h.calls[w.CallID] = true
		c.decide(w.AskID, true)
	}
	h.waits = nil
	c.e.events.emit(Event{Kind: ComputerMoved, WhaleID: c.whale})
}

// consoleMoved is for one that waited: it has the computer now, or waits for another.
func (c *conversation) consoleMoved() {
	defer c.publish()
	if t := c.turn; t != nil && len(t.hands.waits) > 0 && c.e.console.has(c.who()) {
		c.goAhead(t)
	}
}

// leaveComputer lets go of the computer and of a place in the queue.
func (c *conversation) leaveComputer() {
	if t := c.turn; t != nil {
		if t.hands.rest != nil {
			t.hands.rest()
		}
		t.hands.waits = nil
	}
	had, moved := c.e.console.leave(c.who())
	if !had {
		return
	}
	c.e.events.emit(Event{Kind: ComputerMoved, WhaleID: c.whale})
	for _, w := range moved {
		if o := c.e.of(w); o != nil {
			o.post(o.consoleMoved)
		}
	}
}

// refuseComputer says no to what still waits for the computer. A turn that goes on
// all the same must not get it later, behind the user's back.
func (c *conversation) refuseComputer() {
	t := c.turn
	if t == nil || len(t.hands.waits) == 0 {
		return
	}
	for _, w := range t.hands.waits {
		c.decide(w.AskID, false)
	}
	t.hands.waits = nil
	if len(t.hands.calls) == 0 && !c.e.console.has(c.who()) {
		c.leaveComputer()
	}
}

// computerEnded is for the end of a call that controls the computer. After a while
// without another one the computer is free.
func (c *conversation) computerEnded(t *turn, callID string, failed bool) {
	h := &t.hands
	h.waits = slices.DeleteFunc(h.waits, func(w ComputerAsked) bool { return w.CallID == callID })
	if !h.calls[callID] {
		if len(h.waits) == 0 && len(h.calls) == 0 && !c.e.console.has(c.who()) {
			c.leaveComputer() // its place in the queue
		}
		if !failed {
			c.behindOurBack(t, callID)
		}
		return
	}
	delete(h.calls, callID)
	h.reach = slices.DeleteFunc(h.reach, func(w ComputerStepped) bool { return w.CallID == callID })
	if c.e.console.handBack(c.who()) {
		c.e.events.emit(Event{Kind: ComputerMoved, WhaleID: c.whale})
	}
	if len(h.calls) > 0 || len(h.waits) > 0 {
		return
	}
	h.rest = c.e.cfg.Clock.AfterFunc(restsAfter, func() {
		c.post(func() {
			if c.turn == t && len(h.calls) == 0 && len(h.waits) == 0 {
				c.leaveComputer()
			}
		})
	})
}

// stepped is one thing that a call does with the computer.
func (c *conversation) stepped(t *turn, w ComputerStepped) {
	if !t.hands.calls[w.CallID] {
		if k := t.calls[w.CallID]; k == nil || !k.done {
			c.behindOurBack(t, w.CallID)
		}
		return
	}
	if w.App != "" && !slices.Contains(t.hands.in, w.App) {
		t.hands.early = append(t.hands.early, w)
		return
	}
	c.does(t, w)
}

// enters is for a turn that may use an application.
func (c *conversation) enters(t *turn, name string) {
	h := &t.hands
	if !slices.Contains(h.in, name) {
		h.in = append(h.in, name)
	}
	c.does(t, ComputerStepped{App: name, Doing: DeedOpen})
	early := h.early
	h.early = nil
	for _, w := range early {
		if w.App == name {
			c.does(t, w)
		} else {
			h.early = append(h.early, w)
		}
	}
}

func (c *conversation) does(t *turn, w ComputerStepped) {
	if w.Pointer && !c.mayPoint() {
		if w.Done {
			c.behindOurBack(t, w.CallID)
		} else {
			t.hands.reach = append(t.hands.reach, w)
		}
		return
	}
	if w.App != "" && w.Doing.leaves() && !slices.Contains(t.hands.done, w.App) {
		t.hands.done = append(t.hands.done, w.App)
	}
	if c.e.console.move(c.who(), c.session.SessionID, w) {
		c.e.events.emit(Event{Kind: ComputerMoved, WhaleID: c.whale})
	}
}

// behindOurBack stops a whale whose call controls the computer though nobody was
// asked, or whose call used the user's own mouse and keyboard like that. Our part of
// dsh is missing then, or does not work.
func (c *conversation) behindOurBack(t *turn, callID string) {
	if c.stopping != nil {
		return
	}
	tool := computerTool
	if k := t.calls[callID]; k != nil {
		tool = k.String()
	}
	why := Notice{Kind: NoticeUnapproved, Detail: tool}
	if c.work != nil {
		c.breakOff(task.Interrupted, why, false)
		return
	}
	c.notice(why, "")
	c.quiet = true
	c.halt(&stopping{silent: true})
}

// touched are the applications that turns did something in, which no stop takes back.
func touched(turns []*turn) []string {
	var out []string
	for _, t := range turns {
		for _, app := range t.hands.done {
			if !slices.Contains(out, app) {
				out = append(out, app)
			}
		}
	}
	return out
}

// AllowedApp is an application the user lets every whale use without being asked.
type AllowedApp struct {
	ID    int64
	Name  string
	Since time.Time
}

// AllowedApps lists them by name.
func (e *Engine) AllowedApps(ctx context.Context) ([]AllowedApp, error) {
	all, err := e.store.apps(ctx)
	if err != nil {
		return nil, err
	}
	var out []AllowedApp
	for _, a := range all {
		if a.session == "" {
			out = append(out, AllowedApp{ID: a.id, Name: a.name, Since: a.at})
		}
	}
	return out, nil
}

// TakeAppBack has the user asked about an application again, with the next call that
// uses it, also in conversations it is open in already.
func (e *Engine) TakeAppBack(ctx context.Context, id int64) error {
	if err := e.store.dropApp(ctx, id); err != nil {
		return err
	}
	e.events.emit(Event{Kind: ComputerChanged})
	return nil
}

// app is an application as a question names it: what it calls itself, and the bundle
// identifiers of what is called like that here.
type app struct {
	name string
	ids  []string
}

// covers says whether what was said of a counts for b. A name can be anybody's, so
// that alone does only where nothing else was known.
func (a app) covers(b app) bool {
	if len(a.ids) == 0 {
		return a.name == b.name
	}
	return len(b.ids) > 0 && !slices.ContainsFunc(b.ids, func(id string) bool { return !slices.Contains(a.ids, id) })
}

// appRow is an application that whales were let into: for good without a session,
// else for that one.
type appRow struct {
	id      int64
	session string
	app
	at time.Time
}

// letInto says whether nobody has to be asked about an application.
func (c *conversation) letInto(a app) (bool, error) {
	all, err := c.e.store.apps(c.e.ctx)
	return slices.ContainsFunc(all, func(r appRow) bool {
		// For good is only what could be told apart by more than its name.
		return (r.session == c.session.SessionID || r.session == "" && len(r.ids) > 0) && r.covers(a)
	}), err
}

// appAsked is dsh asking whether the whale may operate an application. For some of
// them no user is asked. When dsh tells the name only, what is called like that is
// looked up first.
func (c *conversation) appAsked(t *turn, w QuestionAsked) {
	q := w.Questions[0]
	if c.e.cfg.Operator == nil {
		panic("engine: dsh controls the computer without a program for it")
	}
	t.lookups = append(t.lookups, w.AskID)
	found := func(ids []string, err error) {
		defer c.publish()
		i := slices.Index(t.lookups, w.AskID)
		if i < 0 || c.turn != t || c.stopping != nil {
			return // taken back, or stopped
		}
		t.lookups = slices.Delete(t.lookups, i, i+1)
		if err != nil {
			c.e.log(fmt.Errorf("engine: look %q up: %w", q.App, err))
		}
		if slices.ContainsFunc(ids, computer.OffLimits) {
			c.notice(Notice{Kind: NoticeOffLimits, Detail: q.App}, "")
			c.outbox = append(c.outbox, outgoing{request: "off-limits-" + w.AskID, text: OffLimitsText(q.App)})
			c.post(c.next)
			c.answerApp(w, AppDeny)
			return
		}
		a := app{q.App, ids}
		in, err := c.letInto(a)
		c.check(err)
		if in {
			c.enters(t, a.name)
			c.answerApp(w, AppOnce)
			return
		}
		w.Questions = []Question{q}
		w.Questions[0].Choices = []Choice{{Label: AppOnce}, {Label: AppDeny}}
		if len(ids) > 0 {
			w.Questions[0].Choices = []Choice{{Label: AppOnce}, {Label: AppAlways}, {Label: AppDeny}}
		}
		c.openQuestions(w, subject{app: &a}, nil)
	}
	if q.AppID != "" {
		found([]string{q.AppID}, nil)
		return
	}
	c.e.spawn(func() {
		ids, err := c.e.cfg.Operator.Called(c.e.ctx, q.App)
		c.post(func() { found(ids, err) })
	})
}

func (c *conversation) answerApp(w QuestionAsked, choice string) {
	c.reply(func(ctx context.Context) error {
		return c.e.cfg.Harness.Answer(ctx, w.AskID, []Answer{{QuestionID: w.Questions[0].ID, Choices: []string{choice}}})
	})
}

// appAnswered keeps what the user said about an application, and gives what dsh is
// told: it hears of this one conversation only, as it takes nothing back.
func (c *conversation) appAnswered(a app, choice string) (string, error) {
	if choice != AppOnce && choice != AppAlways {
		return choice, nil
	}
	r := appRow{session: c.session.SessionID, app: a, at: c.e.now()}
	if choice == AppAlways {
		r.session = ""
	}
	if err := c.e.store.addApp(c.e.ctx, c.whale, r); err != nil {
		return "", err
	}
	if choice == AppAlways {
		c.e.events.emit(Event{Kind: ComputerChanged})
	}
	c.enters(c.turn, a.name)
	return AppOnce, nil
}

// pointerAsked is a call that wants the user's own mouse and keyboard. Our part of dsh
// asks in every call that does, and dsh once by itself. The user is asked once for as
// long as both would go by one answer, see lease.
func (c *conversation) pointerAsked(t *turn, w QuestionAsked) {
	switch {
	case c.stopping != nil:
		c.answerApp(w, AppDeny)
		return
	case c.mayPoint():
		c.answerApp(w, AppOnce)
		return
	}
	q := w.Questions[0]
	q.Choices = []Choice{{Label: AppOnce}, {Label: AppDeny}}
	w.Questions = []Question{q}
	c.openQuestions(w, subject{pointer: true, why: t.purpose(w.CallID)}, nil)
}

// purpose is what the whale wrote about a call that controls the computer.
func (t *turn) purpose(callID string) string {
	var a struct {
		Description string `json:"description"`
	}
	if k := t.calls[callID]; k == nil || json.Unmarshal(k.args, &a) != nil {
		return ""
	}
	return cut(oneLine(a.Description), 200)
}

func (c *conversation) pointerAnswered(yes bool) {
	h := &c.turn.hands
	reach := h.reach
	h.reach = nil
	if !yes {
		return
	}
	c.lent = lease{c.session.SessionID, c.attached}
	for _, w := range reach {
		c.does(c.turn, w)
	}
}
