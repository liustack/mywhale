package whale_test

import (
	"reflect"
	"testing"

	"github.com/liustack/mywhale/whale"
)

func TestSegments(t *testing.T) {
	s, _ := openStore(t)
	a, b := newWhale(t, s, "a"), newWhale(t, s, "b")

	_, ok, err := s.CurrentSegment(ctx, a.ID)
	must(t, err)
	if ok {
		t.Fatal("a new whale has a session")
	}
	first, err := s.OpenSegment(ctx, a.ID, 0, "sess-1", 1000)
	must(t, err)
	_, err = s.OpenSegment(ctx, a.ID, 0, "sess-2", 1000)
	wantErr(t, err, whale.ErrSegmentOpen)
	// Long tasks and other whales have their own.
	task, err := s.OpenSegment(ctx, a.ID, 9, "sess-task", 1000)
	must(t, err)
	_, err = s.OpenSegment(ctx, b.ID, 0, "sess-b", 1000)
	must(t, err)

	must(t, s.SetUsage(ctx, first.ID, 300, 2000))
	cur, ok, err := s.CurrentSegment(ctx, a.ID)
	must(t, err)
	if !ok || cur.ID != first.ID || cur.WhaleID != a.ID || cur.TaskID != 0 || cur.SessionID != "sess-1" ||
		cur.UsedTokens != 300 || cur.WindowTokens != 2000 || cur.StartedAt.IsZero() || !cur.EndedAt.IsZero() {
		t.Fatalf("current = %+v %v", cur, ok)
	}

	wantErr(t, s.EndSegment(ctx, first.ID, "", "x"), whale.ErrEmptyReason)
	must(t, s.EndSegment(ctx, first.ID, "window full", "we were writing the report"))
	ended, err := s.Segment(ctx, first.ID)
	must(t, err)
	if ended.EndReason != "window full" || ended.Handoff != "we were writing the report" || !ended.EndedAt.After(ended.StartedAt) {
		t.Fatalf("ended = %+v", ended)
	}
	wantErr(t, s.EndSegment(ctx, first.ID, "again", ""), whale.ErrSegmentEnded)
	wantErr(t, s.SetUsage(ctx, first.ID, 1, 1), whale.ErrSegmentEnded)
	_, ok, err = s.CurrentSegment(ctx, a.ID)
	must(t, err)
	if ok {
		t.Fatal("the task's session passes for the main one")
	}
	second, err := s.OpenSegment(ctx, a.ID, 0, "sess-2", 1000)
	must(t, err)
	if second.ID == first.ID || second.ID == task.ID {
		t.Fatalf("second = %+v", second)
	}

	_, err = s.OpenSegment(ctx, 999, 0, "s", 1)
	wantErr(t, err, whale.ErrWhaleNotFound)
	_, err = s.OpenSegment(ctx, b.ID, 1, "", 1)
	wantErr(t, err, whale.ErrEmptySessionID)
	_, err = s.Segment(ctx, 999)
	wantErr(t, err, whale.ErrSegmentNotFound)
	wantErr(t, s.EndSegment(ctx, 999, "r", ""), whale.ErrSegmentNotFound)
	wantErr(t, s.SetUsage(ctx, 999, 1, 1), whale.ErrSegmentNotFound)

	// A message belongs to a session of its own whale.
	m := add(t, s, whale.NewMessage{WhaleID: a.ID, Kind: whale.KindSystem, SegmentID: second.ID})
	if got := get(t, s, m.ID); got.SegmentID != second.ID {
		t.Fatalf("segment = %d", got.SegmentID)
	}
	for _, seg := range []int64{second.ID, 999} {
		_, err = s.Append(ctx, whale.NewMessage{WhaleID: b.ID, Kind: whale.KindSystem, SegmentID: seg})
		wantErr(t, err, whale.ErrSegmentNotFound)
	}
}

func TestDraft(t *testing.T) {
	s, _ := openStore(t)
	a, b := newWhale(t, s, "a"), newWhale(t, s, "b")
	read := func(id int64) whale.Draft {
		d, err := s.Draft(ctx, id)
		must(t, err)
		return d
	}
	text := func(t string) whale.Draft { return whale.Draft{Text: t} }
	if got := read(a.ID); !got.Empty() {
		t.Fatalf("draft = %+v", got)
	}
	must(t, s.SaveDraft(ctx, a.ID, text("half a")))
	must(t, s.SaveDraft(ctx, a.ID, text("half a thought\n")))
	must(t, s.SaveDraft(ctx, b.ID, text("other")))
	if read(a.ID).Text != "half a thought\n" || read(b.ID).Text != "other" {
		t.Fatalf("drafts = %+v %+v", read(a.ID), read(b.ID))
	}
	must(t, s.SaveDraft(ctx, a.ID, whale.Draft{}))
	if got := read(a.ID); !got.Empty() {
		t.Fatalf("draft = %+v after clearing", got)
	}
	wantErr(t, s.SaveDraft(ctx, 999, text("x")), whale.ErrWhaleNotFound)

	// Files stay with it, also without words, and as they were put in.
	files := []whale.DraftFile{
		{Attachment: whale.Attachment{Path: "/in/护照.jpg", Name: "护照.jpg", MIME: "image/jpeg", Size: 3}, InPlace: true},
		{Attachment: whale.Attachment{Path: "/Users/me/发票", Name: "发票", MIME: "inode/directory"}},
	}
	must(t, s.SaveDraft(ctx, a.ID, whale.Draft{Files: files}))
	if got := read(a.ID); got.Text != "" || !reflect.DeepEqual(got.Files, files) {
		t.Fatalf("draft = %+v", got)
	}
}

func TestDeleteWhaleRemovesSegmentsAndDraft(t *testing.T) {
	s, d := openStore(t)
	a, b := newWhale(t, s, "a"), newWhale(t, s, "b")
	keep, err := s.OpenSegment(ctx, a.ID, 0, "a", 1)
	must(t, err)
	gone, err := s.OpenSegment(ctx, b.ID, 0, "b", 1)
	must(t, err)
	must(t, s.SaveDraft(ctx, a.ID, whale.Draft{Text: "keep"}))
	must(t, s.SaveDraft(ctx, b.ID, whale.Draft{Text: "gone"}))
	must(t, deleteWhale(t, s, d, b.ID))
	_, err = s.Segment(ctx, gone.ID)
	wantErr(t, err, whale.ErrSegmentNotFound)
	_, err = s.Segment(ctx, keep.ID)
	must(t, err)
	var drafts int
	must(t, d.QueryRow(`SELECT count(*) FROM drafts`).Scan(&drafts))
	if drafts != 1 {
		t.Fatalf("%d drafts left, want 1", drafts)
	}
}

func TestAHandoffIsKeptBeforeTheSessionEnds(t *testing.T) {
	s, _ := openStore(t)
	w := newWhale(t, s, "a")
	text, at, err := s.LastHandoff(ctx, w.ID)
	must(t, err)
	if text != "" || !at.IsZero() {
		t.Fatalf("a new whale has the handoff %q of %s", text, at)
	}
	g, err := s.OpenSegment(ctx, w.ID, 0, "one", 0)
	must(t, err)
	must(t, s.SaveHandoff(ctx, g.ID, "first"))
	must(t, s.SaveHandoff(ctx, g.ID, "second"))
	if text, at, err = s.LastHandoff(ctx, w.ID); err != nil || text != "second" || at.IsZero() {
		t.Fatalf("handoff %q of %s, %v", text, at, err)
	}
	// Ending without a new one keeps it, and a session without one hides nothing.
	must(t, s.EndSegment(ctx, g.ID, "too old", ""))
	next, err := s.OpenSegment(ctx, w.ID, 0, "two", 0)
	must(t, err)
	k, err := s.OpenSegment(ctx, w.ID, 9, "task", 0)
	must(t, err)
	must(t, s.SaveHandoff(ctx, k.ID, "of a long task"))
	if text, _, err = s.LastHandoff(ctx, w.ID); err != nil || text != "second" {
		t.Fatalf("handoff %q, %v", text, err)
	}
	must(t, s.EndSegment(ctx, next.ID, "too old", "third"))
	if text, _, err = s.LastHandoff(ctx, w.ID); err != nil || text != "third" {
		t.Fatalf("handoff %q, %v", text, err)
	}
	wantErr(t, s.SaveHandoff(ctx, next.ID, "late"), whale.ErrSegmentEnded)
}

func TestTheSessionOfALongTaskIsFound(t *testing.T) {
	s, _ := openStore(t)
	w := newWhale(t, s, "a")
	_, ok, err := s.TaskSegment(ctx, 9)
	must(t, err)
	if ok {
		t.Fatal("a long task that never began has a session")
	}
	first, err := s.OpenSegment(ctx, w.ID, 9, "one", 0)
	must(t, err)
	must(t, s.EndSegment(ctx, first.ID, "lost", ""))
	second, err := s.OpenSegment(ctx, w.ID, 9, "two", 0)
	must(t, err)
	if g, ok, err := s.TaskSegment(ctx, 9); err != nil || !ok || g.ID != second.ID {
		t.Fatalf("got %+v %v %v", g, ok, err)
	}
	must(t, s.EndSegment(ctx, second.ID, "over", ""))
	if _, ok, err := s.TaskSegment(ctx, 9); err != nil || ok {
		t.Fatalf("an ended session is given: %v", err)
	}
}
