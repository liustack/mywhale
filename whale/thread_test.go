package whale_test

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/whale"
)

// in adds what a whale or the user said in the thread under root.
func in(t *testing.T, s *whale.Store, root whale.Message, kind whale.Kind, state whale.State, body string) whale.Message {
	t.Helper()
	return add(t, s, whale.NewMessage{WhaleID: root.WhaleID, ThreadID: root.ID, Kind: kind, State: state, Body: body})
}

func thread(t *testing.T, s *whale.Store, root int64) whale.Thread {
	t.Helper()
	th, err := s.Thread(ctx, root)
	must(t, err)
	return th
}

func TestThreadSummary(t *testing.T) {
	s, _ := openStore(t)
	w := newWhale(t, s, "a")
	root := reply(t, s, w.ID, "the report")
	if got := thread(t, s, root.ID); !reflect.DeepEqual(got, whale.Thread{RootID: root.ID, WhaleID: w.ID}) {
		t.Fatalf("a message nobody replied to: %+v", got)
	}
	in(t, s, root, whale.KindUser, whale.StateSent, "why 3%?")
	in(t, s, root, whale.KindTool, whale.StateDone, "read a.csv")
	last := in(t, s, root, whale.KindWhale, whale.StateDone, "because\n\nof "+strings.Repeat("长", 300))
	in(t, s, root, whale.KindSystem, whale.StateNone, "")
	running := in(t, s, root, whale.KindWhale, whale.StateStreaming, "")

	got := thread(t, s, root.ID)
	if got.Replies != 2 || got.Unread != 1 || !got.Working {
		t.Fatalf("replies %d unread %d working %v, want 2, 1, true", got.Replies, got.Unread, got.Working)
	}
	if got.LastID != last.ID || got.LastKind != whale.KindWhale || !got.LastAt.Equal(last.CreatedAt) {
		t.Fatalf("last = %+v, want message %d", got, last.ID)
	}
	if !strings.HasPrefix(got.LastText, "because of 长") || len([]rune(got.LastText)) != 200 {
		t.Fatalf("text = %q", got.LastText)
	}
	must(t, s.FinishReply(ctx, running.ID, "done", whale.StateDone))
	if got := thread(t, s, root.ID); got.Working || got.Replies != 3 || got.Unread != 2 || got.LastText != "done" {
		t.Fatalf("after the reply finished: %+v", got)
	}
}

func TestThreadsListsNewestActivityFirst(t *testing.T) {
	s, _ := openStore(t)
	a, b := newWhale(t, s, "a"), newWhale(t, s, "b")
	r1, r2, quiet := reply(t, s, a.ID, "1"), reply(t, s, a.ID, "2"), reply(t, s, a.ID, "3")
	other := reply(t, s, b.ID, "b")
	in(t, s, r1, whale.KindUser, whale.StateSent, "x")
	in(t, s, r2, whale.KindUser, whale.StateSent, "x")
	in(t, s, other, whale.KindUser, whale.StateSent, "x")
	in(t, s, r1, whale.KindWhale, whale.StateDone, "y")

	ths, err := s.Threads(ctx, a.ID)
	must(t, err)
	var roots []int64
	for _, th := range ths {
		roots = append(roots, th.RootID)
		if one := thread(t, s, th.RootID); !reflect.DeepEqual(one, th) {
			t.Errorf("Thread = %+v, Threads = %+v", one, th)
		}
	}
	if !slices.Equal(roots, []int64{r1.ID, r2.ID}) {
		t.Fatalf("threads under %v, want %v and not %d", roots, []int64{r1.ID, r2.ID}, quiet.ID)
	}
	_, err = s.Threads(ctx, 999)
	wantErr(t, err, whale.ErrWhaleNotFound)
}

// The log of a long task and of a run of a routine hangs under its card. It is
// no thread, and the user cannot start one there.
func TestAWorkLogIsNoThread(t *testing.T) {
	s, _ := openStore(t)
	w := newWhale(t, s, "a")
	for _, kind := range []whale.Kind{whale.KindTask, whale.KindRoutine, whale.KindApproval, whale.KindSystem} {
		card := add(t, s, whale.NewMessage{WhaleID: w.ID, Kind: kind, State: whale.StateNone})
		in(t, s, card, whale.KindWhale, whale.StateDone, "found it")
		_, err := s.Thread(ctx, card.ID)
		wantErr(t, err, whale.ErrBadThread)
		_, err = s.OpenThreadSegment(ctx, card.ID, "side", 100)
		wantErr(t, err, whale.ErrBadThread)
	}
	if ths, err := s.Threads(ctx, w.ID); err != nil || len(ths) != 0 {
		t.Fatalf("threads = %+v, %v", ths, err)
	}
}

// What a thread is told when it starts: the main conversation as it was at its
// root and the thread itself, nothing that came later.
func TestThreadVerbatim(t *testing.T) {
	s, _ := openStore(t)
	w := newWhale(t, s, "a")
	one := say(t, s, w.ID, "one")
	reply(t, s, w.ID, "two")
	root := reply(t, s, w.ID, "root")
	other := reply(t, s, w.ID, "later")
	add(t, s, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindUser, State: whale.StateSent, Body: "one, rewritten later", Replaces: one.ID})
	first := in(t, s, root, whale.KindUser, whale.StateSent, "aside")
	in(t, s, other, whale.KindUser, whale.StateSent, "another aside")
	in(t, s, root, whale.KindWhale, whale.StateDone, "answer")
	add(t, s, whale.NewMessage{WhaleID: w.ID, ThreadID: root.ID, Kind: whale.KindUser, State: whale.StateSent, Body: "aside, rewritten", Replaces: first.ID})

	for _, tc := range []struct {
		after  int64
		budget int
		want   []string
	}{
		{0, 1000, []string{"one", "two", "root", "answer", "aside, rewritten"}},
		{one.ID, 1000, []string{"two", "root", "answer", "aside, rewritten"}},
		{root.ID, 1000, []string{"answer", "aside, rewritten"}},
		{0, 19, []string{"one", "aside, rewritten"}},
	} {
		ms, err := s.ThreadVerbatim(ctx, root.ID, tc.after, tc.budget)
		must(t, err)
		if got := bodies(ms); !slices.Equal(got, tc.want) {
			t.Errorf("after %d, budget %d: %q, want %q", tc.after, tc.budget, got, tc.want)
		}
	}
	_, err := s.ThreadVerbatim(ctx, first.ID, 0, 10)
	wantErr(t, err, whale.ErrBadThread)
}

// What a whale can look up in the one conversation must not hold what was said
// in the other.
func TestViewKeepsThreadsAndTheMainConversationApart(t *testing.T) {
	s, _ := openStore(t)
	w := newWhale(t, s, "a")
	card := func(body string) {
		c := add(t, s, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindTask, State: whale.StateNone})
		in(t, s, c, whale.KindWhale, whale.StateDone, body)
	}
	say(t, s, w.ID, "tide main before")
	card("tide log before")
	root := reply(t, s, w.ID, "tide root")
	other := reply(t, s, w.ID, "tide main after")
	card("tide log after")
	in(t, s, root, whale.KindUser, whale.StateSent, "tide in the thread")
	in(t, s, other, whale.KindUser, whale.StateSent, "tide in another thread")

	main := []string{"tide main before", "tide log before", "tide root", "tide main after", "tide log after"}
	inside := []string{"tide main before", "tide log before", "tide root", "tide in the thread"}
	for name, tc := range map[string]struct {
		view *whale.View
		want []string
	}{
		"the user":      {nil, append(slices.Clone(main), "tide in the thread", "tide in another thread")},
		"the main chat": {&whale.View{}, main},
		"the thread":    {&whale.View{ThreadID: root.ID}, inside},
	} {
		hits := find(t, s, whale.SearchQuery{Text: "tide", WhaleID: w.ID, View: tc.view, Limit: 100})
		var got []string
		for _, h := range hits {
			got = append(got, h.Message.Body)
			if tc.view == nil {
				continue
			}
			if ok, err := s.Sees(ctx, *tc.view, h.Message); err != nil || !ok {
				t.Errorf("%s: Sees(%q) = %v, %v, search found it", name, h.Message.Body, ok, err)
			}
		}
		slices.Sort(got)
		want := slices.Sorted(slices.Values(tc.want))
		if !slices.Equal(got, want) {
			t.Errorf("%s finds %q, want %q", name, got, want)
		}
		if tc.view == nil {
			continue
		}
		for _, h := range find(t, s, whale.SearchQuery{Text: "tide", WhaleID: w.ID, Limit: 100}) {
			if ok, err := s.Sees(ctx, *tc.view, h.Message); err != nil || ok != slices.Contains(want, h.Message.Body) {
				t.Errorf("%s: Sees(%q) = %v, %v", name, h.Message.Body, ok, err)
			}
		}
	}
}

func TestMarkThreadRead(t *testing.T) {
	s, _ := openStore(t)
	w := newWhale(t, s, "a")
	root := reply(t, s, w.ID, "root")
	first := in(t, s, root, whale.KindWhale, whale.StateDone, "1")
	second := in(t, s, root, whale.KindWhale, whale.StateDone, "2")
	if n, err := s.UnreadInThreads(ctx); err != nil || n[root.WhaleID] != 2 || len(n) != 1 {
		t.Errorf("unread in threads: %v, %v", n, err)
	}
	must(t, s.MarkThreadRead(ctx, root.ID, first.ID))
	if got := thread(t, s, root.ID).Unread; got != 1 {
		t.Fatalf("unread = %d, want 1", got)
	}
	must(t, s.MarkThreadRead(ctx, root.ID, second.ID))
	must(t, s.MarkThreadRead(ctx, root.ID, first.ID)) // never back
	if got := thread(t, s, root.ID).Unread; got != 0 {
		t.Fatalf("unread = %d, want 0", got)
	}
	elsewhere := reply(t, s, w.ID, "main")
	wantErr(t, s.MarkThreadRead(ctx, root.ID, elsewhere.ID), whale.ErrMessageNotFound)
	wantErr(t, s.MarkThreadRead(ctx, first.ID, second.ID), whale.ErrBadThread)
	wantErr(t, s.MarkThreadRead(ctx, 999, second.ID), whale.ErrMessageNotFound)
}

// Everything that shows the main conversation must look the same with and
// without a busy thread.
func TestThreadLeavesTheMainConversationAlone(t *testing.T) {
	s, _ := openStore(t)
	w := newWhale(t, s, "a")
	say(t, s, w.ID, "one")
	root := reply(t, s, w.ID, "two")
	seen := func() []any {
		sums, err := s.Summaries(ctx)
		must(t, err)
		newest, err := s.Before(ctx, w.ID, 0, 0, 100)
		must(t, err)
		oldest, err := s.After(ctx, w.ID, 0, 0, 100)
		must(t, err)
		recent, err := s.RecentVerbatim(ctx, w.ID, 1000)
		must(t, err)
		g, ok, err := s.CurrentSegment(ctx, w.ID)
		must(t, err)
		return []any{sums, newest, oldest, recent, g, ok}
	}
	before := seen()
	in(t, s, root, whale.KindUser, whale.StateSent, "aside")
	r := in(t, s, root, whale.KindWhale, whale.StateDone, "answer")
	_, err := s.OpenThreadSegment(ctx, root.ID, "side-1", 100)
	must(t, err)
	must(t, s.MarkThreadRead(ctx, root.ID, r.ID))
	if after := seen(); !reflect.DeepEqual(before, after) {
		t.Fatalf("the main conversation changed\nbefore %+v\nafter  %+v", before, after)
	}
	// What comes next still goes to the end of the main conversation.
	say(t, s, w.ID, "three")
	ms, err := s.Before(ctx, w.ID, 0, 0, 100)
	must(t, err)
	if got := bodies(ms); !slices.Equal(got, []string{"one", "two", "three"}) {
		t.Fatalf("main = %v", got)
	}
}

func TestThreadSegment(t *testing.T) {
	s, _ := openStore(t)
	w := newWhale(t, s, "a")
	r1, r2 := reply(t, s, w.ID, "1"), reply(t, s, w.ID, "2")
	reopen := func(root int64) (whale.Segment, bool) {
		t.Helper()
		g, ok, err := s.CurrentThreadSegment(ctx, root)
		must(t, err)
		return g, ok
	}
	if _, ok := reopen(r1.ID); ok {
		t.Fatal("a session before one was opened")
	}
	g1, err := s.OpenThreadSegment(ctx, r1.ID, "side-1", 100)
	must(t, err)
	if g1.WhaleID != w.ID || g1.ThreadID != r1.ID || g1.TaskID != 0 || g1.SessionID != "side-1" {
		t.Fatalf("got %+v", g1)
	}
	// A thread, another thread and the main conversation each have their own.
	_, err = s.OpenThreadSegment(ctx, r1.ID, "side-1b", 100)
	wantErr(t, err, whale.ErrSegmentOpen)
	g2, err := s.OpenThreadSegment(ctx, r2.ID, "side-2", 100)
	must(t, err)
	main, err := s.OpenSegment(ctx, w.ID, 0, "main", 100)
	must(t, err)
	if main.ThreadID != 0 {
		t.Fatalf("main = %+v", main)
	}
	if got, ok, err := s.CurrentSegment(ctx, w.ID); err != nil || !ok || got.ID != main.ID {
		t.Fatalf("current of the main conversation = %+v %v %v", got, ok, err)
	}
	if got, ok := reopen(r2.ID); !ok || got.ID != g2.ID {
		t.Fatalf("current of the second thread = %+v %v", got, ok)
	}
	must(t, s.EndSegment(ctx, g1.ID, "idle", "note"))
	if _, ok := reopen(r1.ID); ok {
		t.Fatal("still open after EndSegment")
	}
	_, err = s.OpenThreadSegment(ctx, r1.ID, "side-1c", 100)
	must(t, err)

	inside := in(t, s, r1, whale.KindUser, whale.StateSent, "x")
	_, err = s.OpenThreadSegment(ctx, inside.ID, "x", 100)
	wantErr(t, err, whale.ErrBadThread)
	_, err = s.OpenThreadSegment(ctx, 999, "x", 100)
	wantErr(t, err, whale.ErrMessageNotFound)
	_, err = s.OpenThreadSegment(ctx, r2.ID, "", 100)
	wantErr(t, err, whale.ErrEmptySessionID)
}

func TestDeletingAWhaleForgetsItsThreads(t *testing.T) {
	s, d := openStore(t)
	newWhale(t, s, "first")
	w := newWhale(t, s, "a")
	root := reply(t, s, w.ID, "root")
	r := in(t, s, root, whale.KindWhale, whale.StateDone, "x")
	must(t, s.MarkThreadRead(ctx, root.ID, r.ID))
	tx, err := d.BeginTx(ctx, nil)
	must(t, err)
	must(t, s.DeleteWhale(ctx, tx, w.ID))
	must(t, tx.Commit())
	var n int
	must(t, d.QueryRow(`SELECT count(*) FROM thread_reads`).Scan(&n))
	if n != 0 {
		t.Fatalf("%d read marks left", n)
	}
}

// A database from before threads keeps its open session and its messages.
func TestThreadMigrationKeepsWhatWasThere(t *testing.T) {
	path := filepath.Join(t.TempDir(), "w.db")
	old := slices.DeleteFunc(slices.Clone(whale.Migrations), func(m db.Migration) bool { return m.ID == "whale/0005-threads" })
	if len(old) != len(whale.Migrations)-1 {
		t.Fatal("no migration whale/0005-threads")
	}
	d, err := db.Open(ctx, path, old...)
	must(t, err)
	newWhale(t, whale.NewStore(d, time.Now), "a") // number 1
	_, err = d.Exec(`INSERT INTO segments (id, whale_id, task_id, session_id, started_at, window_tokens) VALUES (7, 1, 0, 'kept', 1, 100)`)
	must(t, err)
	_, err = d.Exec(`INSERT INTO messages (id, whale_id, kind, body, ref, data, state, segment_id, thread_id, client_key, created_at, updated_at)
		VALUES (3, 1, 'whale', 'root', 0, '', 'done', 7, 0, '', 1, 1)`)
	must(t, err)
	must(t, d.Close())

	d, err = db.Open(ctx, path, whale.Migrations...)
	must(t, err)
	defer d.Close()
	s := whale.NewStore(d, time.Now)
	g, ok, err := s.CurrentSegment(ctx, 1)
	if err != nil || !ok || g.SessionID != "kept" || g.ThreadID != 0 {
		t.Fatalf("current = %+v %v %v", g, ok, err)
	}
	add(t, s, whale.NewMessage{WhaleID: 1, Kind: whale.KindSystem, Data: json.RawMessage(`{}`), ThreadID: 3})
}
