// Package calendar lets whales see and change the user's Calendar and Reminders.
//
// It looks after "MyWhale Calendar and Reminders.app" (cmd/calendar), the small
// program that macOS gives the permissions to, and offers what that one can do as
// the tools of two connectors. What the tools take, what they answer and what the
// user is told before anything changes is all in here. It knows nothing of whales.
package calendar

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/liustack/mywhale/bundle"
)

const (
	// Bundle is what the application is called.
	Bundle = "MyWhale Calendar and Reminders.app"

	executable = "Contents/MacOS/mywhale-calendar"
)

// Kind is one of the two, which macOS has the user allow one by one.
type Kind string

const (
	Events    Kind = "calendar"
	Reminders Kind = "reminders"
)

// Kinds are both of them.
var Kinds = []Kind{Events, Reminders}

// Access is what macOS lets the helper do with a Kind.
type Access string

const (
	Unasked    Access = "unasked"    // the user was never asked
	Restricted Access = "restricted" // whoever runs this computer does not allow it
	None       Access = "none"       // the user said no
	AddOnly    Access = "add_only"   // new events and nothing else. Reminders do not have this
	All        Access = "all"
)

// Source answers questions about the user's calendar: a Helper.
type Source interface {
	Ask(context.Context, Question) (Answer, error)
}

// What can be asked.
const (
	AskAccess  = "access"  // gives a map from Kind to Access
	AskRequest = "request" // the same, after macOS asked the user, which it does once
	AskPlaces  = "places"  // gives []Place
	AskList    = "list"    // gives []Entry
	AskOne     = "one"     // gives an Entry
	AskSave    = "save"    // gives the Entry as it is then. Without an ID it is a new one
	AskDelete  = "delete"
)

// Question is one to a Source. A day is written 2026-12-29 and a time
// 2026-12-29T15:00, as the clock of the computer shows it.
type Question struct {
	Ask  string `json:"ask"`
	Kind Kind   `json:"kind,omitempty"`
	// The range of a list, days and minutes at the end included. Without From and
	// To it is so many days back and ahead of today. Reminders without either have
	// no limit on that side.
	From  string `json:"from,omitempty"`
	To    string `json:"to,omitempty"`
	Back  *int   `json:"back,omitempty"`
	Ahead *int   `json:"ahead,omitempty"`
	Done  bool   `json:"done,omitempty"` // the reminders that are, instead of those that are not

	ID     string  `json:"id,omitempty"`
	Future bool    `json:"future,omitempty"` // the later ones of a series too
	Set    *Fields `json:"set,omitempty"`
}

// Fields is what to write. What is nil stays as it is, and an empty text takes
// away what was there.
type Fields struct {
	Place    *string `json:"place,omitempty"` // the ID of a Place
	Title    *string `json:"title,omitempty"`
	Notes    *string `json:"notes,omitempty"`
	Location *string `json:"location,omitempty"`
	Start    *string `json:"start,omitempty"`
	End      *string `json:"end,omitempty"`
	Alerts   []int   `json:"alerts,omitzero"` // minutes before
	Every    string  `json:"every,omitempty"` // day, week, month or year
	Until    string  `json:"until,omitempty"`
	Due      *string `json:"due,omitempty"`
	Priority *int    `json:"priority,omitempty"` // 1 is high, 5 medium, 9 low, 0 none
	Done     *bool   `json:"done,omitempty"`
}

// Place is a calendar, or a list of reminders.
type Place struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Account  string `json:"account"`
	Writable bool   `json:"writable"`
	Usual    bool   `json:"usual"` // where a new one goes when nobody says where
}

// Entry is an event or a reminder. What the other one has is empty.
type Entry struct {
	// ID of an event has the time it starts in it, as all of a series share the
	// rest. One that was moved is not found under it any more.
	ID       string `json:"id"`
	Title    string `json:"title"`
	Place    string `json:"place"`
	PlaceID  string `json:"placeID"`
	Account  string `json:"account"`
	Location string `json:"location"`
	Notes    string `json:"notes"`
	URL      string `json:"url"`
	Start    string `json:"start"` // two days when it is all day, and the End counts
	End      string `json:"end"`
	Due      string `json:"due"`
	Finished string `json:"finished"`
	Priority int    `json:"priority"`
	Done     bool   `json:"done"`
	Writable bool   `json:"writable"`
	Repeats  bool   `json:"repeats"`
	People   int    `json:"people"` // others who are invited
	Alerts   []int  `json:"alerts"`
}

// Answer is what a Source found.
type Answer struct {
	Result json.RawMessage `json:"result"`
	Now    string          `json:"now"`
	Zone   string          `json:"zone"`
}

// Refused is a no with a reason.
type Refused struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Codes of a Refused.
const (
	NotAllowed = "not_allowed" // the Message is the Access there is
	NotFound   = "not_found"
	ReadOnly   = "read_only" // the Message is the name of the calendar
)

func (r *Refused) Error() string { return fmt.Sprintf("calendar: %s: %s", r.Code, r.Message) }

// Allowed asks a Source what macOS lets it do. It never brings up a question.
func Allowed(ctx context.Context, s Source) (map[Kind]Access, error) {
	return ask[map[Kind]Access](ctx, s, Question{Ask: AskAccess})
}

// Request has macOS ask the user, and waits for as long as that takes. Where the
// user answered before nothing comes up.
func Request(ctx context.Context, s Source, k Kind) (map[Kind]Access, error) {
	return ask[map[Kind]Access](ctx, s, Question{Ask: AskRequest, Kind: k})
}

func ask[T any](ctx context.Context, s Source, q Question) (T, error) {
	var out T
	a, err := s.Ask(ctx, q)
	if err == nil {
		err = json.Unmarshal(a.Result, &out)
	}
	return out, err
}

// Helper is an installed one.
type Helper struct{ path string }

// Install sees to it that the helper in dir is the one in from, and opens it.
func Install(ctx context.Context, from, dir string) (*Helper, error) {
	app, err := bundle.Install(ctx, from, dir)
	if err != nil {
		return nil, err
	}
	return Open(app), nil
}

// Open takes a helper as it is.
func Open(app string) *Helper { return &Helper{path: filepath.Join(app, executable)} }

// askLimit is for everything but the user's own answer. A large calendar took less
// than a second when measured.
const askLimit = 30 * time.Second

// Ask starts the helper for one question.
func (h *Helper) Ask(ctx context.Context, q Question) (Answer, error) {
	line, err := json.Marshal(q)
	if err != nil {
		return Answer{}, err
	}
	if q.Ask != AskRequest {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, askLimit)
		defer cancel()
	}
	var out, said bytes.Buffer
	cmd := exec.CommandContext(ctx, h.path)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(append(line, '\n')), &out, &said
	ran := cmd.Run()
	if ctx.Err() != nil {
		return Answer{}, fmt.Errorf("calendar: the helper did not answer: %w", ctx.Err())
	}
	var got struct {
		Answer
		Error *Refused `json:"error"`
	}
	if err := errors.Join(json.Unmarshal(out.Bytes(), &got), missing(got.Error == nil && got.Result == nil)); err != nil {
		return Answer{}, fmt.Errorf("calendar: the helper gave no answer: %w: %s", errors.Join(ran, err), bytes.TrimSpace(said.Bytes()))
	}
	if got.Error != nil {
		return Answer{}, got.Error
	}
	return got.Answer, nil
}

func missing(yes bool) error {
	if yes {
		return errors.New("neither a result nor an error")
	}
	return nil
}
