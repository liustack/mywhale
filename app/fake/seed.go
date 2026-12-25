package fake

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"time"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/artifacts"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/memories"
	"github.com/liustack/mywhale/app/routines"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/app/whales"
)

// 每头鲸鱼演示一种状态。
const (
	Main     int64 = 1 // 主鲸鱼，对话最长，正在回复
	Writer   int64 = 2 // 在等你批准
	Scout    int64 = 3 // 长活在跑
	Ledger   int64 = 4 // 被卡住
	Keeper   int64 = 5 // 空闲，有例行任务
	Linguist int64 = 6 // 做完了，有未读
	Newborn  int64 = 7 // 还没说过话
)

// 长活。
const (
	TaskSurvey  int64 = 501 // 在跑
	TaskRelease int64 = 502 // 做完，已核对
	TaskClaimed int64 = 503 // 它说做完了
	TaskReview  int64 = 504 // 等你验收
	TaskFailed  int64 = 505
)

const answer = "可以，周五前能交。**先说结论**：正文已经够用，剩下的是核对数字和补两张图。\n\n" +
	"我打算这样排：\n\n1. 今天把 `CHANGELOG` 里的数字和测试报告对一遍。\n2. 明天补两张对比图，浅色深色各一套。\n3. 周四给你一版可以直接发的稿子。\n\n" +
	"```sh\nmake check\ngo test ./... -run TestRelease -count=1\n```\n\n有一处要你定：旧版本的支持截止日，写「六个月」还是写具体日期。写日期更清楚，但以后改起来要发公告。\n"

func (w *World) seed(history int) {
	now := w.now()
	ago := func(d time.Duration) time.Time { return now.Add(-d) }

	w.whales = []whales.Whale{
		{ID: Main, Name: "小鲸", Duty: "新的事先找它", Main: true, Pinned: true, State: whales.Working, Doing: "在核对发布说明", Last: "数字都对上了，还差两张图", LastAt: ago(time.Minute)},
		{ID: Writer, Name: "写手", Duty: "写稿、改稿", State: whales.Waiting, Last: "想改 3 个文件，等你看一眼", LastAt: ago(4 * time.Minute)},
		{ID: Scout, Name: "资料员", Duty: "查资料，给出处", State: whales.Working, Doing: "在读第 14 篇论文", Last: "已经读完 13 篇，有两篇结论相反", LastAt: ago(12 * time.Minute)},
		{ID: Ledger, Name: "账房", Duty: "记账、对账", State: whales.Blocked, Doing: "对账单打不开，要一份不带密码的", Last: "12 月的对账单要密码，我打不开", LastAt: ago(50 * time.Minute)},
		{ID: Linguist, Name: "译员", Duty: "中英互译", State: whales.Done, Last: "README 的英文版译好了", LastAt: ago(2 * time.Hour), Unread: 2},
		{ID: Keeper, Name: "守夜人", Duty: "盯着夜里的构建", State: whales.Idle, Last: "昨晚 6 次构建都过了", LastAt: ago(4 * time.Hour)},
		{ID: Newborn, Name: "Coach", Duty: "陪我练英语口语", State: whales.Idle, LastAt: ago(26 * time.Hour)},
	}

	var looks []whales.Look
	for i := range w.whales {
		look := whales.NewLook(w.whales[i].Name, looks)
		w.whales[i].Look, looks = look, append(looks, look)
	}

	w.history(history, ago(20*time.Hour))
	w.seedMain(ago)
	w.seedOthers(ago)
	w.seedTasks(ago)
	w.seedShelves(now, ago)
	w.seedAsides(ago)
	w.seedExtras(ago)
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
			e.Activity = &chat.Activity{Steps: []chat.Step{{Verb: "读", Object: "会议记录.md", Took: 300 * time.Millisecond}, {Verb: "搜索", Object: "预算", Took: 200 * time.Millisecond}}}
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

const releaseBefore = `# 1.4 发布说明

## 新增

- 长对话滚动更顺
- 支持拖入文件

## 修复

- 修了几个小问题
`

const releaseAfter = `# 1.4 发布说明

## 新增

- 一千条消息的对话，滚动每帧不到 5 毫秒
- 文件和图片可以直接拖进输入框

## 修复

- 断网重连后，没发出去的话会留在原处，点一下重发
- 深色模式下代码块的边框看不清
`

const configBefore = "[release]\nchannel = \"beta\"\nnotes = \"docs/release.md\"\n"
const configAfter = "[release]\nchannel = \"stable\"\nnotes = \"docs/release-1.4.md\"\n"

func (w *World) seedMain(ago func(time.Duration) time.Time) {
	add := func(d time.Duration, e chat.Entry) { e.At = ago(d); w.add(Main, e) }
	add(96*time.Minute, chat.Entry{Kind: chat.User, Delivery: chat.Sent, Text: "1.4 的发布说明，按这份草稿和测试报告写一版能直接发的。图里是上一版的样子，别再那么干巴。",
		Attachments: []chat.Attachment{{Name: "上一版.png", Image: picture(), Size: 184 << 10}, {Name: "发布说明草稿.md", Path: "~/文稿/发布说明草稿.md", Size: 6 << 10}, {Name: "测试报告.pdf", Path: "~/文稿/测试报告.pdf", Size: 1340 << 10}}})
	add(95*time.Minute, chat.Entry{Kind: chat.Tool, Activity: &chat.Activity{Steps: []chat.Step{
		{Verb: "读", Object: "发布说明草稿.md", Took: 200 * time.Millisecond, Output: "42 行"},
		{Verb: "读", Object: "测试报告.pdf", Took: 1800 * time.Millisecond, Output: "11 页"},
		{Verb: "搜索", Object: "滚动 帧耗时", Took: 400 * time.Millisecond, Output: "在 3 个文件里找到 9 处"},
		{Verb: "运行", Object: "go test ./app -run TestScroll", Took: 6200 * time.Millisecond, Output: "ok  \tapp\t5.914s\np50 1.4ms  p95 4.4ms  max 6.4ms"},
	}}})
	add(94*time.Minute, chat.Entry{Kind: chat.Whale, Text: "读完了。草稿里有三处说得比测试结果满，我按实测改：\n\n" +
		"| 草稿里写的 | 实测 | 改成 |\n| --- | --- | --- |\n| 滚动不掉帧 | 最慢一帧 6.4 毫秒 | 每帧不到 7 毫秒 |\n| 启动快一倍 | 1.36 秒降到 0.23 秒 | 启动从 1.36 秒降到 0.23 秒 |\n| 修了几个小问题 | 7 个，其中 2 个丢数据 | 逐条列出来 |\n\n" +
		"「修了几个小问题」这句最好别留。有两个是会丢数据的，读者该知道自己有没有中招。"})
	add(92*time.Minute, chat.Entry{Kind: chat.User, Delivery: chat.Sent, Text: "对，写清楚。另外找资料员查一下别家的更新说明是怎么写的。"})
	add(92*time.Minute+30*time.Second-time.Minute, chat.Entry{Kind: chat.Handoff, Handover: &chat.Handover{From: Main, To: Scout, What: "找 20 份写得好的更新说明，挑出共同点"}})
	add(91*time.Minute, chat.Entry{Kind: chat.Task, Task: TaskSurvey})
	add(30*time.Minute, chat.Entry{Kind: chat.Task, Task: TaskRelease})
	add(28*time.Minute, chat.Entry{Kind: chat.File, Files: []artifacts.File{{ID: 801, Name: "发布说明-1.4.md", Path: "~/文稿/发布说明-1.4.md", Size: 5 << 10, At: ago(28 * time.Minute)}}})
	add(27*time.Minute, chat.Entry{Kind: chat.Question, Question: &approvals.Question{ID: 701, Whale: Main, Ask: "旧版本支持到什么时候，发布说明里怎么写？", Options: []approvals.Option{
		{Title: "写具体日期", Detail: "2027 年 6 月 30 日。最清楚，要改就得发公告"},
		{Title: "写「六个月」", Detail: "从发布那天算起，留点余地"},
		{Title: "先不写", Detail: "等 1.5 定下来再说"},
	}}})
	add(6*time.Minute, chat.Entry{Kind: chat.User, Delivery: chat.Sent, Text: "发布脚本里的渠道也该换成 stable 了吧？"})
	add(5*time.Minute, chat.Entry{Kind: chat.Whale, Text: "是，要改两个文件，再跑一次发布检查。改动在下面，你看过我再动。"})
	add(5*time.Minute, chat.Entry{Kind: chat.Approval, Request: &approvals.Request{ID: 601, Whale: Main, Title: "把发布渠道换成 stable", Dir: "~/项目/航海图", Verdict: approvals.Pending,
		Commands: []string{"make release-check"},
		Changes:  []approvals.Change{{Path: "release.toml", Before: configBefore, After: configAfter}, {Path: "docs/release-1.4.md", Before: releaseBefore, After: releaseAfter}}, At: ago(5 * time.Minute)}})
	add(time.Minute, chat.Entry{Kind: chat.Tool, Activity: &chat.Activity{Running: true, Steps: []chat.Step{
		{Verb: "读", Object: "release.toml", Took: 100 * time.Millisecond, Output: "3 行"},
		{Verb: "核对", Object: "发布说明-1.4.md 里的 9 个数字"},
	}}})
	w.paces[Main] = chat.Busy
}

func (w *World) seedOthers(ago func(time.Duration) time.Time) {
	add := func(whale int64, d time.Duration, e chat.Entry) { e.At = ago(d); w.add(whale, e) }

	add(Writer, 40*time.Minute, chat.Entry{Kind: chat.User, Delivery: chat.Sent, Text: "首页第一段重写，读完要让人想点下载。"})
	add(Writer, 38*time.Minute, chat.Entry{Kind: chat.Whale, Text: "写了三版，挑了最短的一版。它只说一件事：**你明天回来，它还记得昨天说到哪。**"})
	add(Writer, 5*time.Minute, chat.Entry{Kind: chat.Approval, Request: &approvals.Request{ID: 602, Whale: Writer, Title: "替换首页第一段", Dir: "~/项目/官网", Verdict: approvals.Pending, At: ago(5 * time.Minute),
		Changes: []approvals.Change{
			{Path: "content/index.md", Before: "---\ntitle: 首页\n---\n\n一款功能强大的智能助手。\n\n[下载](/download)\n", After: "---\ntitle: 首页\n---\n\n你明天回来，它还记得昨天说到哪。\n\n[下载](/download)\n"},
			{Path: "content/en/index.md", Before: "---\ntitle: Home\n---\n\nA powerful AI assistant.\n", After: "---\ntitle: Home\n---\n\nCome back tomorrow. It remembers where you left off.\n"},
			{Path: "content/旧版首页.md", Before: "旧内容\n", Removed: true}}}})
	add(Writer, 4*time.Minute, chat.Entry{Kind: chat.Approval, Request: &approvals.Request{ID: 603, Whale: Writer, Title: "运行一个外部工具", Dir: "~/项目/官网", Opaque: true, Verdict: approvals.Pending, At: ago(4 * time.Minute)}})

	add(Scout, 91*time.Minute, chat.Entry{Kind: chat.Handoff, Handover: &chat.Handover{From: Main, To: Scout, What: "找 20 份写得好的更新说明，挑出共同点"}})
	add(Scout, 90*time.Minute, chat.Entry{Kind: chat.Task, Task: TaskSurvey})
	add(Scout, 12*time.Minute, chat.Entry{Kind: chat.Whale, Text: "已经读完 13 篇，有两篇结论相反。一篇说更新说明越短越有人看，另一篇说列全了投诉更少。我先都留着，读完再下判断。"})

	add(Ledger, 70*time.Minute, chat.Entry{Kind: chat.User, Delivery: chat.Sent, Text: "12 月的账对一下。"})
	add(Ledger, 52*time.Minute, chat.Entry{Kind: chat.Tool, Activity: &chat.Activity{Steps: []chat.Step{{Verb: "读", Object: "12 月对账单.pdf", Failed: true, Output: "文件加了密码"}}}})
	add(Ledger, 51*time.Minute, chat.Entry{Kind: chat.Task, Task: TaskFailed})
	add(Ledger, 50*time.Minute, chat.Entry{Kind: chat.Whale, Text: "12 月的对账单要密码，我打不开。你另存一份不带密码的拖进来，我接着对。"})

	add(Linguist, 3*time.Hour, chat.Entry{Kind: chat.User, Delivery: chat.Sent, Text: "README 译成英文，别翻译腔。"})
	add(Linguist, 2*time.Hour+time.Minute, chat.Entry{Kind: chat.Task, Task: TaskClaimed})
	add(Linguist, 2*time.Hour, chat.Entry{Kind: chat.Whale, Text: "README 的英文版译好了。「鲸鱼」我统一译成 whale，没有意译。"})

	add(Keeper, 28*time.Hour, chat.Entry{Kind: chat.User, Delivery: chat.Sent, Text: "夜里的构建你帮我盯着，挂了再告诉我。"})
	add(Keeper, 28*time.Hour-time.Minute, chat.Entry{Kind: chat.Whale, Text: "好。每天 23:00 到 7:00 每小时看一次，挂了才叫你。"})
	add(Keeper, 4*time.Hour, chat.Entry{Kind: chat.Task, Task: TaskReview})
	add(Keeper, 4*time.Hour, chat.Entry{Kind: chat.Notice, Notice: chat.NoticeInfo, Text: "电脑睡着时错过了 2 次，已补看 1 次"})
}

func (w *World) seedTasks(ago func(time.Duration) time.Time) {
	w.tasks = []tasks.Task{
		{ID: TaskSurvey, Whale: Scout, Title: "看 20 份更新说明，挑出共同点", Phase: tasks.Running, Doing: "在读第 14 份", Progress: 0.65, Step: 2, Steps: 3, Spent: 860000, Limit: 3000000, Started: ago(91 * time.Minute)},
		{ID: TaskRelease, Whale: Main, Title: "写 1.4 发布说明", Phase: tasks.Verified, Progress: 1, Spent: 420000, Limit: 2000000, Started: ago(88 * time.Minute), Ended: ago(30 * time.Minute), Summary: "7 个修复逐条列出，数字都来自测试报告",
			Evidence: []tasks.Evidence{{Kind: "file", Title: "发布说明-1.4.md", Detail: "开工之后写的，5 KB", Verified: true}, {Kind: "command", Title: "make check", Detail: "全部通过，用时 41 秒", Verified: true}}},
		{ID: TaskClaimed, Whale: Linguist, Title: "把 README 译成英文", Phase: tasks.Claimed, Progress: 1, Spent: 180000, Started: ago(3 * time.Hour), Ended: ago(2 * time.Hour), Summary: "全文译完，保留了原来的小标题",
			Evidence: []tasks.Evidence{{Kind: "file", Title: "README.en.md", Detail: "没找到这个文件", Verified: false}}},
		{ID: TaskReview, Whale: Keeper, Title: "整理上周失败的构建", Phase: tasks.AwaitingReview, Progress: 1, Spent: 310000, Limit: 1000000, Started: ago(6 * time.Hour), Summary: "4 次失败里 3 次是同一个原因：磁盘满了",
			Evidence: []tasks.Evidence{{Kind: "file", Title: "构建失败汇总.md", Detail: "开工之后写的，2 KB", Verified: true}}},
		{ID: TaskFailed, Whale: Ledger, Title: "核对 12 月的账", Phase: tasks.Failed, Progress: 0.2, Spent: 50000, Limit: 1000000, Started: ago(68 * time.Minute), Ended: ago(51 * time.Minute), Summary: "对账单加了密码，打不开"},
		{ID: 506, Whale: Main, Title: "给旧截图统一裁边", Phase: tasks.Stopped, Progress: 0.4, Spent: 70000, Started: ago(26 * time.Hour), Ended: ago(25 * time.Hour), Summary: "你让它停了。已裁好 12 张，原图都在"},
	}
}

func (w *World) seedShelves(now time.Time, ago func(time.Duration) time.Time) {
	day := 24 * time.Hour
	// next 是下一个几点整。
	next := func(hour int) time.Time {
		t := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, now.Location())
		if !t.After(now) {
			t = t.AddDate(0, 0, 1)
		}
		return t
	}
	w.memories[Main] = []memories.Memory{
		{ID: 901, Text: "发布说明里的数字必须来自测试报告，不写估计的", Origin: memories.Said, Source: "对，写清楚。", At: ago(92 * time.Minute), Entry: 0},
		{ID: 902, Text: "周报用中文写，不超过一屏", Origin: memories.Said, Source: "以后周报用中文，别超过一屏。", At: ago(3 * day)},
		{ID: 903, Text: "预算上限 ¥12,000，超出要重新批", Origin: memories.Said, Source: "上限一万二，超了重新找我批。", At: ago(6 * day)},
		{ID: 904, Text: "在做一个叫「航海图」的开源项目，周五发 1.4", Origin: memories.Said, Source: "航海图这周五发 1.4。", At: ago(9 * day), Shared: true},
		{ID: 905, Text: "早上九点前不谈工作", Origin: memories.Said, Source: "九点前别跟我说工作的事。", At: ago(20 * day), Shared: true},
	}
	w.memories[Writer] = []memories.Memory{{ID: 911, Text: "文案不用感叹号", Origin: memories.Said, Source: "别用感叹号，看着累。", At: ago(4 * day)}}
	w.routines[Main] = []routines.Routine{
		{ID: 951, Title: "写日报", When: "每个工作日 17:00", Next: next(17), Last: "昨天写好，已发给你", LastOK: true},
		{ID: 952, Title: "收拾下载文件夹", When: "每天 22:00", Next: next(22), Last: "昨晚挪了 14 个文件", LastOK: true, Paused: true},
	}
	w.routines[Keeper] = []routines.Routine{{ID: 961, Title: "看夜里的构建", When: "每天 23:00 到 7:00，每小时", Next: next(23), Last: "昨晚 6 次都过了", LastOK: true}}
	w.files[Main] = []artifacts.File{
		{ID: 801, Name: "发布说明-1.4.md", Path: "~/文稿/发布说明-1.4.md", Size: 5 << 10, At: ago(28 * time.Minute)},
		{ID: 802, Name: "限流实测.csv", Path: "~/文稿/限流实测.csv", Size: 38 << 10, At: ago(2 * day)},
		{ID: 803, Name: "催问邮件.md", Path: "~/文稿/催问邮件.md", Size: 2 << 10, At: ago(2 * day)},
	}
}

// Stream 让主鲸鱼接着写一条长回复，演示逐字出现。
func (w *World) Stream() {
	w.Reply(Main, answer)
}

// picture 画一张像样的示意图当图片附件：一块深色面板上的几行字和一条曲线。
func picture() []byte {
	const wd, ht = 640, 400
	img := image.NewNRGBA(image.Rect(0, 0, wd, ht))
	fill := func(x0, y0, x1, y1 int, c color.NRGBA) {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				img.SetNRGBA(x, y, c)
			}
		}
	}
	fill(0, 0, wd, ht, color.NRGBA{0xF3, 0xF5, 0xF7, 255})
	fill(0, 0, wd, 44, color.NRGBA{0x1E, 0x33, 0x47, 255})
	fill(24, 16, 180, 28, color.NRGBA{0xD5, 0xDF, 0xE8, 255})
	for i, l := range []int{420, 360, 480, 300} {
		fill(24, 76+i*28, 24+l, 86+i*28, color.NRGBA{0xC4, 0xCD, 0xD6, 255})
	}
	for x := 24; x < wd-24; x++ {
		y := 300 + int(38*math.Sin(float64(x)/70)) - x/12
		fill(x, y, x+3, y+4, color.NRGBA{0x2C, 0x6E, 0x91, 255})
		fill(x, y+4, x+1, ht-24, color.NRGBA{0xE1, 0xEA, 0xF0, 255})
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		panic(fmt.Sprintf("fake: encode picture: %v", err))
	}
	return b.Bytes()
}
