package whale_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/liustack/mywhale/whale"
)

func say(t *testing.T, s *whale.Store, w int64, body string) whale.Message {
	t.Helper()
	return add(t, s, whale.NewMessage{WhaleID: w, Kind: whale.KindUser, State: whale.StateSent, Body: body})
}

func reply(t *testing.T, s *whale.Store, w int64, body string) whale.Message {
	t.Helper()
	return add(t, s, whale.NewMessage{WhaleID: w, Kind: whale.KindWhale, State: whale.StateDone, Body: body})
}

func add(t *testing.T, s *whale.Store, n whale.NewMessage) whale.Message {
	t.Helper()
	m, err := s.Append(ctx, n)
	must(t, err)
	return m
}

func get(t *testing.T, s *whale.Store, id int64) whale.Message {
	t.Helper()
	m, err := s.Message(ctx, id)
	must(t, err)
	return m
}

func bodies(ms []whale.Message) []string {
	var out []string
	for _, m := range ms {
		out = append(out, m.Body)
	}
	return out
}

func TestAppendStoresEveryField(t *testing.T) {
	s, _ := openStore(t)
	w := newWhale(t, s, "a")
	card := add(t, s, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindTask})
	att := []whale.Attachment{
		{Path: "/tmp/a.png", Name: "a.png", MIME: "image/png", Size: 3, Width: 640, Height: 400},
		{Path: "/tmp/b.pdf", Name: "b.pdf", MIME: "application/pdf", Size: 4},
	}
	m := add(t, s, whale.NewMessage{
		WhaleID: w.ID, Kind: whale.KindApproval, Body: "run it?", Ref: 42,
		Data: json.RawMessage(`{"cmd":"ls"}`), CardID: card.ID, Attachments: att,
	})
	got := get(t, s, m.ID)
	if got.WhaleID != w.ID || got.Kind != whale.KindApproval || got.State != whale.StateNone || got.Body != "run it?" ||
		got.Ref != 42 || string(got.Data) != `{"cmd":"ls"}` || got.CardID != card.ID {
		t.Fatalf("got %+v", got)
	}
	if got.CreatedAt.IsZero() || !got.UpdatedAt.Equal(got.CreatedAt) {
		t.Fatalf("times: %v %v", got.CreatedAt, got.UpdatedAt)
	}
	for _, ms := range [][]whale.Attachment{m.Attachments, got.Attachments} {
		if len(ms) != 2 || ms[0].ID == 0 {
			t.Fatalf("attachments = %+v", ms)
		}
		for i, a := range ms {
			a.ID = 0
			if a != att[i] {
				t.Fatalf("attachment %d = %+v, want %+v", i, a, att[i])
			}
		}
	}
}

func TestAppendRejectsWhatBreaksARule(t *testing.T) {
	s, _ := openStore(t)
	a, b := newWhale(t, s, "a"), newWhale(t, s, "b")
	card := func(w whale.Whale, kind whale.Kind, under int64) int64 {
		return add(t, s, whale.NewMessage{WhaleID: w.ID, Kind: kind, CardID: under}).ID
	}
	task := card(a, whale.KindTask, 0)
	under := func(id int64) whale.NewMessage {
		return whale.NewMessage{WhaleID: a.ID, Kind: whale.KindSystem, CardID: id}
	}
	for name, c := range map[string]struct {
		n    whale.NewMessage
		want error
	}{
		"no whale":            {whale.NewMessage{WhaleID: 999, Kind: whale.KindSystem}, whale.ErrWhaleNotFound},
		"unknown kind":        {whale.NewMessage{WhaleID: a.ID, Kind: "poem"}, whale.ErrBadKind},
		"user without state":  {whale.NewMessage{WhaleID: a.ID, Kind: whale.KindUser}, whale.ErrBadState},
		"user streaming":      {whale.NewMessage{WhaleID: a.ID, Kind: whale.KindUser, State: whale.StateStreaming}, whale.ErrBadState},
		"whale sent":          {whale.NewMessage{WhaleID: a.ID, Kind: whale.KindWhale, State: whale.StateSent}, whale.ErrBadState},
		"card with state":     {whale.NewMessage{WhaleID: a.ID, Kind: whale.KindTask, State: whale.StateDone}, whale.ErrBadState},
		"bad json":            {whale.NewMessage{WhaleID: a.ID, Kind: whale.KindSystem, Data: json.RawMessage(`{`)}, whale.ErrBadData},
		"another's card":      {under(card(b, whale.KindTask, 0)), whale.ErrBadCard},
		"a card in a log":     {under(card(a, whale.KindTask, task)), whale.ErrBadCard},
		"under what was said": {under(say(t, s, a.ID, "x").ID), whale.ErrBadCard},
		"under no message":    {under(999), whale.ErrBadCard},
	} {
		_, err := s.Append(ctx, c.n)
		if err != c.want {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	_, err := s.Message(ctx, 999)
	wantErr(t, err, whale.ErrMessageNotFound)
}

func TestClientKeyAppendsOnce(t *testing.T) {
	s, _ := openStore(t)
	a, b := newWhale(t, s, "a"), newWhale(t, s, "b")
	n := whale.NewMessage{
		WhaleID: a.ID, Kind: whale.KindUser, State: whale.StateSending, Body: "hi", ClientKey: "k1",
		Attachments: []whale.Attachment{{Path: "/a", Name: "a"}},
	}
	first := add(t, s, n)
	n.Body = "hi again"
	second := add(t, s, n)
	if second.ID != first.ID || second.Body != "hi" || len(second.Attachments) != 1 {
		t.Fatalf("second = %+v, want the first", second)
	}
	n.WhaleID = b.ID
	if third := add(t, s, n); third.ID == first.ID {
		t.Fatal("the key of one whale hid a message of another")
	}
	// No key, no deduplication.
	say(t, s, a.ID, "same")
	say(t, s, a.ID, "same")

	var wg sync.WaitGroup
	ids := make([]int64, 8)
	for i := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m, err := s.Append(ctx, whale.NewMessage{WhaleID: a.ID, Kind: whale.KindUser, State: whale.StateSent, Body: "once", ClientKey: "k2"})
			if err != nil {
				t.Error(err)
			}
			ids[i] = m.ID
		}()
	}
	wg.Wait()
	for _, id := range ids {
		if id != ids[0] {
			t.Fatalf("ids = %v", ids)
		}
	}
	ms, err := s.Before(ctx, a.ID, 0, 0, 100)
	must(t, err)
	if got := bodies(ms); !slices.Equal(got, []string{"hi", "same", "same", "once"}) {
		t.Fatalf("messages = %v", got)
	}
}

func TestStreamingReply(t *testing.T) {
	s, _ := openStore(t)
	w := newWhale(t, s, "a")
	m := add(t, s, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindWhale, State: whale.StateStreaming})
	must(t, s.SaveStreaming(ctx, m.ID, "one"))
	must(t, s.SaveStreaming(ctx, m.ID, "one two"))
	got := get(t, s, m.ID)
	if got.Body != "one two" || got.State != whale.StateStreaming || !got.UpdatedAt.After(got.CreatedAt) {
		t.Fatalf("got %+v", got)
	}
	wantErr(t, s.FinishReply(ctx, m.ID, "x", whale.StateStreaming), whale.ErrBadState)
	must(t, s.FinishReply(ctx, m.ID, "one two three", whale.StateDone))
	got = get(t, s, m.ID)
	if got.Body != "one two three" || got.State != whale.StateDone {
		t.Fatalf("got %+v", got)
	}
	// A finished reply is not written again.
	wantErr(t, s.SaveStreaming(ctx, m.ID, "late"), whale.ErrBadState)
	wantErr(t, s.FinishReply(ctx, m.ID, "late", whale.StateStopped), whale.ErrBadState)
	wantErr(t, s.SaveStreaming(ctx, 999, "x"), whale.ErrMessageNotFound)
	u := add(t, s, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindUser, State: whale.StateSending, Body: "u"})
	wantErr(t, s.SaveStreaming(ctx, u.ID, "x"), whale.ErrBadState)
}

func TestSendState(t *testing.T) {
	s, _ := openStore(t)
	w := newWhale(t, s, "a")
	u := add(t, s, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindUser, State: whale.StateSending, Body: "u"})
	must(t, s.SetSendState(ctx, u.ID, whale.StateFailed))
	wantErr(t, s.SetSendState(ctx, u.ID, whale.StateSent), whale.ErrBadState)
	must(t, s.SetSendState(ctx, u.ID, whale.StateSending))
	must(t, s.SetSendState(ctx, u.ID, whale.StateSent))
	wantErr(t, s.SetSendState(ctx, u.ID, whale.StateSending), whale.ErrBadState)
	// dsh had it and threw it away unread.
	must(t, s.SetSendState(ctx, u.ID, whale.StateFailed))
	must(t, s.SetSendState(ctx, u.ID, whale.StateSending))
	must(t, s.SetSendState(ctx, u.ID, whale.StateSent))
	if got := get(t, s, u.ID); got.State != whale.StateSent {
		t.Fatalf("state = %q", got.State)
	}
	r := reply(t, s, w.ID, "r")
	wantErr(t, s.SetSendState(ctx, r.ID, whale.StateSent), whale.ErrBadState)
	wantErr(t, s.SetSendState(ctx, 999, whale.StateSent), whale.ErrMessageNotFound)
}

func TestUpdateCard(t *testing.T) {
	s, _ := openStore(t)
	w := newWhale(t, s, "a")
	c := add(t, s, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindTask, Body: "started", Ref: 7})
	must(t, s.UpdateCard(ctx, c.ID, "finished", json.RawMessage(`{"ok":true}`)))
	got := get(t, s, c.ID)
	if got.Body != "finished" || string(got.Data) != `{"ok":true}` || got.Ref != 7 {
		t.Fatalf("got %+v", got)
	}
	wantErr(t, s.UpdateCard(ctx, c.ID, "x", json.RawMessage(`nope`)), whale.ErrBadData)
	// What was said is not edited.
	wantErr(t, s.UpdateCard(ctx, say(t, s, w.ID, "u").ID, "x", nil), whale.ErrBadKind)
	wantErr(t, s.UpdateCard(ctx, reply(t, s, w.ID, "r").ID, "x", nil), whale.ErrBadKind)
	wantErr(t, s.UpdateCard(ctx, 999, "x", nil), whale.ErrMessageNotFound)
}

func TestPaging(t *testing.T) {
	s, _ := openStore(t)
	a, b := newWhale(t, s, "a"), newWhale(t, s, "b")
	var ids []int64
	for i := range 6 {
		ids = append(ids, say(t, s, a.ID, fmt.Sprint(i)).ID)
		say(t, s, b.ID, "b")
	}
	card := add(t, s, whale.NewMessage{WhaleID: a.ID, Kind: whale.KindRoutine, Body: "run"}).ID
	add(t, s, whale.NewMessage{WhaleID: a.ID, Kind: whale.KindWhale, State: whale.StateDone, Body: "t", CardID: card,
		Attachments: []whale.Attachment{{Name: "f"}}})
	for name, c := range map[string]struct {
		after      bool
		card, from int64
		limit      int
		want       []string
	}{
		"newest":         {false, 0, 0, 2, []string{"5", "run"}},
		"older":          {false, 0, ids[4], 3, []string{"1", "2", "3"}},
		"oldest":         {false, 0, ids[1], 3, []string{"0"}},
		"past the start": {false, 0, ids[0], 3, nil},
		"newer":          {true, 0, ids[1], 3, []string{"2", "3", "4"}},
		"from the start": {true, 0, 0, 2, []string{"0", "1"}},
		"past the end":   {true, 0, card, 2, nil},
		"a log":          {false, card, 0, 5, []string{"t"}},
	} {
		page := s.Before
		if c.after {
			page = s.After
		}
		ms, err := page(ctx, a.ID, c.card, c.from, c.limit)
		must(t, err)
		if got := bodies(ms); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
		if c.card != 0 && len(ms) == 1 && len(ms[0].Attachments) != 1 {
			t.Errorf("%s: page without attachments", name)
		}
	}
	_, err := s.Before(ctx, a.ID, 0, 0, 0)
	wantErr(t, err, whale.ErrBadLimit)
}

func summaries(t *testing.T, s *whale.Store) map[int64]whale.Summary {
	t.Helper()
	m, err := s.Summaries(ctx)
	must(t, err)
	return m
}

func TestSummariesAndMarkRead(t *testing.T) {
	s, _ := openStore(t)
	a, b := newWhale(t, s, "a"), newWhale(t, s, "b")
	if got := summaries(t, s); len(got) != 2 || got[b.ID] != (whale.Summary{WhaleID: b.ID}) {
		t.Fatalf("empty = %+v", got)
	}
	task := add(t, s, whale.NewMessage{WhaleID: a.ID, Kind: whale.KindTask})
	say(t, s, a.ID, "question")
	first := reply(t, s, a.ID, "answer\n\n  in two lines")
	// Neither tool activity, an empty reply in progress nor a log shows.
	add(t, s, whale.NewMessage{WhaleID: a.ID, Kind: whale.KindTool, State: whale.StateDone, Body: "ls"})
	live := add(t, s, whale.NewMessage{WhaleID: a.ID, Kind: whale.KindWhale, State: whale.StateStreaming})
	add(t, s, whale.NewMessage{WhaleID: a.ID, Kind: whale.KindApproval, Body: "in a log", CardID: task.ID})
	got := summaries(t, s)[a.ID]
	if got.MessageID != first.ID || got.Text != "answer in two lines" || got.Kind != whale.KindWhale ||
		!got.At.Equal(first.CreatedAt) || got.Unread != 2 { // the card and the answer
		t.Fatalf("got %+v", got)
	}
	must(t, s.MarkRead(ctx, a.ID, first.ID))
	if got := summaries(t, s)[a.ID]; got.Unread != 0 {
		t.Fatalf("unread = %d after reading", got.Unread)
	}
	// A reply counts once it is finished, and a partial one already shows.
	must(t, s.SaveStreaming(ctx, live.ID, "part"))
	if got := summaries(t, s)[a.ID]; got.Text != "part" || got.Unread != 0 {
		t.Fatalf("streaming: %+v", got)
	}
	must(t, s.FinishReply(ctx, live.ID, "whole", whale.StateDone))
	card := add(t, s, whale.NewMessage{WhaleID: a.ID, Kind: whale.KindApproval, Body: "may I?"})
	add(t, s, whale.NewMessage{WhaleID: a.ID, Kind: whale.KindSystem, Body: "note"})
	if got := summaries(t, s)[a.ID]; got.Unread != 2 {
		t.Fatalf("unread = %d, want the reply and the card", got.Unread)
	}
	// The mark never moves back.
	must(t, s.MarkRead(ctx, a.ID, card.ID))
	must(t, s.MarkRead(ctx, a.ID, first.ID))
	if got := summaries(t, s)[a.ID]; got.Unread != 0 {
		t.Fatalf("unread = %d after marking an older one", got.Unread)
	}
	wantErr(t, s.MarkRead(ctx, b.ID, card.ID), whale.ErrMessageNotFound)
}

func TestReconcile(t *testing.T) {
	s, _ := openStore(t)
	w := newWhale(t, s, "a")
	sending := add(t, s, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindUser, State: whale.StateSending, Body: "a"})
	failed := add(t, s, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindUser, State: whale.StateFailed, Body: "b"})
	sent := say(t, s, w.ID, "c")
	streaming := add(t, s, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindWhale, State: whale.StateStreaming, Body: "half"})
	tool := add(t, s, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindTool, State: whale.StateStreaming, Body: "ls"})
	done := reply(t, s, w.ID, "d")

	got, err := s.Reconcile(ctx)
	must(t, err)
	if !slices.Equal(got.Stopped, []int64{streaming.ID, tool.ID}) || !slices.Equal(got.Failed, []int64{sending.ID}) {
		t.Fatalf("reconciled %+v", got)
	}
	for id, want := range map[int64]whale.State{
		sending.ID: whale.StateFailed, failed.ID: whale.StateFailed, sent.ID: whale.StateSent,
		streaming.ID: whale.StateStopped, tool.ID: whale.StateStopped, done.ID: whale.StateDone,
	} {
		if m := get(t, s, id); m.State != want {
			t.Errorf("message %d is %q, want %q", id, m.State, want)
		}
	}
	if m := get(t, s, streaming.ID); m.Body != "half" {
		t.Errorf("body = %q", m.Body)
	}
	if m := get(t, s, done.ID); !m.UpdatedAt.Equal(done.UpdatedAt) {
		t.Error("a finished message was touched")
	}
	again, err := s.Reconcile(ctx)
	must(t, err)
	if again.Stopped != nil || again.Failed != nil {
		t.Fatalf("second run = %+v", again)
	}
}

func TestFindUserQuote(t *testing.T) {
	s, _ := openStore(t)
	a, b := newWhale(t, s, "a"), newWhale(t, s, "b")
	old := say(t, s, a.ID, "以后周报\n\n  用中文写　谢谢")
	say(t, s, a.ID, "Use tabs, not spaces.")
	reply(t, s, a.ID, "好的，我记住了")
	say(t, s, b.ID, "只对 b 说的话")
	for quote, want := range map[string]int64{
		"  周报 用中文写 谢谢 ": old.ID,
		"周报 用中":         old.ID,
		"周报用中文":         0, // a space is not nothing
		"use tabs":      0, // case counts
		"Use tabs not":  0, // punctuation counts
		"我记住了":          0, // the whale said it
		"只对 b 说的话":      0, // said to another whale
		"   ":           0,
		"":              0,
	} {
		id, ok, err := s.FindUserQuote(ctx, a.ID, quote)
		must(t, err)
		if id != want || ok != (want != 0) {
			t.Errorf("quote %q: %d %v, want %d", quote, id, ok, want)
		}
	}
}

func TestRecentVerbatim(t *testing.T) {
	s, _ := openStore(t)
	w := newWhale(t, s, "a")
	say(t, s, w.ID, "一二三四")         // 4
	reply(t, s, w.ID, "五六")         // 2
	say(t, s, w.ID, "七八九")          // 3
	reply(t, s, w.ID, "abcdefghij") // 10
	say(t, s, w.ID, "xy")           // 2
	reply(t, s, w.ID, "z")          // 1
	add(t, s, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindUser, State: whale.StateFailed, Body: "f"})
	add(t, s, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindTool, State: whale.StateDone, Body: "t"})
	add(t, s, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindWhale, State: whale.StateStreaming, Body: "s"})
	card := add(t, s, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindTask})
	add(t, s, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindWhale, State: whale.StateDone, Body: "l", CardID: card.ID})
	for budget, want := range map[int][]string{
		100: {"一二三四", "五六", "七八九", "abcdefghij", "xy", "z"},
		// All the user said (9), then the newest reply; the long one does
		// not fit and nothing older than it is taken.
		12: {"一二三四", "七八九", "xy", "z"},
		// The user's words come before a newer reply.
		5: {"七八九", "xy"},
		2: {"xy"},
		0: nil,
	} {
		ms, err := s.RecentVerbatim(ctx, w.ID, budget)
		must(t, err)
		if got := bodies(ms); !slices.Equal(got, want) {
			t.Errorf("budget %d: %v, want %v", budget, got, want)
		}
	}
	// One paste larger than the whole budget does not hide the rest.
	say(t, s, w.ID, "0123456789012345")
	ms, err := s.RecentVerbatim(ctx, w.ID, 5)
	must(t, err)
	if got := bodies(ms); !slices.Equal(got, []string{"七八九", "xy"}) {
		t.Errorf("after a long paste: %v", got)
	}
}

func TestDeleteWhaleRemovesItsMessages(t *testing.T) {
	s, d := openStore(t)
	a, b := newWhale(t, s, "a"), newWhale(t, s, "b")
	att := []whale.Attachment{{Name: "f"}}
	keep := add(t, s, whale.NewMessage{WhaleID: a.ID, Kind: whale.KindUser, State: whale.StateSent, Body: "keep", Attachments: att})
	gone := add(t, s, whale.NewMessage{WhaleID: b.ID, Kind: whale.KindUser, State: whale.StateSent, Body: "gone", Attachments: att})
	must(t, deleteWhale(t, s, d, b.ID))
	_, err := s.Message(ctx, gone.ID)
	wantErr(t, err, whale.ErrMessageNotFound)
	if m := get(t, s, keep.ID); len(m.Attachments) != 1 {
		t.Fatalf("the other whale's message: %+v", m)
	}
	var n int
	must(t, d.QueryRow(`SELECT count(*) FROM message_attachments`).Scan(&n))
	if n != 1 {
		t.Fatalf("%d attachments left, want 1", n)
	}
}

func TestCardFindsWhatAMessageIsAbout(t *testing.T) {
	s, _ := openStore(t)
	w, other := newWhale(t, s, "a"), newWhale(t, s, "b")
	card := func(whaleID, cardID int64, kind whale.Kind, ref int64) whale.Message {
		return add(t, s, whale.NewMessage{WhaleID: whaleID, CardID: cardID, Kind: kind, Ref: ref})
	}
	want := card(w.ID, 0, whale.KindApproval, 7)
	card(w.ID, 0, whale.KindQuestion, 7)
	card(w.ID, 0, whale.KindApproval, 8)
	card(other.ID, 0, whale.KindApproval, 7)
	task := card(w.ID, 0, whale.KindTask, 1)
	in := card(w.ID, task.ID, whale.KindApproval, 9)
	got, err := s.Card(ctx, w.ID, 0, whale.KindApproval, 7)
	if must(t, err); got.ID != want.ID {
		t.Errorf("got message %d, want %d", got.ID, want.ID)
	}
	got, err = s.Card(ctx, w.ID, task.ID, whale.KindApproval, 9)
	if must(t, err); got.ID != in.ID {
		t.Errorf("in the thread got message %d, want %d", got.ID, in.ID)
	}
	_, err = s.Card(ctx, w.ID, 0, whale.KindApproval, 9)
	wantErr(t, err, whale.ErrMessageNotFound)
}

func TestFinishToolKeepsWhatItGaveBack(t *testing.T) {
	s, _ := openStore(t)
	w := newWhale(t, s, "a")
	m := add(t, s, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindTool, State: whale.StateStreaming, Data: json.RawMessage(`{"tool":"bash"}`)})
	wantErr(t, s.FinishTool(ctx, m.ID, json.RawMessage(`nope`), whale.StateDone), whale.ErrBadData)
	wantErr(t, s.FinishTool(ctx, m.ID, nil, whale.StateStreaming), whale.ErrBadState)
	must(t, s.FinishTool(ctx, m.ID, json.RawMessage(`{"tool":"bash","output":"ok"}`), whale.StateDone))
	got := get(t, s, m.ID)
	if string(got.Data) != `{"tool":"bash","output":"ok"}` || got.State != whale.StateDone || got.Body != "" {
		t.Fatalf("got %+v", got)
	}
	// It ends once, and only a tool line ends this way.
	wantErr(t, s.FinishTool(ctx, m.ID, nil, whale.StateStopped), whale.ErrBadState)
	r := add(t, s, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindWhale, State: whale.StateStreaming})
	wantErr(t, s.FinishTool(ctx, r.ID, nil, whale.StateDone), whale.ErrBadKind)
}

func TestARunningToolLineCanSayMore(t *testing.T) {
	s, _ := openStore(t)
	w := newWhale(t, s, "a")
	m := add(t, s, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindTool, State: whale.StateStreaming, Data: json.RawMessage(`{"tool":"ask"}`)})
	wantErr(t, s.SaveTool(ctx, m.ID, json.RawMessage(`nope`)), whale.ErrBadData)
	must(t, s.SaveTool(ctx, m.ID, json.RawMessage(`{"tool":"ask","whale":"b"}`)))
	if got := get(t, s, m.ID); string(got.Data) != `{"tool":"ask","whale":"b"}` || got.State != whale.StateStreaming {
		t.Fatalf("got %+v", got)
	}
	// Once it has ended it stays as it ended.
	must(t, s.FinishTool(ctx, m.ID, json.RawMessage(`{"tool":"ask"}`), whale.StateDone))
	wantErr(t, s.SaveTool(ctx, m.ID, json.RawMessage(`{"tool":"x"}`)), whale.ErrBadState)
	r := add(t, s, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindWhale, State: whale.StateStreaming})
	wantErr(t, s.SaveTool(ctx, r.ID, json.RawMessage(`{}`)), whale.ErrBadKind)
}

func TestARewrittenMessagePointsAtTheNewOne(t *testing.T) {
	s, _ := openStore(t)
	w, other := newWhale(t, s, "a"), newWhale(t, s, "b")
	old := say(t, s, w.ID, "red")
	reply(t, s, w.ID, "red it is")
	n := whale.NewMessage{WhaleID: w.ID, Kind: whale.KindUser, State: whale.StateSent, Body: "blue", Replaces: old.ID, ClientKey: "k"}
	now := add(t, s, n)
	if again := add(t, s, n); again.ID != now.ID {
		t.Fatalf("the same key added %d and %d", now.ID, again.ID)
	}
	if a, b := get(t, s, old.ID), get(t, s, now.ID); a.ReplacedBy != now.ID || a.Replaces != 0 || b.Replaces != old.ID || b.ReplacedBy != 0 {
		t.Fatalf("old %+v\nnew %+v", a, b)
	}
	// A new session is not told what the user took back.
	ms, err := s.RecentVerbatim(ctx, w.ID, 1000)
	must(t, err)
	if got := bodies(ms); !slices.Equal(got, []string{"red it is", "blue"}) {
		t.Errorf("recent = %q", got)
	}
	theirs := say(t, s, other.ID, "x")
	mine := reply(t, s, w.ID, "y")
	for _, id := range []int64{theirs.ID, mine.ID, old.ID, 999} {
		_, err := s.Append(ctx, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindUser, State: whale.StateSent, Body: "z", Replaces: id})
		wantErr(t, err, whale.ErrBadReplaced)
	}
}

func TestUnseen(t *testing.T) {
	s, _ := openStore(t)
	a, b := newWhale(t, s, "a"), newWhale(t, s, "b")
	want := func(when string, after, newest int64, ids ...int64) {
		t.Helper()
		u, err := s.Unseen(ctx, a.ID, whale.KindTask, whale.KindApproval)
		must(t, err)
		got := make([]int64, len(u.Messages))
		for i, m := range u.Messages {
			got[i] = m.ID
		}
		if u.After != after || u.Newest != newest || !slices.Equal(got, ids) {
			t.Errorf("%s: after %d up to %d %v, want after %d up to %d %v", when, u.After, u.Newest, got, after, newest, ids)
		}
	}
	want("nothing said", 0, 0)
	first := add(t, s, whale.NewMessage{WhaleID: a.ID, Kind: whale.KindTask, Ref: 1})
	want("never read", 0, first.ID, first.ID)
	say(t, s, a.ID, "from the small panel, without a look at the chat")
	want("they said something, and have not seen it", 0, first.ID+1, first.ID)
	must(t, s.MarkRead(ctx, a.ID, first.ID+1))
	said := say(t, s, a.ID, "go on")
	card := add(t, s, whale.NewMessage{WhaleID: a.ID, Kind: whale.KindTask, Ref: 2})
	add(t, s, whale.NewMessage{WhaleID: a.ID, Kind: whale.KindWhale, State: whale.StateDone, Body: "well"})
	add(t, s, whale.NewMessage{WhaleID: b.ID, Kind: whale.KindTask, Ref: 3})
	inLog := add(t, s, whale.NewMessage{WhaleID: a.ID, Kind: whale.KindApproval, Body: "may I?", CardID: card.ID})
	want("what they said last is not news to them", said.ID, inLog.ID, card.ID, inLog.ID)
	must(t, s.MarkRead(ctx, a.ID, card.ID))
	want("read since", card.ID, inLog.ID, inLog.ID)
	live := add(t, s, whale.NewMessage{WhaleID: a.ID, Kind: whale.KindWhale, State: whale.StateStreaming})
	last := add(t, s, whale.NewMessage{WhaleID: a.ID, Kind: whale.KindTask, Ref: 4})
	want("a reply is being written", card.ID, inLog.ID, inLog.ID, last.ID)
	must(t, s.FinishReply(ctx, live.ID, "well", whale.StateDone))
	want("it is written", card.ID, last.ID, inLog.ID, last.ID)
	_, err := s.Unseen(ctx, 99, whale.KindTask)
	wantErr(t, err, whale.ErrWhaleNotFound)
}
