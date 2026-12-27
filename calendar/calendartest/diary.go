// Package calendartest has a calendar that is nobody's, for tests.
package calendartest

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/liustack/mywhale/calendar"
)

const (
	dayForm  = "2006-01-02"
	timeForm = "2006-01-02T15:04"
)

// Diary is a calendar.Source in memory. It is always 9:30 in the morning of Today.
type Diary struct {
	Today string // 2026-12-28

	mu      sync.Mutex
	access  map[calendar.Kind]calendar.Access
	choices map[calendar.Kind]calendar.Access
	places  map[calendar.Kind][]calendar.Place
	entries map[calendar.Kind][]calendar.Entry
	asked   []calendar.Question
	made    int
}

// New gives an empty one with everything allowed. Each Kind has a usual place, a
// second one and one that is read only.
func New() *Diary {
	d := &Diary{
		Today:   "2026-12-28", // a Monday
		access:  map[calendar.Kind]calendar.Access{},
		choices: map[calendar.Kind]calendar.Access{},
		places: map[calendar.Kind][]calendar.Place{
			calendar.Events: {
				{ID: "home", Name: "Home", Account: "iCloud", Writable: true, Usual: true},
				{ID: "work", Name: "Work", Account: "Exchange", Writable: true},
				{ID: "holidays", Name: "Holidays", Account: "Subscribed"},
			},
			calendar.Reminders: {
				{ID: "todo", Name: "To do", Account: "iCloud", Writable: true, Usual: true},
				{ID: "shopping", Name: "Shopping", Account: "iCloud", Writable: true},
				{ID: "team", Name: "Team", Account: "Exchange"},
			},
		},
		entries: map[calendar.Kind][]calendar.Entry{},
	}
	for _, k := range calendar.Kinds {
		d.access[k], d.choices[k] = calendar.All, calendar.All
	}
	return d
}

// Allow sets what macOS allows for all kinds given, or for both.
func (d *Diary) Allow(a calendar.Access, ks ...calendar.Kind) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(ks) == 0 {
		ks = calendar.Kinds
	}
	for _, k := range ks {
		d.access[k] = a
	}
}

// Choose says what the user answers when macOS asks.
func (d *Diary) Choose(k calendar.Kind, a calendar.Access) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.choices[k] = a
}

// Add puts an entry in and gives it as it then is. Without a PlaceID it goes to the
// usual place.
func (d *Diary) Add(k calendar.Kind, e calendar.Entry) calendar.Entry {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.add(k, e)
}

func (d *Diary) add(k calendar.Kind, e calendar.Entry) calendar.Entry {
	i := slices.IndexFunc(d.places[k], func(p calendar.Place) bool { return p.ID == cmp.Or(e.PlaceID, d.places[k][0].ID) })
	p := d.places[k][i]
	e.PlaceID, e.Place, e.Account, e.Writable = p.ID, p.Name, p.Account, p.Writable
	d.made++
	e.ID = fmt.Sprintf("%s-%d", k, d.made)
	if k == calendar.Events {
		e.End = cmp.Or(e.End, e.Start)
		e.ID += "@" + e.Start
	}
	d.entries[k] = append(d.entries[k], e)
	return e
}

// Entries gives what there is.
func (d *Diary) Entries(k calendar.Kind) []calendar.Entry {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.entries[k])
}

// Asked gives the questions of a sort there were.
func (d *Diary) Asked(what string) []calendar.Question {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(d.asked), func(q calendar.Question) bool { return q.Ask != what })
}

// Ask is calendar.Source.
func (d *Diary) Ask(ctx context.Context, q calendar.Question) (calendar.Answer, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.asked = append(d.asked, q)
	res, err := d.answer(q)
	if err != nil {
		return calendar.Answer{}, err
	}
	raw, err := json.Marshal(res)
	return calendar.Answer{Result: raw, Now: d.Today + "T09:30", Zone: "Asia/Shanghai"}, err
}

func (d *Diary) answer(q calendar.Question) (any, error) {
	k := q.Kind
	switch q.Ask {
	case calendar.AskAccess:
		return d.access, nil
	case calendar.AskRequest:
		if d.access[k] == calendar.Unasked {
			d.access[k] = d.choices[k]
		}
		return d.access, nil
	}
	if have := d.access[k]; have != calendar.All && !(have == calendar.AddOnly && q.Ask == calendar.AskSave && q.ID == "") {
		return nil, &calendar.Refused{Code: calendar.NotAllowed, Message: string(have)}
	}
	switch q.Ask {
	case calendar.AskPlaces:
		return d.places[k], nil
	case calendar.AskList:
		return d.list(q), nil
	}
	i := slices.IndexFunc(d.entries[k], func(e calendar.Entry) bool { return e.ID == q.ID })
	if i < 0 && (q.ID != "" || q.Ask != calendar.AskSave) {
		return nil, &calendar.Refused{Code: calendar.NotFound}
	}
	switch q.Ask {
	case calendar.AskOne:
		return d.entries[k][i], nil
	case calendar.AskDelete:
		d.entries[k] = slices.Delete(d.entries[k], i, i+1)
		return struct{}{}, nil
	case calendar.AskSave:
		if i < 0 {
			e := calendar.Entry{Repeats: q.Set.Every != ""}
			d.write(&e, *q.Set)
			return d.add(k, e), nil
		}
		e := &d.entries[k][i]
		d.write(e, *q.Set)
		if at := slices.IndexFunc(d.places[k], func(p calendar.Place) bool { return p.ID == e.PlaceID }); at >= 0 {
			e.Place = d.places[k][at].Name
		}
		if id, _, ok := strings.Cut(e.ID, "@"); ok {
			e.ID = id + "@" + e.Start
		}
		return *e, nil
	}
	return nil, &calendar.Refused{Code: "bad_request", Message: q.Ask}
}

func (d *Diary) write(e *calendar.Entry, set calendar.Fields) {
	for from, to := range map[*string]*string{
		set.Place: &e.PlaceID, set.Title: &e.Title, set.Notes: &e.Notes, set.Location: &e.Location,
		set.Start: &e.Start, set.End: &e.End, set.Due: &e.Due,
	} {
		if from != nil {
			*to = *from
		}
	}
	if set.Start != nil && set.End == nil {
		e.End = *set.Start
		if at, err := time.Parse(timeForm, *set.Start); err == nil {
			e.End = at.Add(time.Hour).Format(timeForm)
		}
	}
	if set.Alerts != nil {
		e.Alerts = set.Alerts
	}
	if set.Priority != nil {
		e.Priority = *set.Priority
	}
	if set.Done != nil {
		e.Done, e.Finished = *set.Done, ""
		if e.Done {
			e.Finished = d.Today + "T09:30"
		}
	}
}

func (d *Diary) list(q calendar.Question) []calendar.Entry {
	today, err := time.Parse(dayForm, d.Today)
	if err != nil {
		panic(err)
	}
	from, to := q.From, q.To
	if from == "" && q.Back != nil {
		from = today.AddDate(0, 0, -*q.Back).Format(dayForm)
	}
	if to == "" && q.Ahead != nil {
		if q.From != "" {
			if today, err = time.Parse(dayForm, q.From[:len(dayForm)]); err != nil {
				panic(err)
			}
		}
		to = today.AddDate(0, 0, *q.Ahead).Format(dayForm)
	}
	out := []calendar.Entry{}
	for _, e := range d.entries[q.Kind] {
		first, last := e.Start, e.End
		if q.Kind == calendar.Reminders {
			if e.Done != q.Done {
				continue
			}
			first = e.Due
			if e.Done {
				first = e.Finished
			}
			if last = first; first == "" && (from != "" || to != "") {
				continue
			}
		}
		// A day sorts before its hours, and as an end it has all of them.
		if last+"~" < from || to != "" && first > to+"~" {
			continue
		}
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b calendar.Entry) int { return strings.Compare(a.Start+a.Due, b.Start+b.Due) })
	return out
}
