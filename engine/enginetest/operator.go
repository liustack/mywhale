package enginetest

import (
	"context"
	"runtime"
	"slices"
	"strings"
	"sync"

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

// Operate begins a call that controls the computer, and asks for the application
// as dsh does before the first use of each. The scene ends the call.
func (t *Turn) Operate(app string) (call string, allowed bool) {
	call = t.Call("cua_run_code", `{"code":"await computer.getApp()"}`)
	q := engine.Question{ID: "app", App: app, Choices: []engine.Choice{{Label: engine.AppOnce}, {Label: engine.AppAlways}, {Label: engine.AppDeny}}}
	a := &asked{call: call, answer: make(chan []engine.Answer, 1), questions: []engine.Question{q}}
	t.signal(engine.QuestionAsked{AskID: t.ask(a), CallID: call, Questions: a.questions})
	select {
	case answers := <-a.answer:
		return call, len(answers) == 1 && len(answers[0].Choices) == 1 && answers[0].Choices[0] != engine.AppDeny
	case <-t.stop:
		runtime.Goexit()
		return "", false
	}
}
