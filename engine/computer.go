package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/liustack/mywhale/computer"
	"github.com/liustack/mywhale/task"
)

const (
	settingComputer = "computer_use"
	oldestMacOS     = 14
	// computerTool is the one dsh controls the computer with.
	computerTool = "cua_run_code"

	// While somebody looks at the page, macOS is asked this often what the user
	// has allowed: often while something is missing, as they are about to.
	lookAgain = 2 * time.Second
	lookAfter = 10 * time.Second
	// cardLimit is how long the card next to System Settings stays when nothing
	// comes of it.
	cardLimit = 10 * time.Minute
)

var (
	// ErrOldSystem refuses to have the computer controlled where dsh cannot.
	ErrOldSystem = errors.New("engine: controlling the computer takes a newer macOS")
	// ErrNoOperator refuses it when the program that does it is not there, or is
	// not one for the dsh that is installed.
	ErrNoOperator = errors.New("engine: what controls the computer cannot be used")
	// ErrOtherOperator is given by Harness.Start: a preset is to control the
	// computer, and the program that does it is made for another version of dsh.
	ErrOtherOperator = errors.New("engine: what controls the computer is made for another dsh")
)

// Operator is the program that clicks, types and looks at the screen. dsh works
// with it by itself. This is for what is between the user and macOS. It is what
// package computer has as Helper.
type Operator interface {
	// Access says what macOS lets it do as of now.
	Access(ctx context.Context) (computer.Access, error)
	// Ask leads the user to where a permission is given. done takes the card away
	// that helps them there.
	Ask(ctx context.Context, p computer.Permission, g computer.Guide) (done func(), err error)
	// Called gives the bundle identifiers of the applications of that name.
	Called(ctx context.Context, name string) (ids []string, err error)
	// Renew ends the process dsh works with, so that the next one knows that it
	// may see the screen.
	Renew(ctx context.Context) error
}

// Grant is how far a permission of macOS goes.
type Grant string

const (
	GrantUnasked Grant = "" // macOS has not been asked yet, see WatchComputer
	GrantAll     Grant = "all"
	GrantSome    Grant = "some" // the user picked applications
	GrantNone    Grant = "none"
	GrantUnknown Grant = "unknown" // there was no answer
)

// ComputerUse is what there is to know of letting whales control the computer. They
// click, type and look in the user's own applications.
//
// Before the first use of each application the user is asked, for as long as it
// takes, see Ask.App. Within one that is allowed the single steps are not asked
// about.
type ComputerUse struct {
	On bool
	// Everyone: all whales have it but those in Except, one that comes later too.
	// Otherwise it is only for those in Only.
	Everyone     bool
	Except, Only []int64
	// Pending: dsh has not been set up accordingly yet. It is once all whales are
	// at rest.
	Pending bool
	// Supported: the system is new enough. Needs is the oldest that is.
	Supported bool
	Needs     string
	// Usable: the program that does it is there and suits the dsh there is.
	Usable bool
	// System is the version of macOS, as the way through System Settings differs.
	System string
	// Control is about clicking and typing, Screen about seeing. See
	// WatchComputer for how they stay up to date.
	Control Grant
	Screen  Grant
}

// Ready says whether nothing is missing for a whale to begin.
func (u ComputerUse) Ready() bool {
	return (u.Control == GrantAll || u.Control == GrantSome) && u.Screen == GrantAll
}

// What the user can say when dsh asks about an application. They are the labels of
// the choices of a question with App.
const (
	AppOnce   = "once"   // for this conversation
	AppDeny   = "deny"   // not in this conversation
	AppAlways = "always" // and never ask again
)

// computerSetting is how it is stored.
type computerSetting struct {
	On     bool    `json:"on"`
	Except []int64 `json:"except,omitempty"`
	ByName bool    `json:"by_name,omitempty"`
	Only   []int64 `json:"only,omitempty"`
}

// has says whether a whale may control the computer.
func (s computerSetting) has(whaleID int64) bool {
	if s.ByName {
		return s.On && slices.Contains(s.Only, whaleID)
	}
	return s.On && !slices.Contains(s.Except, whaleID)
}

// desk is what is known of the program that controls the computer.
type desk struct {
	looking lock // held while it is asked what it may do

	mu     sync.Mutex
	known  bool
	access computer.Access
	failed bool // it did not answer the last time
	blind  bool // the one dsh works with may not know yet that it can see the screen
	unfit  bool // it is made for another dsh

	card    func() // takes the card away, nil when there is none
	cardFor computer.Permission
	cards   int
}

func newDesk() *desk { return &desk{looking: newLock()} }

func (e *Engine) canOperate() bool {
	e.desk.mu.Lock()
	defer e.desk.mu.Unlock()
	return e.cfg.Operator != nil && !e.desk.unfit
}

// Computer tells about controlling the computer.
func (e *Engine) Computer(ctx context.Context) (ComputerUse, error) {
	set, err := e.computerSetting(ctx)
	if err != nil {
		return ComputerUse{}, err
	}
	out := ComputerUse{
		On: set.On, Everyone: !set.ByName, Except: set.Except, Only: set.Only, Usable: e.canOperate(), System: e.cfg.MacOS,
		Supported: atLeast(e.cfg.MacOS, oldestMacOS), Needs: strconv.Itoa(oldestMacOS),
		Pending: e.keeper.computerDiffers(),
	}
	out.Control, out.Screen = e.desk.grants()
	return out, nil
}

// SetComputer lets whales control the computer, or no longer. It is off unless the
// user says so.
func (e *Engine) SetComputer(ctx context.Context, on bool) error {
	switch {
	case on && !atLeast(e.cfg.MacOS, oldestMacOS):
		return ErrOldSystem
	case on && !e.canOperate():
		return ErrNoOperator
	}
	return e.changeComputer(ctx, func(s *computerSetting) { s.On = on })
}

// SetOperateEveryone gives the computer to all whales, those yet to come too, or
// only to those LetOperate names. Neither switches it on or off.
func (e *Engine) SetOperateEveryone(ctx context.Context, everyone bool) error {
	return e.changeComputer(ctx, func(s *computerSetting) { s.ByName = !everyone })
}

// LetOperate leaves a single whale out or takes it in, whatever the others have.
func (e *Engine) LetOperate(ctx context.Context, whaleID int64, may bool) error {
	if _, err := e.whales.Whale(ctx, whaleID); err != nil {
		return err
	}
	return e.changeComputer(ctx, func(s *computerSetting) {
		apart, is := &s.Except, !may
		if s.ByName {
			apart, is = &s.Only, may
		}
		*apart = slices.DeleteFunc(*apart, func(id int64) bool { return id == whaleID })
		if is {
			*apart = append(*apart, whaleID)
		}
	})
}

func (e *Engine) changeComputer(ctx context.Context, change func(*computerSetting)) error {
	e.settingMu.Lock()
	set, err := e.computerSetting(ctx)
	if err == nil {
		change(&set)
		err = e.store.set(ctx, settingComputer, set)
	}
	e.settingMu.Unlock()
	if err != nil {
		return err
	}
	e.events.emit(Event{Kind: ComputerChanged})
	return e.whalesChanged(ctx)
}

func (e *Engine) computerSetting(ctx context.Context) (s computerSetting, err error) {
	return s, e.store.setting(ctx, settingComputer, &s)
}

// operates gives who may control the computer, as far as the user is concerned.
func (e *Engine) operates(ctx context.Context) (func(whaleID int64) bool, error) {
	s, err := e.computerSetting(ctx)
	return s.has, err
}

// leaveOperator goes on without the program, which does not suit dsh.
func (e *Engine) leaveOperator(why error) {
	e.log(fmt.Errorf("engine: nobody controls the computer: %w", why))
	e.desk.mu.Lock()
	e.desk.unfit = true
	e.desk.mu.Unlock()
	e.events.emit(Event{Kind: ComputerChanged})
}

func (d *desk) refit() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.unfit = false
}

func (d *desk) last() (computer.Access, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.access, d.known
}

// grants gives Control and Screen of ComputerUse.
func (d *desk) grants() (control, screen Grant) {
	d.mu.Lock()
	defer d.mu.Unlock()
	switch {
	case d.failed:
		return GrantUnknown, GrantUnknown
	case !d.known:
		return GrantUnasked, GrantUnasked
	case d.access.Screen:
		return Grant(d.access.Control), GrantAll
	}
	return Grant(d.access.Control), GrantNone
}

// putAway takes the card away when it is that one, or whichever it is for 0.
func (d *desk) putAway(n int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.card != nil && (n == 0 || n == d.cards) {
		d.card()
		d.card = nil
	}
}

func (d *desk) shows(n int) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.card != nil && d.cards == n
}

func may(a computer.Access, p computer.Permission) bool {
	if p == computer.ScreenRecording {
		return a.Screen
	}
	return a.Control == computer.All
}

// look asks what the program may do. It reports false when that cannot be told.
func (e *Engine) look(ctx context.Context) (computer.Access, bool) {
	d := e.desk
	d.looking.Lock()
	defer d.looking.Unlock()
	a, err := e.cfg.Operator.Access(ctx)
	if ctx.Err() != nil {
		return computer.Access{}, false
	}
	d.mu.Lock()
	changed := d.known != (err == nil) || d.failed != (err != nil) || d.access != a
	log := err != nil && !d.failed
	d.known, d.access, d.failed = err == nil, a, err != nil
	renew := err == nil && a.Screen && d.blind
	if err == nil {
		d.blind = !a.Screen
	}
	given := err == nil && d.card != nil && may(a, d.cardFor)
	d.mu.Unlock()
	if log {
		e.log(fmt.Errorf("engine: what the helper for the computer may do: %w", err))
	}
	if given {
		d.putAway(0)
	}
	if renew {
		if err := e.cfg.Operator.Renew(ctx); err != nil {
			e.log(fmt.Errorf("engine: start the helper for the computer again: %w", err))
		}
	}
	if changed {
		e.events.emit(Event{Kind: ComputerChanged})
	}
	return a, err == nil
}

// WatchComputer keeps Control and Screen of ComputerUse up to date until ctx ends,
// for as long as they are shown. ComputerChanged tells of every change.
func (e *Engine) WatchComputer(ctx context.Context) {
	e.watchComputer(ctx, func() bool { return true })
}

func (e *Engine) watchComputer(ctx context.Context, goesOn func() bool) {
	for e.canOperate() && goesOn() {
		a, ok := e.look(ctx)
		pause := lookAgain
		if ok && a.Control == computer.All && a.Screen {
			pause = lookAfter
		}
		over := make(chan struct{})
		stop := e.cfg.Clock.AfterFunc(pause, func() { close(over) })
		select {
		case <-over:
		case <-ctx.Done():
			stop()
			return
		case <-e.ctx.Done():
			stop()
			return
		}
	}
}

// AskComputer leads the user to System Settings to give a permission, with a card
// next to it that says how. The card goes away once it is given.
func (e *Engine) AskComputer(ctx context.Context, p computer.Permission, g computer.Guide) error {
	if !e.canOperate() {
		return ErrNoOperator
	}
	d := e.desk
	d.putAway(0)
	done, err := e.cfg.Operator.Ask(ctx, p, g)
	if err != nil {
		return err
	}
	d.mu.Lock()
	if d.card != nil {
		d.card() // asked twice at a time
	}
	d.cards++
	n := d.cards
	d.card, d.cardFor = done, p
	d.mu.Unlock()
	// Nobody may be looking at the page, so this looks for itself.
	watched, cancel := e.timeout(cardLimit)
	e.spawn(func() {
		defer cancel()
		e.watchComputer(watched, func() bool { return d.shows(n) })
		d.putAway(n)
	})
	return nil
}

// appAsked is dsh asking whether the whale may operate an application. For some of
// them no user is asked. dsh tells the name only, so what is called like that is
// looked up first.
func (c *conversation) appAsked(t *turn, w QuestionAsked) {
	app := w.Questions[0].App
	if c.e.cfg.Operator == nil {
		panic("engine: dsh controls the computer without a program for it")
	}
	t.lookups = append(t.lookups, w.AskID)
	c.e.spawn(func() {
		ids, err := c.e.cfg.Operator.Called(c.e.ctx, app)
		c.post(func() {
			defer c.publish()
			i := slices.Index(t.lookups, w.AskID)
			if i < 0 || c.turn != t || c.stopping != nil {
				return // taken back, or stopped
			}
			t.lookups = slices.Delete(t.lookups, i, i+1)
			if err != nil {
				c.e.log(fmt.Errorf("engine: look %q up: %w", app, err))
			}
			if !slices.ContainsFunc(ids, computer.OffLimits) {
				c.openQuestions(w)
				return
			}
			c.notice(Notice{Kind: NoticeOffLimits, Detail: app}, "")
			c.outbox = append(c.outbox, outgoing{request: "off-limits-" + w.AskID, text: OffLimitsText(app)})
			c.post(c.next)
			c.reply(func(ctx context.Context) error {
				return c.e.cfg.Harness.Answer(ctx, w.AskID, []Answer{{QuestionID: w.Questions[0].ID, Choices: []string{AppDeny}}})
			})
		})
	})
}

// operated looks after a call that controls the computer has begun or ended whether
// it still may. output is what the whale got back, and may hold an error that its
// own code has caught.
func (c *conversation) operated(t *turn, ended bool, output string, failed bool) {
	if c.e.cfg.Operator == nil {
		return
	}
	if app, ok := computer.ShutOut(output); ok {
		if !slices.Contains(t.leftOut, app) {
			t.leftOut = append(t.leftOut, app)
			c.notice(Notice{Kind: NoticeAppLeftOut, Detail: app}, "")
		}
		return
	}
	failed = failed || strings.Contains(output, "PERMISSION_DENIED")
	if ended && !failed {
		return
	}
	was, knew := c.e.desk.last()
	c.e.spawn(func() {
		a, ok := c.e.look(c.e.ctx)
		if !ok {
			return
		}
		var needs []computer.Permission
		if a.Control == computer.None {
			needs = append(needs, computer.Accessibility)
		}
		// Much can be done without the screen, so that alone is no reason unless it
		// was there before or something went wrong.
		if !a.Screen && (failed || knew && was.Screen) {
			needs = append(needs, computer.ScreenRecording)
		}
		if needs != nil {
			c.post(func() { c.barredBySystem(t, needs) })
		}
	})
}

// barredBySystem stops a whale that macOS does not let go on.
func (c *conversation) barredBySystem(t *turn, needs []computer.Permission) {
	defer c.publish()
	why := Notice{Kind: NoticeNoPermission, Needs: needs}
	switch {
	case c.turn != t && c.work != nil, c.stopping != nil:
	case c.turn != t:
		c.notice(why, "") // it gave up by itself
	case c.work != nil:
		c.breakOff(task.Interrupted, why, false)
	default:
		c.notice(why, "")
		c.quiet = true
		c.halt(&stopping{silent: true})
	}
}

func systemVersion() string {
	v, err := syscall.Sysctl("kern.osproductversion")
	if err != nil {
		return ""
	}
	return v
}

func atLeast(version string, major int) bool {
	first, _, _ := strings.Cut(version, ".")
	n, err := strconv.Atoi(first)
	return err == nil && n >= major
}
