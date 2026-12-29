package fake

import (
	"path/filepath"
	"time"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/memories"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
)

// 每头鲸鱼管一件事，演示一种状态。
const (
	Main     int64 = 1 // 主鲸鱼，对话最长，正在回复
	Release  int64 = 2 // 在等你批准
	Tokyo    int64 = 3 // 后台任务在跑
	Accounts int64 = 4 // 被卡住
	Builds   int64 = 5 // 空闲，有例行任务
	Practice int64 = 6 // 做完了，有未读
	Newborn  int64 = 7 // 目标被你清空了，也没说过话
)

// 后台任务。
const (
	TaskSurvey  int64 = 501 // 在跑
	TaskReadme  int64 = 502 // 做完，已核对
	TaskClaimed int64 = 503 // 它说做完了
	TaskAsking  int64 = 504 // 做到一半，等你批准
	TaskFailed  int64 = 505
	TaskStopped int64 = 506 // 你让它停的
	TaskSpent   int64 = 507 // 花到上限，中断了
	TaskLost    int64 = 508 // 应用重开，中断了，不记得做到哪
	TaskStuck   int64 = 509 // 停不掉，名字也特别长
)

const answer = "可以，周五前能交。**先说结论**：正文已经够用，剩下的是核对数字和补两张图。\n\n" +
	"我打算这样排：\n\n1. 今天把 `README` 里的数字和测试报告对一遍。\n2. 明天补两张对比图，浅色深色各一套。\n3. 周四给你一版可以直接换上去的。\n\n" +
	"```sh\nmake docs-check\ngo test ./app -run TestScroll -count=1\n```\n\n有一处要你定：旧版本的支持截止日，写「六个月」还是写具体日期。写日期更清楚，但以后改起来要发公告。\n"

func (w *World) seed(history int) {
	now := w.now()
	ago := func(d time.Duration) time.Time { return now.Add(-d) }

	w.enlist([]whales.Whale{
		{ID: Main, Dir: w.at(project), Name: "小鲸", Duty: locales.OneThingFirstGoal(), Main: true, Pinned: true, State: whales.Working, Doing: "在核对英文版 README", Last: "数字都对上了，还差两张图", LastAt: ago(time.Minute)},
		{ID: Release, Dir: w.at(site), Name: "1.4 发版", Duty: "把 1.4 发出去，说明、检查、公告",
			Kind: whales.Proven, DoneWhen: "v1.4.0 的 tag 打好，安装包在 GitHub Releases 上", State: whales.Waiting, Last: "想改 3 个文件，等你看一眼", LastAt: ago(4 * time.Minute)},
		{ID: Tokyo, Name: "东京之行", Duty: "三月底去东京五天", State: whales.Working, Doing: "在看第 14 家酒店", Last: "已经看完 13 家，有两家拿不准", LastAt: ago(12 * time.Minute)},
		{ID: Accounts, Name: "每月对账", Duty: "每个月底把账对一遍", Kind: whales.Kept, State: whales.Blocked, Doing: "对账单打不开，要一份不带密码的", Last: "12 月的对账单要密码，我打不开", LastAt: ago(50 * time.Minute)},
		{ID: Practice, Name: "练口语", Duty: "每天陪我练二十分钟英语", State: whales.Done, Last: "错句本整理好了", LastAt: ago(2 * time.Hour), Unread: 2},
		{ID: Builds, Name: "夜里的构建", Duty: "每晚跑一遍构建，坏了第二天早上告诉我", State: whales.Idle, Last: "上周 4 次没过，3 次是磁盘满了", LastAt: ago(4 * time.Hour)},
		{ID: Newborn, Name: "Podcast", State: whales.Idle, LastAt: ago(26 * time.Hour)},
	})

	w.history(history, ago(20*time.Hour))
	w.seedFiles(ago)
	w.seedMain(ago)
	w.seedOthers(ago)
	w.seedTasks(ago)
	w.seedShelves(ago)
	w.seedRoutines(now, ago, true)
	w.seedExtras(ago)
	w.trace()
}

// enlist 放进这几头鲸鱼，挨个定长相。
func (w *World) enlist(pod []whales.Whale) {
	var looks []whales.Look
	for i := range pod {
		look := whales.NewLook(pod[i].Name, looks)
		pod[i].Look, looks = look, append(looks, look)
		pod[i].Permission = whales.OwnFolders
	}
	w.whales = pod
}

// history 造出一条很长的旧对话：隔几个小时聊一轮，一轮七条。
func (w *World) history(n int, last time.Time) {
	for i := range n {
		e := chat.Entry{ID: int64(i + 1), At: last.Add(-time.Duration((n-1-i)/7)*5*time.Hour - time.Duration((n-1-i)%7)*2*time.Minute)}
		switch (i + 7 - n%7) % 7 {
		case 0:
			e.Kind, e.Delivery = chat.User, chat.Sent
			e.Text = []string{
				"把昨天的会议记录整理一下，重点是 release plan 和预算。",
				"这段接口说明太长了，砍到一半。",
				"上次说的那三个风险，现在还剩哪几个？",
			}[i/7%3]
		case 1:
			e.Kind = chat.Tool
			e.Activity = &chat.Activity{Steps: []chat.Step{{Do: chat.DeedRead, Object: "会议记录.md", Took: 300 * time.Millisecond}, {Do: chat.DeedSearch, Object: "预算", Took: 200 * time.Millisecond}}}
		case 2:
			e.Kind = chat.Whale
			e.Text = "整理好了。**三件事要跟**：\n\n- 预算上限定在 `¥12,000`，超出要重新批\n- 接口冻结在周三，之后只修 bug\n- 第三方 API 的限流还没有对方的书面答复"
		case 3:
			e.Kind, e.Delivery, e.Text = chat.User, chat.Sent, "限流那条你再催一下。"
		case 4:
			e.Kind = chat.Whale
			e.Text = "好。我写了一封催问的邮件草稿，语气比上一封硬一点，附上了我们实测的数据：每分钟 60 次之后开始返回 `429`，平均要等 38 秒才恢复。你看过再发。"
		case 5:
			e.Kind = chat.Whale
			e.Text = "重试的逻辑我也顺手补了：\n\n```go\nfunc retry(ctx context.Context, n int, do func() error) error {\n\tfor i := range n {\n\t\tif err := do(); err == nil {\n\t\t\treturn nil\n\t\t}\n\t\ttime.Sleep(backoff(i)) // 指数退避\n\t}\n\treturn ctx.Err()\n}\n```"
		default:
			e.Kind, e.Delivery, e.Text = chat.User, chat.Sent, "可以，就这样。"
		}
		w.talks[Main] = append(w.talks[Main], e)
	}
}

const readmeBefore = `# 航海图

## 能做什么

- 长对话滚动不掉帧
- 支持拖入文件

## 支持的系统

- 支持所有系统
`

const readmeAfter = `# 航海图

## 能做什么

- 一千条消息的对话，滚动每帧不到 7 毫秒
- 文件和图片可以直接拖进输入框

## 支持的系统

- macOS 26 和 27 都测过
- 更早的系统没测过，不保证能装
`

const siteBefore = "[site]\nlanguage = \"zh\"\nhome = \"README.md\"\n"
const siteAfter = "[site]\nlanguage = \"en\"\nhome = \"README.en.md\"\n"

// forwarded 是你在小鲸那里说的、转发给东京之行的原话。
const forwarded = "另外酒店要能洗衣服，离地铁站走路 8 分钟以内。"

// tokyoAnswered 是东京之行对转发来的那句话的回答。平常的一天里它答完了，凑齐的那一份里它还在回。
const tokyoAnswered = "记下了。看过的 13 家里，能洗衣服、离地铁站走路 8 分钟以内的有 4 家：浅草 2 家，上野 2 家。\n\n" +
	"浅草那两家住客都说夜里安静，我先按这两家比价，明天中午前给你挑一家。上野的两家便宜一截，可隔壁就是电车，夜里吵，先放着。"

func (w *World) seedMain(ago func(time.Duration) time.Time) {
	add := func(d time.Duration, e chat.Entry) { e.At = ago(d); w.add(Main, e) }
	add(96*time.Minute, chat.Entry{Kind: chat.User, Delivery: chat.Sent, Text: "README 译成英文，别翻译腔，数字照测试报告核一遍。图里是上一版的样子，别再那么干巴。",
		Attachments: []chat.Attachment{w.gave(papers + "/上一版.png"), w.gave(project + "/README.md"), w.gave(papers + "/测试报告.pdf")}})
	add(95*time.Minute, chat.Entry{Kind: chat.Tool, Activity: &chat.Activity{Steps: []chat.Step{
		{Do: chat.DeedRead, Object: "README.md", Files: []string{w.at(project + "/README.md")}, Took: 200 * time.Millisecond, Output: "186 行"},
		{Do: chat.DeedRead, Object: "测试报告.pdf", Files: []string{w.at(papers + "/测试报告.pdf")}, Took: 1800 * time.Millisecond, Output: "11 页"},
		{Do: chat.DeedSearch, Object: "滚动 帧耗时", Took: 400 * time.Millisecond, Output: "在 3 个文件里找到 9 处"},
		{Do: chat.DeedRun, Object: "go test ./app -run TestScroll", Took: 6200 * time.Millisecond, Output: "ok  \tapp\t5.914s\np50 1.4ms  p95 4.4ms  max 6.4ms"},
	}}})
	add(94*time.Minute, chat.Entry{Kind: chat.Whale, Text: "读完了。`README.md` 里有三处说得比测试结果满，译之前先按实测改：\n\n" +
		"| 原来写的 | 实测 | 改成 |\n| --- | --- | --- |\n| 滚动不掉帧 | 最慢一帧 6.4 毫秒 | 每帧不到 7 毫秒 |\n| 启动快一倍 | 1.36 秒降到 0.23 秒 | 启动从 1.36 秒降到 0.23 秒 |\n| 支持所有系统 | 只测过 macOS 26 和 27 | 写明这两个版本 |\n\n" +
		"「支持所有系统」这句最好别留。照着装却装不上的人，头一个怪的就是 README。"})
	add(92*time.Minute, chat.Entry{Kind: chat.User, Delivery: chat.Sent, Text: "对，写清楚。" + forwarded})
	add(92*time.Minute-20*time.Second, chat.Entry{Kind: chat.Whale, Text: "好，照实测写。酒店的事归东京之行，转发过去了。"})
	add(92*time.Minute-30*time.Second, chat.Entry{Kind: chat.Handoff, Handover: &chat.Handover{From: Main, To: Tokyo, What: forwarded, Forward: true, Status: chat.HandoverDone,
		Reply: &chat.Reply{State: chat.ReplyComing}}})
	add(91*time.Minute, chat.Entry{Kind: chat.Task, Task: TaskSurvey})
	add(30*time.Minute, chat.Entry{Kind: chat.Task, Task: TaskReadme})
	add(28*time.Minute, chat.Entry{Kind: chat.File, Files: w.files[Main][:1]})
	add(27*time.Minute, chat.Entry{Kind: chat.Question, Question: &approvals.Question{ID: 701, Whale: Main, Ask: "旧版本支持到什么时候，README 里怎么写？", Options: []approvals.Option{
		{Title: "写具体日期", Detail: "2027 年 6 月 30 日。最清楚，要改就得发公告", Suggested: true},
		{Title: "写「六个月」", Detail: "从新版发布那天算起，留点余地"},
		{Title: "先不写", Detail: "等 1.5 定下来再说"},
	}}})
	add(6*time.Minute, chat.Entry{Kind: chat.User, Delivery: chat.Sent, Text: "英文版有了，文档站默认也该换成英文了吧？"})
	add(5*time.Minute, chat.Entry{Kind: chat.Whale, Text: "是，要改两个文件，再把链接查一遍。改动在下面，你看过我再动。"})
	add(5*time.Minute, chat.Entry{Kind: chat.Approval, Request: &approvals.Request{ID: 601, Whale: Main, Title: "把文档站默认换成英文", Suggests: "这周的读者八成用英文，英文版的数字也核对过了", Dir: "~/项目/航海图", Verdict: approvals.Pending,
		Commands: []string{"make docs-check"},
		Changes:  []approvals.Change{{Path: "site.toml", File: w.at(project + "/site.toml"), Before: siteBefore, After: siteAfter}, {Path: "README.md", File: w.at(project + "/README.md"), Before: readmeBefore, After: readmeAfter}}, At: ago(5 * time.Minute)}})
	add(time.Minute, chat.Entry{Kind: chat.Tool, Activity: &chat.Activity{Running: true, Steps: []chat.Step{
		{Do: chat.DeedRead, Object: "site.toml", Files: []string{w.at(project + "/site.toml")}, Took: 100 * time.Millisecond, Output: "3 行"},
		{Do: chat.DeedCheck, Object: "README.en.md 里的 9 个数字"},
	}}})
	w.paces[Main] = chat.Busy
}

// gave 是你随话带的一个文件。
func (w *World) gave(name string) chat.Attachment {
	return chat.Attachment{Name: filepath.Base(name), Path: w.at(name), Size: w.size(name), Shape: files.Measure(w.at(name))}
}

func (w *World) seedOthers(ago func(time.Duration) time.Time) {
	add := func(whale int64, d time.Duration, e chat.Entry) { e.At = ago(d); w.add(whale, e) }

	add(Release, 26*time.Hour, chat.Entry{Kind: chat.User, Delivery: chat.Sent, Text: "周五发 1.4。发布说明、检查、公告都归你。"})
	add(Release, 25*time.Hour, chat.Entry{Kind: chat.Whale, Text: "发布说明写好了，7 个修复逐条列出来，会丢数据的 2 个放在最前面。检查也过了，明天写公告。"})
	add(Release, 25*time.Hour-time.Second, chat.Entry{Kind: chat.File, Files: w.files[Release]})
	add(Release, 40*time.Minute, chat.Entry{Kind: chat.User, Delivery: chat.Sent, Text: "公告写短点，读完就知道该不该升。"})
	add(Release, 38*time.Minute, chat.Entry{Kind: chat.Whale, Text: "写了三版，挑了最短的一版。它只说一件事：**断网时没发出去的话，重连以后点一下就能重发。**"})
	add(Release, 5*time.Minute, chat.Entry{Kind: chat.Approval, Request: &approvals.Request{ID: 602, Whale: Release, Title: "删掉 旧版公告.md，改 2 个文件", Loses: true, Dir: "~/项目/官网", Verdict: approvals.Pending, At: ago(5 * time.Minute),
		Changes: []approvals.Change{
			{Path: "news/1.4.md", File: w.at(site + "/news/1.4.md"), Before: newsBefore, After: newsAfter},
			{Path: "news/en/1.4.md", File: w.at(site + "/news/en/1.4.md"), Before: newsEnBefore, After: "---\ntitle: 1.4\n---\n\nMessages that failed offline now go out with one click.\n"},
			{Path: "news/旧版公告.md", File: w.at(site + "/news/旧版公告.md"), Before: oldNews, Removed: true}}}})
	add(Release, 4*time.Minute, chat.Entry{Kind: chat.Approval, Request: &approvals.Request{ID: 603, Whale: Release, Title: "运行一个外部工具", Dir: "~/项目/官网", Opaque: true, Verdict: approvals.Pending, At: ago(4 * time.Minute)}})

	add(Tokyo, 5*24*time.Hour, chat.Entry{Kind: chat.User, Delivery: chat.Sent, Text: "排一下三月底去东京的五天行程，两个人，别排太满。"})
	add(Tokyo, 5*24*time.Hour-2*time.Minute, chat.Entry{Kind: chat.Whale, Text: "先按 3 月 26 日去、30 日回排了一版，每天上午、下午各一处，晚上空着。住哪还没定，你想要热闹的还是安静的？"})
	add(Tokyo, 5*24*time.Hour-3*time.Minute, chat.Entry{Kind: chat.User, Delivery: chat.Sent, Text: "安静的，离地铁近一点。"})
	add(Tokyo, 100*time.Minute, chat.Entry{Kind: chat.Task, Task: TaskStuck})
	add(Tokyo, 91*time.Minute, chat.Entry{Kind: chat.Handoff, Handover: &chat.Handover{From: Main, To: Tokyo, What: forwarded, Forward: true, Status: chat.HandoverDone}})
	add(Tokyo, 90*time.Minute, chat.Entry{Kind: chat.Task, Task: TaskSurvey})
	add(Tokyo, 84*time.Minute, chat.Entry{Kind: chat.Notice, Notice: chat.NoticeReminder, Text: "看一眼浅草那家酒店降价没有。", Detail: locales.ReminderAt(kit.DayTime(ago(84*time.Minute), w.now()))})
	add(Tokyo, 20*time.Minute, chat.Entry{Kind: chat.User, Delivery: chat.Sent, Text: "行程的封面，做个能转的灯笼。"})
	add(Tokyo, 14*time.Minute, chat.Entry{Kind: chat.File, Text: "拖一下就能转。", Files: w.files[Tokyo][:1]})
	add(Tokyo, 12*time.Minute, chat.Entry{Kind: chat.Whale, Text: "已经看完 13 家，有两家拿不准：住客一半说安静，一半说隔壁说话都听得见。我先都留着，看完再下判断。"})

	add(Accounts, 70*time.Minute, chat.Entry{Kind: chat.User, Delivery: chat.Sent, Text: "12 月的账对一下。"})
	add(Accounts, 52*time.Minute, chat.Entry{Kind: chat.Tool, Activity: &chat.Activity{Steps: []chat.Step{{Do: chat.DeedRead, Object: "12 月对账单.pdf", Files: []string{w.at(papers + "/对账/12 月对账单.pdf")}, Failed: true, Output: "文件加了密码"}}}})
	add(Accounts, 51*time.Minute, chat.Entry{Kind: chat.Task, Task: TaskFailed})
	add(Accounts, 51*time.Minute, chat.Entry{Kind: chat.Task, Task: TaskLost})
	add(Accounts, 50*time.Minute, chat.Entry{Kind: chat.Whale, Text: "12 月的对账单要密码，我打不开。你另存一份不带密码的拖进来，我接着对。"})

	add(Practice, 3*time.Hour, chat.Entry{Kind: chat.User, Delivery: chat.Sent, Text: "把这周说错的句子整理成一本，按原因分。"})
	add(Practice, 2*time.Hour+time.Minute, chat.Entry{Kind: chat.Task, Task: TaskClaimed})
	add(Practice, 2*time.Hour+time.Second, chat.Entry{Kind: chat.File, Text: "错句本、生词表和对照稿都在这。", Files: w.files[Practice]})
	add(Practice, 2*time.Hour, chat.Entry{Kind: chat.Whale, Text: "错句本整理好了，41 句分成 5 类。说错最多的是讲过去的事，今晚就从这里练起。"})

	add(Builds, 28*time.Hour, chat.Entry{Kind: chat.User, Delivery: chat.Sent, Text: "每晚跑一遍构建，坏了第二天早上告诉我。"})
	add(Builds, 28*time.Hour-time.Minute, chat.Entry{Kind: chat.Whale, Text: "好。每晚 23:00 跑，坏了我早上说是哪一步，没坏就不吵你。"})
	add(Builds, 9*time.Hour, chat.Entry{Kind: chat.Task, Task: TaskSpent})
	add(Builds, 4*time.Hour, chat.Entry{Kind: chat.Task, Task: TaskAsking})
	add(Builds, 4*time.Hour, chat.Entry{Kind: chat.Notice, Notice: chat.NoticeInfo, Text: "电脑睡着时错过了 2 次，已补跑 1 次"})
	add(Builds, 3*time.Hour, chat.Entry{Kind: chat.Approval, Request: &approvals.Request{ID: 604, Whale: Builds, Title: "删掉一些文件，具体是哪些要看命令", Loses: true, Suggests: "磁盘只剩 2 GB，今晚的构建放不下。清单里是没人再用的旧版本", Dir: "~/项目/航海图",
		Commands: []string{"while read -r old; do rm -rf \"releases/$old\"; done < 旧版本.txt"}, Verdict: approvals.Pending, At: ago(3 * time.Hour)}})
}

const newsBefore = "---\ntitle: 1.4 来了\n---\n\n我们很高兴地推出功能更强大的 1.4。\n\n[下载](/download)\n"
const newsEnBefore = "---\ntitle: 1.4\n---\n\nWe are thrilled to announce 1.4.\n"
const oldNews = "旧内容\n"
const newsAfter = "---\ntitle: 1.4 来了\n---\n\n断网时没发出去的话，重连以后点一下就能重发。\n\n[下载](/download)\n"

func (w *World) seedShelves(ago func(time.Duration) time.Time) {
	day := 24 * time.Hour
	w.memories[Main] = []memories.Memory{
		{ID: 901, Text: "README 里的数字必须来自测试报告，不写估计的", Origin: memories.Said, Source: "对，写清楚。", At: ago(92 * time.Minute), Entry: 0},
		{ID: 902, Text: "周报用中文写，不超过一屏", Origin: memories.Said, Source: "以后周报用中文，别超过一屏。", At: ago(3 * day)},
		{ID: 903, Text: "预算上限 ¥12,000，超出要重新批", Origin: memories.Said, Source: "上限一万二，超了重新找我批。", At: ago(6 * day)},
		{ID: 904, Text: "在做一个叫「航海图」的开源项目，周五发 1.4", Origin: memories.Said, Source: "航海图这周五发 1.4。", At: ago(9 * day), Shared: true},
		{ID: 905, Text: "早上九点前不谈工作", Origin: memories.Said, Source: "九点前别跟我说工作的事。", At: ago(20 * day), Shared: true},
	}
	w.memories[Release] = []memories.Memory{{ID: 911, Text: "公告不用感叹号", Origin: memories.Said, Source: "别用感叹号，看着累。", At: ago(4 * day)}}
	w.memories[Tokyo] = []memories.Memory{{ID: 921, Text: "两个人去，每天别排太满", Origin: memories.Said, Source: "排一下三月底去东京的五天行程，两个人，别排太满。", At: ago(5 * day)}}
}

// Stream 让主鲸鱼接着写一条长回复，演示逐字出现。
func (w *World) Stream() {
	w.Reply(Main, answer)
}
