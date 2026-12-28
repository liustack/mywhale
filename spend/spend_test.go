package spend_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/spend"
)

var ctx = context.Background()

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func zone(t *testing.T, name string) *time.Location {
	t.Helper()
	l, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func open(t *testing.T) (*spend.Store, *clock, *sql.DB) {
	t.Helper()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "a.db"), spend.Migrations...)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	c := &clock{time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)}
	return spend.NewStore(d, c.now), c, d
}

func record(t *testing.T, s *spend.Store, e spend.New) spend.Totals {
	t.Helper()
	got, err := s.Record(ctx, e, time.UTC)
	if err != nil {
		t.Fatalf("Record(%+v): %v", e, err)
	}
	return got
}

func turn(whale, task, run, in, out int64) spend.New {
	return spend.New{WhaleID: whale, TaskID: task, RunID: run, Input: in, Output: out, Kind: spend.KindTurn, Attended: task == 0 && run == 0}
}

func TestRecordReturnsTheTotals(t *testing.T) {
	s, _, _ := open(t)
	record(t, s, turn(1, 0, 0, 1000, 1000)) // attended chat
	record(t, s, turn(1, 7, 0, 10, 1))
	record(t, s, spend.New{WhaleID: 1, TaskID: 7, Input: 20, Output: 2, Kind: spend.KindSubtask})
	record(t, s, turn(2, 0, 3, 100, 10))
	got := record(t, s, spend.New{WhaleID: 1, TaskID: 7, RunID: 4, Input: 40, Output: 4, Kind: spend.KindCompaction})
	want := spend.Totals{
		Task:          spend.Total{Input: 70, Output: 7},
		Run:           spend.Total{Input: 40, Output: 4},
		WhaleDay:      spend.Total{Input: 1070, Output: 1007},
		UnattendedDay: spend.Total{Input: 170, Output: 17},
	}
	if got != want {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	// No task and no run: their totals are empty, not a sum of the rest.
	got = record(t, s, turn(1, 0, 0, 1, 1))
	if got.Task != (spend.Total{}) || got.Run != (spend.Total{}) {
		t.Fatalf("got %+v", got)
	}

	for name, tc := range map[string]struct {
		got  func() (spend.Total, error)
		want int64
	}{
		"task": {func() (spend.Total, error) { return s.Task(ctx, 7) }, 77},
		"run":  {func() (spend.Total, error) { return s.Run(ctx, 3) }, 110},
		"whale day": {func() (spend.Total, error) {
			return s.WhaleDay(ctx, 2, time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC), time.UTC)
		}, 110},
		"unattended": {func() (spend.Total, error) {
			return s.UnattendedDay(ctx, time.Date(2026, 12, 25, 23, 0, 0, 0, time.UTC), time.UTC)
		}, 187},
	} {
		total, err := tc.got()
		if err != nil || total.Sum() != tc.want {
			t.Errorf("%s = %+v %v, want sum %d", name, total, err, tc.want)
		}
	}
}

func TestWhatIsCachedAndWhatIsEstimated(t *testing.T) {
	s, c, _ := open(t)
	record(t, s, spend.New{WhaleID: 1, TaskID: 7, Input: 100, Cached: 90, Output: 5, Kind: spend.KindTurn})
	got, err := s.Record(ctx, spend.New{WhaleID: 1, TaskID: 7, Input: 50, Output: 1, Estimated: true, Kind: spend.KindTurn}, time.UTC)
	want := spend.Total{Input: 150, Output: 6, Cached: 90, Estimated: 51}
	if err != nil || got.Task != want || got.UnattendedDay != want || want.Sum() != 156 {
		t.Errorf("totals %+v, %v", got, err)
	}
	all, err := s.Unattended(ctx, c.t, time.UTC)
	if err != nil || len(all) != 1 || all[0].Total != want {
		t.Errorf("shares %+v, %v", all, err)
	}
	entries, err := s.TaskEntries(ctx, 7)
	if err != nil || len(entries) != 2 || entries[0].Cached != 90 || entries[0].Estimated || !entries[1].Estimated {
		t.Errorf("entries %+v, %v", entries, err)
	}
	for _, n := range []spend.New{{WhaleID: 1, Input: 5, Cached: 6, Kind: spend.KindTurn}, {WhaleID: 1, Input: 5, Cached: -1, Kind: spend.KindTurn}} {
		if _, err := s.Record(ctx, n, time.UTC); err == nil {
			t.Errorf("recorded %+v", n)
		}
	}
}

func TestTheBooksNameTheModel(t *testing.T) {
	s, _, d := open(t)
	record(t, s, spend.New{WhaleID: 1, Input: 5, Output: 1, Model: "pro", Kind: spend.KindTurn})
	record(t, s, spend.New{WhaleID: 1, Input: 5, Output: 1, Estimated: true, Kind: spend.KindTurn})
	var pro, unnamed int
	if err := d.QueryRow(`SELECT sum(model = 'pro'), sum(model = '') FROM spend`).Scan(&pro, &unnamed); err != nil || pro != 1 || unnamed != 1 {
		t.Errorf("%d with the model, %d without, %v", pro, unnamed, err)
	}
}

func TestADayFollowsTheTimeZone(t *testing.T) {
	s, c, _ := open(t)
	shanghai := zone(t, "Asia/Shanghai") // UTC+8: its 25th starts on the 24th at 16:00 UTC
	at := func(day, hour, min int, tokens int64) {
		c.t = time.Date(2026, 12, day, hour, min, 0, 0, time.UTC)
		record(t, s, turn(1, 1, 0, tokens, 0))
	}
	at(24, 15, 59, 1) // 24th 23:59 in Shanghai
	at(24, 16, 0, 2)  // 25th 00:00
	at(25, 15, 59, 4) // 25th 23:59
	at(25, 16, 0, 8)  // 26th 00:00

	day := time.Date(2026, 12, 25, 12, 0, 0, 0, shanghai)
	for name, tc := range map[string]struct {
		loc  *time.Location
		want int64
	}{"shanghai": {shanghai, 6}, "utc": {time.UTC, 12}} {
		got, err := s.WhaleDay(ctx, 1, day, tc.loc)
		if err != nil || got.Input != tc.want {
			t.Errorf("%s whale day = %d %v, want %d", name, got.Input, err, tc.want)
		}
		got, err = s.UnattendedDay(ctx, day, tc.loc)
		if err != nil || got.Input != tc.want {
			t.Errorf("%s unattended day = %d %v, want %d", name, got.Input, err, tc.want)
		}
	}
	c.t = time.Date(2026, 12, 25, 16, 30, 0, 0, time.UTC)
	got, err := s.Record(ctx, turn(1, 1, 0, 16, 0), shanghai)
	if err != nil || got.WhaleDay.Input != 24 || got.UnattendedDay.Input != 24 {
		t.Fatalf("Record in Shanghai: %+v %v", got, err)
	}
}

// The day clocks go back in New York is 25 hours long.
func TestADayCanBeLongerThan24Hours(t *testing.T) {
	s, c, _ := open(t)
	ny := zone(t, "America/New_York")
	c.t = time.Date(2026, 11, 1, 23, 30, 0, 0, ny)
	record(t, s, turn(1, 1, 0, 1, 0))
	c.t = time.Date(2026, 11, 2, 0, 0, 0, 0, ny)
	record(t, s, turn(1, 1, 0, 2, 0))
	got, err := s.WhaleDay(ctx, 1, time.Date(2026, 11, 1, 0, 0, 0, 0, ny), ny)
	if err != nil || got.Input != 1 {
		t.Fatalf("got %+v %v", got, err)
	}
}

func TestRecordRefuses(t *testing.T) {
	s, _, _ := open(t)
	for name, tc := range map[string]struct {
		e    spend.New
		want error
	}{
		"kind":            {spend.New{Kind: "x"}, spend.ErrKind},
		"negative input":  {spend.New{Kind: spend.KindTurn, Input: -1}, spend.ErrNegative},
		"negative output": {spend.New{Kind: spend.KindTurn, Output: -1}, spend.ErrNegative},
		"watched task":    {spend.New{Kind: spend.KindTurn, TaskID: 1, Attended: true}, spend.ErrAttended},
		"watched routine": {spend.New{Kind: spend.KindTurn, RunID: 1, Attended: true}, spend.ErrAttended},
	} {
		if _, err := s.Record(ctx, tc.e, time.UTC); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
	}
	if _, err := s.Task(ctx, 0); !errors.Is(err, spend.ErrNoID) {
		t.Errorf("Task(0): %v", err)
	}
	if _, err := s.Run(ctx, 0); !errors.Is(err, spend.ErrNoID) {
		t.Errorf("Run(0): %v", err)
	}
	if _, err := s.TaskEntries(ctx, 0); !errors.Is(err, spend.ErrNoID) {
		t.Errorf("TaskEntries(0): %v", err)
	}
	if _, err := s.RunEntries(ctx, 0); !errors.Is(err, spend.ErrNoID) {
		t.Errorf("RunEntries(0): %v", err)
	}
}

func TestEntries(t *testing.T) {
	s, c, _ := open(t)
	first := c.t
	record(t, s, turn(1, 7, 2, 1, 2))
	record(t, s, turn(1, 8, 0, 9, 9))
	c.t = c.t.Add(time.Minute)
	record(t, s, spend.New{WhaleID: 1, TaskID: 7, Input: 3, Output: 4, Kind: spend.KindSubtask})

	got, err := s.TaskEntries(ctx, 7)
	if err != nil || len(got) != 2 {
		t.Fatalf("got %+v %v", got, err)
	}
	want := spend.Entry{ID: got[0].ID, New: turn(1, 7, 2, 1, 2), At: got[0].At}
	if got[0] != want || !got[0].At.Equal(first) || got[1].Kind != spend.KindSubtask || !got[1].At.Equal(c.t) {
		t.Fatalf("got %+v", got)
	}
	run, err := s.RunEntries(ctx, 2)
	if err != nil || len(run) != 1 || run[0] != got[0] {
		t.Fatalf("run %+v %v", run, err)
	}
}

func TestOver(t *testing.T) {
	totals := spend.Totals{
		Task:          spend.Total{Input: 60, Output: 40},
		Run:           spend.Total{Input: 50},
		WhaleDay:      spend.Total{Input: 200},
		UnattendedDay: spend.Total{Output: 300},
	}
	for name, tc := range map[string]struct {
		limits spend.Limits
		ok     bool
		over   []spend.Item
	}{
		"no limits":    {spend.Limits{}, true, nil},
		"all under":    {spend.Limits{Task: 101, Run: 51, WhaleDay: 201, UnattendedDay: 301}, true, nil},
		"reached":      {spend.Limits{Task: 100}, false, []spend.Item{spend.ItemTask}},
		"passed":       {spend.Limits{Run: 10}, false, []spend.Item{spend.ItemRun}},
		"every one":    {spend.Limits{Task: 1, Run: 1, WhaleDay: 1, UnattendedDay: 1}, false, []spend.Item{spend.ItemTask, spend.ItemRun, spend.ItemWhaleDay, spend.ItemUnattendedDay}},
		"only one set": {spend.Limits{UnattendedDay: 300}, false, []spend.Item{spend.ItemUnattendedDay}},
	} {
		ok, over := spend.Check(tc.limits, totals)
		if ok != tc.ok || !slices.Equal(over, tc.over) {
			t.Errorf("%s: %v %v, want %v %v", name, ok, over, tc.ok, tc.over)
		}
	}
}

// The day's total must not shrink with a whale, or deleting one would give the
// others more to spend.
func TestDeleteWhale(t *testing.T) {
	s, c, d := open(t)
	record(t, s, turn(1, 7, 5, 1, 1))
	record(t, s, turn(2, 8, 0, 1, 1))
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
	gone, _ := s.Task(ctx, 7)
	kept, _ := s.Task(ctx, 8)
	if gone.Sum() != 0 || kept.Sum() != 2 {
		t.Fatalf("gone %+v kept %+v", gone, kept)
	}
	got, err := s.Unattended(ctx, c.t, time.UTC)
	want := []spend.Share{
		{Total: spend.Total{Input: 1, Output: 1}}, // nobody's
		{WhaleID: 2, TaskID: 8, Total: spend.Total{Input: 1, Output: 1}},
	}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("the day: %+v, %v, want %+v", got, err, want)
	}
}

func TestWhoSpentUnattended(t *testing.T) {
	s, c, _ := open(t)
	record(t, s, turn(1, 7, 0, 10, 1))
	record(t, s, turn(1, 7, 0, 10, 1))
	record(t, s, turn(2, 8, 3, 100, 0))
	record(t, s, turn(1, 0, 0, 1000, 0)) // the user was there
	record(t, s, spend.New{WhaleID: 1, Input: 5, Kind: spend.KindCompaction})
	c.t = c.t.AddDate(0, 0, 1)
	record(t, s, turn(1, 9, 0, 1, 0))
	got, err := s.Unattended(ctx, c.t.AddDate(0, 0, -1), time.UTC)
	want := []spend.Share{
		{WhaleID: 2, TaskID: 8, RunID: 3, Total: spend.Total{Input: 100}},
		{WhaleID: 1, TaskID: 7, Total: spend.Total{Input: 20, Output: 2}},
		{WhaleID: 1, Total: spend.Total{Input: 5}},
	}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %+v, %v", got, err)
	}
}
