package fake

import (
	"cmp"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/pending"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/locales"
)

// 后台任务。

type board struct{ w *World }

// inside 加上后台任务的号，就是它自己那段对话记在谁名下。比哪头鲸鱼的号都大。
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
			t.Later = time.Time{}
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
		t.Phase, t.Doing, t.Summary, t.Did, t.Ended, t.Later = tasks.Running, "接着做", "", nil, time.Time{}, time.Time{}
		if limit > 0 {
			t.Limit = limit
		}
	})
}

// PutOff 和审批卡片的以后再说一样，到早上九点再提醒。
func (b board) PutOff(id int64) (until time.Time, err error) {
	until = laterFrom(b.w.now())
	return until, b.move(id, func(t *tasks.Task) { t.Later = until })
}

func (b board) TakeUp(id int64) error {
	return b.move(id, func(t *tasks.Task) { t.Later = time.Time{} })
}

func (b board) Accept(int64) error { return errNotFound }
func (b board) Return(int64) error { return errNotFound }

// Work 改一个后台任务，看卡片怎么变。
func (w *World) Work(id int64, change func(t *tasks.Task)) {
	if err := (board{w}).move(id, change); err != nil {
		panic(err)
	}
}

// pendingInside 是后台任务里等着你定的事，和停在半路等你定的后台任务。拿着锁叫。
func (w *World) pendingInside() []pending.Item {
	var out []pending.Item
	for i := range w.tasks {
		t := &w.tasks[i]
		if t.Halted() || t.PutOff() {
			k := *t
			out = append(out, pending.Item{Whale: t.Whale, Entry: w.cardOf(t.ID, t.Whale), In: t.ID, At: cmp.Or(t.Ended, t.Started), Task: &k})
		}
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

// asked 是后台任务里的一件事定了，它接着做。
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
	case k.Stopping && len(k.Left) > 0:
		return now, chat.Unstopped, stop
	case k.Stopping:
		return now, chat.Stopping, stop
	case k.Phase == tasks.Running && k.Behind == "":
		return now, chat.Busy, stop
	case !k.Phase.Over():
		return now, chat.Waiting, stop
	}
	return now, chat.Resting, stop
}

func (t talks) InsideEntries(task, before int64, n int) []chat.Entry {
	return t.Entries(inside+task, before, n)
}

// TellInside 把你的话记进任务自己的经过，过一会儿算送到。做完的那种就此接着做。
func (t talks) TellInside(task int64, d chat.Draft) error {
	points, err := sent(d.Points)
	if err != nil {
		return err
	}
	w := t.w
	w.mu.Lock()
	i := slices.IndexFunc(w.tasks, func(k tasks.Task) bool { return k.ID == task })
	if i < 0 || w.tasks[i].Phase == tasks.Stopped {
		w.mu.Unlock()
		return errors.New(locales.ErrorTaskOver())
	}
	e := w.add(inside+task, chat.Entry{Kind: chat.User, Text: d.Text, Attachments: d.Attachments, Points: points, Delivery: chat.Sending})
	if k := &w.tasks[i]; k.Phase.Over() {
		k.Phase, k.Doing, k.Ended, k.Summary, k.Evidence = tasks.Running, "", time.Time{}, "", nil
	}
	w.mu.Unlock()
	w.emit(inside+task, chat.Event{What: chat.Added, Entry: e})
	w.changed()
	w.after(15, func() {
		w.mu.Lock()
		got := w.entry(inside+task, e.ID)
		if got == nil {
			w.mu.Unlock()
			return
		}
		got.Delivery = chat.Sent
		ch := *got
		w.mu.Unlock()
		w.emit(inside+task, chat.Event{What: chat.Changed, Entry: ch})
	})
	return nil
}

func (w *World) seedTasks(ago func(time.Duration) time.Time) {
	did := []string{"读 截图清单.txt", "运行 sips --cropToHeightWidth 800 1280 图-01.png 等 12 张", "写 裁好的/说明.md"}
	asks := approvals.Request{ID: 611, Whale: Builds, Title: "删掉 30 天前的构建缓存", Loses: true, Suggests: "4 次失败里 3 次是磁盘满了，腾出地方才能再跑一次", Dir: "~/项目/航海图",
		Commands: []string{"find .cache/build -mtime +30 -delete"}, Verdict: approvals.Pending, At: ago(4 * time.Hour)}
	w.tasks = []tasks.Task{
		{ID: TaskSurvey, Whale: Tokyo, Title: "看 20 家酒店，挑出 3 家", Phase: tasks.Running, Doing: "在看第 14 家", Spent: 860000, Limit: 3000000, Started: ago(91 * time.Minute)},
		{ID: TaskStuck, Whale: Tokyo, Title: "把 Tokyo Metro 和 JR East 2027 春季时刻表整站下载下来，按线路和车站分文件夹存好，再列一张目录", Phase: tasks.Running, Stopping: true, Doing: "停不掉，还在跑：wget",
			Left: []string{"wget --mirror --wait=1 https://timetables.example.com/tokyo/2027-spring/"}, Spent: 240000, Guessed: 90000, Limit: 3000000, Started: ago(100 * time.Minute)},
		{ID: TaskReadme, Whale: Main, Title: "把 README 译成英文", Phase: tasks.Verified, Spent: 420000, Limit: 2000000, Started: ago(88 * time.Minute), Ended: ago(30 * time.Minute), Summary: "186 行都译了，数字都来自测试报告", Folder: "/Users/me/项目/MyWhale", Changed: 2,
			Rounds: []tasks.Round{{Number: 1, Files: 2, Bytes: 14_000, Ended: ago(30 * time.Minute), Until: ago(30*time.Minute).AddDate(0, 0, 30), Commits: true}},
			Evidence: []tasks.Evidence{{Kind: tasks.Pull, Title: "PR #12", Detail: "liustack/mywhale", State: "做完时还开着", URL: "https://github.com/liustack/mywhale/pull/12", Verified: true},
				{Kind: "file", Title: "README.en.md", Path: w.at(papers + "/README.en.md"), Verified: true}, {Kind: "command", Title: "make docs-check", Detail: "42 个链接都打得开，用时 41 秒", Verified: true},
				{Kind: tasks.Commits, Title: "2 个提交", Detail: "docs: add the English README、docs: fix three numbers", State: "4f1c2ab", Verified: true}}},
		{ID: TaskClaimed, Whale: Practice, Title: "把这周说错的句子整理成一本", Phase: tasks.Claimed, Spent: 180000, Started: ago(3 * time.Hour), Ended: ago(2 * time.Hour), Summary: "41 句，按原因分成 5 类",
			Evidence: []tasks.Evidence{{Kind: "file", Title: "错句本.md", Path: w.at(moved + "/错句本.md"), Detail: "没找到这个文件", Verified: false}}},
		{ID: TaskAsking, Whale: Builds, Title: "整理上周失败的构建", Phase: tasks.AwaitingApproval, Doing: "等你批准", Spent: 310000, Limit: 1000000, Started: ago(6 * time.Hour), Requests: []approvals.Request{asks}, Folder: "/Users/me/项目/航海图", Changed: -1},
		{ID: TaskSpent, Whale: Builds, Title: "把一年的构建日志按失败原因归类", Phase: tasks.Interrupted, Spent: 1020000, Guessed: 40000, Limit: 1000000, Started: ago(11 * time.Hour), Ended: ago(3 * time.Hour), Summary: "到上限了", Resumes: true, Folder: "/Users/me/项目/航海图", Changed: -1,
			Did: []string{"读 2026-01 到 2026-08 的 212 份日志", "写 归类.csv"}},
		{ID: TaskFailed, Whale: Accounts, Title: "核对 12 月的账", Phase: tasks.Failed, Spent: 50000, Limit: 1000000, Started: ago(68 * time.Minute), Ended: ago(51 * time.Minute), Summary: "对账单加了密码，打不开", Folder: "/Users/me/文稿/对账", Changed: 0},
		{ID: TaskLost, Whale: Accounts, Title: "补齐 11 月缺的发票", Phase: tasks.Interrupted, Spent: 30000, Limit: 1000000, Started: ago(69 * time.Minute), Ended: ago(51 * time.Minute), Summary: "应用关过一次，做到一半断了"},
		{ID: TaskStopped, Whale: Main, Title: "给旧截图统一裁边", Phase: tasks.Stopped, Spent: 70000, Guessed: 20000, Started: ago(26 * time.Hour), Ended: ago(25 * time.Hour), Summary: "你让它停了", Did: did},
	}
	w.plans[TaskReadme] = []tasks.Change{{Path: "README.en.md", Kind: tasks.FileMade, Files: 1}, {Path: "README.md", Kind: tasks.FileChanged, Files: 1, Since: true}}
	in := func(task int64, d time.Duration, e chat.Entry) { e.At = ago(d); w.add(inside+task, e) }
	in(TaskSurvey, 91*time.Minute, chat.Entry{Kind: chat.Tool, Activity: &chat.Activity{Steps: []chat.Step{{Do: chat.DeedWeb, Object: "东京 酒店 自助洗衣 安静", Took: 2 * time.Second}, {Do: chat.DeedOpen, Object: "https://example.com/tokyo-hotels", Took: time.Second}}}})
	in(TaskSurvey, 85*time.Minute, chat.Entry{Kind: chat.Progress, Text: "在找浅草和上野的酒店"})
	in(TaskSurvey, 80*time.Minute, chat.Entry{Kind: chat.Whale, Text: "先收了 20 家：上野的 6 家，浅草和藏前的 14 家。浅草那边安静，也便宜一截，先从那边看起。"})
	in(TaskSurvey, 62*time.Minute, chat.Entry{Kind: chat.Progress, Text: "上野的 6 家看完了，留下 1 家"})
	in(TaskSurvey, 40*time.Minute, chat.Entry{Kind: chat.Tool, Activity: &chat.Activity{Steps: []chat.Step{{Do: chat.DeedRead, Object: "13 家的住客评价", Took: 9 * time.Second}, {Do: chat.DeedWrite, Object: "酒店对照.md", Took: time.Second}}}})
	in(TaskSurvey, 26*time.Minute, chat.Entry{Kind: chat.Progress, Text: "在核对两家说法对不上的评价"})
	in(TaskSurvey, 12*time.Minute, chat.Entry{Kind: chat.Whale, Text: "看完 13 家，留下来的都过得了这三条：\n\n1. 楼里有**投币洗衣机**。\n2. 走到地铁站不超过 8 分钟。\n3. 夜里十一点以后还能入住。\n\n有两家的评价对不上，先都留着。"})
	in(TaskSurvey, 2*time.Minute, chat.Entry{Kind: chat.Progress, Text: "在看第 14 家"})
	in(TaskSurvey, time.Minute, chat.Entry{Kind: chat.Tool, Activity: &chat.Activity{Running: true, Steps: []chat.Step{{Do: chat.DeedRead, Object: "第 14 家的住客评价"}}}})
	in(TaskStuck, 99*time.Minute, chat.Entry{Kind: chat.Whale, Text: "先数了一遍，一共 1,914 页。整站拉下来再分。"})
	in(TaskStuck, 95*time.Minute, chat.Entry{Kind: chat.Tool, Activity: &chat.Activity{Running: true, Steps: []chat.Step{{Do: chat.DeedRun, Object: "wget --mirror --wait=1 https://timetables.example.com/tokyo/2027-spring/"}}}})
	in(TaskAsking, 5*time.Hour, chat.Entry{Kind: chat.Whale, Text: "4 次失败里 3 次是同一个原因：磁盘满了。"})
	in(TaskAsking, 4*time.Hour, chat.Entry{Kind: chat.Approval, Request: &asks})
	in(TaskReadme, 40*time.Minute, chat.Entry{Kind: chat.Whale, Text: "和测试报告对完了，三处说满的先改好再译。"})
	in(TaskSpent, 11*time.Hour, chat.Entry{Kind: chat.Whale, Text: "一年的日志有 318 份，先按月份一份份读，读一份记一行原因。"})
	in(TaskSpent, 10*time.Hour, chat.Entry{Kind: chat.Tool, Activity: &chat.Activity{Steps: []chat.Step{{Do: chat.DeedRead, Object: "2026-01 到 2026-08 的 212 份日志", Took: 41 * time.Minute}, {Do: chat.DeedWrite, Object: "归类.csv", Took: time.Second}}}})
	in(TaskSpent, 9*time.Hour+10*time.Minute, chat.Entry{Kind: chat.Whale, Text: "读到 8 月底，失败的一共 64 次：磁盘满了 27 次，测试超时 19 次，依赖下不来 11 次，别的 7 次。归类.csv 里一行一次。"})
	in(TaskLost, 69*time.Minute, chat.Entry{Kind: chat.Whale, Text: "11 月的发票在邮件里有 23 张，账上记了 31 笔，先把对不上的 8 笔列出来。"})
}

// trace 照对话里写着的，给每个后台任务补上从哪来的，在做的再补上走到哪了。
func (w *World) trace() {
	for i := range w.tasks {
		t := &w.tasks[i]
		t.From, t.Trail = w.origin(*t), nil
		if t.Phase.Over() {
			continue
		}
		for _, e := range w.talks[inside+t.ID] {
			if e.Kind == chat.Progress {
				t.Trail = append(t.Trail, tasks.Step{Entry: e.ID, At: e.At, Text: e.Text})
			}
		}
	}
}

// origin 是卡片上面最近的一句你的话，或者别的鲸鱼交来的那一句。
func (w *World) origin(t tasks.Task) tasks.From {
	es := w.talks[t.Whale]
	card := slices.IndexFunc(es, func(e chat.Entry) bool { return e.Kind == chat.Task && e.Task == t.ID })
	for i := card - 1; i >= 0; i-- {
		switch e := es[i]; {
		case e.Kind == chat.User:
			return tasks.From{Kind: tasks.FromSaid, Whale: t.Whale, Entry: e.ID, At: e.At, Text: e.Text}
		case e.Kind == chat.Handoff && e.Handover.To == t.Whale && e.Handover.Forward: // 指到你在那头说的那句
			for _, said := range w.talks[e.Handover.From] {
				if said.Kind == chat.User && strings.Contains(said.Text, e.Handover.What) {
					return tasks.From{Kind: tasks.FromForward, Whale: e.Handover.From, Entry: said.ID, At: said.At, Text: e.Handover.What, Name: w.whale(e.Handover.From).Name}
				}
			}
		case e.Kind == chat.Handoff && e.Handover.To == t.Whale:
			for _, asked := range w.talks[e.Handover.From] {
				if h := asked.Handover; asked.Kind == chat.Handoff && h.What == e.Handover.What {
					return tasks.From{Kind: tasks.FromWhale, Whale: h.From, Entry: asked.ID, At: e.At, Text: h.What, Name: w.whale(h.From).Name}
				}
			}
		}
	}
	return tasks.From{}
}
