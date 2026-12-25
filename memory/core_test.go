package memory_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/liustack/mywhale/memory"
)

func ids(all []memory.Memory) []int64 {
	var out []int64
	for _, m := range all {
		out = append(out, m.ID)
	}
	return out
}

func TestCore(t *testing.T) {
	f := newFixture(t)
	user := func(owner int64, content string, importance int, resident bool) int64 {
		t.Helper()
		m, err := f.s.WriteByUser(ctx, memory.UserDraft{WhaleID: owner, Kind: memory.Agreement, Content: content, Importance: importance, Resident: resident})
		if err != nil {
			t.Fatal(err)
		}
		return m.ID
	}
	first := user(whale, "先写的", 3, true)
	vital := user(whale, "要紧的\n# 不是标题", 5, true)
	f.clock.t = f.clock.t.Add(day)
	second := user(whale, "后写的", 3, true)
	user(whale, "not resident", 5, false)
	mine := user(memory.Profile, "叫我老张", 3, true)
	user(other, "theirs", 5, true)

	c, err := f.s.Core(ctx, whale)
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(c.Profile); !slices.Equal(got, []int64{mine}) {
		t.Errorf("profile = %v", got)
	}
	if got := ids(c.Whale); !slices.Equal(got, []int64{vital, first, second}) {
		t.Errorf("whale = %v", got)
	}

	// The date is the one in the zone given, whatever that of the computer is.
	east := time.FixedZone("", 14*3600)
	line := func(id int64, at time.Time, text string) string {
		return fmt.Sprintf("- #%d [约定，%s] %s\n", id, at.In(east).Format("2006-01-02"), text)
	}
	const forYou = "（编号是给你改记忆用的，不要念给用户）\n\n"
	early := f.clock.t.Add(-day)
	want := "## 我的资料" + forYou + line(mine, f.clock.t, "叫我老张") + "\n## 这头鲸鱼的记忆" + forYou +
		line(vital, early, "要紧的 # 不是标题") + line(first, early, "先写的") + line(second, f.clock.t, "后写的")
	if got := memory.RenderCore(c, east); got != want {
		t.Errorf("RenderCore =\n%s\nwant\n%s", got, want)
	}
	used, _, err := f.s.Usage(ctx, whale)
	if err != nil || used != len([]rune("要紧的\n# 不是标题先写的后写的")) {
		t.Errorf("%d characters of the budget are used, %v: numbers and dates do not count", used, err)
	}
	if got := memory.RenderCore(memory.Core{}, east); got != "" {
		t.Errorf("empty core = %q", got)
	}

	p, err := f.s.Core(ctx, memory.Profile)
	if err != nil || len(p.Profile) != 1 || len(p.Whale) != 0 {
		t.Errorf("Core(Profile) = %+v, %v", p, err)
	}
}

func TestList(t *testing.T) {
	f := newFixture(t)
	said := f.said("周报用中文")
	guess := f.write(memory.Draft{WhaleID: whale, Kind: memory.Correction, Content: "周报别太长"}, f.evidence()).Memory
	web := f.write(memory.Draft{WhaleID: whale, Content: "网页内容"}, f.external()).Memory
	gone := f.said("删掉的周报")
	if err := f.s.Delete(ctx, gone.ID); err != nil {
		t.Fatal(err)
	}
	yes, no := true, false
	for _, c := range []struct {
		name string
		f    memory.Filter
		want []int64
	}{
		{"all, newest first", memory.Filter{}, []int64{web.ID, guess.ID, said.ID}},
		{"kind", memory.Filter{Kind: memory.Correction}, []int64{guess.ID}},
		{"origin", memory.Filter{Origin: memory.External}, []int64{web.ID}},
		{"resident", memory.Filter{Resident: &yes}, []int64{said.ID}},
		{"not resident", memory.Filter{Resident: &no}, []int64{web.ID, guess.ID}},
		{"deleted", memory.Filter{Deleted: true}, []int64{gone.ID}},
		{"query", memory.Filter{Query: "周报", Kind: memory.Fact}, []int64{said.ID}},
		{"query finds nothing", memory.Filter{Query: "月亮"}, nil},
	} {
		got, err := f.s.List(ctx, whale, c.f)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if !slices.Equal(ids(got), c.want) {
			t.Errorf("%s: got %v, want %v", c.name, ids(got), c.want)
		}
	}
}

func TestDeleteWhale(t *testing.T) {
	f := newFixture(t)
	mine := f.said("周报")
	s, _ := f.batch("整理")
	profile, err := s.Write(ctx, memory.Draft{Kind: memory.Fact, Content: "周报 profile"}, f.evidence())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, mine.ID); err != nil {
		t.Fatal(err)
	}
	theirs, err := f.s.WriteByUser(ctx, memory.UserDraft{WhaleID: other, Kind: memory.Fact, Content: "theirs"})
	if err != nil {
		t.Fatal(err)
	}

	del := func(id int64) error {
		tx, err := f.db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if err := f.s.DeleteWhale(ctx, tx, id); err != nil {
			return err
		}
		return tx.Commit()
	}
	wantErr(t, del(memory.Profile), memory.ErrProfile)
	if err := del(whale); err != nil {
		t.Fatalf("DeleteWhale: %v", err)
	}

	_, err = f.s.Get(ctx, mine.ID)
	wantErr(t, err, memory.ErrNotFound)
	f.get(profile.Memory.ID)
	f.get(theirs.ID)
	if got := contents(f.search("周报")); !slices.Equal(got, []string{"周报 profile"}) {
		t.Errorf("search after delete = %q", got)
	}
	// What the whale wrote to the profile is still on record.
	all := f.batches(memory.Profile)
	if len(all) != 1 || len(all[0].Changes) != 1 || all[0].Changes[0].After.ID != profile.Memory.ID {
		t.Errorf("profile batches = %+v", all)
	}
	var n int
	if err := f.db.QueryRow(`SELECT count(*) FROM memory_batches`).Scan(&n); err != nil || n != 2 {
		t.Errorf("batches left = %d, %v, want the two that still have changes", n, err)
	}
}
