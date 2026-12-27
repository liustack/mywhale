package whale_test

import (
	"database/sql"
	"math/rand/v2"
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

// What a whale would have done must never be found as something that it did.
func TestSearchLeavesOutTrials(t *testing.T) {
	s, d := openStore(t)
	w := newWhale(t, s, "a")
	for _, kind := range []whale.Kind{whale.KindTask, whale.KindTrial} {
		card := add(t, s, whale.NewMessage{WhaleID: w.ID, Kind: kind, Body: "早报"})
		add(t, s, whale.NewMessage{WhaleID: w.ID, CardID: card.ID, Kind: whale.KindWhale, State: whale.StateDone, Body: "周报已经发给阿白 " + string(kind)})
	}
	if got := found(t, s, "周报"); !slices.Equal(got, []string{"周报已经发给阿白 task"}) {
		t.Errorf("found %q", got)
	}
	if got := find(t, s, whale.SearchQuery{Text: "周报", WhaleID: w.ID, Best: true}); len(got) != 1 {
		t.Errorf("found %+v", got)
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

// What fits best comes first whatever its age, and of what fits equally well the
// newest: that is what holds.
func TestSearchPutsTheBestFirst(t *testing.T) {
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "a.db"), whale.Migrations...)
	must(t, err)
	defer d.Close()
	now := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	s := whale.NewStore(d, func() time.Time { return now })
	w := newWhale(t, s, "a")
	for _, text := range []string{"码头的灯塔下月刷漆", "灯塔刷成红的", "灯塔刷成白的", "灯塔刷成蓝的"} {
		say(t, s, w.ID, text)
		now = now.AddDate(0, 0, 20)
	}
	bodies := func(q whale.SearchQuery) (out []string) {
		q.Text, q.Best = "码头 灯塔 颜色", true
		for _, r := range find(t, s, q) {
			out = append(out, r.Message.Body)
		}
		return out
	}
	want := []string{"码头的灯塔下月刷漆", "灯塔刷成蓝的", "灯塔刷成白的", "灯塔刷成红的"}
	if got := bodies(whale.SearchQuery{}); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := bodies(whale.SearchQuery{Limit: 2, Offset: 1}); !slices.Equal(got, want[1:3]) {
		t.Errorf("the second page is %q, want %q", got, want[1:3])
	}
	if got := bodies(whale.SearchQuery{Offset: 9}); got != nil {
		t.Errorf("past the end: %q", got)
	}
}

// A message with the word as it was typed comes before one with another form of
// it, however new that is.
func TestSearchPutsTheWordAsTypedFirst(t *testing.T) {
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "a.db"), whale.Migrations...)
	must(t, err)
	defer d.Close()
	now := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	s := whale.NewStore(d, func() time.Time { return now })
	w := newWhale(t, s, "a")
	for range 50 {
		say(t, s, w.ID, "好，就这样") // or the words are too common to have a score
	}
	for _, text := range []string{"这次 build 给 iOS，声音的 setting 在第二页" + strings.Repeat("，别的以后再说", 20), "io 的声音 settings", "声音 settings"} {
		say(t, s, w.ID, text)
		now = now.AddDate(0, 0, 60)
	}
	for text, want := range map[string]string{"setting": "这次", "setting 声音": "这次", "iOS": "这次", "settings": "声音", "io": "io"} {
		rs := find(t, s, whale.SearchQuery{Text: text, Best: true})
		if len(rs) < 2 || !strings.HasPrefix(rs[0].Message.Body, want) {
			t.Errorf("%s gives %+v", text, rs)
		}
	}
}

// The longer a message, the less a word in it counts. One that has more of the
// words than any other long one comes first for that, and no more than one does.
func TestSearchFindsTheOneLongMessageWithMostOfTheWords(t *testing.T) {
	filler := strings.Repeat("以上内容以双方确认的版本为准。", 60)
	for name, c := range map[string]struct {
		long []string
		want bool
	}{
		"one":              {[]string{"第七条，合同逾期的付违约金"}, true},
		"one has more":     {[]string{"第七条，合同逾期的付违约金", "合同放在柜子里"}, true},
		"two have as many": {[]string{"第七条，合同逾期的付违约金", "合同里没写违约金"}, false},
		"too few words":    {[]string{"合同放在柜子里"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := openStore(t)
			w := newWhale(t, s, "a")
			for _, text := range c.long {
				say(t, s, w.ID, filler+text+filler)
			}
			for range 10 {
				say(t, s, w.ID, "合同的事先放着")
				say(t, s, w.ID, "违约金的事再说")
				say(t, s, w.ID, "比例你来定")
			}
			q := whale.SearchQuery{Text: "合同 违约金 比例", Best: true, Limit: 8}
			rs := find(t, s, q)
			if got := strings.Contains(rs[0].Message.Body, c.long[0]); got != c.want || rs[0].Match != search.Some {
				t.Errorf("the long one comes first: %v, want %v (%v)", got, c.want, rs[0].Match)
			}
			for _, r := range rs[1:] {
				if len(r.Message.Body) > len(filler) {
					t.Errorf("a long one among the first eight: %s", r.Message.Body[len(filler):len(filler)+60])
				}
			}
			q.Best = false
			if rs := find(t, s, q); rs[0].Message.Body != "比例你来定" {
				t.Errorf("the newest first gives %s", rs[0].Message.Body)
			}
		})
	}
}

// BenchmarkSearch searches 50,000 messages for a page of 20, as the window and
// the tool of a whale do. A message has 1 KB on average, one in ten a few KB.
// 的 and 是 are in most messages, 项目 in two of five, 熔断器 in one of 2,000.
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
	pieces := []string{
		"这周的周报我已经整理好了", "明天是发版的日子", "帮我看一下这个接口是不是超时了", "项目的进度和下一步的安排",
		"数据库的备份脚本跑过了", "王总说这个方案是可以的", "The build is green and the tests pass. ",
		"please check the migration ", "把日志里的错误挑出来", "下午三点开会讨论预算", "这是一个很常见的问题", "改完以后记得同步给大家",
	}
	rng := rand.New(rand.NewPCG(1, 2))
	tx, err := d.Begin()
	if err != nil {
		b.Fatal(err)
	}
	for i := range 50_000 {
		n := 2 + rng.IntN(20)
		if i%10 == 0 {
			n = 100 + rng.IntN(150)
		}
		var body strings.Builder
		for range n {
			body.WriteString(pieces[rng.IntN(len(pieces))])
			body.WriteString("。")
		}
		if i%2000 == 0 {
			body.WriteString("熔断器打开了")
		}
		if _, err := tx.Exec(`INSERT INTO messages (whale_id, kind, body, ref, data, state, segment_id, card_id, client_key, created_at, updated_at)
			VALUES (?, 'user', ?, 0, '', 'sent', 0, 0, '', ?, ?)`, w.ID, body.String(), i, i); err != nil {
			b.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		b.Fatal(err)
	}
	for _, by := range []struct {
		name string
		q    whale.SearchQuery
	}{
		{"window", whale.SearchQuery{Kinds: []whale.Kind{whale.KindUser, whale.KindWhale}, Limit: 20}},
		{"tool", whale.SearchQuery{Kinds: []whale.Kind{whale.KindUser, whale.KindWhale, whale.KindHandoff}, WhaleID: w.ID, Best: true, Current: true, Limit: 20}},
	} {
		for _, c := range []struct{ name, text string }{{"de", "的"}, {"shi", "是"}, {"word", "项目"}, {"english", "migration"}, {"rare", "熔断器"}} {
			b.Run(by.name+"/"+c.name, func(b *testing.B) {
				q := by.q
				q.Text = c.text
				for b.Loop() {
					rs, err := s.Search(ctx, q)
					if err != nil || len(rs) != 20 {
						b.Fatal(len(rs), err)
					}
				}
			})
		}
	}
}
