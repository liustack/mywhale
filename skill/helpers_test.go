package skill_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/skill"
)

var ctx = context.Background()

const (
	blue   = int64(1)
	orange = int64(2)
)

// clock is the injected time: it moves one second at every reading.
type clock struct{ t time.Time }

func (c *clock) now() time.Time {
	c.t = c.t.Add(time.Second)
	return c.t
}

func openStore(t *testing.T) (*skill.Store, *sql.DB) {
	t.Helper()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "s.db"), skill.Migrations...)
	must(t, err)
	t.Cleanup(func() { d.Close() })
	c := &clock{t: time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)}
	return skill.NewStore(d, c.now), d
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

func content(name string) skill.Content {
	return skill.Content{Name: name, Title: "周报", Description: "写周报。用户要周报时用。", Body: "先看上周的。"}
}

func create(t *testing.T, s *skill.Store, c skill.Content) skill.Skill {
	t.Helper()
	k, err := s.Create(ctx, skill.New{Content: c, Everyone: true})
	must(t, err)
	return k
}
