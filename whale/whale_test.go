package whale_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/liustack/mywhale/avatar"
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
		Look:    whale.Look{Version: 2, Seed: "蓝鲸", Sea: "ice"},
		Folders: []string{"/a", "/b"},
	})
	must(t, err)
	got, err := s.Whale(ctx, w.ID)
	must(t, err)
	if got.Name != "阿蓝" || got.Duty != "管周报" || got.Look != (whale.Look{Version: 2, Seed: "蓝鲸", Sea: "ice"}) {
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
	must(t, s.UpdateWhale(ctx, w.ID, whale.WhaleUpdate{Folders: &[]string{}, Look: &whale.Look{Version: 2, Seed: "a", Sea: "clay"}}))
	got, err = s.Whale(ctx, w.ID)
	must(t, err)
	if len(got.Folders) != 0 || got.Look.Sea != "clay" || !got.Pinned {
		t.Fatalf("got %+v", got)
	}
	if got.Model != (whale.Model{}) {
		t.Errorf("nobody chose a model and it has %+v", got.Model)
	}
	must(t, s.UpdateWhale(ctx, w.ID, whale.WhaleUpdate{Model: &whale.Model{ID: "m", Effort: "max"}}))
	must(t, s.UpdateWhale(ctx, w.ID, whale.WhaleUpdate{Pinned: ptr(false)}))
	if got, err = s.Whale(ctx, w.ID); err != nil || got.Model != (whale.Model{ID: "m", Effort: "max"}) {
		t.Errorf("the model is %+v, %v", got.Model, err)
	}
	wantErr(t, s.UpdateWhale(ctx, w.ID, whale.WhaleUpdate{Model: &whale.Model{Effort: "max"}}), whale.ErrBadModel)
	wantErr(t, s.UpdateWhale(ctx, w.ID, whale.WhaleUpdate{Permission: ptr(whale.Permission("root"))}), whale.ErrBadPermission)
	wantErr(t, s.UpdateWhale(ctx, 999, whale.WhaleUpdate{}), whale.ErrWhaleNotFound)
}

func TestAWhaleGetsALookThatStays(t *testing.T) {
	s, _ := openStore(t)
	seas := map[string]bool{}
	for i := range len(avatar.AllSeas()) {
		w := newWhale(t, s, fmt.Sprintf("鲸%d", i))
		if w.Look.Version != int(avatar.Latest) || w.Look.Seed != w.Name || seas[w.Look.Sea] {
			t.Errorf("look %+v, with %v taken", w.Look, seas)
		}
		seas[w.Look.Sea] = true
	}
	// With all of them taken, it is the one its name gives.
	w := newWhale(t, s, "多出来的")
	if p, err := avatar.New("多出来的", avatar.Options{}); err != nil || w.Look.Sea != string(p.Traits.Sea) {
		t.Errorf("look %+v, %v", w.Look, err)
	}
	must(t, s.UpdateWhale(ctx, w.ID, whale.WhaleUpdate{Name: ptr("改了名")}))
	got, err := s.Whale(ctx, w.ID)
	if must(t, err); got.Look != w.Look {
		t.Errorf("a new name changed the look from %+v to %+v", w.Look, got.Look)
	}
	for _, bad := range []whale.Look{{}, {Version: 9, Seed: "a", Sea: "ice"}, {Version: 2, Seed: "a", Sea: "lava"}, {Version: 2, Seed: "a"}} {
		wantErr(t, s.UpdateWhale(ctx, w.ID, whale.WhaleUpdate{Look: &bad}), whale.ErrBadLook)
		if bad != (whale.Look{}) {
			_, err := s.CreateWhale(ctx, whale.NewWhale{Name: "坏", Look: bad})
			wantErr(t, err, whale.ErrBadLook)
		}
	}
}

// Looks used to be put into two fields of text, by the interface.
func TestLooksFromBeforeAreKept(t *testing.T) {
	file := filepath.Join(t.TempDir(), "w.db")
	n := slices.IndexFunc(whale.Migrations, func(m db.Migration) bool { return m.ID == "whale/0008-look" })
	old, err := db.Open(ctx, file, whale.Migrations[:n]...)
	must(t, err)
	for _, w := range [][3]string{{"a", "v2:阿蓝", "ice"}, {"b", "", ""}, {"c", "round", "blue"}} {
		_, err := old.Exec(`INSERT INTO whales (name, name_key, duty, avatar_shape, avatar_color, is_primary, permission, position, created_at)
			VALUES (?1, ?1, '', ?2, ?3, 0, 'full', 1, 1)`, w[0], w[1], w[2])
		must(t, err)
	}
	must(t, old.Close())
	d, err := db.Open(ctx, file, whale.Migrations...)
	must(t, err)
	defer d.Close()
	s := whale.NewStore(d, time.Now)
	_, err = s.Reconcile(ctx)
	must(t, err)
	all, err := s.Whales(ctx, true)
	must(t, err)
	if all[0].Look != (whale.Look{Version: 2, Seed: "阿蓝", Sea: "ice"}) {
		t.Errorf("the look that was there became %+v", all[0].Look)
	}
	if b, c := all[1].Look, all[2].Look; b.Seed != "b" || c.Seed != "c" || b.Sea == c.Sea || b.Sea == "ice" || c.Sea == "ice" {
		t.Errorf("without one before: %+v and %+v", b, c)
	}
}

func TestListOrderPinnedHiddenReorder(t *testing.T) {
	s, _ := openStore(t)
	a, b, c, d := newWhale(t, s, "a"), newWhale(t, s, "b"), newWhale(t, s, "c"), newWhale(t, s, "d")
	must(t, s.UpdateWhale(ctx, c.ID, whale.WhaleUpdate{Pinned: ptr(true)}))
	must(t, s.WrapUp(ctx, b.ID, false, 0, nothingElse))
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

func nothingElse(*sql.Tx) error { return nil }

func TestWrappingUpAndComingBack(t *testing.T) {
	s, _ := openStore(t)
	a, b := newWhale(t, s, "a"), newWhale(t, s, "b")
	hidden := func(id int64) bool {
		t.Helper()
		w, err := s.Whale(ctx, id)
		must(t, err)
		return w.Hidden
	}
	wantErr(t, s.WrapUp(ctx, a.ID, false, 0, nothingElse), whale.ErrPrimaryStays)
	wantErr(t, s.WrapUp(ctx, 99, false, 0, nothingElse), whale.ErrWhaleNotFound)
	failed := errors.New("failed")
	wantErr(t, s.WrapUp(ctx, b.ID, false, 0, func(*sql.Tx) error { return failed }), failed)
	if hidden(a.ID) || hidden(b.ID) {
		t.Fatal("hidden all the same")
	}
	must(t, s.WrapUp(ctx, b.ID, false, 0, nothingElse))
	must(t, s.UpdateWhale(ctx, b.ID, whale.WhaleUpdate{Pinned: ptr(true)}))
	if !hidden(b.ID) {
		t.Fatal("a change of something else brought it back")
	}
	for _, want := range []bool{true, false} {
		if was, err := s.ComeBack(ctx, b.ID); err != nil || was != want || hidden(b.ID) {
			t.Fatalf("came back: %v, %v", was, err)
		}
	}
	must(t, s.WrapUp(ctx, b.ID, false, 0, nothingElse))
	must(t, s.SetPrimary(ctx, b.ID))
	if hidden(b.ID) {
		t.Fatal("the primary whale is hidden")
	}
}
