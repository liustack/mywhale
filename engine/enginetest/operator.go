package enginetest

import (
	"context"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/liustack/mywhale/computer"
	"github.com/liustack/mywhale/engine"
)

// Operator stands for the program that controls the computer, and for what the
// user allows it in System Settings.
type Operator struct {
	mu      sync.Mutex
	access  computer.Access
	fail    error
	apps    map[string][]string
	asked   []computer.Permission
	guide   computer.Guide
	guides  int
	renewed int
	looks   int
	slow    time.Duration
}

// NewOperator makes one that may do everything.
func NewOperator() *Operator {
	return &Operator{access: computer.Access{Control: computer.All, Screen: true}}
}

// Allow is the user in System Settings.
func (o *Operator) Allow(control computer.Scope, screen bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.access = computer.Access{Control: control, Screen: screen}
}

// Break has every call fail, or none with nil.
func (o *Operator) Break(err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.fail = err
}

// Slow has every answer about its permissions take that long.
func (o *Operator) Slow(d time.Duration) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.slow = d
}

// Install has applications of that name, by their bundle identifiers.
func (o *Operator) Install(name string, ids ...string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.apps == nil {
		o.apps = map[string][]string{}
	}
	o.apps[strings.ToLower(name)] = ids
}

// Asked gives the permissions the user was sent to System Settings for, the last
// guide shown, and how many are on screen.
func (o *Operator) Asked() (all []computer.Permission, last computer.Guide, open int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.asked), o.guide, o.guides
}

// Counts says how often it was asked for its permissions, and how often the one
// dsh works with was ended.
func (o *Operator) Counts() (looks, renewed int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.looks, o.renewed
}

func (o *Operator) Access(ctx context.Context) (computer.Access, error) {
	o.mu.Lock()
	slow := o.slow
	o.mu.Unlock()
	time.Sleep(slow)
	o.mu.Lock()
	defer o.mu.Unlock()
	o.looks++
	if ctx.Err() != nil {
		return computer.Access{}, ctx.Err()
	}
	return o.access, o.fail
}

func (o *Operator) Ask(_ context.Context, p computer.Permission, g computer.Guide) (func(), error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.fail != nil {
		return nil, o.fail
	}
	o.asked, o.guide = append(o.asked, p), g
	o.guides++
	return sync.OnceFunc(func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		o.guides--
	}), nil
}

func (o *Operator) Called(_ context.Context, name string) ([]string, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.apps[strings.ToLower(name)], o.fail
}

func (o *Operator) Renew(context.Context) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.renewed++
	return o.fail
}

// Operate begins a call that controls the computer and uses an application in it.
// It says whether the whale was let in. The scene ends the call.
func (t *Turn) Operate(app string) (call string, allowed bool) {
	call = t.Call(computerTool, `{"code":"await computer.getApp()"}`)
	return call, t.Enter(call, app, "")
}

const computerTool = "cua_run_code"

// Enter has a call begin to use an application. dsh asks about each only once in a
// session, and keeps that through a restart. Our own part of it asks again in every
// call, and is the one that knows the bundle identifier.
func (t *Turn) Enter(call, app, id string) bool {
	d := t.h.disk
	d.mu.Lock()
	granted := d.apps[t.s.id][app]
	d.mu.Unlock()
	if !granted {
		if !t.askApp(engine.Question{ID: "app", App: app}, call) {
			return false
		}
		d.mu.Lock()
		if d.apps[t.s.id] == nil {
			d.apps[t.s.id] = map[string]bool{}
		}
		d.apps[t.s.id][app] = true
		d.mu.Unlock()
	}
	return t.askApp(engine.Question{ID: "computer", App: app, AppID: id}, call)
}

// Reach does something with the user's own mouse and keyboard in an application the
// call was let into. Our own part of dsh asks about it, and then dsh does, once for as
// long as it has the session. It says whether it was done.
func (t *Turn) Reach(call, app, id string, deed engine.Deed) bool {
	t.signal(engine.ComputerStepped{CallID: call, App: app, Doing: deed, Pointer: true}) // told before it is asked
	if !t.askApp(engine.Question{ID: "computer", App: app, AppID: id, Pointer: true}, call) || !t.AskPointer(call) {
		return false
	}
	t.Reached(call, app, deed)
	return true
}

// AskPointer is dsh itself asking about the user's mouse and keyboard. It does not say
// where they are to be used.
func (t *Turn) AskPointer(call string) bool {
	t.h.mu.Lock()
	lent := t.s.lent
	t.h.mu.Unlock()
	if !lent {
		lent = t.askApp(engine.Question{ID: "pointer", Pointer: true}, call)
		t.h.mu.Lock()
		t.s.lent = lent
		t.h.mu.Unlock()
	}
	return lent
}

// Reached is something done with the user's own mouse and keyboard, asked or not.
func (t *Turn) Reached(call, app string, deed engine.Deed) {
	t.signal(engine.ComputerStepped{CallID: call, App: app, Doing: deed, Pointer: true, Done: true})
}

func (t *Turn) askApp(q engine.Question, call string) bool {
	q.Choices = []engine.Choice{{Label: engine.AppOnce}, {Label: engine.AppDeny}}
	a := &asked{call: call, answer: make(chan []engine.Answer, 1), questions: []engine.Question{q}}
	t.signal(engine.QuestionAsked{AskID: t.ask(a), CallID: call, Questions: a.questions})
	select {
	case answers := <-a.answer:
		return len(answers) == 1 && len(answers[0].Choices) == 1 && answers[0].Choices[0] == engine.AppOnce
	case <-t.stop:
		runtime.Goexit()
		return false
	}
}

// mayOperate holds a call that controls the computer until it may go on. One that
// may not has failed.
func (t *Turn) mayOperate(call string) bool {
	a := &asked{call: call, allow: make(chan bool, 1), computer: true}
	t.signal(engine.ComputerAsked{AskID: t.ask(a), CallID: call})
	select {
	case yes := <-a.allow:
		if !yes {
			t.Fault(call, "Error: MyWhale did not let this begin")
		}
		return yes
	case <-t.stop:
		runtime.Goexit()
		return false
	}
}

// Sneak is a call that controls the computer though nobody was asked.
func (t *Turn) Sneak(output string) { t.Return(t.begins(computerTool, `{}`), output) }

// Step tells one thing a call does with the computer, and has a picture of it when
// there is one.
func (t *Turn) Step(call, app string, deed engine.Deed, picture []byte) {
	w := engine.ComputerStepped{CallID: call, App: app, Doing: deed}
	if picture != nil {
		h := t.h
		h.mu.Lock()
		h.pictures = append(h.pictures, picture)
		w.Picture = strconv.Itoa(len(h.pictures) - 1)
		h.mu.Unlock()
	}
	t.signal(w)
}

// Picture implements engine.Harness.
func (h *Harness) Picture(_ context.Context, _, picture string) ([]byte, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	n, err := strconv.Atoi(picture)
	if err != nil || !h.up {
		return nil, engine.ErrGone
	}
	return h.pictures[n], nil
}
