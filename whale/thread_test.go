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

func TestMarkThreadRead(t *testing.T) {
	s, _ := openStore(t)
	w := newWhale(t, s, "a")
	root := reply(t, s, w.ID, "root")
	first := in(t, s, root, whale.KindWhale, whale.StateDone, "1")
	second := in(t, s, root, whale.KindWhale, whale.StateDone, "2")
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
