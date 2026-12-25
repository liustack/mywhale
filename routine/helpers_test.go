package routine_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/routine"
)

type env struct {
	t   *testing.T
	ctx context.Context
	db  *sql.DB
	s   *routine.Store
	now time.Time
}

// start is a Monday.
var start = time.Date(2027, 3, 1, 8, 0, 0, 0, time.UTC)

func newEnv(t *testing.T, opts ...routine.Option) *env {
	t.Helper()
	ctx := context.Background()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "r.db"), routine.Migrations...)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	e := &env{t: t, ctx: ctx, db: d, now: start}
	e.s = routine.NewStore(d, func() time.Time { return e.now }, opts...)
	return e
}

func cronSpec(expr string) routine.Spec {
	return routine.Spec{Title: "report", Prompt: "write the report", Timezone: "UTC", Trigger: routine.Trigger{Cron: expr}}
}

func (e *env) create(spec routine.Spec) routine.Routine {
	e.t.Helper()
	r, err := e.s.Create(e.ctx, 1, 7, spec, nil)
	if err != nil {
		e.t.Fatalf("Create: %v", err)
	}
	return r
}

func (e *env) next(id int64) time.Time {
	e.t.Helper()
	at, err := e.s.Next(e.ctx, id, e.now)
	if err != nil {
		e.t.Fatalf("Next: %v", err)
	}
	return at
}

func wantTime(t *testing.T, got, want time.Time) {
	t.Helper()
	if !got.Equal(want) {
		t.Fatalf("time = %v, want %v", got.UTC(), want.UTC())
	}
}
