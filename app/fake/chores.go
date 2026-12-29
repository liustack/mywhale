package fake

import (
	"slices"
	"time"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/artifacts"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/routines"
	"github.com/liustack/mywhale/locales"
)

// 例行任务。

type routineBook struct{ w *World }

func (b routineBook) Routines(whale int64) []routines.Routine {
	b.w.mu.Lock()
	defer b.w.mu.Unlock()
	return slices.Clone(b.w.routines[whale])
}

func (b routineBook) Watch(fn func()) func() { return b.w.watch(fn) }

func (b routineBook) edit(id int64, fn func(r *routines.Routine)) error {
	b.w.mu.Lock()
	found := false
	for _, rs := range b.w.routines {
		for i := range rs {
			if rs[i].ID == id {
				fn(&rs[i])
				found = true
			}
		}
	}
	b.w.mu.Unlock()
	b.w.changed()
	if !found {
		return errNotFound
	}
	return nil
}

func (b routineBook) SetPaused(id int64, on bool) error {
	return b.edit(id, func(r *routines.Routine) {
		r.Paused = on
		b.w.plan(r)
		if k := b.w.whale(r.Whale); !on && k != nil {
			k.Archived = false
		}
	})
}

// GiveUp 演示夜里跑构建那一件连着三次没做成，被停用了。
func (w *World) GiveUp() {
	const why, nightly = "没做成：代码仓库要重新登录", 961
	w.mu.Lock()
	r := approvals.Request{ID: w.id(), Whale: Builds, Title: locales.RoutineStopped("跑一遍构建"), Verdict: approvals.Pending, At: w.now(),
		Stopped: &approvals.Stopped{Routine: nightly, Name: "跑一遍构建", Since: w.now().Add(-59 * time.Hour).Truncate(time.Hour), Times: 3, Why: why}}
	card := w.add(Builds, chat.Entry{Kind: chat.Approval, Request: &r})
	w.mu.Unlock()
	w.emit(Builds, chat.Event{What: chat.Added, Entry: card})
	routineBook{w}.edit(nightly, func(r *routines.Routine) {
		r.Paused, r.Last, r.LastOK = true, why, false
		w.plan(r)
	})
}

// RunNow 记下一次，过一会儿做完。
func (b routineBook) RunNow(id int64) error {
	b.w.mu.Lock()
	run := routines.Run{ID: b.w.id(), Due: b.w.now(), Started: b.w.now(), Status: routines.Running, Cause: routines.Manual, Line: "正在做"}
	b.w.mu.Unlock()
	if err := b.edit(id, func(r *routines.Routine) {
		r.Last, r.LastOK, r.Over, r.Ran = run.Line, true, false, run.Due
		b.w.runs[id] = append([]routines.Run{run}, b.w.runs[id]...)
	}); err != nil {
		return err
	}
	b.w.after(60, func() {
		b.edit(id, func(r *routines.Routine) {
			rs := slices.Clone(b.w.runs[id])
			for i := range rs {
				if rs[i].ID == run.ID {
					rs[i].Status, rs[i].Ended, rs[i].Spent, rs[i].Line = routines.Done, b.w.now(), 42000, "做完了"
				}
			}
			b.w.runs[id], r.Last = rs, "做完了"
		})
	})
	return nil
}

// Try 试一次，过一会儿走完。对话里有一行。
func (b routineBook) Try(id int64) error {
	var whale int64
	var title string
	if err := b.edit(id, func(r *routines.Routine) { whale, title = r.Whale, r.Title }); err != nil {
		return err
	}
	b.w.mu.Lock()
	x := &routines.Trial{ID: b.w.id(), At: b.w.now(), Status: routines.Running}
	b.w.trials[id] = x
	line := b.w.add(whale, chat.Entry{Kind: chat.Trial, Text: locales.TrialLineNow(title), Trial: &chat.Tried{Routine: id, Now: true}})
	b.w.mu.Unlock()
	b.w.emit(whale, chat.Event{What: chat.Added, Entry: line})
	b.w.changed()
	b.w.after(60, func() { b.endTrial(id, x.ID, triedOut()) })
	return nil
}

func (b routineBook) StopTrial(id, trial int64) error {
	b.endTrial(id, trial, routines.Trial{Status: routines.Interrupted, Why: locales.NoticeStopped(), Spent: 9000})
	return nil
}

func (b routineBook) endTrial(id, trial int64, end routines.Trial) {
	b.w.mu.Lock()
	x := b.w.trials[id]
	if x == nil || x.ID != trial || x.Status != routines.Running {
		b.w.mu.Unlock()
		return
	}
	end.ID, end.At = x.ID, x.At
	b.w.trials[id] = &end
	var ended []chat.Event
	var of int64
	for whale, rs := range b.w.routines {
		i := slices.IndexFunc(rs, func(r routines.Routine) bool { return r.ID == id })
		if i < 0 {
			continue
		}
		of = whale
		for j := range b.w.talks[whale] {
			if e := &b.w.talks[whale][j]; e.Trial != nil && e.Trial.Routine == id && e.Trial.Now {
				e.Trial, e.Text = &chat.Tried{Routine: id}, locales.TrialLineShort(rs[i].Title)
				if end.Status == routines.Done {
					e.Text = locales.TrialLineDone(len(end.Would)+len(end.Asks), rs[i].Title)
				}
				ended = append(ended, chat.Event{What: chat.Changed, Entry: *e})
			}
		}
	}
	b.w.mu.Unlock()
	for _, ev := range ended {
		b.w.emit(of, ev)
	}
	b.w.changed()
}

func (b routineBook) Tried(id int64) (*routines.Trial, error) {
	b.w.mu.Lock()
	defer b.w.mu.Unlock()
	return b.w.trials[id], nil
}

// triedOut 是演示里试完的那一次。
func triedOut() routines.Trial {
	return routines.Trial{
		Status: routines.Done, Spent: 41000,
		Said: "每个工作日五点，你会收到一页日报：做完的、卡住的、明天要做的各一句。今天卡住的是限流那条。还剩几件要跑命令才数得出来，这次没数。",
		Would: []routines.Deed{
			{Do: "写", What: "~/文稿/日报/12月28日.md", More: "做完的 3 件，卡住的 1 件，明天要做的 2 件"},
			{Do: "运行", What: "grep -c '\\[ \\]' ~/文稿/待办清单.md", More: "数一数还剩几件没做", Command: true},
		},
		Asks: []routines.Deed{
			{Do: "用", What: connectors.ToolOf("邮箱", "send_email"), More: "subject：12 月 28 日日报\nto：me@example.com"},
		},
		Looked: []routines.Deed{
			{Do: "读", What: "~/文稿/待办清单.md"}, {Do: "读", What: "~/文稿/日报/12月25日.md"}, {Do: "翻旧话", What: "限流"},
		},
	}
}

func (b routineBook) Create(whale int64, s routines.Spec) (routines.Routine, error) {
	return b.create(whale, s, false)
}

func (b routineBook) Draft(whale int64, s routines.Spec) (routines.Routine, error) {
	return b.create(whale, s, true)
}

func (b routineBook) create(whale int64, s routines.Spec, paused bool) (routines.Routine, error) {
	b.w.mu.Lock()
	r := routines.Routine{ID: b.w.id(), Whale: whale, Last: "还没做过", LastOK: true, Spec: s, Paused: paused}
	b.w.fill(&r, s)
	b.w.routines[whale] = append(slices.Clone(b.w.routines[whale]), r)
	b.w.mu.Unlock()
	b.w.changed()
	return r, nil
}

// Suggest 演示一头鲸鱼建议把一件事设成自动化，给出那条建议。
func (w *World) Suggest(whale int64, s routines.Spec) int64 {
	w.mu.Lock()
	o := &routines.Offer{ID: w.id(), Whale: whale, Spec: s, When: routines.PlanOf(s.Trigger, w.now()).Words(), Status: routines.OfferOpen}
	e := w.add(whale, chat.Entry{Kind: chat.Offer, Offer: o})
	w.mu.Unlock()
	w.emit(whale, chat.Event{What: chat.Added, Entry: e})
	w.changed()
	return o.ID
}

func (b routineBook) Take(offer int64, s routines.Spec, paused bool) (made routines.Routine, err error) {
	whale, err := b.settle(offer, routines.OfferTaken)
	if err != nil {
		return made, err
	}
	return b.create(whale, s, paused)
}

func (b routineBook) Decline(offer int64) error {
	_, err := b.settle(offer, routines.OfferDeclined)
	return err
}

func (b routineBook) settle(offer int64, as routines.OfferStatus) (whale int64, err error) {
	w := b.w
	w.mu.Lock()
	var ev chat.Event
	for id, es := range w.talks {
		for i := range es {
			if o := es[i].Offer; o != nil && o.ID == offer {
				now := *o
				now.Status, es[i].Offer, whale = as, &now, id
				ev = chat.Event{What: chat.Changed, Entry: es[i]}
			}
		}
	}
	w.mu.Unlock()
	if whale == 0 {
		return 0, errNotFound
	}
	w.emit(whale, ev)
	w.changed()
	return whale, nil
}

func (b routineBook) Update(id int64, s routines.Spec) error {
	return b.edit(id, func(r *routines.Routine) { b.w.fill(r, s) })
}

func (b routineBook) Delete(id int64) error {
	b.w.mu.Lock()
	for whale, rs := range b.w.routines {
		b.w.routines[whale] = slices.DeleteFunc(slices.Clone(rs), func(r routines.Routine) bool { return r.ID == id })
	}
	delete(b.w.runs, id)
	delete(b.w.trials, id)
	b.w.mu.Unlock()
	b.w.changed()
	return nil
}

func (b routineBook) Runs(id int64) ([]routines.Run, error) {
	b.w.mu.Lock()
	defer b.w.mu.Unlock()
	return slices.Clone(b.w.runs[id]), nil
}

func (w *World) fill(r *routines.Routine, s routines.Spec) {
	r.Title, r.Spec, r.When = s.Title, s, routines.Called(s, routines.PlanOf(s.Trigger, w.now()).Words())
	w.plan(r)
}

// plan 算下一次是什么时候。演示里够用就行：今天的这个钟点过了就是明天。
func (w *World) plan(r *routines.Routine) {
	r.Next = time.Time{}
	p, now := routines.PlanOf(r.Spec.Trigger, w.now()), w.now()
	switch {
	case r.Paused || p.Rhythm == routines.OnChange || p.Rhythm == routines.Written:
	case p.Rhythm == routines.Once:
		if p.At.After(now) {
			r.Next = p.At
		}
	default:
		on := func(t time.Time) bool {
			switch day := int(t.Weekday()); p.Rhythm {
			case routines.Workdays:
				return day != 0 && day != 6
			case routines.Weekly:
				return slices.Contains(p.Days, day)
			case routines.Monthly:
				return t.Day() == p.Date
			}
			return true
		}
		for r.Next = p.At; !r.Next.After(now) || !on(r.Next); {
			r.Next = r.Next.AddDate(0, 0, 1)
		}
	}
}

// seedRoutines 把做过的几次都摆上：做成的、没做成的、跳过的、错过了补的、花到上限的。busy 的再多一个回头看过、没出声的。
func (w *World) seedRoutines(now time.Time, ago func(time.Duration) time.Time, busy bool) {
	day := 24 * time.Hour
	add := func(whale, id int64, s routines.Spec, paused bool, last string, ok bool, runs ...routines.Run) {
		r := routines.Routine{ID: id, Whale: whale, Paused: paused, Last: last, LastOK: ok}
		r.Over = len(runs) > 0 && runs[0].Status == routines.OverLimit
		w.fill(&r, s)
		w.routines[whale] = append(w.routines[whale], r)
		for i := range runs {
			runs[i].ID = id*100 + int64(i)
			if !runs[i].Ended.IsZero() || runs[i].Status == routines.Expired || runs[i].Status == routines.Overlapped {
				runs[i].Due = runs[i].Due.Truncate(time.Hour)
			}
		}
		if w.runs[id] = runs; len(runs) > 0 {
			w.routines[whale][len(w.routines[whale])-1].Ran = runs[0].Due
		}
	}
	ran := func(d time.Duration, st routines.Status, cause routines.Cause, spent int64, line string) routines.Run {
		at := ago(d).Truncate(time.Hour)
		return routines.Run{Due: at, Started: at, Ended: at.Add(3 * time.Minute), Status: st, Cause: cause, Spent: spent, Line: line}
	}
	skipped := func(d time.Duration, st routines.Status, missed int, line string) routines.Run {
		return routines.Run{Due: ago(d), Status: st, Cause: routines.Scheduled, Missed: missed, Line: line}
	}
	add(Main, 951, routines.Spec{Title: "写日报", Prompt: "把今天做完的、卡住的、明天要做的各写一句，数字从待办清单里来，不超过一屏。写好发给我。", Trigger: routines.Trigger{Cron: "0 17 * * 1-5"}, Limit: 200000}, false, "昨天写好，已发给你", true,
		ran(17*time.Hour, routines.Done, routines.Scheduled, 38000, "昨天写好，已发给你"), ran(41*time.Hour, routines.Done, routines.Scheduled, 41000, "写好了，有一处卡住"),
		skipped(65*time.Hour, routines.Overlapped, 0, "上一次还没做完，这次跳过了"))
	add(Main, 952, routines.Spec{Title: "收拾下载文件夹", Prompt: "把下载文件夹里超过一周没动过的文件按类型分到文件夹里，别删东西。", Trigger: routines.Trigger{Cron: "0 22 * * *"}}, true, "昨晚挪了 14 个文件", true,
		ran(12*time.Hour, routines.Done, routines.Scheduled, 22000, "昨晚挪了 14 个文件"))
	seen := triedOut()
	seen.ID, seen.At = 9520, ago(20*time.Minute)
	seen.Said = "每晚十点，下载文件夹里一周没动过的文件会按类型收进四个文件夹。现在这么做会挪 14 个，都不删。"
	seen.Would = []routines.Deed{{Do: "运行", What: "mkdir -p ~/下载/安装包 && mv ~/下载/*.dmg ~/下载/安装包/", More: "把 5 个安装包收到一起", Command: true}, {Do: "移到废纸篓", What: "未完成的下载.crdownload"}}
	seen.Asks, seen.Looked = nil, []routines.Deed{{Do: "找", What: "~/下载/*"}}
	w.trials[952] = &seen
	late := ran(4*time.Hour, routines.Done, routines.CatchUp, 61000, "错过了 3 次，只补最后一次。过了")
	late.Missed = 2
	add(Builds, 961, routines.Spec{Title: "跑一遍构建", Prompt: "拉下最新的代码跑一遍构建和测试，没过就说清哪一步挂了。", Trigger: routines.Trigger{Cron: "0 23 * * *"}}, false, "昨晚的过了", true,
		late, ran(28*time.Hour, routines.Done, routines.Scheduled, 58000, "过了"), skipped(52*time.Hour, routines.Expired, 4, "错过了 5 次，过了期限，没有补"))
	add(Builds, 962, routines.Spec{Title: "Dependency Digest：把用到的 12 个依赖的更新说明收成一页", Prompt: "看一遍这 12 个依赖这周的更新说明，挑出会弄坏构建的，一条一句。", Trigger: routines.Trigger{Cron: "30 8 * * 1"}, Limit: 500000}, false, "花到上限，停了", false,
		ran(4*day, routines.OverLimit, routines.Scheduled, 500000, "花到上限，停了"), ran(11*day, routines.Failed, routines.Manual, 12000, "没连上网"))
	add(Accounts, 971, routines.Spec{Title: "新来的发票记一笔", Prompt: "文件夹里来了新发票，就把日期、金额、对方记进流水。", Trigger: routines.Trigger{Folder: "~/文稿/发票", Pattern: "*.pdf"}}, false, "记了 2 张", true,
		ran(3*day, routines.Done, routines.Changed, 9000, "记了 2 张"))
	add(Accounts, 972, routines.Spec{Title: "月底对账", Prompt: "把这个月的对账单和流水对一遍，对不上的逐笔列出来，不猜原因。", Trigger: routines.Trigger{Cron: "0 9 28 * *"}}, false, "11 月的对完了，差 1 笔", true,
		ran(27*day, routines.Done, routines.Scheduled, 52000, "11 月的对完了，差 1 笔"))
	add(Tokyo, 991, routines.Spec{Title: "带上护照", Remind: "护照和两张打印的机票放进随身的包。", Trigger: routines.Trigger{At: time.Date(now.Year()+1, 3, 25, 20, 0, 0, 0, now.Location())}}, false, "还没做过", true)
	booked := ran(time.Hour, routines.Done, routines.Scheduled, 0, locales.RunReminded())
	booked.Ended = booked.Started
	add(Tokyo, 992, routines.Spec{Title: "看房价", Remind: "看一眼浅草那家酒店降价没有。", Trigger: routines.Trigger{Cron: "0 9 * * 1,5"}}, false, locales.RunReminded(), true, booked)
	if busy { // 鲸鱼给自己定的回头看，到点看过、没出声，又写了一句。
		looked := ran(9*time.Hour, routines.Done, routines.Scheduled, 0, locales.RunQuietNothing())
		looked.Ended, looked.Said = looked.Started, "磁盘清出来了，重跑也过了。"
		add(Builds, 963, routines.Spec{Title: "看磁盘清出来没有", Prompt: "看构建机的磁盘清出来没有，清出来就重跑昨晚挂的那次。", Trigger: routines.Trigger{At: ago(9 * time.Hour).Truncate(time.Hour)}, FollowUp: true}, false, locales.RunQuietNothing(), true, looked)
	}
	add(Practice, 981, routines.Spec{Title: "练二十分钟英语", Prompt: "用英语问我，一次问一句，我答完再问下一句。二十分钟收，说错的地方最后一起讲。", Trigger: routines.Trigger{Cron: "0 20 * * *"}}, false, "昨晚练了，改了 3 处", true,
		ran(14*time.Hour, routines.Done, routines.Scheduled, 31000, "昨晚练了，改了 3 处"))
}

// seedFiles 摆产物：今天、这周、更早的都有，有几个后来不在了，有一个后来又改过，有一个名字特别长。
func (w *World) seedFiles(ago func(time.Duration) time.Time) {
	day := 24 * time.Hour
	add := func(whale, id int64, group artifacts.Group, at time.Duration, name string) {
		w.files[whale] = append(w.files[whale], artifacts.File{ID: id, Name: name, Path: w.at(papers + "/" + name), Size: w.size(papers + "/" + name), At: ago(at), Group: group, Modified: w.made(papers + "/" + name), Shape: w.shape(papers + "/" + name), Whale: whale})
	}
	gone := func(whale, id int64, group artifacts.Group, at time.Duration, name string, kb int64) {
		w.files[whale] = append(w.files[whale], artifacts.File{ID: id, Name: name, Path: w.at(moved + "/" + name), Size: kb << 10, At: ago(at), Group: group, Gone: true})
	}
	add(Main, 801, artifacts.Today, 28*time.Minute, "README.en.md")
	add(Main, 802, artifacts.ThisWeek, 2*day, "限流实测.csv")
	add(Main, 803, artifacts.ThisWeek, 2*day, "催问邮件.md")
	add(Main, 804, artifacts.ThisWeek, 3*day, budget)
	add(Main, 805, artifacts.Earlier, 9*day, "会议记录-1215.md")
	gone(Main, 806, artifacts.Earlier, 16*day, "旧版首页截图.png", 640)
	add(Main, 807, artifacts.Earlier, 30*day, "接口说明-精简版.md")
	add(Release, 811, artifacts.ThisWeek, 25*time.Hour, "发布说明-1.4.md")
	add(Release, 812, artifacts.ThisWeek, 25*time.Hour, "对比图-浅色.png")
	add(Release, 813, artifacts.ThisWeek, 25*time.Hour, "对比图-深色.png")
	add(Release, 814, artifacts.ThisWeek, 25*time.Hour, "断网重发.mp4")
	add(Tokyo, 842, artifacts.Today, 14*time.Minute, lantern)
	add(Tokyo, 841, artifacts.ThisWeek, 5*day, "五天行程.md")
	gone(Practice, 821, artifacts.Today, 2*time.Hour, "错句本.md", 11)
	add(Practice, 822, artifacts.Today, 2*time.Hour, "生词表.csv")
	words := &w.files[Practice][1]
	words.Modified = words.Modified.Add(-time.Hour) // 交了以后又加过词
	gone(Practice, 823, artifacts.Today, 2*time.Hour, "原句和改法.md", 46)
}
