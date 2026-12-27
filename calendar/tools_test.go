package calendar_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/liustack/mywhale/calendar"
	"github.com/liustack/mywhale/calendar/calendartest"
)

// desk is a whale's side of the tools.
type desk struct {
	*calendartest.Diary
	t      *testing.T
	lines  map[calendar.Kind]*mcp.ClientSession
	denied []calendar.Access
}

func open(t *testing.T) *desk {
	t.Helper()
	d := &desk{Diary: calendartest.New(), t: t, lines: map[calendar.Kind]*mcp.ClientSession{}}
	for _, k := range calendar.Kinds {
		here, there := mcp.NewInMemoryTransports()
		server := calendar.Server(k, d, func(a calendar.Access) { d.denied = append(d.denied, a) })
		if _, err := server.Connect(t.Context(), there, nil); err != nil {
			t.Fatal(err)
		}
		line, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(t.Context(), here, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { line.Close() })
		d.lines[k] = line
	}
	return d
}

type obj = map[string]any

func (d *desk) try(k calendar.Kind, tool string, args obj) (string, bool) {
	d.t.Helper()
	res, err := d.lines[k].CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		d.t.Fatal(err)
	}
	return res.Content[0].(*mcp.TextContent).Text, !res.IsError
}

func (d *desk) call(k calendar.Kind, tool string, args obj) string {
	d.t.Helper()
	said, ok := d.try(k, tool, args)
	if !ok {
		d.t.Fatalf("%s was refused: %s", tool, said)
	}
	return said
}

func has(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(text, p) {
			t.Errorf("no %q in:\n%s", p, text)
		}
	}
}

func hasNot(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if strings.Contains(text, p) {
			t.Errorf("%q should not be in:\n%s", p, text)
		}
	}
}

func TestOnlyToolsThatChangeSomethingAreToBeAskedAbout(t *testing.T) {
	d := open(t)
	reading := map[calendar.Kind][]string{}
	for k, line := range d.lines {
		for tool, err := range line.Tools(t.Context(), nil) {
			if err != nil {
				t.Fatal(err)
			}
			if tool.Annotations.ReadOnlyHint {
				reading[k] = append(reading[k], tool.Name)
			}
			schema, _ := json.Marshal(tool.InputSchema)
			hasNot(t, string(schema), `"null"`)
		}
		slices.Sort(reading[k])
	}
	want := map[calendar.Kind][]string{
		calendar.Events:    {"list_calendars", "list_events", "read_event"},
		calendar.Reminders: {"list_reminder_lists", "list_reminders", "read_reminder"},
	}
	if fmt.Sprint(reading) != fmt.Sprint(want) {
		t.Errorf("read only are %v, want %v", reading, want)
	}
}

func TestListEvents(t *testing.T) {
	d := open(t)
	d.Add(calendar.Events, calendar.Entry{Title: "Dentist", Start: "2026-12-29T15:00", End: "2026-12-29T16:00", Location: "Main St", People: 2, Alerts: []int{30}})
	d.Add(calendar.Events, calendar.Entry{Title: "Trip", Start: "2026-12-30", End: "2027-01-02", PlaceID: "work"})
	d.Add(calendar.Events, calendar.Entry{Title: "Spring", Start: "2027-03-20", PlaceID: "holidays", Notes: "about a dentist"})

	week := d.call(calendar.Events, "list_events", nil)
	has(t, week, "It is Monday 2026-12-28 09:30, Asia/Shanghai. 2 events found.",
		`Tue 2026-12-29 15:00 to 16:00: "Dentist" in "Home", at "Main St", reminds 30 minutes before, 2 others invited, id calendar-1@`,
		`Wed 2026-12-30 to Sat 2027-01-02 all day: "Trip" in "Work"`)
	has(t, d.call(calendar.Events, "list_events", obj{"query": "DENTIST"}), "2 events", "Dentist", "Spring", "read only")
	has(t, d.call(calendar.Events, "list_events", obj{"calendar": "work"}), "1 events", "Trip")
	has(t, d.call(calendar.Events, "list_events", obj{"from": "2027-03-20", "to": "2027-03-20"}), "1 events", "Spring")

	for _, x := range []struct {
		args obj
		want string
	}{
		{obj{"calendar": "Wrok"}, `no calendar named "Wrok", there are: Home, Work, Holidays`},
		{obj{"from": "tomorrow"}, "from must be a day like"},
		{obj{"from": "2026-12-30", "to": "2026-12-29"}, "to is before from"},
		{obj{"from": "2020-01-01", "to": "2026-12-29"}, "too long"},
		{obj{"day": "2020-01-01"}, `unknown field "day"`},
	} {
		if said, ok := d.try(calendar.Events, "list_events", x.args); ok || !strings.Contains(said, x.want) {
			t.Errorf("%v: %q, want %q", x.args, said, x.want)
		}
	}
}

func TestWhatIsLeftOutOfAListIsSaid(t *testing.T) {
	d := open(t)
	long := strings.Repeat("和", 300)
	for range 203 {
		d.Add(calendar.Events, calendar.Entry{Title: "x", Start: "2026-12-29", Notes: long})
	}
	said := d.call(calendar.Events, "list_events", nil)
	has(t, said, "203 events found. Only the first 200 are here", "the other 3", "notes begin")
	if n := strings.Count(said, "\n"); n != 200 {
		t.Errorf("%d lines", n)
	}
	has(t, d.call(calendar.Events, "read_event", obj{"id": d.Entries(calendar.Events)[0].ID}), `notes "`+long+`"`)
}

func TestCreateEvent(t *testing.T) {
	d := open(t)
	has(t, d.call(calendar.Events, "create_event", obj{"title": "Lunch", "start": "2026-12-29T12:00", "calendar": "Work", "alerts": []int{10}}),
		`Added: Tue 2026-12-29 12:00 to 13:00: "Lunch" in "Work"`)
	d.call(calendar.Events, "create_event", obj{"title": "Off", "start": "2026-12-31", "end": "2027-01-03", "every": "year", "until": "2030-01-01"})
	set := d.Asked(calendar.AskSave)[1].Set
	if *set.Place != "home" || set.Every != "year" || set.Until != "2030-01-01" || *set.End != "2027-01-03" {
		t.Errorf("asked for %+v", set)
	}
	for _, x := range []struct {
		args obj
		want string
	}{
		{obj{"title": " ", "start": "2026-12-29"}, "title must not be empty"},
		{obj{"title": "x", "start": "2026-12-29T15:00", "end": "2026-12-29T15:00"}, "end must be after start"},
		{obj{"title": "x", "start": "2026-12-29", "end": "2026-12-29T15:00"}, "both be days"},
		{obj{"title": "x", "start": "2026-12-29", "until": "2026-12-31"}, "until goes with every"},
		{obj{"title": "x", "start": "2026-12-29", "alerts": []int{-5}}, "minutes before"},
		{obj{"title": "x", "start": "2026-12-29", "calendar": "Holidays"}, `can read "Holidays" but not change it`},
	} {
		if said, ok := d.try(calendar.Events, "create_event", x.args); ok || !strings.Contains(said, x.want) {
			t.Errorf("%v: %q, want %q", x.args, said, x.want)
		}
	}
	if n := len(d.Entries(calendar.Events)); n != 2 {
		t.Errorf("%d events", n)
	}
}

func TestUpdateChangesOnlyWhatIsGiven(t *testing.T) {
	d := open(t)
	e := d.Add(calendar.Events, calendar.Entry{Title: "Dentist", Start: "2026-12-29T15:00", End: "2026-12-29T16:00", Notes: "bring card", Location: "Main St"})
	d.call(calendar.Events, "update_event", obj{"id": e.ID, "start": "2026-12-30T09:00", "location": ""})
	got := d.Entries(calendar.Events)[0]
	if got.Start != "2026-12-30T09:00" || got.Location != "" || got.Notes != "bring card" || got.Title != "Dentist" || got.Place != "Home" {
		t.Errorf("it is %+v", got)
	}
	// It was moved, so the old id is of nothing now.
	if said, ok := d.try(calendar.Events, "delete_event", obj{"id": e.ID}); ok || !strings.Contains(said, "List again") {
		t.Error(said)
	}
	for _, x := range []struct {
		args obj
		want string
	}{
		{obj{"id": got.ID}, "nothing was given"},
		{obj{"id": got.ID, "end": "2026-12-30T10:00"}, "end needs start"},
		{obj{"id": got.ID, "title": "x", "later": true}, "does not repeat"},
	} {
		if said, ok := d.try(calendar.Events, "update_event", x.args); ok || !strings.Contains(said, x.want) {
			t.Errorf("%v: %q, want %q", x.args, said, x.want)
		}
	}
}

func TestReminders(t *testing.T) {
	d := open(t)
	has(t, d.call(calendar.Reminders, "create_reminder", obj{"title": "Call mum", "due": "2026-12-29T18:00", "priority": "high"}),
		`Added: "Call mum" in "To do", due Tue 2026-12-29 18:00, high priority, id reminders-1`)
	d.call(calendar.Reminders, "create_reminder", obj{"title": "Milk", "list": "shopping"})
	has(t, d.call(calendar.Reminders, "list_reminders", nil), "2 reminders", "Milk", "no due date", "Call mum")
	has(t, d.call(calendar.Reminders, "list_reminders", obj{"to": "2026-12-31"}), "1 reminders", "Call mum")

	has(t, d.call(calendar.Reminders, "complete_reminder", obj{"id": "reminders-2"}), `Completed: "Milk"`, "completed 2026-12-28 09:30")
	has(t, d.call(calendar.Reminders, "list_reminders", obj{"completed": true}), "1 completed reminders", "Milk")
	if said, ok := d.try(calendar.Reminders, "complete_reminder", obj{"id": "reminders-2"}); ok {
		t.Error(said)
	}
	d.call(calendar.Reminders, "complete_reminder", obj{"id": "reminders-2", "undo": true})
	d.call(calendar.Reminders, "update_reminder", obj{"id": "reminders-1", "due": "", "priority": "none"})
	has(t, d.call(calendar.Reminders, "delete_reminder", obj{"id": "reminders-2"}), `Deleted "Milk"`)
	left := d.Entries(calendar.Reminders)
	if len(left) != 1 || left[0].Due != "" || left[0].Priority != 0 {
		t.Errorf("left %+v", left)
	}
	if said, ok := d.try(calendar.Reminders, "create_reminder", obj{"title": "x", "every": "day"}); ok || !strings.Contains(said, "needs due") {
		t.Error(said)
	}
}

func TestWithoutPermission(t *testing.T) {
	d := open(t)
	d.Allow(calendar.None, calendar.Events)
	said, ok := d.try(calendar.Events, "list_events", nil)
	if ok || !strings.Contains(said, "has not allowed MyWhale to use the calendar") {
		t.Error(said)
	}
	if fmt.Sprint(d.denied) != "[none]" {
		t.Errorf("heard of %v", d.denied)
	}
	d.call(calendar.Reminders, "list_reminders", nil)
	if n := len(d.Asked(calendar.AskRequest)); n != 0 {
		t.Errorf("a call had macOS ask the user %d times", n)
	}
}

func TestAddOnly(t *testing.T) {
	d := open(t)
	d.Allow(calendar.AddOnly, calendar.Events)
	d.call(calendar.Events, "create_event", obj{"title": "Lunch", "start": "2026-12-29T12:00"})
	for tool, args := range map[string]obj{
		"list_events": nil, "delete_event": {"id": "calendar-1@2026-12-29T12:00"},
		"create_event": {"title": "Lunch", "start": "2026-12-29T12:00", "calendar": "Work"},
	} {
		if said, ok := d.try(calendar.Events, tool, args); ok || !strings.Contains(said, "add new events and nothing else") {
			t.Errorf("%s: %s", tool, said)
		}
	}
}

func TestLookSaysWhatWillChangeAndChangesNothing(t *testing.T) {
	d := open(t)
	e := d.Add(calendar.Events, calendar.Entry{Title: "Standup", Start: "2026-12-29T10:00", End: "2026-12-29T10:15", Repeats: true, People: 3})
	look := func(tool, args string) *calendar.Change {
		t.Helper()
		c, err := calendar.Look(t.Context(), d, calendar.Events, tool, json.RawMessage(args))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	if c := look("delete_event", `{"id":"`+e.ID+`","later":true}`); c.Do != calendar.Delete || c.Was.Title != "Standup" || c.Was.People != 3 || !c.Later {
		t.Errorf("a delete is %+v", c)
	}
	if c := look("update_event", `{"id":"`+e.ID+`","calendar":"Work"}`); c.Do != calendar.Update || c.Place != "Work" || *c.Set.Place != "work" {
		t.Errorf("an update is %+v", c)
	}
	if c := look("create_event", `{"title":"Lunch","start":"2026-12-29T12:00"}`); c.Do != calendar.Create || c.Was != nil || c.Place != "Home" {
		t.Errorf("a new one is %+v", c)
	}
	if c := look("list_events", `{}`); c != nil {
		t.Errorf("reading is %+v", c)
	}
	if _, err := calendar.Look(t.Context(), d, calendar.Events, "delete_event", json.RawMessage(`{"id":"gone"}`)); err == nil {
		t.Error("the user would be asked about an event that is not there")
	}
	if len(d.Asked(calendar.AskSave))+len(d.Asked(calendar.AskDelete)) != 0 {
		t.Error("looking changed something")
	}
}
