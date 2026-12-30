package routines_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/routines"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// book 记下界面叫了什么。refuse 不是空的就什么都不收。
type book struct {
	routines.Book
	world         *fake.World
	made, changed []routines.Spec
	deleted, run  []int64
	refuse        error
	runs          []routines.Run
	drafts        []routines.Spec
	trial         *routines.Trial // 不是空的就当是最近试的那次
}

func (b *book) Draft(whale int64, sp routines.Spec) (routines.Routine, error) {
	if b.refuse != nil {
		return routines.Routine{}, b.refuse
	}
	b.drafts = append(b.drafts, sp)
	return b.Book.Draft(whale, sp)
}
func (b *book) Tried(id int64) (*routines.Trial, error) {
	if b.trial != nil {
		return b.trial, nil
	}
	return b.Book.Tried(id)
}

func (b *book) Create(whale int64, sp routines.Spec) (routines.Routine, error) {
	if b.refuse != nil {
		return routines.Routine{}, b.refuse
	}
	b.made = append(b.made, sp)
	return b.Book.Create(whale, sp)
}
func (b *book) Update(id int64, sp routines.Spec) error {
	b.changed = append(b.changed, sp)
	return b.Book.Update(id, sp)
}
func (b *book) Delete(id int64) error { b.deleted = append(b.deleted, id); return b.Book.Delete(id) }
func (b *book) RunNow(id int64) error { b.run = append(b.run, id); return b.Book.RunNow(id) }
func (b *book) Runs(id int64) ([]routines.Run, error) {
	if b.runs != nil {
		return b.runs, nil
	}
	return b.Book.Runs(id)
}

// stand 把右栏那一组和一件的详情并排摆开，小窗口也挂上。
func stand(t *testing.T, b *book, whale, id int64, zoned func(sp *routines.Spec)) (*ui.Tester, *routines.Desk) {
	t.Helper()
	b.world = fake.New(func() time.Time { return now }, 0)
	b.Book = b.world.Services().Routines
	if zoned != nil {
		r := one(b, whale, id)
		zoned(&r.Spec)
		if err := b.Book.Update(id, r.Spec); err != nil {
			t.Fatal(err)
		}
	}
	d := routines.NewDesk(b, func() time.Time { return now })
	d.PickFolder = func() string { return "/Users/me/文稿/发票" }
	tt := ui.NewTesterWith(func() {
		theme.Apply(ui.Current())
		rs := kit.Follow(b.Watch, func() []routines.Routine { return b.Routines(whale) })
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Canvas)).Children(func() {
			ui.Column().Style(s.Width(296), s.Padding(theme.LG)).Children(func() { d.Panel(rs, whale, func(int64) {}) })
			ui.Column().Style(s.Width(400), s.Height(s.Fill)).Children(func() {
				d.Page(whale, id, func() float32 { return 0 }, func(int64) {}, func(int64) {})
			})
		})
		d.Dialogs()
	}, 760, 900, ui.TesterOptions{Now: now})
	tt.SetLocale("zh-CN")
	tt.Advance(time.Second)
	t.Cleanup(tt.Close)
	return tt, d
}

func one(b *book, whale, id int64) routines.Routine {
	rs := b.Routines(whale)
	i := slices.IndexFunc(rs, func(r routines.Routine) bool { return r.ID == id })
	if i < 0 {
		return routines.Routine{}
	}
	return rs[i]
}

// 自动化那一页左边一列名字，每种语言都放得下，不截断。
func TestTheNamesOnThePageFit(t *testing.T) {
	for _, tag := range []string{"en", "zh-Hans"} {
		apptest.In(t, tag)
		for _, name := range []string{locales.RoutineNext(), locales.RoutineMost(), locales.RoutineMissed()} {
			tt := ui.NewTester(func() {
				theme.Apply(ui.Current())
				ui.Row().Children(func() { ui.Text(name).Style(theme.Body, theme.OneLine) })
			}, 400, 60)
			tt.Frame()
			if r, ok := tt.Find(name); !ok || r.W > theme.FormLabel {
				t.Errorf("%s 的「%s」宽 %v，那一列只有 %v", tag, name, r.W, theme.FormLabel)
			}
			tt.Close()
		}
	}
}

// tap 点名字以 name 开头的最后一颗，盖在上面的小窗口排在后面。
func tap(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	var at *ui.AccessInfo
	for _, a := range tt.AccessAll() {
		if strings.HasPrefix(a.Name, name) && a.Bounds.W > 0 && a.Role != ui.RoleText && a.Role != ui.RoleGroup && a.Role != ui.RoleHeading {
			at = &a
		}
	}
	if at == nil {
		t.Fatalf("没有「%s」：%q", name, tt.Texts())
	}
	tt.ClickAt(ui.Point{X: at.Bounds.X + at.Bounds.W/2, Y: at.Bounds.Y + at.Bounds.H/2})
	tt.Advance(time.Second)
}

func choose(t *testing.T, tt *ui.Tester, cell, item string) {
	t.Helper()
	tap(t, tt, cell)
	if err := tt.ChooseMenuItem(item); err != nil {
		t.Fatalf("「%s」里选不了「%s」：%v", cell, item, err)
	}
	tt.Advance(time.Second)
}

const report = 951 // 写日报

// 每一种「什么时候」填出来的条件都对，该填没填的时候按不了。
func TestNewRoutineOfEveryRhythm(t *testing.T) {
	for _, c := range []struct {
		name string
		fill func(tt *ui.Tester)
		want routines.Trigger
	}{
		{"每天", func(tt *ui.Tester) {}, routines.Trigger{Cron: "0 9 * * *"}},
		{"每个工作日", func(tt *ui.Tester) { choose(t, tt, "什么时候", "每个工作日") }, routines.Trigger{Cron: "0 9 * * 1-5"}},
		{"每周", func(tt *ui.Tester) { choose(t, tt, "什么时候", "每周"); tap(t, tt, "周一") }, routines.Trigger{Cron: "0 9 * * 1,5"}},
		{"每月", func(tt *ui.Tester) { choose(t, tt, "什么时候", "每月"); choose(t, tt, "几号", "31 号") }, routines.Trigger{Cron: "0 9 31 * *"}},
		{"隔几个小时", func(tt *ui.Tester) {
			choose(t, tt, "什么时候", "隔几个小时")
			choose(t, tt, "隔几个小时", "每 4 小时")
		}, routines.Trigger{Cron: "0 */4 * * *"}},
		{"文件夹", func(tt *ui.Tester) {
			choose(t, tt, "什么时候", "文件夹里有变化")
			if a, _ := tt.AccessNamed("创建"); !a.Disabled {
				t.Error("还没选文件夹，不该创建得了")
			}
			tap(t, tt, "选文件夹…")
			for range 200 { // 系统窗口在别的协程里
				time.Sleep(time.Millisecond)
				tt.Frame()
			}
			tap(t, tt, "只看这样的文件")
			tt.Type("*.pdf")
		}, routines.Trigger{Folder: "/Users/me/文稿/发票", Pattern: "*.pdf"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := &book{}
			tt, _ := stand(t, b, fake.Main, report, nil)
			tap(t, tt, "新建自动化")
			if a, ok := tt.AccessNamed("创建"); !ok || !a.Disabled {
				t.Error("什么都没填，不该创建得了")
			}
			tt.Type("收发票")
			tap(t, tt, "要它做的")
			tt.Type("记一笔")
			c.fill(tt)
			tt.Advance(time.Second)
			tap(t, tt, "创建")
			if len(b.made) != 1 {
				t.Fatalf("没建成：%q", tt.Texts())
			}
			if got := b.made[0]; got.Trigger != c.want || got.Title != "收发票" || got.Prompt != "记一笔" {
				t.Errorf("建的是 %+v，应当是 %+v", got, c.want)
			}
		})
	}
}

// 编辑只动你动的那几样，认不出的时间原样留着，时区也不丢。
func TestEditingKeepsWhatYouDidNotTouch(t *testing.T) {
	b := &book{}
	tt, d := stand(t, b, fake.Main, report, func(sp *routines.Spec) {
		sp.Trigger, sp.Timezone, sp.Stale = routines.Trigger{Cron: "0 23,0-7 * * *"}, "Asia/Tokyo", 90*time.Minute
	})
	was := one(b, fake.Main, report).Spec
	d.EditOf(fake.Main, report)
	tt.Advance(time.Second)
	if !tt.HasText("编辑「写日报」") {
		t.Errorf("标题没说在编辑哪一件：%q", tt.Texts())
	}
	if !tt.HasText("照 Asia/Tokyo 的钟点") {
		t.Error("时区不是这里的，没说")
	}
	choose(t, tt, "一次最多", "50 万 token")
	tap(t, tt, "存储")
	was.Limit = 500_000
	if len(b.changed) != 1 || b.changed[0] != was {
		t.Errorf("存成了 %+v，应当是 %+v", b.changed, was)
	}
}

// 鲸鱼给自己定的回头看，看得出是回头看。到点只是它自己再看一眼，没有上限，也没有现在做一次。
func TestAFollowUpIsNotWork(t *testing.T) {
	const flat = 992
	b := &book{}
	tt, _ := stand(t, b, fake.Tokyo, flat, func(sp *routines.Spec) {
		sp.Title, sp.Remind, sp.Prompt, sp.FollowUp = "客户回信", "", "看客户回信了没有", true
		sp.Trigger = routines.Trigger{At: now.Add(48 * time.Hour)}
	})
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "回头再看 · ") {
		t.Errorf("没说是回头看：%q", tt.Texts())
	}
	for _, not := range []string{"一次最多", "现在做一次"} {
		if tt.HasText(not) {
			t.Errorf("回头看的详情里有「%s」", not)
		}
	}
}

// 提醒看得出是提醒，不花钱的事一样都不问：没有上限，也没有现在做一次。改完还是提醒。
func TestAReminderIsNotWork(t *testing.T) {
	const flat = 992
	b := &book{}
	tt, d := stand(t, b, fake.Tokyo, flat, nil)
	when := "提醒 · 每周一、五 09:00"
	if a, ok := tt.AccessNamed("看房价，" + when); !ok || a.Role == ui.RoleText {
		t.Errorf("右栏那一行没说是提醒：%q", tt.Texts())
	}
	for _, want := range []string{when, "看一眼浅草那家酒店降价没有。", "提醒过了", "今天 09:00"} {
		if !tt.HasText(want) {
			t.Errorf("详情里没有「%s」：%q", want, tt.Texts())
		}
	}
	for _, not := range []string{"一次最多", "现在做一次", "要它做的"} {
		if tt.HasText(not) {
			t.Errorf("提醒的详情里有「%s」", not)
		}
	}
	was := one(b, fake.Tokyo, flat).Spec
	d.EditOf(fake.Tokyo, flat)
	tt.Advance(time.Second)
	if tt.HasText("一次最多") || tt.HasText("要它做的") {
		t.Errorf("编辑提醒问了多余的：%q", tt.Texts())
	}
	tap(t, tt, "什么时候")
	if err := tt.ChooseMenuItem("文件夹里有变化"); err == nil {
		t.Error("提醒选得了盯文件夹")
	}
	if err := tt.ChooseMenuItem("每天"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tap(t, tt, "存储")
	was.Trigger = routines.Trigger{Cron: "0 9 * * *"}
	if len(b.changed) != 1 || b.changed[0] != was {
		t.Errorf("存成了 %+v，应当是 %+v", b.changed, was)
	}
}

// 手工建提醒：换成提醒以后不问花多少、错过了怎么办，也盯不了文件夹。之前选过的那些不带进去。
func TestNewReminder(t *testing.T) {
	b := &book{}
	tt, _ := stand(t, b, fake.Tokyo, 992, nil) // 旁边那一页也是提醒
	tap(t, tt, "新建自动化")
	tt.Type("房东")
	choose(t, tt, "一次最多", "50 万 token")
	choose(t, tt, "错过了", "1 小时以内补一次")
	choose(t, tt, "什么时候", "文件夹里有变化")
	tap(t, tt, "提醒")
	for _, not := range []string{"要它做的", "一次最多", "选文件夹…", "只要一次"} {
		if tt.HasText(not) {
			t.Errorf("新建提醒问了「%s」", not)
		}
	}
	for _, a := range tt.AccessAll() {
		if strings.HasPrefix(a.Name, "错过了，") && a.Role == ui.RoleButton {
			t.Error("新建提醒问了错过了怎么办")
		}
	}
	tap(t, tt, "提醒什么")
	tt.Type("给房东打电话")
	tap(t, tt, "创建")
	want := routines.Spec{Title: "房东", Remind: "给房东打电话", Trigger: routines.Trigger{Cron: "0 9 * * *"}}
	if len(b.made) != 1 || b.made[0] != want {
		t.Errorf("建的是 %+v，应当是 %+v", b.made, want)
	}
}

// 只等一次和最晚时间一层层露出来：盯文件夹才问只要一次，只要一次才问最晚，最晚可以不填。
func TestNewWatchForOneTime(t *testing.T) {
	for name, c := range map[string]struct {
		until bool
		want  time.Time
	}{"一直等": {}, "等到": {true, time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)}} {
		t.Run(name, func(t *testing.T) {
			b := &book{}
			tt, _ := stand(t, b, fake.Main, report, nil)
			tap(t, tt, "新建自动化")
			tt.Type("合同")
			tap(t, tt, "要它做的")
			tt.Type("看金额")
			if tt.HasText("只要一次") {
				t.Error("按时间的不该问只要一次")
			}
			choose(t, tt, "什么时候", "文件夹里有变化")
			tap(t, tt, "选文件夹…")
			for range 200 { // 系统窗口在别的协程里
				time.Sleep(time.Millisecond)
				tt.Frame()
			}
			if tt.HasText("最晚") {
				t.Error("没说只要一次，不该问最晚")
			}
			tap(t, tt, "只要一次")
			if !tt.HasText("一直等") {
				t.Errorf("最晚没有先空着：%q", tt.Texts())
			}
			if c.until {
				choose(t, tt, "最晚", "等到")
			}
			tap(t, tt, "创建")
			want := routines.Trigger{Folder: "/Users/me/文稿/发票", Once: true, Until: c.want}
			if len(b.made) != 1 || b.made[0].Trigger != want {
				t.Errorf("建的是 %+v，应当是 %+v", b.made, want)
			}
		})
	}
}

// 改别的，只等一次和最晚时间不能丢。
func TestEditingKeepsHowLongToWait(t *testing.T) {
	const bills = 971
	b := &book{}
	tt, d := stand(t, b, fake.Accounts, bills, func(sp *routines.Spec) {
		sp.Trigger.Once, sp.Trigger.Until = true, now.Add(5*time.Hour)
	})
	was := one(b, fake.Accounts, bills).Spec
	d.EditOf(fake.Accounts, bills)
	tt.Advance(time.Second)
	choose(t, tt, "一次最多", "50 万 token")
	tap(t, tt, "存储")
	was.Limit = 500_000
	if len(b.changed) != 1 || b.changed[0] != was {
		t.Errorf("存成了 %+v，应当是 %+v", b.changed, was)
	}
}

// 存不下的，窗口不关，说为什么。
func TestRefusedRoutineStaysOpen(t *testing.T) {
	b := &book{refuse: errors.New("这个时间已经过了。")}
	tt, _ := stand(t, b, fake.Main, report, nil)
	tap(t, tt, "新建自动化")
	tt.Type("收发票")
	tap(t, tt, "要它做的")
	tt.Type("记一笔")
	tt.Key(ui.Cmd, ui.KeyEnter)
	tt.Advance(time.Second)
	if !tt.HasText("这个时间已经过了。") {
		t.Errorf("没说为什么：%q", tt.Texts())
	}
}

// 名字那一格和别的表一样，回车就是存。
func TestReturnInTheNameSaves(t *testing.T) {
	b := &book{}
	tt, d := stand(t, b, fake.Main, report, nil)
	d.EditOf(fake.Main, report)
	tt.Advance(time.Second)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("周报")
	tt.Key(0, ui.KeyEnter)
	tt.Advance(time.Second)
	if len(b.changed) != 1 || b.changed[0].Title != "周报" {
		t.Errorf("回车以后存成了 %+v", b.changed)
	}
}

// 详情页上：现在做一次看得到在做，每一种结果都照实说，删掉先问。
func TestRoutineDetail(t *testing.T) {
	b := &book{}
	tt, _ := stand(t, b, fake.Main, report, nil)
	for _, want := range []string{"下一次", "今天 17:00", "20 万 token", "醒来补一次", "上一次还没做完，这次跳过了"} {
		if !tt.HasText(want) {
			t.Errorf("详情里没有「%s」：%q", want, tt.Texts())
		}
	}
	tap(t, tt, "现在做一次")
	if a, _ := tt.AccessNamed("现在做一次"); len(b.run) != 1 || !tt.HasText("正在做") || !a.Disabled {
		t.Errorf("点了现在做一次，叫了 %v，屏幕上是 %q", b.run, tt.Texts())
	}
	tap(t, tt, "删除自动化…")
	tap(t, tt, "取消")
	if len(b.deleted) != 0 {
		t.Fatal("取消了还是删了")
	}
	tap(t, tt, "删除自动化…")
	tap(t, tt, "删除")
	if !slices.Equal(b.deleted, []int64{report}) {
		t.Errorf("删了 %v", b.deleted)
	}
}

// 花到上限停了的：说清停过，也说清下次什么时候再做，能当场把上限调高一档。
func TestRoutineStoppedAtItsLimit(t *testing.T) {
	const digest = 962
	b := &book{}
	tt, d := stand(t, b, fake.Builds, digest, nil)
	if !tt.HasText("上次到上限停了，周一 08:30 再做") {
		t.Errorf("没说下次什么时候：%q", tt.Texts())
	}
	tap(t, tt, "放宽上限…")
	tap(t, tt, "存储")
	if got := one(b, fake.Builds, digest).Spec.Limit; got != 1_000_000 {
		t.Errorf("上限调到了 %d", got)
	}
	if err := d.Book.SetPaused(digest, true); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !tt.HasText("上次到上限停了") {
		t.Errorf("停着就没有下次：%q", tt.Texts())
	}
}

// 上限写出数来，不止说平常的上限，表单里还换算成够做几件。
func TestUsualLimitIsSpelledOut(t *testing.T) {
	b := &book{trial: &routines.Trial{Status: routines.Done}} // 没花钱，不和上限混
	tt, d := stand(t, b, fake.Main, 952, nil)
	if !tt.HasText("平常的上限") || tt.HasText("万 token") {
		t.Errorf("不知道设置里是多少的时候：%q", tt.Texts())
	}
	d.Usual, d.Typical = func() int64 { return 2_000_000 }, func() int64 { return 400_000 }
	d.EditOf(fake.Main, 952)
	tt.Advance(time.Second)
	if !tt.HasText("平常的上限，200 万 token") || !tt.HasText("照最近一周，大约够做 5 条支线") {
		t.Errorf("没写出数，也没换算：%q", tt.Texts())
	}
	choose(t, tt, "一次最多", "20 万 token")
	if !tt.HasText("照最近一周，一条支线大约要 40 万 token，这些多半不够") {
		t.Errorf("不够没说：%q", tt.Texts())
	}
}

func TestEveryOutcomeIsToldAsItWas(t *testing.T) {
	at := now.Add(-3 * time.Hour)
	b := &book{runs: []routines.Run{
		{ID: 1, Due: at, Status: routines.Waiting}, {ID: 2, Due: at, Started: at, Status: routines.Running},
		{ID: 3, Due: at, Started: at, Ended: at.Add(2 * time.Minute), Status: routines.Done, Cause: routines.CatchUp, Spent: 30_000},
		{ID: 4, Due: at, Started: at, Status: routines.Failed}, {ID: 5, Due: at, Started: at, Status: routines.Interrupted},
		{ID: 6, Due: at, Started: at, Status: routines.OverLimit}, {ID: 7, Due: at, Status: routines.Expired}, {ID: 8, Due: at, Status: routines.Overlapped},
	}}
	tt, _ := stand(t, b, fake.Main, report, nil)
	for _, want := range []string{"在排队", "正在做", "做完了", "今天 07:24 · 2 分钟 · 补的", "没做成", "中断了", "花到上限，停了", "错过太久，没有补", "上一次还没做完，这次跳过了"} {
		if !tt.HasText(want) {
			t.Errorf("没有「%s」", want)
		}
	}
	b = &book{runs: []routines.Run{}}
	if tt, _ = stand(t, b, fake.Main, report, nil); !tt.HasText("还没做过") {
		t.Error("一次都没做过，没说")
	}
}

// 详情里能试一次：先说清什么都不会改，走完列出它本来会做什么、花了多少。
func TestTryingItOut(t *testing.T) {
	b := &book{}
	tt, _ := stand(t, b, fake.Main, report, nil)
	has := func(when string, want ...string) {
		t.Helper()
		all := strings.Join(tt.Texts(), "\n")
		for _, w := range want {
			if !strings.Contains(all, w) {
				t.Errorf("%s：没有「%s」：%q", when, w, tt.Texts())
			}
		}
	}
	has("没试过", "试运行", "只看不动：不改文件，不发东西，不跑命令")
	tap(t, tt, "试一次")
	has("在试", "正在试，什么都不会改。", "停下")
	if len(b.run) != 0 {
		t.Error("真的做了一次")
	}
	for range 90 { // 演示里走完要这么多步
		b.world.Step()
	}
	tt.Advance(time.Second)
	has("试完", "试完了，什么都没改。", "4.1 万 token", "本来会做 2 件事", "本来要先问你 1 件事", "看过 3 样东西", "这些命令一条都没跑", "~/文稿/日报/12月28日.md", "to：me@example.com")
	if tt.HasText("~/文稿/日报/12月25日.md") {
		t.Error("看过的一开始就摊开了")
	}
	tap(t, tt, "看过 3 样东西")
	has("点开看过的", "~/文稿/日报/12月25日.md")
	if r := one(b, fake.Main, report); r.Last != "昨天写好，已发给你" {
		t.Errorf("上一次成了 %q", r.Last)
	}
	tap(t, tt, "再试一次")
	tap(t, tt, "停下")
	has("停下", "没试完，什么都没改。", "已停")
}

// 没挡住的那一次不能说什么都没改。改过以后的旧结果要说明。
func TestATrialIsToldAsItWent(t *testing.T) {
	for _, c := range []struct {
		name      string
		x         routines.Trial
		want, not []string
	}{
		{"没挡住", routines.Trial{Status: routines.Failed, Slipped: true, Why: "没有经过你同意就做了：运行 git push"}, []string{"停下了，有一步没能挡住。", "git push"}, []string{"什么都没改"}},
		{"没有要改的", routines.Trial{Status: routines.Done, Said: "今天没有新的"}, []string{"试完了，什么都没改。", "今天没有新的", "本来也没有要改的、要发的。"}, []string{"本来会做"}},
		{"改过", routines.Trial{Status: routines.Done, Changed: true}, []string{"试完以后你改过它"}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			tt, _ := stand(t, &book{trial: &c.x}, fake.Main, report, nil)
			all := strings.Join(tt.Texts(), "\n")
			for _, w := range c.want {
				if !strings.Contains(all, w) {
					t.Errorf("没有「%s」：%q", w, tt.Texts())
				}
			}
			for _, w := range c.not {
				if strings.Contains(all, w) {
					t.Errorf("写了「%s」", w)
				}
			}
		})
	}
}

// 从表单里先试一次：新的存下来停着，看过再启用。
func TestTryingBeforeTurningItOn(t *testing.T) {
	b := &book{}
	tt, d := stand(t, b, fake.Main, report, nil)
	var shown routines.Routine
	d.Made = func(r routines.Routine) { shown = r }
	d.New(fake.Main)
	tt.Advance(time.Second)
	tt.Type("早报")
	tap(t, tt, "要它做的")
	tt.Type("写一份早报")
	tt.Advance(time.Second)
	tap(t, tt, "先试一次，什么都不改")
	if len(b.made) != 0 || len(b.drafts) != 1 || b.drafts[0].Prompt != "写一份早报" || shown.ID == 0 || !one(b, fake.Main, shown.ID).Paused {
		t.Fatalf("建成了 %+v，先停着的 %+v，去看的是 %+v", b.made, b.drafts, shown)
	}
	if x, err := b.Tried(shown.ID); err != nil || x == nil || x.Status != routines.Running {
		t.Errorf("没开始试：%+v，%v", x, err)
	}

	// 改到一半想试：先存下改的，停没停着照旧。
	d.EditOf(fake.Main, report)
	tt.Advance(time.Second)
	tap(t, tt, "先试一次，什么都不改")
	if len(b.changed) != 1 || one(b, fake.Main, report).Paused {
		t.Errorf("改了 %+v", b.changed)
	}
}

// 提醒没有可试的，停着的试完就地启用。
func TestWhatCanBeTried(t *testing.T) {
	b := &book{}
	tt, _ := stand(t, b, fake.Tokyo, 991, nil)
	if strings.Contains(strings.Join(tt.Texts(), "\n"), "试") {
		t.Errorf("提醒也能试：%q", tt.Texts())
	}
	const downloads = 952
	b = &book{}
	tt, _ = stand(t, b, fake.Main, downloads, nil)
	tap(t, tt, "启用")
	if one(b, fake.Main, downloads).Paused {
		t.Error("没启用")
	}
}
