package whale_test

import (
	"database/sql"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/sqlite/search"

	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/whale"
)

func find(t *testing.T, s *whale.Store, q whale.SearchQuery) []whale.SearchResult {
	t.Helper()
	if q.Limit == 0 {
		q.Limit = 50
	}
	rs, err := s.Search(ctx, q)
	must(t, err)
	return rs
}

func found(t *testing.T, s *whale.Store, text string) []string {
	t.Helper()
	var out []string
	for _, r := range find(t, s, whale.SearchQuery{Text: text}) {
		out = append(out, r.Message.Body)
	}
	return out
}

// checkIndex fails when the index holds anything but the searchable messages.
func checkIndex(t *testing.T, d *sql.DB) {
	t.Helper()
	if _, err := d.Exec(`INSERT INTO message_search (message_search, rank) VALUES ('integrity-check', 1)`); err != nil {
		t.Fatalf("index does not match the messages: %v", err)
	}
}

func TestSearchChineseEnglishAndMixed(t *testing.T) {
	s, d := openStore(t)
	w := newWhale(t, s, "a")
	say(t, s, w.ID, "我们明天去北京开会")
	reply(t, s, w.ID, "Deploy the Release tonight")
	add(t, s, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindHandoff, Body: "把 README 的周报部分交给你"})
	for text, want := range map[string]string{
		"北京":        "我们明天去北京开会",
		"开会":        "我们明天去北京开会",
		"release":   "Deploy the Release tonight",
		"readme 周报": "把 README 的周报部分交给你",
		"周报":        "把 README 的周报部分交给你",
	} {
		if got := found(t, s, text); !slices.Equal(got, []string{want}) {
			t.Errorf("search %q: %v", text, got)
		}
	}
	for _, text := range []string{"上海", "", `"*`} {
		if got := found(t, s, text); got != nil {
			t.Errorf("search %q: %v", text, got)
		}
	}
	checkIndex(t, d)
}

func TestSearchCoversOnlyWhatWasSaid(t *testing.T) {
	s, d := openStore(t)
	w := newWhale(t, s, "a")
	for _, k := range []whale.Kind{whale.KindApproval, whale.KindQuestion, whale.KindTask, whale.KindRoutine, whale.KindFile, whale.KindSystem} {
		add(t, s, whale.NewMessage{WhaleID: w.ID, Kind: k, Body: "苹果"})
	}
	add(t, s, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindTool, State: whale.StateDone, Body: "苹果"})
	if got := found(t, s, "苹果"); got != nil {
		t.Fatalf("found %v", got)
	}
	// Rebuilding the index, as a new tokenizer option will, keeps them out.
	_, err := d.Exec(`INSERT INTO message_search (message_search) VALUES ('rebuild')`)
	must(t, err)
	if got := found(t, s, "苹果"); got != nil {
		t.Fatalf("found after rebuild %v", got)
	}
	checkIndex(t, d)
}

func TestSearchFollowsChanges(t *testing.T) {
	s, d := openStore(t)
	w := newWhale(t, s, "a")
	live := add(t, s, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindWhale, State: whale.StateStreaming, Body: "香蕉"})
	must(t, s.SaveStreaming(ctx, live.ID, "香蕉很甜"))
	if got := found(t, s, "香蕉"); got != nil {
		t.Fatalf("a reply in progress was found: %v", got)
	}
	checkIndex(t, d)
	must(t, s.FinishReply(ctx, live.ID, "香蕉很甜，西瓜也是", whale.StateDone))
	if got := found(t, s, "西瓜"); len(got) != 1 {
		t.Fatalf("finished reply: %v", got)
	}

	stopped := add(t, s, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindWhale, State: whale.StateStreaming, Body: "葡萄"})
	_, err := s.Reconcile(ctx)
	must(t, err)
	if got := found(t, s, "葡萄"); len(got) != 1 || get(t, s, stopped.ID).State != whale.StateStopped {
		t.Fatalf("stopped reply: %v", got)
	}

	card := add(t, s, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindHandoff, Body: "樱桃"})
	must(t, s.UpdateCard(ctx, card.ID, "草莓", nil))
	if found(t, s, "樱桃") != nil || len(found(t, s, "草莓")) != 1 {
		t.Fatal("the index did not follow a new body")
	}
	u := add(t, s, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindUser, State: whale.StateSending, Body: "芒果"})
	must(t, s.SetSendState(ctx, u.ID, whale.StateSent))
	if got := found(t, s, "芒果"); len(got) != 1 {
		t.Fatalf("user message: %v", got)
	}
	checkIndex(t, d)
}

func TestSearchAfterDeleteWhale(t *testing.T) {
	s, d := openStore(t)
	a, b := newWhale(t, s, "a"), newWhale(t, s, "b")
	say(t, s, a.ID, "苹果 keep")
	say(t, s, b.ID, "苹果 gone")
	add(t, s, whale.NewMessage{WhaleID: b.ID, Kind: whale.KindTool, State: whale.StateDone, Body: "苹果"})
	add(t, s, whale.NewMessage{WhaleID: b.ID, Kind: whale.KindWhale, State: whale.StateStreaming, Body: "苹果"})
	must(t, deleteWhale(t, s, d, b.ID))
	if got := found(t, s, "苹果"); !slices.Equal(got, []string{"苹果 keep"}) {
		t.Fatalf("found %v", got)
	}
	checkIndex(t, d)
}

func TestSearchOrderLevelsFiltersAndPages(t *testing.T) {
	s, _ := openStore(t)
	a, b := newWhale(t, s, "a"), newWhale(t, s, "b")
	phrase1 := say(t, s, a.ID, "美国总统布什访问中国")
	part := say(t, s, a.ID, "他宣布什么时候出发")
	phrase2 := reply(t, s, b.ID, "布什")
	phrase3 := add(t, s, whale.NewMessage{WhaleID: a.ID, Kind: whale.KindHandoff, Body: "查一下布什的生平，越细越好，不着急，周五之前给我"})

	ids := func(rs []whale.SearchResult) []int64 {
		var out []int64
		for _, r := range rs {
			out = append(out, r.Message.ID)
		}
		return out
	}
	all := find(t, s, whale.SearchQuery{Text: "布什"})
	// The closest level first, newest first inside a level.
	if got, want := ids(all), []int64{phrase3.ID, phrase2.ID, phrase1.ID, part.ID}; !slices.Equal(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
	if all[0].Match != search.Phrase || all[3].Match != search.Characters {
		t.Fatalf("levels = %v %v", all[0].Match, all[3].Match)
	}
	var marked []string
	for _, p := range all[0].Snippet {
		if p.Hit {
			marked = append(marked, p.Text)
		}
	}
	if !slices.Equal(marked, []string{"布什"}) {
		t.Fatalf("snippet = %+v", all[0].Snippet)
	}

	for name, c := range map[string]struct {
		q    whale.SearchQuery
		want []int64
	}{
		"whale":  {whale.SearchQuery{WhaleID: b.ID}, []int64{phrase2.ID}},
		"kinds":  {whale.SearchQuery{Kinds: []whale.Kind{whale.KindWhale, whale.KindHandoff}}, []int64{phrase3.ID, phrase2.ID}},
		"since":  {whale.SearchQuery{Since: phrase2.CreatedAt}, []int64{phrase3.ID, phrase2.ID}},
		"until":  {whale.SearchQuery{Until: phrase2.CreatedAt}, []int64{phrase1.ID, part.ID}},
		"both":   {whale.SearchQuery{WhaleID: a.ID, Since: part.CreatedAt, Until: part.CreatedAt.Add(time.Millisecond)}, []int64{part.ID}},
		"page 1": {whale.SearchQuery{Limit: 3}, []int64{phrase3.ID, phrase2.ID, phrase1.ID}},
		"page 2": {whale.SearchQuery{Limit: 3, Offset: 3}, []int64{part.ID}},
		"beyond": {whale.SearchQuery{Limit: 3, Offset: 9}, nil},
	} {
		c.q.Text = "布什"
		if got := ids(find(t, s, c.q)); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	_, err := s.Search(ctx, whale.SearchQuery{Text: "x"})
	wantErr(t, err, whale.ErrBadLimit)
	_, err = s.Search(ctx, whale.SearchQuery{Text: "x", Limit: 1, Offset: -1})
	wantErr(t, err, whale.ErrBadLimit)
}

// BenchmarkSearch searches 100,000 messages for a page of 20. A rare word is
// in one message of twenty, the common one in all of them.
func BenchmarkSearch(b *testing.B) {
	d, err := db.Open(ctx, filepath.Join(b.TempDir(), "b.db"), whale.Migrations...)
	if err != nil {
		b.Fatal(err)
	}
	defer d.Close()
	s := whale.NewStore(d, time.Now)
	w, err := s.CreateWhale(ctx, whale.NewWhale{Name: "a"})
	if err != nil {
		b.Fatal(err)
	}
	filler := strings.Repeat("我们今天讨论了一下项目的进度和下一步的安排。The build is green and the tests pass. ", 2)
	tx, err := d.Begin()
	if err != nil {
		b.Fatal(err)
	}
	for i := range 100_000 {
		body := filler
		switch i % 20 {
		case 0:
			body += "周报记得发给大家"
		case 10:
			body += "please check the migration"
		}
		if _, err := tx.Exec(`INSERT INTO messages (whale_id, kind, body, ref, data, state, segment_id, thread_id, client_key, created_at, updated_at)
			VALUES (?, 'user', ?, 0, '', 'sent', 0, 0, '', ?, ?)`, w.ID, body, i, i); err != nil {
			b.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		b.Fatal(err)
	}
	for _, c := range []struct{ name, text string }{{"chinese", "周报"}, {"english", "migration"}, {"common", "项目"}} {
		b.Run(c.name, func(b *testing.B) {
			for b.Loop() {
				rs, err := s.Search(ctx, whale.SearchQuery{Text: c.text, Limit: 20})
				if err != nil || len(rs) != 20 {
					b.Fatal(len(rs), err)
				}
			}
		})
	}
}
