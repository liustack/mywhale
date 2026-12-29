package engine_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/calendar"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

func events(w *enginetest.World) engine.CalendarUse {
	w.T.Helper()
	all, err := w.Calendars(ctx)
	w.Must(err)
	return all[slices.IndexFunc(all, func(u engine.CalendarUse) bool { return u.Kind == engine.CalendarEvents })]
}

// calendarOn has the calendar on for all whales, and lets dsh take it in.
func calendarOn(w *enginetest.World) {
	w.T.Helper()
	w.Must(w.SetCalendar(ctx, engine.CalendarEvents, true))
	w.Sleep(3 * time.Second)
}

// viaCalendar plays a whale that calls one tool of the calendar.
func viaCalendar(tool, args string, got *string) enginetest.Scene {
	return func(t *enginetest.Turn) { *got, _ = t.Theirs("mac-calendar", tool, args) }
}

func TestOneSwitchAndOneQuestionOfMacOS(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Diary.Allow(calendar.Unasked)
		if u := events(w); u.On || !u.Supported || !u.Usable || u.Access != engine.AccessNotLooked || u.Connector != 0 {
			t.Errorf("at first: %+v", u)
		}
		calendarOn(w)
		if u := events(w); !u.On || u.Asking || !u.Ready() {
			t.Errorf("then: %+v", u)
		}
		if asked := w.Diary.Asked(calendar.AskRequest); len(asked) != 1 || asked[0].Kind != calendar.Events {
			t.Errorf("macOS was to ask %+v", asked)
		}
		w.Diary.Add(calendar.Events, calendar.Entry{Title: "牙医", Start: "2026-12-29T15:00", End: "2026-12-29T16:00"})
		var got string
		w.Dsh.Play(id, viaCalendar("list_events", "{}", &got))
		w.Say(id, "明天有什么")
		if !strings.Contains(got, `"牙医"`) {
			t.Errorf("the whale reads %q", got)
		}
		if n := cardsOpen(w); n != 0 {
			t.Errorf("%d cards for reading", n)
		}

		// Who may use it is apart from the switch, and is the same after off and on.
		other := w.NewWhale("阿白", "")
		w.Must(w.SetConnectorForEveryone(ctx, events(w).Connector, false))
		w.Must(w.SetConnectorForWhale(ctx, events(w).Connector, id, true))
		if u := events(w); !u.On || u.Everyone {
			t.Errorf("for one by name: %+v", u)
		}
		w.Must(w.SetCalendar(ctx, engine.CalendarEvents, false))
		w.Sleep(3 * time.Second)
		if u := events(w); u.On {
			t.Errorf("switched off: %+v", u)
		}
		if x := plug(w, id, "mac-calendar"); x.State != engine.ConnectorOff {
			t.Errorf("off is not off for a whale: %+v", x)
		}
		w.Must(w.SetCalendar(ctx, engine.CalendarEvents, true))
		w.Sleep(3 * time.Second)
		if c := plug(w, id, "mac-calendar").Connector; c.Everyone || c.Off {
			t.Errorf("the connector: %+v", c)
		}
		w.Dsh.Play(other, func(t *enginetest.Turn) { got, _ = t.Ours("connector_offer", map[string]any{"which": "calendar"}) })
		w.Say(other, "明天有什么")
		if !strings.Contains(got, "has not let you use it") || led(t, w, other) != 1 {
			t.Errorf("one that is not named reads %q, %d cards", got, led(t, w, other))
		}
		w.Dsh.Play(id, viaCalendar("list_events", "{}", &got))
		w.Say(id, "明天有什么")
		if !strings.Contains(got, `"牙医"`) {
			t.Errorf("the one named reads %q", got)
		}
	}, newSystem)
}

// It must never happen that something in the calendar is changed or deleted before
// the user has said yes, nor that they do not know what.
func TestTheUserIsAskedAboutWhatChangesInTheCalendar(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		calendarOn(w)
		e := w.Diary.Add(calendar.Events, calendar.Entry{Title: "周会", Start: "2026-12-29T10:00", End: "2026-12-29T11:00", Repeats: true, People: 3})
		var got string
		w.Dsh.Play(id, viaCalendar("delete_event", `{"id":"`+e.ID+`","later":true}`, &got))
		w.Say(id, "周会不开了")
		w.Sleep(time.Hour)
		a := w.Waits()
		if c := a.Change; c == nil || c.Do != calendar.Delete || c.Was.Title != "周会" || c.Was.People != 3 || !c.Later {
			t.Fatalf("the card is about %+v", a.Change)
		}
		if len(a.Loss.Things) != 1 || a.Loss.Things[0].Kind != approval.LostSeries || !slices.Equal(a.Loss.Things[0].Targets, []string{"周会"}) {
			t.Errorf("what is lost: %+v", a.Loss)
		}
		if n := len(w.Diary.Entries(calendar.Events)); n != 1 {
			t.Fatal("deleted before any answer")
		}
		w.Must(w.Deny(ctx, a.ID))
		w.Settle()
		if n := len(w.Diary.Entries(calendar.Events)); n != 1 || !strings.Contains(got, "The user said no") {
			t.Errorf("after a no there are %d, and the whale reads %q", n, got)
		}

		w.Dsh.Play(id, viaCalendar("create_event", `{"title":"午饭","start":"2026-12-29T12:00"}`, &got))
		w.Say(id, "明天中午约午饭")
		a = w.Waits()
		if a.Change.Do != calendar.Create || a.Change.Place != "Home" || !a.Loss.None() {
			t.Errorf("a new one: %+v, %+v", a.Change, a.Loss)
		}
		w.Must(w.Approve(ctx, a.ID))
		w.Settle()
		if all := w.Diary.Entries(calendar.Events); len(all) != 2 || all[1].Title != "午饭" {
			t.Errorf("there is %+v", all)
		}

		// What cannot be done is not asked about.
		w.Dsh.Play(id, viaCalendar("delete_event", `{"id":"gone@1"}`, &got))
		w.Say(id, "删掉那个")
		if n := cardsOpen(w); n != 0 || !strings.Contains(got, "List again") {
			t.Errorf("%d cards, and the whale reads %q", n, got)
		}
	}, newSystem)
}

// Even a new event is only allowed on its card: a shared calendar tells others.
func TestTheCalendarIsNotChangedFromANotification(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		calendarOn(w)
		var got string
		w.Dsh.Play(id, viaCalendar("create_event", `{"title":"午饭","start":"2026-12-29T12:00"}`, &got))
		w.Say(id, "明天中午约午饭")
		w.Sleep(2 * time.Minute)
		a := w.Waits()
		if n := w.Notifications(); len(n) != 1 || n[0].Offer != engine.OfferNone {
			t.Errorf("notifications: %+v", n)
		}
		for _, do := range []engine.PressKind{engine.PressApprove, engine.PressDeny} {
			if err := w.Press(ctx, press(a, do)); !errors.Is(err, engine.ErrLookFirst) {
				t.Errorf("a press of %s gave %v", do, err)
			}
		}
		if n := len(w.Diary.Entries(calendar.Events)); n != 0 {
			t.Error("something is in the calendar")
		}
		w.Must(w.Deny(ctx, a.ID))
	})
}

// A trial run reads the calendar and changes nothing in it, whatever the user lets
// the whale do. What it would have changed is told by what is there.
func TestATrialLeavesTheCalendarAlone(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		calendarOn(w)
		w.Must(w.SetConnectorTool(ctx, events(w).Connector, "create_event", engine.ToolDirect))
		e := w.Diary.Add(calendar.Events, calendar.Entry{Title: "周会", Start: "2026-12-29T10:00", End: "2026-12-29T11:00"})
		r := makeRoutine(w, id, daily("排日程"))
		w.Dsh.PlayLook(id, func(t *enginetest.Turn) {
			for _, call := range []struct{ tool, args, want string }{
				{"list_events", "{}", "周会"},
				{"create_event", `{"title":"午饭","start":"2026-12-29T12:00"}`, "Not done"},
				{"delete_event", `{"id":"` + e.ID + `"}`, "Not done"},
				{"delete_event", `{"id":"no such"}`, "Not found"},
			} {
				if answer, _ := t.Theirs("mac-calendar", call.tool, call.args); !strings.Contains(answer, call.want) {
					w.T.Errorf("%s answers %q", call.tool, answer)
				}
			}
			t.Say("以后每天排好日程")
		})
		try(w, r.ID)
		if all := w.Diary.Entries(calendar.Events); len(all) != 1 || all[0].Title != "周会" {
			t.Errorf("in the calendar: %+v", all)
		}
		if n := cardsOpen(w); n != 0 {
			t.Errorf("the user is asked %d times", n)
		}
		x := tried(w, r.ID)
		if len(x.Held) != 2 || x.Held[0].Asks || !x.Held[1].Asks {
			t.Fatalf("held: %+v", x.Held)
		}
		if c := x.Held[0].Change; c == nil || c.Do != calendar.Create || *c.Set.Title != "午饭" {
			t.Errorf("the new one: %+v", c)
		}
		if c := x.Held[1].Change; c == nil || c.Do != calendar.Delete || c.Was.Title != "周会" {
			t.Errorf("the one to go: %+v", c)
		}
	}, newSystem)
}

func cardsOpen(w *enginetest.World) int {
	w.T.Helper()
	w.Settle()
	all, err := w.Waiting(ctx)
	w.Must(err)
	return len(all)
}

func led(t *testing.T, w *enginetest.World, id int64) (n int) {
	t.Helper()
	ms, err := w.Messages(ctx, id, 0, 100)
	w.Must(err)
	for _, m := range ms {
		if m.Notice != nil && m.Notice.Kind == engine.NoticeConnect && m.Notice.Detail == "calendar" {
			n++
		}
	}
	return n
}

func TestACardLeadsToTheSwitchAndNobodyElseTurnsIt(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Diary.Allow(calendar.Unasked)
		var got string
		offer := func(t *enginetest.Turn) {
			for range 2 {
				got, _ = t.Ours("connector_offer", map[string]any{"which": "calendar"})
			}
		}
		w.Dsh.Play(id, offer)
		w.Say(id, "我明天有什么安排")
		if !strings.Contains(got, "switched off") || led(t, w, id) != 1 {
			t.Errorf("the whale reads %q, %d cards", got, led(t, w, id))
		}
		if u := events(w); u.On || u.Connector != 0 || len(w.Diary.Asked(calendar.AskRequest)) != 0 {
			t.Errorf("the whale switched it on: %+v", u)
		}

		w.Diary.Choose(calendar.Events, calendar.None)
		calendarOn(w)
		w.Dsh.Play(id, offer)
		w.Say(id, "现在呢")
		if !strings.Contains(got, "macOS does not allow") || led(t, w, id) != 2 {
			t.Errorf("the whale reads %q, %d cards", got, led(t, w, id))
		}
		w.Dsh.Play(id, viaCalendar("list_events", "{}", &got))
		w.Say(id, "看一眼")
		if !strings.Contains(got, "has not allowed") || led(t, w, id) != 3 {
			t.Errorf("the whale reads %q, %d cards", got, led(t, w, id))
		}
		// Nobody is asked about a change that macOS would not let through.
		w.Dsh.Play(id, viaCalendar("create_event", `{"title":"x","start":"2026-12-29"}`, &got))
		w.Say(id, "加一个")
		if n := cardsOpen(w); n != 0 || !strings.Contains(got, "has not allowed") {
			t.Errorf("%d cards, and the whale reads %q", n, got)
		}
		w.Diary.Allow(calendar.All)
		w.Dsh.Play(id, offer)
		w.Say(id, "好了")
		if !strings.Contains(got, "on already") || led(t, w, id) != 4 {
			t.Errorf("the whale reads %q, %d cards", got, led(t, w, id))
		}
	}, newSystem)
}

func TestWhatTheUserAllowsForTheCalendarShowsByItself(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.Diary.Choose(calendar.Events, calendar.AddOnly)
		w.Diary.Allow(calendar.Unasked)
		calendarOn(w)
		if u := events(w); u.Access != calendar.AddOnly || u.Ready() {
			t.Errorf("after the question: %+v", u)
		}
		looking, leave := context.WithCancel(ctx)
		over := make(chan struct{})
		go func() { defer close(over); w.WatchCalendars(looking) }()
		defer func() { leave(); <-over }()
		w.Diary.Allow(calendar.All)
		w.Sleep(3 * time.Second)
		if u := events(w); !u.Ready() {
			t.Errorf("after System Settings: %+v", u)
		}
	}, newSystem)
}

func TestWithoutTheHelperOrOnAnOldSystemThereIsNoCalendar(t *testing.T) {
	missing := false
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		calendarOn(w)
		missing = true
		w.Restart()
		if u := events(w); u.Usable || !u.On {
			t.Errorf("%+v", u)
		}
		if err := w.SetCalendar(ctx, engine.CalendarReminders, true); !errors.Is(err, engine.ErrNoCalendar) {
			t.Errorf("switched on: %v", err)
		}
		w.Must(w.SetCalendar(ctx, engine.CalendarEvents, false))
		w.Say(id, "在吗")
		contains(t, "conversation", chat(w, id), "whale done: ok")
	}, newSystem, func(c *engine.Config) {
		if missing {
			c.Calendar = nil
		}
	})
	enginetest.Run(t, func(w *enginetest.World) {
		if err := w.SetCalendar(ctx, engine.CalendarEvents, true); !errors.Is(err, engine.ErrOldSystem) {
			t.Errorf("on 13: %v", err)
		}
		if u := events(w); u.Supported || u.Needs != "14" {
			t.Errorf("on 13: %+v", u)
		}
	}, func(c *engine.Config) { c.MacOS = "13.6" })
}

func TestAWhaleGoesOnOnceTheUserTurnsOnWhatItNeeded(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Diary.Allow(calendar.All)
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Ours("connector_offer", map[string]any{"which": "calendar"}) })
		w.Say(id, "我明天有什么安排")
		if err := w.Connected(ctx, id, "calendar"); !errors.Is(err, engine.ErrNotConnected) {
			t.Fatalf("while it is still off: %v", err)
		}
		if u := events(w); u.On {
			t.Fatalf("the whale switched it on: %+v", u)
		}

		// Told at once after the switch, it has the calendar's tools in that turn.
		w.Must(w.SetCalendar(ctx, engine.CalendarEvents, true))
		var got, listed string
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			got = t.Prompt.Text
			listed, _ = t.Theirs("mac-calendar", "list_events", "{}")
			t.Say("明天十点开会")
		})
		w.Must(w.Connected(ctx, id, "calendar"))
		w.Sleep(3 * time.Second)
		if !strings.Contains(got, engine.ConnectedText("calendar")) {
			t.Fatalf("the whale was told %q", got)
		}
		if listed == "" || strings.Contains(listed, "not") {
			t.Errorf("the calendar gave %q", listed)
		}
		if n := led(t, w, id); n != 1 {
			t.Errorf("%d cards", n)
		}
	}, newSystem)
}
