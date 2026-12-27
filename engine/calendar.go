package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/calendar"
	"github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/tools"
)

// oldestForCalendar is the first macOS that lets a program ask for all of the
// calendar, in the way the helper does.
const oldestForCalendar = 14

// ErrNoCalendar refuses to connect the calendar when the program that reads it is
// not there.
var ErrNoCalendar = errors.New("engine: what reads the calendar is not there")

type (
	// CalendarKind is the calendar or the reminders.
	CalendarKind = calendar.Kind
	// CalendarAccess is what macOS allows.
	CalendarAccess = calendar.Access
	// CalendarChange is what a call is going to do to either.
	CalendarChange = calendar.Change
	CalendarEntry  = calendar.Entry
)

const (
	CalendarEvents    = calendar.Events
	CalendarReminders = calendar.Reminders
)

const (
	// AccessNotLooked: nobody has asked macOS yet, see WatchCalendars.
	AccessNotLooked CalendarAccess = ""
	// AccessUnknown: it was asked, and there was no answer.
	AccessUnknown CalendarAccess = "unknown"
)

// calendarKeys are the builtins they are.
var calendarKeys = map[CalendarKind]string{CalendarEvents: connector.Calendar, CalendarReminders: connector.Reminders}

func calendarOf(key string) (CalendarKind, bool) {
	for kind, k := range calendarKeys {
		if k == key {
			return kind, true
		}
	}
	return "", false
}

// CalendarUse is what there is to know of letting whales use the Calendar or the
// Reminders of this computer. Each is a connector like others, so who has it and
// what its tools may do is set the same way.
type CalendarUse struct {
	Kind      CalendarKind
	Connector int64 // 0 until it is switched on for the first time
	On        bool  // for every whale without a switch of its own
	// Supported: the system is new enough. Needs is the oldest that is.
	Supported bool
	Needs     string
	// Usable: the program that does it is there.
	Usable bool
	Access CalendarAccess
	// Asking: macOS is asking the user right now.
	Asking bool
}

// Ready says whether nothing is missing for a whale to begin.
func (u CalendarUse) Ready() bool { return u.On && u.Usable && u.Access == calendar.All }

// diaries is what is known of the program that reads the calendar.
type diaries struct {
	looking lock // held while it is asked what it may do

	mu     sync.Mutex
	access map[CalendarKind]CalendarAccess
	failed bool
	asking map[CalendarKind]bool
}

func (d *diaries) set(access map[CalendarKind]CalendarAccess, failed bool) (changed bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if failed {
		access = map[CalendarKind]CalendarAccess{CalendarEvents: AccessUnknown, CalendarReminders: AccessUnknown}
	}
	for _, k := range calendar.Kinds {
		changed = changed || d.access[k] != access[k]
	}
	d.access, d.failed = access, failed
	return changed
}

// Calendars tells about the Calendar and the Reminders.
func (e *Engine) Calendars(ctx context.Context) ([]CalendarUse, error) {
	all, err := e.connectors.List(ctx)
	if err != nil {
		return nil, err
	}
	d := &e.diaries
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]CalendarUse, len(calendar.Kinds))
	for i, k := range calendar.Kinds {
		out[i] = CalendarUse{
			Kind: k, Supported: atLeast(e.cfg.MacOS, oldestForCalendar), Needs: strconv.Itoa(oldestForCalendar),
			Usable: e.cfg.Calendar != nil, Access: d.access[k], Asking: d.asking[k],
		}
		if at := slices.IndexFunc(all, func(c connector.Connector) bool { return c.Builtin == calendarKeys[k] }); at >= 0 {
			out[i].Connector, out[i].On = all[at].ID, all[at].Everyone
		}
	}
	return out, nil
}

func (e *Engine) canReadCalendar() error {
	switch {
	case !atLeast(e.cfg.MacOS, oldestForCalendar):
		return ErrOldSystem
	case e.cfg.Calendar == nil:
		return ErrNoCalendar
	}
	return nil
}

// ownTools makes the server of a builtin the application has the tools for.
func (e *Engine) ownTools(key string, whaleID int64) (*mcp.Server, error) {
	k, ok := calendarOf(key)
	if !ok {
		return nil, fmt.Errorf("there is no %s in this application", key)
	}
	if err := e.canReadCalendar(); err != nil {
		return nil, err
	}
	return calendar.Server(k, e.cfg.Calendar, func(a CalendarAccess) { e.calendarBarred(whaleID, k, a) }), nil
}

// SetCalendar lets all whales use the Calendar or the Reminders, or no longer. The
// first time macOS then asks the user, who may take as long as they like.
func (e *Engine) SetCalendar(ctx context.Context, k CalendarKind, on bool) error {
	if err := e.canReadCalendar(); on && err != nil {
		return err
	}
	var id int64
	err := e.changeConnectors(func() error {
		all, err := e.connectors.List(ctx)
		if err != nil {
			return err
		}
		if i := slices.IndexFunc(all, func(c connector.Connector) bool { return c.Builtin == calendarKeys[k] }); i >= 0 {
			id = all[i].ID
			return e.connectors.SetEveryone(ctx, id, on)
		}
		if !on {
			return nil
		}
		c, err := e.connectors.AddBuiltin(ctx, calendarKeys[k], true)
		id = c.ID
		return err
	})
	if err != nil || !on {
		return err
	}
	e.tryLater(id)
	return e.AllowCalendar(k)
}

// AllowCalendar has macOS ask the user for the permission, behind. It does so once:
// after an answer only System Settings can change it.
func (e *Engine) AllowCalendar(k CalendarKind) error {
	if err := e.canReadCalendar(); err != nil {
		return err
	}
	if !e.isOpen() {
		return ErrClosed
	}
	d := &e.diaries
	d.mu.Lock()
	already := d.asking[k]
	if d.asking == nil {
		d.asking = map[CalendarKind]bool{}
	}
	d.asking[k] = true
	d.mu.Unlock()
	if already {
		return nil
	}
	e.events.emit(Event{Kind: CalendarsChanged})
	e.spawn(func() {
		access, err := calendar.Request(e.closing, e.cfg.Calendar, k)
		d.mu.Lock()
		delete(d.asking, k)
		d.mu.Unlock()
		if e.closing.Err() != nil {
			return
		}
		if err != nil {
			e.log(fmt.Errorf("engine: ask for the %s: %w", k, err))
		}
		d.set(access, err != nil)
		e.events.emit(Event{Kind: CalendarsChanged})
	})
	return nil
}

// lookAtCalendars asks what the program may do.
func (e *Engine) lookAtCalendars(ctx context.Context) {
	d := &e.diaries
	d.looking.Lock()
	defer d.looking.Unlock()
	access, err := calendar.Allowed(ctx, e.cfg.Calendar)
	if ctx.Err() != nil {
		return
	}
	d.mu.Lock()
	was := d.failed
	d.mu.Unlock()
	if err != nil && !was {
		e.log(fmt.Errorf("engine: what may be done with the calendar: %w", err))
	}
	if d.set(access, err != nil) {
		e.events.emit(Event{Kind: CalendarsChanged})
	}
}

// WatchCalendars keeps the Access of CalendarUse up to date until ctx ends, for as
// long as it is shown. CalendarsChanged tells of every change.
func (e *Engine) WatchCalendars(ctx context.Context) {
	for e.canReadCalendar() == nil {
		e.lookAtCalendars(ctx)
		pause := lookAfter
		all, err := e.Calendars(ctx)
		if err == nil && slices.ContainsFunc(all, func(u CalendarUse) bool { return u.On && !u.Ready() }) {
			pause = lookAgain
		}
		if !e.sleep(ctx, pause) {
			return
		}
	}
}

// sleep waits, and reports false when ctx or the engine ended before.
func (e *Engine) sleep(ctx context.Context, pause time.Duration) bool {
	over := make(chan struct{})
	stop := e.cfg.Clock.AfterFunc(pause, func() { close(over) })
	select {
	case <-over:
		return true
	case <-ctx.Done():
	case <-e.ctx.Done():
	}
	stop()
	return false
}

// tryOwn looks at start what the application has for its own connectors: another
// version may have other tools, or none.
func (e *Engine) tryOwn(ctx context.Context) error {
	all, err := e.connectors.List(ctx)
	if err != nil {
		return err
	}
	used := false
	for _, c := range all {
		if c.Transport == connector.Own {
			if _, err := e.connectors.Check(ctx, c.ID); err != nil {
				return err
			}
			used = used || c.Everyone
		}
	}
	if used && e.canReadCalendar() == nil {
		e.spawn(func() { e.lookAtCalendars(e.closing) })
	}
	return nil
}

// calendarBarred is for a call that macOS did not let through. The user is shown
// where to allow it.
func (e *Engine) calendarBarred(whaleID int64, k CalendarKind, a CalendarAccess) {
	d := &e.diaries
	d.mu.Lock()
	changed := d.access[k] != a
	d.access = maps.Clone(d.access)
	if d.access == nil {
		d.access = map[CalendarKind]CalendarAccess{}
	}
	d.access[k] = a
	d.mu.Unlock()
	if changed {
		e.events.emit(Event{Kind: CalendarsChanged})
	}
	e.pointTo(whaleID, k)
}

// pointTo puts a card into the chat that leads the user to the switch. One is enough
// until the user says something again.
func (e *Engine) pointTo(whaleID int64, k CalendarKind) {
	c := e.of(who{whale: whaleID})
	if c == nil {
		return // deleted
	}
	c.post(func() {
		defer c.publish()
		if slices.Contains(c.pointed, k) {
			return
		}
		c.pointed = append(c.pointed, k)
		c.notice(Notice{Kind: NoticeConnect, Detail: string(k)}, "")
	})
}

// OfferConnection tells a whale how it stands to the Calendar or the Reminders. It
// never switches anything on.
func (b backend) OfferConnection(ctx context.Context, c tools.Caller, which string) (tools.Connection, error) {
	if b.e.canReadCalendar() != nil {
		return tools.ConnectionNever, nil
	}
	k := CalendarKind(which)
	b.e.lookAtCalendars(ctx)
	uses, err := b.e.Calendars(ctx)
	if err != nil {
		return "", err
	}
	u := uses[slices.Index(calendar.Kinds, k)]
	on := false
	if u.Connector != 0 {
		own, err := b.e.connectors.Switches(ctx, u.Connector)
		if err != nil {
			return "", err
		}
		var set bool
		if on, set = own[c.WhaleID]; !set {
			on = u.On
		}
	}
	switch {
	case !on:
		b.e.pointTo(c.WhaleID, k)
		return tools.ConnectionOff, nil
	case u.Access != calendar.All:
		b.e.pointTo(c.WhaleID, k)
		return tools.ConnectionBarred, nil
	}
	return tools.ConnectionOn, nil
}

// change finds out what a call to one of our own connectors would do, for the card.
// The error is for the model: nobody is asked about what cannot be done.
func (e *Engine) change(ctx context.Context, c connector.Call) (*CalendarChange, error) {
	k, ok := calendarOf(c.Connector.Builtin)
	if !ok {
		return nil, nil
	}
	if err := e.canReadCalendar(); err != nil {
		return nil, err
	}
	what, err := calendar.Look(ctx, e.cfg.Calendar, k, c.Tool, c.Args)
	var no *calendar.Refused
	if errors.As(err, &no) && no.Code == calendar.NotAllowed {
		e.calendarBarred(c.WhaleID, k, CalendarAccess(no.Message))
	}
	return what, err
}

// about puts a change into the request the user decides on.
func about(n *approval.New, c *CalendarChange) error {
	if c == nil {
		return nil
	}
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	n.About = data
	if c.Do == calendar.Delete {
		kind := approval.LostReminder
		switch {
		case c.Later:
			kind = approval.LostSeries
		case c.Kind == CalendarEvents:
			kind = approval.LostEvent
		}
		n.Loss = Loss{Things: []approval.Lost{{Kind: kind, Targets: []string{c.Was.Title}}}}
	}
	return nil
}
