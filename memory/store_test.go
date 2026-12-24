package memory_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/memory"
)

var ctx = context.Background()

// quotes stands for the chat log: whale -> what the user said -> message.
type quotes map[int64]map[string]int64

func (q quotes) FindUserQuote(_ context.Context, whaleID int64, quote string) (int64, bool, error) {
	id, ok := q[whaleID][quote]
	return id, ok, nil
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

type fixture struct {
	*testing.T
	s     *memory.Store
	db    *sql.DB
	clock *clock
	chat  quotes
}

const (
	whale = int64(1)
	other = int64(2)
)

func newFixture(t *testing.T, cfg ...memory.Config) *fixture {
	t.Helper()
	c := memory.Config{ProfileBudget: 1000, WhaleBudget: 1000}
	if len(cfg) > 0 {
		c = cfg[0]
	}
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "m.db"), memory.Migrations...)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	clk := &clock{time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)}
	return &fixture{T: t, db: d, s: memory.NewStore(d, clk.now, c), clock: clk, chat: quotes{
		whale: {"周报用中文": 11, "reply in English": 12},
		other: {"我住在杭州": 21},
	}}
}

func (f *fixture) evidence() memory.Evidence {
	return memory.Evidence{Speaker: whale, MessageID: 99, Quotes: f.chat}
}

func (f *fixture) external() memory.Evidence {
	e := f.evidence()
	e.ExternalSeen = true
	return e
}

// write makes a memory of the whale that is inferred unless the draft quotes
// the user.
func (f *fixture) write(d memory.Draft, e memory.Evidence) memory.Result {
	f.Helper()
	if d.Kind == "" {
		d.Kind = memory.Fact
	}
	r, err := f.s.Write(ctx, d, e)
	if err != nil {
		f.Fatalf("Write(%+v): %v", d, err)
	}
	return r
}

// said writes a resident memory the user is on record saying.
func (f *fixture) said(content string) memory.Memory {
	f.Helper()
	return f.write(memory.Draft{WhaleID: whale, Content: content, Quote: "周报用中文", Resident: true}, f.evidence()).Memory
}

func (f *fixture) get(id int64) memory.Memory {
	f.Helper()
	m, err := f.s.Get(ctx, id)
	if err != nil {
		f.Fatalf("Get(%d): %v", id, err)
	}
	return m
}

func (f *fixture) used(owner int64) int {
	f.Helper()
	used, _, err := f.s.Usage(ctx, owner)
	if err != nil {
		f.Fatalf("Usage: %v", err)
	}
	return used
}

func wantErr(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
}
