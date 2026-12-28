package app_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/memories"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/theme"
)

// reports 是一条建议：周报以后都照这次来。
var reports = memories.Offer{Job: fake.Weekly.Job, Text: fake.Weekly.Text, Full: fake.Weekly.Full}

const (
	wondered = "以后「周报」都照这次来？"
	firstWay = "开头一句话说这周最要紧的结论。"
)

// learned 是一头鲸鱼记着的那几件活怎么做，新的在前。
func (d *desk) learned(whale int64) (out []memories.Memory) {
	for _, m := range d.world.Services().Memories.Memories(whale) {
		if m.Full != "" {
			out = append(out, m)
		}
	}
	return out
}

// 点「以后都照这样做」是替你说一句，它记住了就在对话里说一行，不弹小窗口，不出草稿，也没有什么等你定。
func TestAlwaysLikeThisIsRemembered(t *testing.T) {
	d := open(t, setup{})
	sv := d.world.Services()
	drafts, waiting := len(sv.Skills.Drafts()), len(sv.Pending.Items())
	if !d.command(t, "learn") {
		t.Fatal("菜单里没有「以后都照这样做」")
	}
	d.Advance(time.Second)
	if (&drawer{desk: *d}).asked() || !d.HasText("小鲸在记了") {
		t.Fatalf("按了以后是 %q", d.Texts())
	}
	said := func() (n int) {
		for _, e := range sv.Conversations.Entries(fake.Main, 0, 200) {
			if e.Kind == chat.User && e.Text == "以后都照这样做。" {
				n++
			}
		}
		return n
	}
	d.command(t, "learn") // 手快又按了一下
	if n := said(); n != 1 {
		t.Errorf("替你说了 %d 遍", n)
	}
	d.step(80)
	d.Advance(time.Second)
	if !d.HasText("记住了「周报」怎么做") || len(d.learned(fake.Main)) != 1 {
		t.Fatalf("没说记住了：%q", d.Texts())
	}
	if len(sv.Skills.Drafts()) != drafts || len(sv.Pending.Items()) != waiting {
		t.Error("多了一份草稿，或者多了一件等你定的")
	}
	d.tap(t, "看看")
	if !d.HasText(firstWay) || !d.HasText("你今天说的，它写下来的") {
		t.Errorf("点「看看」没打开那一篇：%q", d.Texts())
	}
	d.tidy(t)
}

// 做成了的支线上也有，说得出是哪件活。
func TestAlwaysLikeThisNamesTheTask(t *testing.T) {
	d := open(t, setup{})
	i := slices.IndexFunc(d.world.Services().Tasks.Tasks(fake.Main), func(k tasks.Task) bool { return k.Phase == tasks.Verified })
	k := d.world.Services().Tasks.Tasks(fake.Main)[i]
	d.opens(t, k)
	d.tap(t, "以后都照这样做")
	es := d.world.Services().Conversations.Entries(fake.Main, 0, 1)
	if want := "以后「" + k.Title + "」都照这样做。"; es[0].Text != want {
		t.Errorf("替你说的是 %q，应当是 %q", es[0].Text, want)
	}
}

// wondering 开着一头问你一件活以后是不是都这样做的鲸鱼。
func wondering(t *testing.T, o memories.Offer) (d *desk, status func() memories.OfferStatus) {
	t.Helper()
	d = calm(t, setup{}, fake.Tokyo)
	id := d.world.Wonder(fake.Tokyo, o)
	d.Advance(time.Second)
	return d, func() (out memories.OfferStatus) {
		for _, e := range d.world.Services().Conversations.Entries(fake.Tokyo, 0, 200) {
			if e.Way != nil && e.Way.ID == id {
				out = e.Way.Status
			}
		}
		return out
	}
}

// 它问的那一句不耽误谁：不算待处理，全文收着，点开能看。点了才记，收成一行，能看能撤销。
func TestSayingFromNowOn(t *testing.T) {
	waiting := len(calm(t, setup{}, fake.Tokyo).world.Services().Pending.Items())
	d, status := wondering(t, reports)
	if n := len(d.world.Services().Pending.Items()); n != waiting {
		t.Errorf("待处理从 %d 件变成 %d 件", waiting, n)
	}
	if !d.HasText(reports.Text) || d.HasText(firstWay) {
		t.Fatalf("应当有那一行，全文收着：%q", d.Texts())
	}
	d.tapIn(t, wondered, "具体怎么做")
	if !d.HasText(firstWay) {
		t.Errorf("点开看不到全文：%q", d.Texts())
	}
	d.tapIn(t, wondered, "具体怎么做") // 收回去
	if len(d.learned(fake.Tokyo)) != 0 {
		t.Error("还没点就记了")
	}
	d.tapIn(t, wondered, "以后都这样")
	if status() != memories.OfferTaken || len(d.learned(fake.Tokyo)) != 1 || !d.HasText("记住了「周报」怎么做") {
		t.Fatalf("点了以后是 %q，记着 %d 条，窗口里是 %q", status(), len(d.learned(fake.Tokyo)), d.Texts())
	}
	d.tap(t, "看看")
	if !d.HasText("它今天写的，你点了「以后都这样」") {
		t.Errorf("没说从哪来：%q", d.Texts())
	}
	d.tap(t, "撤销")
	if status() != memories.OfferUndone || len(d.learned(fake.Tokyo)) != 0 || !d.HasText("撤销了") || d.HasText(firstWay) {
		t.Errorf("撤销以后是 %q，窗口里是 %q", status(), d.Texts())
	}
	d.tidy(t)
}

func TestSayingJustThisOnce(t *testing.T) {
	d, status := wondering(t, reports)
	d.tapIn(t, wondered, "只这一次")
	if status() != memories.OfferDeclined || len(d.learned(fake.Tokyo)) != 0 || !d.HasText("只这一次") {
		t.Errorf("点了以后是 %q，窗口里是 %q", status(), d.Texts())
	}
	d.tidy(t)
}

// 改已经记着的，卡片上看得到改了哪一行。它读过外面的东西才提的，说出来。
func TestAChangeShowsWhatChanges(t *testing.T) {
	d := calm(t, setup{}, fake.Tokyo)
	o := reports
	o.Memory = d.world.Learn(fake.Tokyo, fake.Weekly)
	o.Full, o.Outside = strings.Replace(o.Full, "每段不超过三条", "每段不超过两条", 1), true
	d.world.Wonder(fake.Tokyo, o)
	d.Advance(time.Second)
	for _, want := range []string{"以后「周报」也这样改？", "说这话之前，它读过网页或文件。", "+1", "−1"} {
		if !d.HasText(want) {
			t.Errorf("卡片上没有「%s」：%q", want, d.Texts())
		}
	}
	d.tidy(t)
}

// book 从右栏的记忆里点开那一篇。
func (d *desk) book(t *testing.T) {
	t.Helper()
	d.tap(t, "记忆")
	d.tap(t, fake.Weekly.Text)
	if !d.HasText(firstWay) {
		t.Fatalf("没打开那一篇：%q", d.Texts())
	}
}

func (d *desk) filled(t *testing.T, name string) string {
	t.Helper()
	a, ok := d.AccessByRole(ui.RoleTextField, name)
	if !ok {
		t.Fatalf("没有能写的「%s」：%q", name, d.Texts())
	}
	return a.Value
}

func (d *desk) rewrite(t *testing.T, name, text string) {
	t.Helper()
	d.filled(t, name)
	if err := d.Click(name); err != nil {
		t.Fatal(err)
	}
	d.Key(ui.Cmd, ui.KeyA)
	d.Type(text)
	d.Advance(time.Second)
}

func written(t *testing.T) *desk {
	t.Helper()
	d := open(t, setup{h: 1100, w: theme.WindowWidth, still: true, saved: app.Saved{Whale: fake.Tokyo}, world: fake.Calm(func() time.Time { return noon }, 0)})
	d.world.Learn(fake.Tokyo, fake.Weekly)
	d.Advance(time.Second)
	d.book(t)
	return d
}

// 一篇怎么做原地就能改。改了才说什么时候生效，存下以后看得到以前的样子，也换得回去。退回去是记忆那一页。
func TestAWayIsChangedInPlace(t *testing.T) {
	d := written(t)
	quote, _ := d.Find("「以后周报都照这样写」")
	d.tap(t, "编辑")
	if (&drawer{desk: *d}).asked() || d.filled(t, "一句话") != fake.Weekly.Text || d.filled(t, "具体怎么做") != fake.Weekly.Full {
		t.Fatalf("改的不是原来的字：%q", d.Texts())
	}
	if now, _ := d.Find("「以后周报都照这样写」"); now.Y < quote.Y-1 || now.Y > quote.Y+1 {
		t.Errorf("点了编辑，底下的从 %v 挪到 %v", quote.Y, now.Y)
	}
	if d.HasText("下次说话时生效") {
		t.Error("还没改就说什么时候生效")
	}
	d.rewrite(t, "具体怎么做", "先写结论。")
	if !d.HasText("下次说话时生效") {
		t.Errorf("改了没说什么时候生效：%q", d.Texts())
	}
	d.press(ui.Cmd, ui.KeyS)
	d.Advance(time.Second)
	if m := d.learned(fake.Tokyo)[0]; m.Full != "先写结论。" || m.Text != fake.Weekly.Text || !d.HasText("改过 1 次") || d.HasText("下次说话时生效") {
		t.Fatalf("存成了 %+v，窗口里是 %q", m, d.Texts())
	}
	d.tap(t, "改过 1 次")
	d.tap(t, "它今天写的")
	d.tap(t, "用回这一版")
	if m := d.learned(fake.Tokyo)[0]; m.Full != fake.Weekly.Full {
		t.Errorf("换回来的是 %q", m.Full)
	}
	d.tap(t, "返回")
	if _, ok := d.starts("搜索记忆"); !ok {
		t.Errorf("退回去不是记忆那一页：%q", d.Texts())
	}
	d.tidy(t)
}

// 写到一半去别处，回来还是写到一半的样子。不改了的能接着写。
func TestAHalfWrittenWayIsNotLost(t *testing.T) {
	d := written(t)
	d.tap(t, "编辑")
	d.rewrite(t, "一句话", "周报越短越好")
	d.win.Go(fake.Main)
	d.Advance(time.Second)
	d.win.Go(fake.Tokyo)
	d.Advance(time.Second)
	if got := d.filled(t, "一句话"); got != "周报越短越好" {
		t.Fatalf("回来以后是 %q", got)
	}
	d.press(0, ui.KeyEscape)
	d.Advance(time.Second)
	if m := d.learned(fake.Tokyo)[0]; m.Text != fake.Weekly.Text || !d.HasText(firstWay) {
		t.Fatalf("按了 Esc，记着的是 %+v，窗口里是 %q", m, d.Texts())
	}
	d.tap(t, "接着写")
	if got := d.filled(t, "一句话"); got != "周报越短越好" {
		t.Errorf("接着写的是 %q", got)
	}
}

// 你改的这会儿它自己也改过，不盖掉，字还留着。
func TestAWayChangedMeanwhileIsNotOverwritten(t *testing.T) {
	d := written(t)
	d.tap(t, "编辑")
	d.rewrite(t, "具体怎么做", "先写结论。")
	b := d.world.Services().Memories
	if err := b.Rewrite(d.learned(fake.Tokyo)[0], fake.Weekly.Text, "它改的"); err != nil {
		t.Fatal(err)
	}
	d.Advance(time.Second)
	d.tap(t, "存储")
	if m := d.learned(fake.Tokyo)[0]; m.Full != "它改的" || d.filled(t, "具体怎么做") != "先写结论。" || !d.HasText("没存下来") {
		t.Errorf("记着的是 %q，窗口里是 %q", m.Full, d.Texts())
	}
}

// 忘掉了就离开那一篇，能撤销。
func TestForgettingAWay(t *testing.T) {
	d := written(t)
	d.tap(t, "忘掉")
	if len(d.learned(fake.Tokyo)) != 0 || d.HasText(firstWay) {
		t.Fatalf("忘掉以后是 %q", d.Texts())
	}
	d.pressLast(t, "撤销")
	if len(d.learned(fake.Tokyo)) != 1 {
		t.Error("没找回来")
	}
}
