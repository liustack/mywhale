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
	"github.com/liustack/mywhale/locales"
)

// Calm 是平常的一天：六头鲸鱼里一头有一件事等你，一头有新的，一头在忙，别的都安静。
// 打开 -fake 看到的是它。各种状态凑齐的那一份是 New，测试和样图用。
func Calm(now func() time.Time, history int) *World { return CalmIn(shared(), now, history) }

// CalmIn 同 Calm，说到的文件放在 dir 里，不和别人共用。
func CalmIn(dir string, now func() time.Time, history int) *World {
	furnish(dir)
	w := Empty(now)
	w.dir = dir
	at := now()
	ago := func(d time.Duration) time.Time { return at.Add(-d) }
	w.enlist([]whales.Whale{
		{ID: Main, Dir: w.at(project), Name: "小鲸", Duty: locales.OneThingFirstGoal(), Main: true, Pinned: true, State: whales.Idle, Last: "换好了，42 个链接都打得开", LastAt: ago(20 * time.Minute)},
		{ID: Release, Dir: w.at(site), Name: "1.4 发版", Duty: "把 1.4 发出去，说明、检查、公告", State: whales.Waiting, Last: "写了三版，挑了最短的一版", LastAt: ago(4 * time.Minute)},
		{ID: Tokyo, Name: "东京之行", Duty: "三月底去东京五天", State: whales.Working, Doing: "在看第 14 家酒店", Last: "已经看完 13 家，有两家拿不准", LastAt: ago(12 * time.Minute)},
		{ID: Accounts, Name: "每月对账", Duty: "每个月底把账对一遍", State: whales.Idle, Last: "12 月的账对完了，差 3 笔，都列在表里", LastAt: ago(50 * time.Minute)},
		{ID: Practice, Name: "练口语", Duty: "每天陪我练二十分钟英语", State: whales.Done, Last: "错句本整理好了，41 句分成 5 类", LastAt: ago(2 * time.Hour), Unread: 1},
		{ID: Builds, Name: "夜里的构建", Duty: "每晚跑一遍构建，坏了第二天早上告诉我", State: whales.Idle, Door: locales.WhaleDoorDay(), Last: "夜里那次没过，重跑两遍都过了", LastAt: ago(26 * time.Hour)},
	})

	w.history(history, ago(20*time.Hour))
	w.seedFiles(ago)
	w.seedMain(ago)
	w.seedOthers(ago)
	w.seedTasks(ago)
	w.seedShelves(ago)
	w.seedRoutines(at, ago, false)
	w.settle(ago)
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
				{Do: chat.DeedChange, Object: "site.toml", Files: []string{w.at(project + "/site.toml")}, Took: 100 * time.Millisecond}, {Do: chat.DeedChange, Object: "README.md", Files: []string{w.at(project + "/README.md")}, Took: 100 * time.Millisecond},
				{Do: chat.DeedRun, Object: "make docs-check", Took: 41 * time.Second, Output: "42 个链接都打得开"}}}
		case e.At.After(ago(7 * time.Minute)): // 让最后几句早一点，这会儿已经没事了
			e.At = e.At.Add(-20 * time.Minute)
		}
	}
	add(Main, 20*time.Minute, chat.Entry{Kind: chat.Whale, Text: "换好了，42 个链接都打得开。"})

	// 1.4 发版：一件要你批准，别的没有。
	w.talks[Release] = slices.DeleteFunc(w.talks[Release], func(e chat.Entry) bool { return e.Request != nil })
	add(Release, 4*time.Minute, chat.Entry{Kind: chat.Approval, Request: &approvals.Request{ID: 602, Whale: Release, Title: "把 1.4 的公告放上官网", Dir: "~/项目/官网", Verdict: approvals.Pending, At: ago(4 * time.Minute),
		Changes: []approvals.Change{{Path: "news/1.4.md", File: w.at(site + "/news/1.4.md"), Before: newsBefore, After: newsAfter}}}})

	w.talks[Tokyo] = slices.DeleteFunc(w.talks[Tokyo], func(e chat.Entry) bool { return e.Task == TaskStuck })

	// 东京之行答完了转发来的那句话，小鲸那里的回复卡上是它的回答。
	for i, e := range w.talks[Tokyo] {
		if e.Kind == chat.Handoff {
			w.talks[Tokyo] = slices.Insert(w.talks[Tokyo], i+1, chat.Entry{ID: w.id(), Kind: chat.Whale, At: ago(88 * time.Minute), Text: tokyoAnswered})
			break
		}
	}
	for i := range w.talks[Main] {
		if e := &w.talks[Main][i]; e.Kind == chat.Handoff && e.Handover.Forward {
			h := *e.Handover
			h.Reply = &chat.Reply{State: chat.ReplyGiven, Text: tokyoAnswered, At: ago(88 * time.Minute)}
			e.Handover = &h
		}
	}

	w.talks[Accounts] = nil
	add(Accounts, 70*time.Minute, chat.Entry{Kind: chat.User, Delivery: chat.Sent, Text: "12 月的账对一下。"})
	add(Accounts, 52*time.Minute, chat.Entry{Kind: chat.Tool, Activity: &chat.Activity{Steps: []chat.Step{
		{Do: chat.DeedRead, Object: "12 月对账单.pdf", Files: []string{w.at(papers + "/对账/12 月对账单.pdf")}, Took: 900 * time.Millisecond, Output: "6 页"}, {Do: chat.DeedRead, Object: "12 月流水.csv", Files: []string{w.at(papers + "/对账/12 月流水.csv")}, Took: 200 * time.Millisecond, Output: "214 行"}, {Do: chat.DeedWrite, Object: "对不上的.csv", Files: []string{w.at(papers + "/对账/对不上的.csv")}, Took: 100 * time.Millisecond}}}})
	add(Accounts, 50*time.Minute, chat.Entry{Kind: chat.Whale, Text: "12 月的账对完了，差 3 笔，都列在 `对不上的.csv` 里。两笔是手续费，一笔是 12 月 9 日的退款，对账单上有，流水里没有。"})
	w.files[Accounts] = []artifacts.File{{ID: 831, Name: "对不上的.csv", Path: w.at(papers + "/对账/对不上的.csv"), Size: w.size(papers + "/对账/对不上的.csv"), At: ago(50 * time.Minute), Group: artifacts.Today, Modified: w.made(papers + "/对账/对不上的.csv")}}

	for i := range w.files[Practice] {
		f := &w.files[Practice][i]
		f.Gone, f.Path, f.Size, f.Modified = false, w.at(papers+"/"+f.Name), w.size(papers+"/"+f.Name), w.made(papers+"/"+f.Name)
	}
	say := func(d time.Duration, text string) chat.Entry {
		return chat.Entry{Kind: chat.User, Delivery: chat.Sent, At: ago(d), Text: text}
	}
	answer := func(d time.Duration, text string) chat.Entry {
		return chat.Entry{Kind: chat.Whale, At: ago(d), Text: text}
	}
	today := w.talks[Practice]
	w.talks[Practice] = nil
	for _, e := range append([]chat.Entry{
		answer(14*time.Hour, "Twenty minutes, starting now. **Tell me about the last trip you took.**"),
		say(14*time.Hour-2*time.Minute, "Last year I go to Kyoto with a friend. We eat many ramen and walk to everywhere."),
		answer(14*time.Hour-3*time.Minute, "What was the best thing you ate there?"),
		say(14*time.Hour-5*time.Minute, "The ramen near the station. The soup was so good that I drank all of it."),
		answer(14*time.Hour-20*time.Minute, "到点了，今天有三处要改：\n\n- 讲去年的事，go 要说 went，eat 要说 ate\n- many ramen 要说 a lot of ramen\n- walk to everywhere 里的 to 去掉\n\n最后那句 so good that 用得很顺。"),
	}, today...) {
		w.add(Practice, e)
	}
	for i := range w.talks[Practice] {
		if e := &w.talks[Practice][i]; len(e.Files) > 0 {
			e.Files = w.files[Practice]
		}
	}

	w.talks[Builds] = nil
	add(Builds, 9*24*time.Hour, chat.Entry{Kind: chat.User, Delivery: chat.Sent, Text: "每晚跑一遍构建，坏了第二天早上告诉我。"})
	add(Builds, 9*24*time.Hour-time.Minute, chat.Entry{Kind: chat.Whale, Text: "好。每晚 23:00 跑，坏了我早上说是哪一步，没坏就不吵你。"})
	add(Builds, 26*time.Hour, chat.Entry{Kind: chat.Whale, Text: "夜里那次没过，测试超时了一次：`TestScroll` 等了 30 秒没等到窗口。重跑两遍都过了，先不用管。再有一次，我就去查它为什么慢。"})

	w.tasks = slices.DeleteFunc(w.tasks, func(t tasks.Task) bool { return t.ID != TaskSurvey && t.ID != TaskReadme && t.ID != TaskClaimed })
	for i := range w.tasks {
		if t := &w.tasks[i]; t.ID == TaskClaimed {
			t.Phase, t.Evidence = tasks.Verified, []tasks.Evidence{{Kind: "file", Title: "错句本.md", Path: w.at(papers + "/错句本.md"), Verified: true}}
		}
	}
	w.trace()
	w.routines[Builds] = slices.DeleteFunc(w.routines[Builds], func(r routines.Routine) bool { return !r.LastOK })
}

// connect 让技能和连接器都好好地接着。
func (w *World) connect() {
	w.extras.installed = slices.DeleteFunc(w.extras.installed, func(k skills.Installed) bool { return k.Why != "" })
	w.extras.plugs = slices.DeleteFunc(w.extras.plugs, func(c connectors.Connector) bool { return c.Trial != connectors.Works })
	w.extras.sockets = map[[2]int64]connectors.State{}
}
