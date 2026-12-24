package whale_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/whale"
)

var ctx = context.Background()

// clock is the injected time: it moves one second at every reading.
type clock struct{ t time.Time }

func (c *clock) now() time.Time {
	c.t = c.t.Add(time.Second)
	return c.t
}

func openStore(t *testing.T) (*whale.Store, *sql.DB) {
	t.Helper()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "w.db"), whale.Migrations...)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	c := &clock{t: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	return whale.NewStore(d, c.now), d
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func wantErr(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("error = %v, want %v", got, want)
	}
}

func newWhale(t *testing.T, s *whale.Store, name string) whale.Whale {
	t.Helper()
	w, err := s.CreateWhale(ctx, whale.NewWhale{Name: name})
	must(t, err)
	return w
}

func names(t *testing.T, s *whale.Store, hidden bool) []string {
	t.Helper()
	ws, err := s.Whales(ctx, hidden)
	must(t, err)
	var out []string
	for _, w := range ws {
		out = append(out, w.Name)
	}
	return out
}

func ptr[T any](v T) *T { return &v }

func TestCreateWhaleDefaultsAndStoredFields(t *testing.T) {
	s, _ := openStore(t)
	w, err := s.CreateWhale(ctx, whale.NewWhale{
		Name:    "  阿蓝 ",
		Duty:    "管周报",
		Avatar:  whale.Avatar{Shape: "round", Color: "blue"},
		Folders: []string{"/a", "/b"},
	})
	must(t, err)
	got, err := s.Whale(ctx, w.ID)
	must(t, err)
	if got.Name != "阿蓝" || got.Duty != "管周报" || got.Avatar != (whale.Avatar{Shape: "round", Color: "blue"}) {
		t.Fatalf("got %+v", got)
	}
	if !got.Notify || got.Pinned || got.Hidden || got.Permission != whale.PermissionWorkspaceWrite {
		t.Fatalf("defaults: %+v", got)
	}
	if !slices.Equal(got.Folders, []string{"/a", "/b"}) {
		t.Fatalf("folders = %v", got.Folders)
	}
	if got.CreatedAt.IsZero() || !got.CreatedAt.Equal(w.CreatedAt) {
		t.Fatalf("created %v, returned %v", got.CreatedAt, w.CreatedAt)
	}
}

func TestFirstWhaleIsPrimaryAndOnlyOne(t *testing.T) {
	s, _ := openStore(t)
	a, b := newWhale(t, s, "a"), newWhale(t, s, "b")
	if !a.Primary || b.Primary {
		t.Fatalf("primary: a=%v b=%v, want only a", a.Primary, b.Primary)
	}
	must(t, s.SetPrimary(ctx, b.ID))
	must(t, s.SetPrimary(ctx, b.ID))
	ws, err := s.Whales(ctx, true)
	must(t, err)
	for _, w := range ws {
		if w.Primary != (w.ID == b.ID) {
			t.Fatalf("%s primary = %v after switching to b", w.Name, w.Primary)
		}
	}
	wantErr(t, s.SetPrimary(ctx, 999), whale.ErrWhaleNotFound)
	b2, err := s.Whale(ctx, b.ID)
	must(t, err)
	if !b2.Primary {
		t.Fatal("a failed switch left no primary whale")
	}
}

func TestNameMustBeNonEmptyAndUnique(t *testing.T) {
	s, _ := openStore(t)
	newWhale(t, s, "Ada")
	b := newWhale(t, s, "Émile")
	for name, want := range map[string]error{
		" \t　":  whale.ErrEmptyName,
		" ada ": whale.ErrNameTaken,
		"éMILE": whale.ErrNameTaken,
	} {
		_, err := s.CreateWhale(ctx, whale.NewWhale{Name: name})
		if !errors.Is(err, want) {
			t.Errorf("create %q: %v, want %v", name, err, want)
		}
	}
	wantErr(t, s.UpdateWhale(ctx, b.ID, whale.WhaleUpdate{Name: ptr("ADA")}), whale.ErrNameTaken)
	wantErr(t, s.UpdateWhale(ctx, b.ID, whale.WhaleUpdate{Name: ptr("  ")}), whale.ErrEmptyName)
	// A whale may change the case of its own name.
	must(t, s.UpdateWhale(ctx, b.ID, whale.WhaleUpdate{Name: ptr(" ÉMILE ")}))
	got, err := s.WhaleByName(ctx, " émile")
	must(t, err)
	if got.ID != b.ID || got.Name != "ÉMILE" {
		t.Fatalf("by name: %+v", got)
	}
	_, err = s.WhaleByName(ctx, "nobody")
	wantErr(t, err, whale.ErrWhaleNotFound)
}

func TestUpdateWhaleChangesOnlyWhatIsGiven(t *testing.T) {
	s, _ := openStore(t)
	w, err := s.CreateWhale(ctx, whale.NewWhale{Name: "a", Duty: "d", Folders: []string{"/x"}})
	must(t, err)
	must(t, s.UpdateWhale(ctx, w.ID, whale.WhaleUpdate{
		Notify: ptr(false), Pinned: ptr(true), Permission: ptr(whale.PermissionFull),
	}))
	got, err := s.Whale(ctx, w.ID)
	must(t, err)
	if got.Notify || !got.Pinned || got.Permission != whale.PermissionFull || got.Duty != "d" || !slices.Equal(got.Folders, []string{"/x"}) {
		t.Fatalf("got %+v", got)
	}
	must(t, s.UpdateWhale(ctx, w.ID, whale.WhaleUpdate{Folders: &[]string{}, Avatar: &whale.Avatar{Color: "red"}}))
	got, err = s.Whale(ctx, w.ID)
	must(t, err)
	if len(got.Folders) != 0 || got.Avatar.Color != "red" || !got.Pinned {
		t.Fatalf("got %+v", got)
	}
	wantErr(t, s.UpdateWhale(ctx, w.ID, whale.WhaleUpdate{Permission: ptr(whale.Permission("root"))}), whale.ErrBadPermission)
	wantErr(t, s.UpdateWhale(ctx, 999, whale.WhaleUpdate{}), whale.ErrWhaleNotFound)
}

func TestListOrderPinnedHiddenReorder(t *testing.T) {
	s, _ := openStore(t)
	a, b, c, d := newWhale(t, s, "a"), newWhale(t, s, "b"), newWhale(t, s, "c"), newWhale(t, s, "d")
	must(t, s.UpdateWhale(ctx, c.ID, whale.WhaleUpdate{Pinned: ptr(true)}))
	must(t, s.UpdateWhale(ctx, b.ID, whale.WhaleUpdate{Hidden: ptr(true)}))
	if got := names(t, s, false); !slices.Equal(got, []string{"c", "a", "d"}) {
		t.Fatalf("visible = %v", got)
	}
	must(t, s.Reorder(ctx, []int64{d.ID, b.ID, a.ID, c.ID}))
	if got := names(t, s, true); !slices.Equal(got, []string{"c", "d", "b", "a"}) {
		t.Fatalf("all after reorder = %v", got)
	}
	for _, bad := range [][]int64{
		{d.ID, a.ID, c.ID},
		{d.ID, a.ID, c.ID, c.ID},
		{d.ID, a.ID, c.ID, 999},
	} {
		wantErr(t, s.Reorder(ctx, bad), whale.ErrBadOrder)
	}
	// A new whale goes to the end.
	newWhale(t, s, "e")
	if got := names(t, s, true); !slices.Equal(got, []string{"c", "d", "b", "a", "e"}) {
		t.Fatalf("after create = %v", got)
	}
}

func deleteWhale(t *testing.T, s *whale.Store, d *sql.DB, id int64) error {
	t.Helper()
	tx, err := d.BeginTx(ctx, nil)
	must(t, err)
	defer tx.Rollback()
	if err := s.DeleteWhale(ctx, tx, id); err != nil {
		return err
	}
	return tx.Commit()
}

func TestDeleteWhale(t *testing.T) {
	s, d := openStore(t)
	a, b := newWhale(t, s, "a"), newWhale(t, s, "b")
	wantErr(t, deleteWhale(t, s, d, a.ID), whale.ErrPrimaryWhale)
	wantErr(t, deleteWhale(t, s, d, 999), whale.ErrWhaleNotFound)

	// The caller's transaction decides.
	tx, err := d.BeginTx(ctx, nil)
	must(t, err)
	must(t, s.DeleteWhale(ctx, tx, b.ID))
	must(t, tx.Rollback())
	_, err = s.Whale(ctx, b.ID)
	must(t, err)

	must(t, deleteWhale(t, s, d, b.ID))
	_, err = s.Whale(ctx, b.ID)
	wantErr(t, err, whale.ErrWhaleNotFound)
	// Other tables point at whales by number: a number is never used again.
	if c := newWhale(t, s, "b"); c.ID == b.ID {
		t.Fatalf("id %d was reused", c.ID)
	}
}
