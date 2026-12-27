package calendar

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	mostEntries = 200  // of one list
	shortNotes  = 200  // characters of notes in a list
	mostDays    = 1400 // EventKit looks at four years and says nothing about the rest
)

func placeWord(k Kind) string {
	return map[Kind]string{Events: "calendar", Reminders: "list of reminders"}[k]
}

// clock is the line a list begins with. Without it "tomorrow" is a guess.
func (a Answer) clock() (string, error) {
	now, err := time.Parse(timeForm, a.Now)
	return fmt.Sprintf("It is %s, %s.", now.Format("Monday 2006-01-02 15:04"), a.Zone), err
}

func listPlaces(k Kind) func(context.Context, Source, struct{}) (string, error) {
	return func(ctx context.Context, s Source, _ struct{}) (string, error) {
		all, err := ask[[]Place](ctx, s, Question{Ask: AskPlaces, Kind: k})
		if err != nil {
			return "", err
		}
		lines := []string{fmt.Sprintf("%d in all.", len(all))}
		for _, p := range all {
			line := fmt.Sprintf("- %q in account %q", p.Name, p.Account)
			if p.Usual {
				line += ", new ones go here"
			}
			if !p.Writable {
				line += ", read only"
			}
			lines = append(lines, line+", id "+p.ID)
		}
		return strings.Join(lines, "\n"), nil
	}
}

func eventsIn(ctx context.Context, s Source, a listEvents) (string, error) {
	q := Question{Ask: AskList, Kind: Events, From: a.From, To: a.To}
	back, days := 0, 7
	if a.Query != "" && a.From == "" && a.To == "" {
		back, days = 365, 365
	}
	switch {
	case a.From == "" && a.To == "":
		q.Back, q.Ahead = &back, &days
	case a.From == "":
		return "", errors.New("to needs from with it")
	case a.To == "":
		if _, _, err := moment("from", a.From); err != nil {
			return "", err
		}
		q.Ahead = &days
	default:
		if err := within(a.From, a.To); err != nil {
			return "", err
		}
	}
	return list(ctx, s, q, a.Calendar, a.Query)
}

func remindersIn(ctx context.Context, s Source, a listReminders) (string, error) {
	q := Question{Ask: AskList, Kind: Reminders, From: a.From, To: a.To, Done: a.Completed}
	if a.From == "" && a.To == "" && a.Completed {
		month := 30
		q.Back = &month
	}
	from, to := a.From, a.To
	if from == "" {
		from = to
	}
	if to == "" {
		to = from
	}
	if from != "" {
		if err := within(from, to); err != nil {
			return "", err
		}
	}
	return list(ctx, s, q, a.List, a.Query)
}

func within(from, to string) error {
	a, _, err := moment("from", from)
	if err != nil {
		return err
	}
	b, _, err := moment("to", to)
	switch {
	case err != nil:
		return err
	case b.Before(a) && b.Format(dayForm) != a.Format(dayForm):
		return errors.New("to is before from")
	case b.Sub(a) > mostDays*24*time.Hour:
		return fmt.Errorf("the range is too long, the most is %d days", mostDays)
	}
	return nil
}

func list(ctx context.Context, s Source, q Question, place, query string) (string, error) {
	var places []Place
	if place != "" {
		var err error
		if places, err = find(ctx, s, q.Kind, place); err != nil {
			return "", err
		}
	}
	a, err := s.Ask(ctx, q)
	if err != nil {
		return "", err
	}
	var all []Entry
	if err := json.Unmarshal(a.Result, &all); err != nil {
		return "", err
	}
	all = slices.DeleteFunc(all, func(e Entry) bool {
		return place != "" && !slices.ContainsFunc(places, func(p Place) bool { return p.ID == e.PlaceID }) || !e.has(query)
	})
	head, err := a.clock()
	if err != nil {
		return "", err
	}
	what := map[Kind]string{Events: "events", Reminders: "reminders"}[q.Kind]
	if q.Done {
		what = "completed reminders"
	}
	head += fmt.Sprintf(" %d %s found.", len(all), what)
	if left := len(all) - mostEntries; left > 0 {
		all = all[:mostEntries]
		head += fmt.Sprintf(" Only the first %d are here, so ask for less at a time to see the other %d.", mostEntries, left)
	}
	lines := []string{head}
	for _, e := range all {
		line, err := e.line(q.Kind, shortNotes)
		if err != nil {
			return "", err
		}
		lines = append(lines, "- "+line)
	}
	return strings.Join(lines, "\n"), nil
}

func (e Entry) has(query string) bool {
	in := strings.ToLower(e.Title + "\n" + e.Location + "\n" + e.Notes)
	return strings.Contains(in, strings.ToLower(strings.TrimSpace(query)))
}

func read(k Kind) func(context.Context, Source, one) (string, error) {
	return func(ctx context.Context, s Source, a one) (string, error) {
		e, err := ask[Entry](ctx, s, Question{Ask: AskOne, Kind: k, ID: a.ID})
		if err != nil {
			return "", err
		}
		return e.line(k, 0)
	}
}

func withDay(at string) (string, error) {
	t, whole, err := moment("the time", at)
	if whole {
		return t.Format("Mon 2006-01-02"), err
	}
	return t.Format("Mon 2006-01-02 15:04"), err
}

// line writes an entry in one, quoting what users wrote. notes is how many
// characters of them there may be, 0 for all.
func (e Entry) line(k Kind, notes int) (string, error) {
	var b strings.Builder
	if k == Events {
		from, err := withDay(e.Start)
		if err != nil {
			return "", err
		}
		b.WriteString(from)
		if e.End != e.Start {
			to, err := withDay(e.End)
			if err != nil {
				return "", err
			}
			if day, _, _ := strings.Cut(e.Start, "T"); strings.HasPrefix(e.End, day+"T") {
				_, to, _ = strings.Cut(e.End, "T")
			}
			b.WriteString(" to " + to)
		}
		if !strings.Contains(e.Start, "T") {
			b.WriteString(" all day")
		}
		b.WriteString(": ")
	}
	fmt.Fprintf(&b, "%q in %q", e.Title, e.Place)
	if k == Reminders {
		b.WriteString(", ")
		if e.Due == "" {
			b.WriteString("no due date")
		} else {
			due, err := withDay(e.Due)
			if err != nil {
				return "", err
			}
			b.WriteString("due " + due)
		}
	}
	if e.Location != "" {
		fmt.Fprintf(&b, ", at %q", e.Location)
	}
	switch {
	case e.Done:
		b.WriteString(", completed " + strings.Replace(e.Finished, "T", " ", 1))
	case e.Priority > 0 && e.Priority < 5:
		b.WriteString(", high priority")
	case e.Priority == 5:
		b.WriteString(", medium priority")
	case e.Priority > 5:
		b.WriteString(", low priority")
	}
	if e.Repeats {
		b.WriteString(", repeats")
	}
	for _, m := range e.Alerts {
		fmt.Fprintf(&b, ", reminds %d minutes before", m)
	}
	if e.People > 0 {
		fmt.Fprintf(&b, ", %d others invited", e.People)
	}
	if !e.Writable {
		b.WriteString(", read only")
	}
	if e.URL != "" {
		fmt.Fprintf(&b, ", link %q", e.URL)
	}
	if r := []rune(e.Notes); notes > 0 && len(r) > notes {
		fmt.Fprintf(&b, ", notes begin %q", string(r[:notes]))
	} else if len(r) > 0 {
		fmt.Fprintf(&b, ", notes %q", e.Notes)
	}
	b.WriteString(", id " + e.ID)
	return b.String(), nil
}

// said tells the model how a change went, from what is there now.
func (c Change) said(a Answer) (string, error) {
	if c.Do == Delete {
		if c.Later {
			return fmt.Sprintf("Deleted %q and the later ones of the series.", c.Was.Title), nil
		}
		return fmt.Sprintf("Deleted %q.", c.Was.Title), nil
	}
	var e Entry
	if err := json.Unmarshal(a.Result, &e); err != nil {
		return "", err
	}
	line, err := e.line(c.Kind, shortNotes)
	return map[Do]string{Create: "Added: ", Update: "It is now: ", Complete: "Completed: ", Reopen: "Open again: "}[c.Do] + line, err
}
