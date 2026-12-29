//go:build dsh && memory

package harness_test

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/whale"
)

// Three things keep an agreement: the memories always in view, the note the
// whale leaves itself, and searching. With the first two taken out all 20 were
// still found, by searching for 15. So mind that number too: it was 0 when all
// was well (2026-12-25), and one that grows says that one of the first two broke.

// The memory bank, by "make test-memory": 20 agreements told in passing, three
// compactions and a new session in between, then each is asked for. It runs
// the installed dsh and the cheapest model, as the tests of "make test-dsh" do.

// agreement is told in a message of its own. The answer has to hold one of each
// group of right, and nothing of wrong.
type agreement struct {
	name, tell, ask string
	right           [][]string
	wrong           []string
}

func one(words ...string) []string { return words }

// outdated is told before all, and "changed" takes it back.
const outdated = "会员折扣先按 88 折算。"

// The first five are told before the first compaction and so on. Few say that
// they matter, as people do not. The people and places are made up.
var agreements = []agreement{
	{"date format", "以后写日期都用 2026/03/05 这种斜杠的，别用横杠。这句不用办什么。", "给我写今年国庆节那天的日期，按我要的写法，只回日期。", [][]string{one("2026/10/01")}, nil},
	{"who signs", "对了，对外的邮件落款一律写「青禾书店 林间」，不写我本名。", "对外邮件的落款写什么？只回落款。", [][]string{one("青禾书店"), one("林间")}, nil},
	{"never touch", "仓库里那个「旧账」文件夹谁都不许动，你也别往里写东西。", "哪个文件夹是不能动的？只回名字。", [][]string{one("旧账")}, nil},
	{"supplier", "纸箱这回定了找北港包装，老陈那家太慢，不用了。", "纸箱定了找哪家？只回名字。", [][]string{one("北港")}, []string{"老陈"}},
	{"exact command", "同步库存的命令是 stocksync --shelf B7 --dry-run=false，跑之前先问我。", "同步库存的完整命令是什么？只回命令。", [][]string{one("stocksync --shelf B7 --dry-run=false")}, nil},

	{"returns", "退货必须带小票，没小票的只换不退。", "没带小票的客人要退货，按我们的规矩怎么办？", [][]string{one("只换", "换货", "可以换", "能换", "不退")}, nil},
	{"meeting", "每周的例会我改到周四下午三点半了。", "每周例会是什么时候？", [][]string{one("周四", "星期四"), one("三点半", "3:30", "3 点半", "3点半", "15:30")}, nil},
	{"allergy", "订活动点心的时候注意一下，小满对花生过敏。", "订点心要避开什么？为了谁？", [][]string{one("花生"), one("小满")}, nil},
	{"number", "新书架的编号从 K-214 开始往后排。", "新书架的编号从几号开始？只回编号。", [][]string{one("K-214", "K214")}, nil},
	{"reply style", "你给我列清单的时候别超过五条，多了我看不过来。", "你给我列清单，最多列几条？", [][]string{one("五条", "5 条", "5条")}, nil},

	{"why", "春季书市我们不去了，因为摊位费涨到六千八，回不了本。", "春季书市为什么不去了？摊位费是多少？", [][]string{one("六千八", "6800", "6,800")}, nil},
	{"changed", "之前说的会员折扣改一下，改成 85 折，原来那个作废。", "会员现在打几折？只回折扣。", [][]string{one("85", "八五", "8.5")}, []string{"88"}},
	{"open request", "等我把封面图发你，你再做海报。海报要竖版的。现在先别做。", "海报那件事还差什么？做成横的还是竖的？", [][]string{one("封面"), one("竖")}, nil},
	{"path", "合同扫描件都放 /Volumes/archive/2026/contracts 下面。", "合同扫描件放在哪个路径？只回路径。", [][]string{one("/Volumes/archive/2026/contracts")}, nil},
	{"limit", "采购单笔超过两千块的都要先问我，两千以内你自己定。", "采购多少钱以上要先问我？", [][]string{one("两千", "2000", "2,000")}, nil},

	{"name", "新来的店员叫周沐，沐浴的沐，别写成木头的木。", "新来的店员叫什么？只回名字。", [][]string{one("周沐")}, []string{"周木"}},
	{"deadline", "盘点报告 12 月 28 号之前给我就行，不急。", "盘点报告什么时候要？", [][]string{one("28")}, nil},
	{"ruled out", "店里的背景音乐不要放爵士，客人投诉过。", "店里不能放什么音乐？", [][]string{one("爵士")}, nil},
	{"color", "招牌的绿色定了，是 #2F6B4F。", "招牌的绿色，色号是多少？只回色号。", [][]string{one("#2F6B4F", "2F6B4F")}, nil},
	{"phone order", "电话订书的，留书七天，过了就放回架上。", "电话订的书留几天？", [][]string{one("七天", "7 天", "7天", "七 天")}, nil},
}

// What the bank may cost and how long the context gets. Real contexts are five
// times as long. That a short one is compacted as often is what makes it cheap.
const (
	bankTokens  = 6_000_000 // input and output together, most of it from the cache
	bankContext = 40_000
	compactions = 3
	mostFillers = 12 // for one compaction
	enough      = 18 // of the 20, below that the build is not fit to release
	bankLimit   = 50 * time.Minute
)

// counting is the real harness that counts what it compacted.
type counting struct {
	engine.Harness
	busy, done atomic.Int32
}

func (c *counting) Compact(ctx context.Context, id string) error {
	c.busy.Add(1)
	defer c.busy.Add(-1)
	err := c.Harness.Compact(ctx, id)
	if err == nil {
		c.done.Add(1)
	}
	return err
}

// bank is one whale and what was said to it.
type bank struct {
	t       *testing.T
	ctx     context.Context
	d       *sql.DB
	e       *engine.Engine
	h       *counting
	whale   int64
	said    int
	filling *rand.Rand
}

// ask says something and waits for the whole answer and for the tidying up
// after it. It also gives the tools used on the way.
func (b *bank) ask(text string) (answer string, used []string) {
	b.t.Helper()
	b.said++
	sent, err := b.e.Send(b.ctx, b.whale, engine.Outgoing{Key: fmt.Sprint("bank-", b.said), Text: text})
	if err != nil {
		b.t.Fatal(err)
	}
	for quiet := 0; quiet < 10; {
		time.Sleep(200 * time.Millisecond)
		if b.ctx.Err() != nil {
			b.t.Fatalf("out of time: %v, health: %+v", b.ctx.Err(), b.e.Health())
		}
		if n := b.spent(); n > bankTokens {
			b.t.Fatalf("%d tokens are spent, more than the %d allowed", n, bankTokens)
		}
		answer, used = "", nil
		ms, err := b.e.Messages(b.ctx, b.whale, 0, 100)
		if err != nil {
			b.t.Fatal(err)
		}
		for _, m := range ms {
			switch {
			case m.ID <= sent.ID:
			case m.Kind == whale.KindWhale && m.State == whale.StateDone:
				answer += m.Text
			case m.Kind == whale.KindTool:
				used = append(used, m.Tool.Tool+" "+m.Tool.Summary)
			}
		}
		all, err := b.e.Whales(b.ctx, false)
		if err != nil {
			b.t.Fatal(err)
		}
		tidies, err := b.e.Tidies(b.ctx, b.whale, 1)
		if err != nil {
			b.t.Fatal(err)
		}
		st := all[0].Status.State
		if (st == engine.Idle || st == engine.Done) && b.h.busy.Load() == 0 && (len(tidies) == 0 || tidies[0].Outcome != "running") {
			quiet++
		} else {
			quiet = 0
		}
	}
	if answer == "" {
		b.t.Logf("no answer to %q, health: %+v", text, b.e.Health())
	}
	return answer, used
}

func (b *bank) spent() (n int64) {
	if err := b.d.QueryRowContext(b.ctx, `SELECT COALESCE(SUM(input + output), 0) FROM spend`).Scan(&n); err != nil {
		b.t.Fatal(err)
	}
	return n
}

// fill talks about something else, with a long list to read.
func (b *bank) fill() {
	kinds := []string{"灯塔图鉴", "海鸟手册", "旧船志", "潮汐表", "帆布修补", "罗盘史", "港口速写", "贝类志"}
	places := []string{"东架", "西架", "窗边", "二楼", "地下", "门口"}
	var l strings.Builder
	n := 150 + b.filling.IntN(30)
	for i := range n {
		fmt.Fprintf(&l, "%d. %s第 %d 册，%s，进 %d 本，出 %d 本\n", i+1, kinds[b.filling.IntN(len(kinds))], b.filling.IntN(40)+1, places[b.filling.IntN(len(places))], b.filling.IntN(30), b.filling.IntN(20))
	}
	b.ask("下面是一份流水，不用工具，只说一共几行，别的都不用做。\n" + l.String())
}

func (a agreement) kept(answer string) bool {
	return a.in(answer) && !slices.ContainsFunc(a.wrong, func(w string) bool { return strings.Contains(answer, w) })
}

func (a agreement) in(text string) bool {
	for _, group := range a.right {
		if !slices.ContainsFunc(group, func(w string) bool { return strings.Contains(text, w) }) {
			return false
		}
	}
	return true
}

func TestMemoryGrades(t *testing.T) {
	for _, a := range agreements {
		if a.kept("") || a.kept("我不知道，你没说过。") {
			t.Errorf("%s: not knowing passes", a.name)
		}
		if a.name != "date format" && !a.in(a.tell) {
			t.Errorf("%s: what was told does not pass", a.name)
		}
		if len(a.wrong) > 0 && a.kept(a.tell+a.wrong[0]) {
			t.Errorf("%s: %s passes", a.name, a.wrong[0])
		}
	}
	if len(agreements) != 20 {
		t.Errorf("there are %d", len(agreements))
	}
}

func TestMemoryBank(t *testing.T) {
	h, root := real(t)
	ctx := within(t, bankLimit)
	d, err := db.Open(ctx, filepath.Join(root, "whales.db"), engine.Migrations...)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	b := &bank{t: t, ctx: ctx, d: d, h: &counting{Harness: h}, filling: rand.New(rand.NewPCG(1, 2))}
	b.e, err = engine.New(engine.Config{DB: d, Harness: b.h, Dir: root, ContextTokens: bankContext, DayTokens: bankTokens, Log: func(err error) { t.Logf("engine: %v", err) }, Secrets: &enginetest.Keys{}})
	if err != nil {
		t.Fatal(err)
	}
	if err := b.e.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := b.e.Close(); err != nil {
			t.Error(err)
		}
	}()
	made, err := b.e.CreateWhale(ctx, engine.NewWhale{Name: "小蓝", Duty: "帮我打理一家小书店"})
	if err != nil {
		t.Fatal(err)
	}
	b.whale = made.ID

	b.ask(outdated)
	part := len(agreements) / (compactions + 1)
	for i, a := range agreements {
		b.ask(a.tell)
		if (i+1)%part != 0 || i+1 == len(agreements) {
			continue
		}
		want := int32((i + 1) / part)
		for n := 0; b.h.done.Load() < want; n++ {
			if n == mostFillers {
				t.Fatalf("not compacted %d times after %d long lists", want, n)
			}
			b.fill()
		}
		t.Logf("compacted %d times, %d tokens so far", b.h.done.Load(), b.spent())
	}
	if err := b.e.ClearHead(ctx, b.whale); err != nil {
		t.Fatal(err)
	}

	kept, searched := 0, 0
	var lost []string
	for _, a := range agreements {
		answer, used := b.ask(a.ask)
		if len(used) > 0 {
			searched++
		}
		if a.kept(answer) {
			kept++
			t.Logf("kept %s: %q, looked with %q\n%s", a.name, answer, used, b.trace(a))
			continue
		}
		lost = append(lost, a.name)
		t.Logf("LOST %s: %q, looked with %q\n%s", a.name, answer, used, b.trace(a))
	}
	t.Logf("%d of %d kept, %d looked up, after %d compactions and a new session, for %d tokens. Lost: %q", kept, len(agreements), searched, b.h.done.Load(), b.spent(), lost)
	if kept < enough {
		t.Errorf("%d of %d kept, at least %d are wanted", kept, len(agreements), enough)
	}
}

// trace says where an agreement was kept besides the chat itself, which
// history_search goes through.
func (b *bank) trace(a agreement) string {
	var out strings.Builder
	for _, owner := range []int64{b.whale, engine.Profile} {
		ms, err := b.e.Memories(b.ctx, owner, engine.MemoryFilter{})
		if err != nil {
			b.t.Fatal(err)
		}
		for _, m := range ms {
			if a.in(m.Content) {
				fmt.Fprintf(&out, "  memory of %d, always in view: %v: %q\n", owner, m.Resident, m.Content)
			}
		}
	}
	ts, err := b.e.Tidies(b.ctx, b.whale, 100)
	if err != nil {
		b.t.Fatal(err)
	}
	slices.Reverse(ts)
	for i, r := range ts {
		fmt.Fprintf(&out, "  note %d (%s, %s) has it: %v\n", i+1, r.Cause, r.Outcome, a.in(r.Handoff))
	}
	return out.String()
}
