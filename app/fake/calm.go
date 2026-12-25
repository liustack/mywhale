package fake

import (
	"slices"
	"time"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/artifacts"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/routines"
	"github.com/liustack/mywhale/app/skills"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/app/whales"
)

// Calm 是平常的一天：七头鲸鱼里一头有一件事等你，一头有新的，一头在忙，别的都安静。
// 打开 -fake 看到的是它。各种状态凑齐的那一份是 New，测试和样图用。
func Calm(now func() time.Time, history int) *World {
	w := Empty(now)
	at := now()
	ago := func(d time.Duration) time.Time { return at.Add(-d) }
	w.enlist([]whales.Whale{
		{ID: Main, Name: "小鲸", Duty: "新的事先找它", Main: true, Pinned: true, State: whales.Idle, Last: "渠道换好了，检查也过了，周五可以发", LastAt: ago(20 * time.Minute)},
		{ID: Writer, Name: "写手", Duty: "写稿、改稿", State: whales.Waiting, Last: "写了三版，挑了最短的一版", LastAt: ago(4 * time.Minute)},
		{ID: Scout, Name: "资料员", Duty: "查资料，给出处", State: whales.Working, Doing: "在读第 14 篇论文", Last: "已经读完 13 篇，有两篇结论相反", LastAt: ago(12 * time.Minute)},
		{ID: Ledger, Name: "账房", Duty: "记账、对账", State: whales.Idle, Last: "12 月的账对完了，差 3 笔，都列在表里", LastAt: ago(50 * time.Minute)},
		{ID: Linguist, Name: "译员", Duty: "中英互译", State: whales.Done, Last: "README 的英文版译好了", LastAt: ago(2 * time.Hour), Unread: 1},
		{ID: Keeper, Name: "守夜人", Duty: "盯着夜里的构建", State: whales.Idle, Last: "昨晚 6 次构建都过了", LastAt: ago(4 * time.Hour)},
		{ID: Newborn, Name: "Coach", Duty: "陪我练英语口语", State: whales.Idle, LastAt: ago(26 * time.Hour)},
	})

	w.history(history, ago(20*time.Hour))
	w.seedFiles(ago)
	w.seedMain(ago)
	w.seedOthers(ago)
	w.seedTasks(ago)
	w.seedShelves(ago)
	w.seedRoutines(at, ago)
	w.settle(ago)
	w.seedAsides(ago)
	for root := range w.asides.whale { // 串都看过了
		if es := w.talks[-root]; len(es) > 0 {
			w.asides.seen[root] = es[len(es)-1].ID
			w.entry(Main, root).Side = w.side(root)
		}
	}
	w.seedExtras(ago)
	w.connect()
	return w
}

// settle 把凑齐的那一份里等着、坏着、断着的都办完，留下平常的一天该有的。
func (w *World) settle(ago func(time.Duration) time.Time) {
	add := func(whale int64, d time.Duration, e chat.Entry) { e.At = ago(d); w.add(whale, e) }

	// 小鲸：问过的答了，要批的批了，手上的事做完了。
	delete(w.paces, Main)
	for i := range w.talks[Main] {
		e := &w.talks[Main][i]
		switch {
		case e.Question != nil:
			q := *e.Question
			q.Picked = []int{1}
			e.Question = &q
		case e.Request != nil:
			r := *e.Request
			r.Verdict = approvals.Approved
			e.Request = &r
		case e.Activity != nil && e.Activity.Running:
			e.At, e.Activity = ago(21*time.Minute), &chat.Activity{Steps: []chat.Step{
				{Do: chat.DeedChange, Object: "release.toml", Took: 100 * time.Millisecond}, {Do: chat.DeedChange, Object: "docs/release-1.4.md", Took: 100 * time.Millisecond},
				{Do: chat.DeedRun, Object: "make release-check", Took: 41 * time.Second, Output: "9 个数字都和测试报告对得上"}}}
		case e.At.After(ago(7 * time.Minute)): // 让最后几句早一点，这会儿已经没事了
			e.At = e.At.Add(-20 * time.Minute)
		}
	}
	add(Main, 20*time.Minute, chat.Entry{Kind: chat.Whale, Text: "渠道换好了，检查也过了，周五可以发。"})

	// 写手：一件要你批准，别的没有。
	w.talks[Writer] = w.talks[Writer][:2]
	add(Writer, 4*time.Minute, chat.Entry{Kind: chat.Approval, Request: &approvals.Request{ID: 602, Whale: Writer, Title: "替换首页第一段", Dir: "~/项目/官网", Verdict: approvals.Pending, At: ago(4 * time.Minute),
		Changes: []approvals.Change{{Path: "content/index.md", Before: "---\ntitle: 首页\n---\n\n一款功能强大的智能助手。\n\n[下载](/download)\n", After: "---\ntitle: 首页\n---\n\n你明天回来，它还记得昨天说到哪。\n\n[下载](/download)\n"}}}})

	w.talks[Scout] = slices.DeleteFunc(w.talks[Scout], func(e chat.Entry) bool { return e.Task == TaskStuck })

	w.talks[Ledger] = nil
	add(Ledger, 70*time.Minute, chat.Entry{Kind: chat.User, Delivery: chat.Sent, Text: "12 月的账对一下。"})
	add(Ledger, 52*time.Minute, chat.Entry{Kind: chat.Tool, Activity: &chat.Activity{Steps: []chat.Step{
		{Do: chat.DeedRead, Object: "12 月对账单.pdf", Took: 900 * time.Millisecond, Output: "6 页"}, {Do: chat.DeedRead, Object: "12 月流水.csv", Took: 200 * time.Millisecond, Output: "214 行"}, {Do: chat.DeedWrite, Object: "对不上的.csv", Took: 100 * time.Millisecond}}}})
	add(Ledger, 50*time.Minute, chat.Entry{Kind: chat.Whale, Text: "12 月的账对完了，差 3 笔，都列在表里。两笔是手续费，一笔是 12 月 9 日的退款，对账单上有，流水里没有。"})
	w.files[Ledger] = []artifacts.File{{ID: 831, Name: "对不上的.csv", Path: "~/文稿/对账/对不上的.csv", Size: 1 << 10, At: ago(50 * time.Minute), Group: artifacts.Today}}

	for i := range w.files[Linguist] {
		w.files[Linguist][i].Gone = false
	}
	for i := range w.talks[Linguist] {
		if e := &w.talks[Linguist][i]; len(e.Files) > 0 {
			e.Files = w.files[Linguist]
		}
	}

	w.talks[Keeper] = slices.DeleteFunc(w.talks[Keeper], func(e chat.Entry) bool { return e.Kind == chat.Task || e.Kind == chat.Notice })
	add(Keeper, 4*time.Hour, chat.Entry{Kind: chat.Whale, Text: "昨晚 6 次构建都过了，最慢的一次 12 分钟。"})

	w.tasks = slices.DeleteFunc(w.tasks, func(t tasks.Task) bool { return t.ID != TaskSurvey && t.ID != TaskRelease && t.ID != TaskClaimed })
	for i := range w.tasks {
		if t := &w.tasks[i]; t.ID == TaskClaimed {
			t.Phase, t.Evidence = tasks.Verified, []tasks.Evidence{{Kind: "file", Title: "README.en.md", Detail: "开工之后写的，11 KB", Verified: true}}
		}
	}
	w.routines[Keeper] = slices.DeleteFunc(w.routines[Keeper], func(r routines.Routine) bool { return !r.LastOK })
}

// connect 让技能和连接器都好好地接着。
func (w *World) connect() {
	for i := range w.extras.skills {
		w.extras.skills[i].state = map[int64]skills.Use{}
	}
	w.extras.drafts = nil
	w.extras.plugs = slices.DeleteFunc(w.extras.plugs, func(c connectors.Connector) bool { return c.Trial != connectors.Works })
	w.extras.sockets = map[[2]int64]connectors.State{}
}
