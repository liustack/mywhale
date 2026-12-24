package artifact_test

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"testing/fstest"
	"time"

	"github.com/liustack/mywhale/artifact"
	"github.com/liustack/mywhale/db"
)

var ctx = context.Background()

var shanghai = time.FixedZone("CST", 8*3600)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

// 2026-12-23 is a Wednesday.
var wednesday = time.Date(2026, 12, 23, 10, 0, 0, 0, shanghai)

func open(t *testing.T) (*artifact.Store, *clock, *sql.DB) {
	t.Helper()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "a.db"), artifact.Migrations...)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	c := &clock{wednesday}
	s := artifact.NewStore(d, c.now)
	s.Stat = func(string) (fs.FileInfo, error) { return fstest.MapFS{"f": {}}.Stat("f") }
	return s, c, d
}

func register(t *testing.T, s *artifact.Store, whale int64, path, name string) artifact.Artifact {
	t.Helper()
	got, err := s.Register(ctx, artifact.New{WhaleID: whale, Path: path, Name: name, Type: "text/plain", Size: 1})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	return got
}

func names(as []artifact.Artifact) []string {
	out := []string{}
	for _, a := range as {
		out = append(out, a.Name)
	}
	return out
}

func TestRegisterTwiceUpdates(t *testing.T) {
	s, c, _ := open(t)
	first := register(t, s, 1, "/w/a.txt", "a")
	c.t = c.t.Add(time.Hour)
	second, err := s.Register(ctx, artifact.New{WhaleID: 1, TaskID: 2, MessageID: 3, Path: "/w/a.txt", Name: "a2", Type: "text/markdown", Size: 9})
	if err != nil {
		t.Fatal(err)
	}
	if second.ID != first.ID || second.Name != "a2" || second.TaskID != 2 || second.MessageID != 3 ||
		second.Type != "text/markdown" || second.Size != 9 || !second.RegisteredAt.Equal(c.t) {
		t.Fatalf("got %+v", second)
	}
	register(t, s, 2, "/w/a.txt", "other whale")
	got, err := s.List(ctx, 1, shanghai)
	if err != nil || !slices.Equal(names(got.Today), []string{"a2"}) || len(got.ThisWeek)+len(got.Earlier) != 0 {
		t.Fatalf("got %+v %v", got, err)
	}
}

func TestRegisterRefuses(t *testing.T) {
	s, _, _ := open(t)
	for _, path := range []string{"", "a.txt", "/w/../a.txt", "/w//a.txt", "/w/a/"} {
		if _, err := s.Register(ctx, artifact.New{WhaleID: 1, Path: path, Name: "a"}); !errors.Is(err, artifact.ErrPath) {
			t.Errorf("%q: err = %v, want ErrPath", path, err)
		}
	}
	if _, err := s.Register(ctx, artifact.New{WhaleID: 1, Path: "/a"}); !errors.Is(err, artifact.ErrName) {
		t.Errorf("no name: %v", err)
	}
}

func TestListGroups(t *testing.T) {
	s, c, _ := open(t)
	for name, at := range map[string]time.Time{
		"now":            wednesday,
		"early today":    time.Date(2026, 12, 23, 0, 0, 0, 0, shanghai),
		"late yesterday": time.Date(2026, 12, 22, 23, 59, 0, 0, shanghai),
		"monday":         time.Date(2026, 12, 21, 0, 0, 0, 0, shanghai),
		"sunday":         time.Date(2026, 12, 20, 23, 59, 0, 0, shanghai),
		"last month":     time.Date(2026, 11, 1, 12, 0, 0, 0, shanghai),
	} {
		c.t = at
		register(t, s, 1, "/w/"+name, name)
	}
	c.t = wednesday
	got, err := s.List(ctx, 1, shanghai)
	if err != nil {
		t.Fatal(err)
	}
	for label, pair := range map[string][2][]string{
		"today":     {names(got.Today), {"now", "early today"}},
		"this week": {names(got.ThisWeek), {"late yesterday", "monday"}},
		"earlier":   {names(got.Earlier), {"sunday", "last month"}},
	} {
		if !slices.Equal(pair[0], pair[1]) {
			t.Errorf("%s = %v, want %v", label, pair[0], pair[1])
		}
	}
	// In UTC it is still the 23rd 02:00, and "early today" was on the 22nd.
	got, err = s.List(ctx, 1, time.UTC)
	if err != nil || !slices.Equal(names(got.Today), []string{"now"}) {
		t.Fatalf("UTC today = %v %v", names(got.Today), err)
	}
}

func TestSundayBelongsToTheWeekBefore(t *testing.T) {
	s, c, _ := open(t)
	c.t = time.Date(2026, 12, 21, 9, 0, 0, 0, shanghai) // Monday
	register(t, s, 1, "/w/a", "a")
	c.t = time.Date(2026, 12, 27, 9, 0, 0, 0, shanghai) // Sunday
	got, err := s.List(ctx, 1, shanghai)
	if err != nil || !slices.Equal(names(got.ThisWeek), []string{"a"}) {
		t.Fatalf("got %+v %v", got, err)
	}
}

func TestSearch(t *testing.T) {
	s, c, _ := open(t)
	register(t, s, 1, "/w/1", "周报 Draft.md")
	c.t = c.t.Add(time.Minute)
	register(t, s, 1, "/w/2", "Übersicht draft")
	register(t, s, 1, "/w/3", "100% done_x")
	register(t, s, 2, "/w/4", "draft of another whale")
	for query, want := range map[string][]string{
		"draft":  {"Übersicht draft", "周报 Draft.md"},
		"周报":     {"周报 Draft.md"},
		"über":   {"Übersicht draft"},
		"%":      {"100% done_x"},
		"_":      {"100% done_x"},
		"absent": {},
	} {
		got, err := s.Search(ctx, 1, query)
		if err != nil || !slices.Equal(names(got), want) {
			t.Errorf("%q: %v %v, want %v", query, names(got), err, want)
		}
	}
}

func TestMissingFilesAreMarked(t *testing.T) {
	s, _, _ := open(t)
	for _, name := range []string{"there", "gone", "parent is a file", "locked"} {
		register(t, s, 1, "/w/"+name, name)
	}
	there := s.Stat
	s.Stat = func(path string) (fs.FileInfo, error) {
		switch path {
		case "/w/gone":
			return nil, fs.ErrNotExist
		case "/w/parent is a file":
			return nil, &fs.PathError{Op: "stat", Path: path, Err: syscall.ENOTDIR}
		case "/w/locked":
			return nil, fs.ErrPermission
		}
		return there(path)
	}
	want := map[string]artifact.FileState{
		"there": artifact.FilePresent, "gone": artifact.FileMissing,
		"parent is a file": artifact.FileMissing, "locked": artifact.FileUnknown,
	}
	list, err := s.List(ctx, 1, shanghai)
	if err != nil {
		t.Fatal(err)
	}
	found, err := s.Search(ctx, 1, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, got := range [][]artifact.Artifact{list.Today, found} {
		if len(got) != len(want) {
			t.Fatalf("got %v", names(got))
		}
		for _, a := range got {
			if a.File != want[a.Name] {
				t.Errorf("%s: %s, want %s", a.Name, a.File, want[a.Name])
			}
		}
	}
}

func TestRealFileSystemByDefault(t *testing.T) {
	_, _, d := open(t)
	s := artifact.NewStore(d, (&clock{wednesday}).now)
	path := filepath.Join(t.TempDir(), "a")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := register(t, s, 1, path, "a"); got.File != artifact.FilePresent {
		t.Fatalf("got %s", got.File)
	}
	os.Remove(path)
	got, err := s.Search(ctx, 1, "a")
	if err != nil || got[0].File != artifact.FileMissing {
		t.Fatalf("got %+v %v", got, err)
	}
}

func TestDeleteWhale(t *testing.T) {
	s, _, d := open(t)
	register(t, s, 1, "/w/a", "gone")
	register(t, s, 2, "/w/a", "kept")
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteWhale(ctx, tx, 1); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	gone, _ := s.Search(ctx, 1, "")
	kept, _ := s.Search(ctx, 2, "")
	if len(gone) != 0 || len(kept) != 1 {
		t.Fatalf("gone %v kept %v", names(gone), names(kept))
	}
}
