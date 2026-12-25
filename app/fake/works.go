package fake

import (
	"slices"
	"time"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/pending"
	"github.com/liustack/mywhale/app/tasks"
)

// 长活。

type board struct{ w *World }

// inside 加上长活的号，就是它自己那段对话记在谁名下。比哪头鲸鱼的号都大。
const inside int64 = 1 << 40

func (b board) Tasks(whale int64) []tasks.Task {
	b.w.mu.Lock()
	defer b.w.mu.Unlock()
	var out []tasks.Task
	for _, t := range b.w.tasks {
		if t.Whale == whale {
			out = append(out, t)
		}
	}
	return out
}

func (b board) Task(id int64) (tasks.Task, bool) {
	b.w.mu.Lock()
	defer b.w.mu.Unlock()
	for _, t := range b.w.tasks {
		if t.ID == id {
			return t, true
		}
	}
	return tasks.Task{}, false
}

func (b board) Watch(fn func()) func() { return b.w.watch(fn) }

func (b board) move(id int64, fn func(t *tasks.Task)) error {
	b.w.mu.Lock()
	i := slices.IndexFunc(b.w.tasks, func(t tasks.Task) bool { return t.ID == id })
	if i < 0 {
		b.w.mu.Unlock()
		return errNotFound
	}
	fn(&b.w.tasks[i])
	b.w.mu.Unlock()
	b.w.changed()
	return nil
}

// Stop 过一会儿才停干净，停不掉的那种一直停不掉。中断了的当场就算不做了。
func (b board) Stop(id int64) error {
	stopped := func(t *tasks.Task) {
		t.Phase, t.Stopping, t.Doing, t.Ended, t.Summary = tasks.Stopped, false, "", b.w.now(), "你让它停了"
		t.Requests, t.Questions = nil, nil
	}
	var wait bool
	err := b.move(id, func(t *tasks.Task) {
		if t.Phase == tasks.Interrupted {
			stopped(t)
			return
		}
		wait, t.Stopping, t.Doing = len(t.Left) == 0, true, "正在停"
	})
	if wait && err == nil {
		b.w.after(20, func() { b.move(id, stopped) })
	}
	return err
}

func (b board) Continue(id, limit int64) error {
	return b.move(id, func(t *tasks.Task) {
		t.Phase, t.Doing, t.Summary, t.Did, t.Ended = tasks.Running, "接着做", "", nil, time.Time{}
		if limit > 0 {
			t.Limit = limit
		}
	})
}

func (b board) Accept(int64) error { return errNotFound }
func (b board) Return(int64) error { return errNotFound }

// Work 改一件长活，看卡片怎么变。
func (w *World) Work(id int64, change func(t *tasks.Task)) {
	if err := (board{w}).move(id, change); err != nil {
		panic(err)
	}
}

// pendingInside 是长活里等着你定的事。拿着锁叫。
func (w *World) pendingInside() []pending.Item {
	var out []pending.Item
	for i := range w.tasks {
		t := &w.tasks[i]
		for j := range t.Requests {
			r := t.Requests[j]
			out = append(out, pending.Item{ID: r.ID, Whale: t.Whale, Entry: w.cardOf(t.ID, t.Whale), In: t.ID, At: r.At, Request: &r})
		}
		for j := range t.Questions {
			q := t.Questions[j]
			out = append(out, pending.Item{ID: q.ID, Whale: t.Whale, Entry: w.cardOf(t.ID, t.Whale), In: t.ID, At: q.At, Question: &q})
		}
	}
	return out
}

func (w *World) cardOf(task, whale int64) int64 {
	for _, e := range w.talks[whale] {
		if e.Kind == chat.Task && e.Task == task {
			return e.ID
		}
	}
	return 0
}

// asked 是长活里的一件事定了，它接着做。
func (w *World) asked(id int64) {
	w.mu.Lock()
	for i := range w.tasks {
		t := &w.tasks[i]
		was := len(t.Requests) + len(t.Questions)
		t.Requests = slices.DeleteFunc(slices.Clone(t.Requests), func(r approvals.Request) bool { return r.ID == id })
		t.Questions = slices.DeleteFunc(slices.Clone(t.Questions), func(q approvals.Question) bool { return q.ID == id })
		if left := len(t.Requests) + len(t.Questions); left == 0 && was > 0 {
			t.Phase, t.Doing = tasks.Running, "接着做"
		}
	}
	w.mu.Unlock()
}

func (t talks) Inside(task int64, n int, fn func(chat.Event)) ([]chat.Entry, chat.Pace, func()) {
	now, _, stop := t.Watch(inside+task, n, fn)
	k, _ := board(t).Task(task)
	switch {
	case k.Stopping:
		return now, chat.Stopping, stop
	case !k.Phase.Over():
		return now, chat.Busy, stop
	}
	return now, chat.Resting, stop
}

func (t talks) InsideEntries(task, before int64, n int) []chat.Entry {
	return t.Entries(inside+task, before, n)
}

func (w *World) seedTasks(ago func(time.Duration) time.Time) {
	did := []string{"读 截图清单.txt", "运行 sips --cropToHeightWidth 800 1280 图-01.png 等 12 张", "写 裁好的/说明.md"}
	asks := approvals.Request{ID: 611, Whale: Keeper, Title: "删掉 30 天前的构建缓存", Loses: true, Why: "4 次失败里 3 次是磁盘满了，腾出地方才能再跑一次", Dir: "~/项目/航海图",
		Commands: []string{"find .cache/build -mtime +30 -delete"}, Verdict: approvals.Pending, At: ago(4 * time.Hour)}
	w.tasks = []tasks.Task{
		{ID: TaskSurvey, Whale: Scout, Title: "看 20 份更新说明，挑出共同点", Phase: tasks.Running, Doing: "在读第 14 份", Spent: 860000, Limit: 3000000, Started: ago(91 * time.Minute)},
		{ID: TaskStuck, Whale: Scout, Title: "把 Release Notes Archive 2019-2026 整站下载下来，按产品和版本号分文件夹存好，再列一张目录", Phase: tasks.Running, Stopping: true, Doing: "停不掉，还在跑：wget",
			Left: []string{"wget --mirror --wait=1 https://archive.example.com/release-notes/2019-2026/"}, Spent: 240000, Guessed: 90000, Limit: 3000000, Started: ago(100 * time.Minute)},
		{ID: TaskRelease, Whale: Main, Title: "写 1.4 发布说明", Phase: tasks.Verified, Spent: 420000, Limit: 2000000, Started: ago(88 * time.Minute), Ended: ago(30 * time.Minute), Summary: "7 个修复逐条列出，数字都来自测试报告",
			Evidence: []tasks.Evidence{{Kind: "file", Title: "发布说明-1.4.md", Detail: "开工之后写的，5 KB", Verified: true}, {Kind: "command", Title: "make check", Detail: "全部通过，用时 41 秒", Verified: true}}},
		{ID: TaskClaimed, Whale: Linguist, Title: "把 README 译成英文", Phase: tasks.Claimed, Spent: 180000, Started: ago(3 * time.Hour), Ended: ago(2 * time.Hour), Summary: "全文译完，保留了原来的小标题",
			Evidence: []tasks.Evidence{{Kind: "file", Title: "README.en.md", Detail: "没找到这个文件", Verified: false}}},
		{ID: TaskAsking, Whale: Keeper, Title: "整理上周失败的构建", Phase: tasks.AwaitingApproval, Doing: "等你批准", Spent: 310000, Limit: 1000000, Started: ago(6 * time.Hour), Requests: []approvals.Request{asks}},
		{ID: TaskSpent, Whale: Keeper, Title: "把一年的构建日志按失败原因归类", Phase: tasks.Interrupted, Spent: 1020000, Guessed: 40000, Limit: 1000000, Started: ago(11 * time.Hour), Ended: ago(9 * time.Hour), Summary: "到上限了", Resumes: true,
			Did: []string{"读 2026-01 到 2026-08 的 212 份日志", "写 归类.csv"}},
		{ID: TaskFailed, Whale: Ledger, Title: "核对 12 月的账", Phase: tasks.Failed, Spent: 50000, Limit: 1000000, Started: ago(68 * time.Minute), Ended: ago(51 * time.Minute), Summary: "对账单加了密码，打不开"},
		{ID: TaskLost, Whale: Ledger, Title: "补齐 11 月缺的发票", Phase: tasks.Interrupted, Spent: 30000, Limit: 1000000, Started: ago(69 * time.Minute), Ended: ago(51 * time.Minute), Summary: "应用关过一次，做到一半断了"},
		{ID: TaskStopped, Whale: Main, Title: "给旧截图统一裁边", Phase: tasks.Stopped, Spent: 70000, Guessed: 20000, Started: ago(26 * time.Hour), Ended: ago(25 * time.Hour), Summary: "你让它停了", Did: did},
	}
	in := func(task int64, d time.Duration, e chat.Entry) { e.At = ago(d); w.add(inside+task, e) }
	in(TaskSurvey, 91*time.Minute, chat.Entry{Kind: chat.Tool, Activity: &chat.Activity{Steps: []chat.Step{{Do: chat.DeedWeb, Object: "release notes 写得好的例子", Took: 2 * time.Second}, {Do: chat.DeedOpen, Object: "https://example.com/changelog", Took: time.Second}}}})
	in(TaskSurvey, 80*time.Minute, chat.Entry{Kind: chat.Whale, Text: "先收了 20 份：大公司的 6 份，小团队的 14 份。小团队的写得更像人话，先从那边读起。"})
	in(TaskSurvey, 40*time.Minute, chat.Entry{Kind: chat.Tool, Activity: &chat.Activity{Steps: []chat.Step{{Do: chat.DeedRead, Object: "13 份更新说明", Took: 9 * time.Second}, {Do: chat.DeedWrite, Object: "摘记.md", Took: time.Second}}}})
	in(TaskSurvey, 12*time.Minute, chat.Entry{Kind: chat.Whale, Text: "读完 13 篇，共同点有三条：\n\n1. 第一句就说**你会少遇到什么麻烦**。\n2. 会丢数据的修复放最前面。\n3. 不写「若干优化」。\n\n有两篇结论相反，先都留着。"})
	in(TaskSurvey, time.Minute, chat.Entry{Kind: chat.Tool, Activity: &chat.Activity{Running: true, Steps: []chat.Step{{Do: chat.DeedRead, Object: "第 14 份"}}}})
	in(TaskStuck, 99*time.Minute, chat.Entry{Kind: chat.Whale, Text: "先数了一遍，一共 1,914 页。整站拉下来再分。"})
	in(TaskStuck, 95*time.Minute, chat.Entry{Kind: chat.Tool, Activity: &chat.Activity{Running: true, Steps: []chat.Step{{Do: chat.DeedRun, Object: "wget --mirror --wait=1 https://archive.example.com/release-notes/2019-2026/"}}}})
	in(TaskAsking, 5*time.Hour, chat.Entry{Kind: chat.Whale, Text: "4 次失败里 3 次是同一个原因：磁盘满了。"})
	in(TaskAsking, 4*time.Hour, chat.Entry{Kind: chat.Approval, Request: &asks})
	in(TaskRelease, 40*time.Minute, chat.Entry{Kind: chat.Whale, Text: "草稿和测试报告对完了，7 个修复逐条列出来。"})
}
