package calendar

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Do is what a Change does.
type Do string

const (
	Create   Do = "create"
	Update   Do = "update"
	Complete Do = "complete"
	Reopen   Do = "reopen" // takes back a Complete
	Delete   Do = "delete"
)

// Change is what a call is going to do, for the user to agree to.
type Change struct {
	Kind Kind
	Do   Do
	Was  *Entry  `json:",omitempty"` // as it is now, nil for a new one
	Set  *Fields `json:",omitempty"` // nil when it is deleted
	// Place is the name of the calendar or list it goes to, empty when it stays
	// where it is, or when nobody can tell: with AddOnly macOS does not say.
	Place string `json:",omitempty"`
	Later bool   `json:",omitempty"` // the later ones of the series too
}

func (c Change) question() Question {
	q := Question{Ask: AskSave, Kind: c.Kind, Set: c.Set, Future: c.Later}
	if c.Do == Delete {
		q.Ask = AskDelete
	}
	if c.Was != nil {
		q.ID = c.Was.ID
	}
	return q
}

// Look finds out what a call would change, and changes nothing. It gives nil for a
// tool that only reads. The error is one the model can read.
func Look(ctx context.Context, s Source, k Kind, name string, args json.RawMessage) (*Change, error) {
	i := slices.IndexFunc(tools, func(t tool) bool { return t.kind == k && t.name == name })
	if i < 0 {
		return nil, fmt.Errorf("there is no tool %s", name)
	}
	if tools[i].plan == nil {
		return nil, nil
	}
	c, err := tools[i].plan(ctx, s, args)
	if err != nil {
		return nil, readable(k, err)
	}
	return &c, nil
}

const (
	dayForm  = "2006-01-02"
	timeForm = "2006-01-02T15:04"
)

// moment reads a day or a time.
func moment(name, text string) (at time.Time, whole bool, err error) {
	if at, err = time.Parse(dayForm, text); err == nil {
		return at, true, nil
	}
	if at, err = time.Parse(timeForm, text); err == nil {
		return at, false, nil
	}
	return at, false, fmt.Errorf("%s must be a day like 2026-12-29 or a time like 2026-12-29T15:00, got %q", name, text)
}

// span checks the start and the end of something.
func span(from, to string) error {
	a, whole, err := moment("start", from)
	if err != nil || to == "" {
		return err
	}
	b, wholeEnd, err := moment("end", to)
	switch {
	case err != nil:
		return err
	case whole != wholeEnd:
		return errors.New("start and end must both be days, or both be times")
	case b.Before(a) || !whole && b.Equal(a):
		return errors.New("end must be after start")
	}
	return nil
}

func repetition(every, until string) error {
	if every != "" && !slices.Contains([]string{"day", "week", "month", "year"}, every) {
		return fmt.Errorf("every must be day, week, month or year, got %q", every)
	}
	if until == "" {
		return nil
	}
	if every == "" {
		return errors.New("until goes with every")
	}
	_, whole, err := moment("until", until)
	if err == nil && !whole {
		err = errors.New("until must be a day like 2026-12-29")
	}
	return err
}

// find gives the places of a name or an ID.
func find(ctx context.Context, s Source, k Kind, which string) ([]Place, error) {
	all, err := ask[[]Place](ctx, s, Question{Ask: AskPlaces, Kind: k})
	if err != nil {
		return nil, err
	}
	var found []Place
	var names []string
	for _, p := range all {
		if p.ID == which {
			return []Place{p}, nil
		}
		if strings.EqualFold(p.Name, which) {
			found = append(found, p)
		}
		names = append(names, p.Name)
	}
	if len(found) == 0 {
		return nil, fmt.Errorf("there is no %s named %q, there are: %s", placeWord(k), which, strings.Join(names, ", "))
	}
	return found, nil
}

// put says where something goes. Without a name that is the usual place, for the
// user to know, as far as macOS tells.
func put(ctx context.Context, s Source, c *Change, which string) error {
	if which == "" {
		all, err := ask[[]Place](ctx, s, Question{Ask: AskPlaces, Kind: c.Kind})
		var no *Refused
		if errors.As(err, &no) && no.Code == NotAllowed && no.Message == string(AddOnly) {
			return nil
		}
		if err != nil {
			return err
		}
		i := slices.IndexFunc(all, func(p Place) bool { return p.Usual })
		if i < 0 {
			return fmt.Errorf("there is no usual %s, so say which", placeWord(c.Kind))
		}
		// By its number, so that it goes where the user was told it would.
		c.Set.Place, c.Place = &all[i].ID, all[i].Name
		return nil
	}
	found, err := find(ctx, s, c.Kind, which)
	switch {
	case err != nil:
		return err
	case len(found) > 1:
		return fmt.Errorf("there are %d named %q, so give the id from %s", len(found), which, map[Kind]string{Events: "list_calendars", Reminders: "list_reminder_lists"}[c.Kind])
	case !found[0].Writable:
		return &Refused{Code: ReadOnly, Message: found[0].Name}
	}
	c.Set.Place, c.Place = &found[0].ID, found[0].Name
	return nil
}

// existing begins a change of what is there.
func existing(ctx context.Context, s Source, k Kind, do Do, id string, later bool) (Change, error) {
	c := Change{Kind: k, Do: do, Later: later}
	if id == "" {
		return c, errors.New("id must not be empty")
	}
	e, err := ask[Entry](ctx, s, Question{Ask: AskOne, Kind: k, ID: id})
	switch {
	case err != nil:
		return c, err
	case !e.Writable:
		return c, &Refused{Code: ReadOnly, Message: e.Place}
	case later && !e.Repeats:
		return c, errors.New("this one does not repeat, so there are no later ones")
	}
	c.Was = &e
	return c, nil
}

func planCreateEvent(ctx context.Context, s Source, a createEvent) (Change, error) {
	c := Change{Kind: Events, Do: Create, Set: a.fields(&a.Title)}
	c.Set.Every, c.Set.Until = a.Every, a.Until
	if a.Start == nil {
		return c, errors.New("start is needed")
	}
	if err := cmp.Or(named(a.Title), span(*a.Start, text(a.End)), repetition(a.Every, a.Until), ahead(a.Alerts)); err != nil {
		return c, err
	}
	return c, put(ctx, s, &c, text(a.Calendar))
}

func planUpdateEvent(ctx context.Context, s Source, a updateEvent) (Change, error) {
	var err error
	if a.Title != nil {
		err = named(*a.Title)
	}
	switch {
	case err != nil:
	case a.Start != nil:
		err = span(*a.Start, text(a.End))
	case a.End != nil:
		err = errors.New("end needs start with it")
	}
	if err = cmp.Or(err, ahead(a.Alerts)); err != nil {
		return Change{}, err
	}
	c, err := existing(ctx, s, Events, Update, a.ID, a.Later)
	if err != nil {
		return c, err
	}
	c.Set = a.fields(a.Title)
	return moved(ctx, s, c, a.Calendar)
}

func planDeleteEvent(ctx context.Context, s Source, a deleteEvent) (Change, error) {
	return existing(ctx, s, Events, Delete, a.ID, a.Later)
}

func planCreateReminder(ctx context.Context, s Source, a createReminder) (Change, error) {
	c := Change{Kind: Reminders, Do: Create}
	set, err := a.fields(&a.Title)
	if err = cmp.Or(named(a.Title), err, repetition(a.Every, a.Until)); err != nil {
		return c, err
	}
	if a.Every != "" && text(a.Due) == "" {
		return c, errors.New("one that repeats needs due")
	}
	c.Set = set
	c.Set.Every, c.Set.Until = a.Every, a.Until
	return c, put(ctx, s, &c, text(a.List))
}

func planUpdateReminder(ctx context.Context, s Source, a updateReminder) (Change, error) {
	set, err := a.fields(a.Title)
	if a.Title != nil {
		err = cmp.Or(named(*a.Title), err)
	}
	if err != nil {
		return Change{}, err
	}
	c, err := existing(ctx, s, Reminders, Update, a.ID, false)
	if err != nil {
		return c, err
	}
	c.Set = set
	return moved(ctx, s, c, a.List)
}

func planCompleteReminder(ctx context.Context, s Source, a completeReminder) (Change, error) {
	do, done := Complete, true
	if a.Undo {
		do, done = Reopen, false
	}
	c, err := existing(ctx, s, Reminders, do, a.ID, false)
	if err == nil && c.Was.Done == done {
		err = errors.New("nothing to do, it is that way already")
	}
	c.Set = &Fields{Done: &done}
	return c, err
}

func planDeleteReminder(ctx context.Context, s Source, a one) (Change, error) {
	return existing(ctx, s, Reminders, Delete, a.ID, false)
}

func moved(ctx context.Context, s Source, c Change, to *string) (Change, error) {
	if which := text(to); which != "" {
		if err := put(ctx, s, &c, which); err != nil {
			return c, err
		}
	}
	if f := *c.Set; f.Place == nil && f.Title == nil && f.Notes == nil && f.Location == nil && f.Start == nil && f.Due == nil && f.Priority == nil && f.Alerts == nil {
		return c, errors.New("nothing was given to change")
	}
	return c, nil
}

func named(title string) error {
	if strings.TrimSpace(title) == "" {
		return errors.New("title must not be empty")
	}
	return nil
}

func ahead(alerts []int) error {
	if slices.ContainsFunc(alerts, func(m int) bool { return m < 0 }) {
		return errors.New("alerts are minutes before the start, so 0 or more")
	}
	return nil
}

func text(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
